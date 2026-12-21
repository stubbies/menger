package cli

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

type request struct {
	ctx       context.Context
	db        *sql.DB
	out, diag io.Writer
	flags     map[string]string
	argv      []string
}
type command struct {
	options      string
	write, child bool
	handle       func(request) error
}

var commands = map[string]command{
	"daemon":  {"", false, false, serve},
	"purge":   {"project confirm", true, false, purge},
	"export":  {"project format", false, false, export},
	"usage":   {"project from until format", false, false, usageReport},
	"charge":  {"project step price", true, false, charge},
	"observe": {"project label check-label task source artifact", true, false, observe},
	"inspect": {"project run", false, false, inspect}, "history": {"project after limit", false, false, history}, "reconcile": {"project run", true, false, reconcile},
	"verify":   {"project run verifier timeout pass-env artifact", true, true, verify},
	"run":      {"project label check-label task timeout pass-env artifact", true, true, run},
	"discover": {"root project", false, false, discover},
	"project":  {"root name", true, false, register},
}
var usage = d.New(d.Usage, nil)

func execute(spec command, args []string, out, diag io.Writer) int {
	op := args[0]
	args = args[1:]
	bad := func() int { return d.Report(diag, slog.LevelInfo, op, usage) }
	if op == "project" {
		if len(args) == 0 || args[0] != "register" {
			return bad()
		}
		args = args[1:]
	}
	r := request{out: out, diag: diag, flags: map[string]string{}}
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, name := range strings.Fields("config " + spec.options) {
		fs.Func(name, "", func(v string) error {
			if r.flags[name] != "" || v == "" {
				return usage
			}
			r.flags[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || r.flags["config"] == "" {
		return bad()
	}
	r.argv = fs.Args()
	if spec.child {
		idx := len(args) - len(r.argv)
		if len(r.argv) == 0 || idx < 1 || args[idx-1] != "--" {
			return bad()
		}
	} else if len(r.argv) > 0 {
		return bad()
	}
	cfg, err := load(r.flags["config"])
	if err != nil {
		return d.Report(diag, cfg.Level, op, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	r.ctx = ctx
	r.db, err = storage.Existing(ctx, os.Getenv("HOME"), !spec.write)
	if err == nil {
		err = spec.handle(r)
		if e := r.db.Close(); err == nil {
			err = e
		}
	}
	if errors.Is(err, projects.Invalid) {
		err = usage
	}
	return d.Report(diag, cfg.Level, op, err)
}
func register(r request) error {
	id, e := projects.Register(r.ctx, r.db, r.flags["root"], r.flags["name"])
	if e == nil {
		_, e = fmt.Fprintln(r.out, id)
	}
	return e
}
func discover(r request) error {
	id, e := projects.Discover(r.ctx, r.db, r.flags["root"], r.flags["project"])
	if e == nil {
		_, e = fmt.Fprintln(r.out, id)
	}
	return e
}
