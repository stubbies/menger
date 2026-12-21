package cli

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/stubbies/menger/internal/adapters/codex"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
	"github.com/stubbies/menger/internal/projects"
)

func observe(r request) error { return capture(r, os.Stdin) }

func capture(r request, in io.ReadCloser) error {
	f := r.flags
	if f["source"] != "codex" {
		return usage
	}
	root, e := projects.Workspace(r.ctx, r.db, f["project"])
	if e != nil {
		return e
	}
	ref, e := ledger.Start(r.ctx, r.db, f["project"], f["task"], f["label"], f["check-label"], "observe")
	if e != nil {
		return e
	}
	start := time.Now()
	var c observation.Counter
	var active, failed, gap bool
	coverage, err := observation.Read(r.ctx, in, codex.Decode, func(v observation.Fact) error {
		switch v.Kind {
		case "turn.started":
			gap = gap || active
			active = true
		case "turn.completed":
			if !active {
				gap = true
				return nil
			}
			active = false
			return c.Add(uint64(c.Samples+1), v.Counts, false)
		case "turn.failed", "error":
			failed = true
			active = false
		}
		return nil
	})
	ms := time.Since(start).Milliseconds()
	c.Incomplete = gap || active || coverage.Incomplete || err != nil || c.Samples == 0 || failed
	o := ledger.Outcome{Status: "completed", Duration: &ms}
	switch {
	case r.ctx.Err() != nil:
		o.Status = "cancelled"
	case failed:
		o.Status = "failed"
	case c.Incomplete:
		o.Status = "incomplete"
	case f["artifact"] != "":
		o.Digest = digest(root, f["artifact"])
		if o.Digest == "" {
			o.Status = "incomplete"
		}
	}
	return r.result(ref, o, ledger.EndObservation(context.WithoutCancel(r.ctx), r.db, ref, o, "codex", c.Totals))
}
