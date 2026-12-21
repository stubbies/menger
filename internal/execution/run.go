package execution

import (
	"context"
	"github.com/stubbies/menger/internal/ledger"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Request struct {
	Dir        string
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
	return cmd, nil
}
func Run(ctx context.Context, r Request) (o ledger.Outcome) {
	start := time.Now()
	defer func() { ms := time.Since(start).Milliseconds(); o.Duration = &ms }()
	cmd, e := r.command()
	if e != nil || ctx.Err() != nil || cmd.Start() != nil {
		o.Status = "start_failed"
		return
	}
	e = cmd.Wait()
	exit := cmd.ProcessState.ExitCode()
	o.Exit = &exit
	o.Status = "completed"
	if e != nil {
		o.Status = "failed"
	}
	return
}
