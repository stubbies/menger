package cli

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/stubbies/menger/internal/adapters/claude"
	"github.com/stubbies/menger/internal/adapters/codex"
	"github.com/stubbies/menger/internal/adapters/gemini"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
	"github.com/stubbies/menger/internal/projects"
)

func observe(r request) error { return capture(r, os.Stdin) }

func capture(r request, in io.ReadCloser) error {
	f := r.flags
	var stream codex.Stream
	var decode observation.Decoder
	switch f["source"] {
	case "codex":
		decode = stream.Decode
	case "claude-code":
		decode = claude.Decode
	case "gemini":
		decode = gemini.Decode
	default:
		return usage
	}
	linked := f["link"] != ""
	if linked && (f["source"] != "codex" || f["link"] != "mcp" || f["task"] != "" || f["label"] != "" || f["check-label"] != "" || f["artifact"] != "") {
		return usage
	}
	root, e := projects.Workspace(r.ctx, r.db, f["project"])
	if e != nil {
		return e
	}
	artifact, e := bindArtifact(root, f["artifact"])
	if e != nil {
		return e
	}
	defer artifact.close()
	ref := ledger.Ref{Project: f["project"]}
	if !linked {
		ref, e = ledger.Start(r.ctx, r.db, f["project"], f["task"], f["label"], f["check-label"], "observe")
		if e != nil {
			return e
		}
	}
	start := time.Now()
	var c observation.Counter
	var active, failed, gap bool
	var turns int
	coverage, err := observation.Read(r.ctx, in, decode, func(v observation.Fact) error {
		switch v.Kind {
		case "turn.started":
			turns++
			gap = gap || active
			active = true
		case "turn.completed", "turn.failed":
			failed = failed || v.Kind == "turn.failed"
			if !active {
				gap = true
				return nil
			}
			active = false
			if v.Kind == "turn.failed" && v.Counts == (observation.Counts{}) {
				return nil
			}
			return c.Add(uint64(c.Samples+1), v.Counts, false)
		case "error":
			failed = true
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
		o.Digest = artifact.digest()
		if o.Digest == "" {
			o.Status = "incomplete"
		}
	}
	if turns != 1 || stream.Ambiguous {
		stream.Call = nil
	}
	if linked && stream.Call == nil {
		return usage
	}
	ref, e = ledger.RecordObservation(context.WithoutCancel(r.ctx), r.db, ref, o, f["source"], c.Totals, stream.Call)
	if e == ledger.Conflict {
		return usage
	}
	return r.result(ref, o, e)
}
