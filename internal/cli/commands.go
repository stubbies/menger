package cli

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/stubbies/menger/internal/accounting"
	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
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
	"infer":      {"project label check-label task grant prompt artifact max-output-tokens format", true, false, infer},
	"daemon":     {"", false, false, serve},
	"purge":      {"project confirm", true, false, purge},
	"export":     {"project format", false, false, export},
	"proposals":  {"project from until plan", false, false, proposals},
	"operations": {"project from until format input-limit fingerprints", false, false, operationReport},
	"retries":    {"project from until format", false, false, retryReport},
	"usage":      {"project from until format", false, false, usageReport},
	"charge":     {"project step price", true, false, charge},
	"hook":       {"project run source", true, false, hook},
	"observe":    {"project label check-label task source artifact link", true, false, observe},
	"inspect":    {"project run", false, false, inspect},
	"history":    {"project after limit", false, false, history},
	"reconcile":  {"project run", true, false, reconcile},
	"verify":     {"project run verifier timeout pass-env artifact cwd", true, true, verify},
	"run":        {"project label check-label task timeout pass-env artifact hooks cwd", true, true, run},
	"discover":   {"root project", false, false, discover},
	"project":    {"root name", true, false, register},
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
	if spec.child {
		idx := slices.Index(args, "--")
		if idx < 0 || idx == len(args)-1 {
			return bad()
		}
		r.argv = args[idx+1:]
		args = args[:idx]
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || r.flags["config"] == "" {
		return bad()
	}
	if op != "daemon" && op != "project" && op != "discover" && r.flags["project"] == "" {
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
		if p := r.flags["project"]; p != "" {
			err = projects.CheckID(ctx, r.db, p)
		}
		if err == nil {
			err = spec.handle(r)
		}
		if e := r.db.Close(); err == nil {
			err = e
		}
	}
	if errors.Is(err, projects.Invalid) || errors.Is(err, ledger.Conflict) || errors.Is(err, accounting.Invalid) || errors.Is(err, sql.ErrNoRows) {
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
