package cli

import (
	"context"
	"os"
	"time"

	"github.com/stubbies/menger/internal/adapters/hooks"
	"github.com/stubbies/menger/internal/ledger"
)

func hook(r request) error {
	ctx, cancel := context.WithTimeout(r.ctx, time.Second)
	defer cancel()
	source := r.flags["source"]
	run := r.flags["run"]
	if run == "" || (source != "claude-code" && source != "codex") {
		return usage
	}
	v, e := hooks.Read(ctx, os.Stdin, source)
	if e != nil {
		v = hooks.Event{Kind: "gap"}
	}
	return ledger.Hook(r.ctx, r.db, r.flags["project"], run, source, v.Call, v.Kind)
}
