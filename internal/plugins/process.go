package plugins

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	startupLimit  = 5 * time.Second
	shutdownLimit = time.Second
	cancelGrace   = 200 * time.Millisecond
)

// Stage a single self-contained executable. The bytes hashed here are the
// bytes launched, even if the installation is replaced during negotiation.
func (c Candidate) stage(ctx context.Context, dir, tmp string) (string, error) {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return "", ErrInvalid
	}
	defer root.Close()
	path := filepath.Join(tmp, "plugin")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if e != nil {
		return "", ErrFailed
	}
	budget := int64(maxExecutable)
	current, e := inspect(ctx, root, c.file, f, &budget)
	closeErr := f.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil || current.Pin != c.Pin {
		return "", ErrInvalid
	}
	return path, nil
}

type call struct {
	frame     []byte
	authorize func() error
	cancel    bool
}

func (c Candidate) run(ctx context.Context, dir, workspace string, invoke *call) (Result, error) {
	tmp, e := os.MkdirTemp("", "menger-plugin-")
	if e != nil {
		return Result{}, ErrFailed
	}
	defer os.RemoveAll(tmp)
	if !filepath.IsAbs(tmp) {
		return Result{}, ErrFailed
	}
	path, e := c.stage(ctx, dir, tmp)
	if e != nil {
		return Result{}, e
	}
	cmd := exec.Command(path)
	cmd.Dir = workspace
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, e := cmd.StdinPipe()
	if e != nil {
		return Result{}, ErrFailed
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		return Result{}, ErrFailed
	}
	defer out.Close()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if cmd.Start() != nil {
		return Result{}, ErrFailed
	}
	pid := cmd.Process.Pid
	// The controller owns deadlines and revocation. A blocked read or write
	// cannot prevent it from closing both pipes and reaping the process group.
	kill := func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = in.Close()
		_ = out.Close()
	}
	reader := bufio.NewReaderSize(out, maxFrame+1)
	done := make(chan error, 1)
	var result Result
	phase := func(limit time.Duration, work func() error, canCancel bool) error {
		op, stop := context.WithTimeout(ctx, limit)
		defer stop()
		go func() { done <- work() }()
		select {
		case err := <-done:
			return err
		case <-op.Done():
			if canCancel {
				msg, _ := frame("", "cancel", map[string]string{"id": "2"})
				// Never let an unresponsive reader block termination.
				sent := make(chan struct{})
				go func() { _, _ = in.Write(msg); close(sent) }()
				select {
				case <-done:
					kill()
					<-sent
					return op.Err()
				case <-time.After(cancelGrace):
				}
				kill()
				<-sent
			} else {
				kill()
			}
			<-done
			return op.Err()
		}
	}
	e = phase(startupLimit, func() error { return initialize(in, reader, c.Manifest) }, false)
	if e == nil && invoke != nil {
		e = invoke.authorize()
		if e == nil {
			e = ctx.Err()
		}
		if e == nil {
			e = phase(5*time.Minute, func() error {
				if _, err := in.Write(invoke.frame); err != nil {
					return ErrFailed
				}
				var err error
				result, err = readResult(reader, c.Manifest)
				return err
			}, invoke.cancel)
		}
	}
	if e != nil {
		kill()
		_ = cmd.Wait()
		return Result{}, e
	}
	_ = in.Close()
	// Require clean EOF and a successful exit. Reject any extra stdout.
	e = phase(shutdownLimit, func() error {
		if _, err := reader.ReadByte(); err != io.EOF {
			kill()
			_ = cmd.Wait()
			return ErrProtocol
		}
		if cmd.Wait() != nil {
			return ErrFailed
		}
		return nil
	}, false)
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	if e != nil {
		return Result{}, e
	}
	return result, nil
}
