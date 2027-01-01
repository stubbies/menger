package execution

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/stubbies/menger/internal/ledger"
)

type Request struct {
	Dir        string
	HookRun    string
	Args, Pass []string
	Out, Err   io.Writer
	Timeout    time.Duration
}

func (r Request) command() (*exec.Cmd, error) {
	if len(r.Args) == 0 || r.Args[0] == "" || !filepath.IsAbs(r.Dir) {
		return nil, os.ErrInvalid
	}
	path := os.Getenv("PATH")
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			return nil, os.ErrPermission
		}
	}
	bin, e := exec.LookPath(r.Args[0])
	if e != nil || !filepath.IsAbs(bin) {
		return nil, os.ErrPermission
	}
	cmd := exec.Command(bin, r.Args[1:]...)
	cmd.Dir = r.Dir
	cmd.Stdout = r.Out
	cmd.Stderr = r.Err
	cmd.Env = []string{"PATH=" + path}
	for _, k := range append([]string{"HOME", "TMPDIR", "LANG", "LC_ALL"}, r.Pass...) {
		if k == "" || strings.ContainsAny(k, "=\x00") {
			return nil, os.ErrInvalid
		}
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if r.HookRun != "" {
		cmd.Env = append(cmd.Env, "MENGER_RUN_ID="+r.HookRun)
	}
	return cmd, nil
}

func Run(ctx context.Context, r Request) (o ledger.Outcome) {
	start := time.Now()
	defer func() { ms := time.Since(start).Milliseconds(); o.Duration = &ms }()
	if r.Timeout == 0 {
		r.Timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	if ctx.Err() != nil {
		o.Status = cancelStatus(ctx)
		return
	}
	cmd, e := r.command()
	if e != nil {
		o.Status = "start_failed"
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	if cmd.Start() != nil {
		o.Status = "start_failed"
		return
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e = <-done:
	case <-ctx.Done():
		select {
		case e = <-done:
		default:
			o.Status = cancelStatus(ctx)
			stopGroup(cmd.Process.Pid, done)
			return
		}
	}
	exit := cmd.ProcessState.ExitCode()
	o.Exit = &exit
	o.Status = "completed"
	if e != nil {
		o.Status = "failed"
	}
	return
}

func cancelStatus(ctx context.Context) string {
	if ctx.Err() == context.DeadlineExceeded {
		return "timed_out"
	}
	return "cancelled"
}

// Wait for both the direct child and any remaining members of its process group.
func stopGroup(pid int, done <-chan error) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			done = nil
		case <-tick.C:
		case <-timer.C:
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			if done != nil {
				<-done
			}
			return
		}
		if done == nil && syscall.Kill(-pid, 0) == syscall.ESRCH {
			return
		}
	}
}
