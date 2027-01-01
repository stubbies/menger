package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/plugins"
)

// Only host-assigned references and fixed outcomes may leave the server.
type outcome struct {
	Index  int    `json:"index"`
	Status string `json:"status"`
	Task   string `json:"task_id,omitempty"`
	Run    string `json:"run_id,omitempty"`
	Step   string `json:"step_id,omitempty"`
	Check  string `json:"check_id,omitempty"`
}

func (s *Server) call(ctx context.Context, id jsontext.Value, op operation, input string) object {
	// Resolve the entire chain before creating ledger entries or launching a
	// process. The plugin host also checks each grant at dispatch time.
	items, e := s.host.List(ctx)
	if e != nil || !s.authorized() || !op.allowed(items) {
		return failure(id, -32001, "Operation unavailable")
	}
	steps := make([]outcome, len(op.Steps))
	failed := false
	for i, step := range op.Steps {
		v := outcome{Index: i + 1, Status: "skipped"}
		if !failed {
			v = s.runStep(ctx, op.Name, step, input, i+1)
			failed = v.Status != "verified"
			input = *step.Expected
		}
		steps[i] = v
	}
	result := object{"schema_version": 1, "steps": steps}
	text, _ := json.Marshal(result)
	return success(id, object{"isError": failed, "structuredContent": result,
		"content": []object{{"type": "text", "text": string(text)}}})
}

func status(e error) string {
	switch {
	case errors.Is(e, context.Canceled):
		return "cancelled"
	case errors.Is(e, context.DeadlineExceeded):
		return "timed_out"
	case errors.Is(e, plugins.ErrDenied):
		return "denied"
	case e != nil:
		return "failed"
	default:
		return "completed"
	}
}

// Each step is its own task, never an apparent retry of the previous step.
// Bind the check to the returned bytes and compare to an operator-provided
// exact answer. A plugin cannot assert its own verification verdict.
func (s *Server) runStep(ctx context.Context, name string, step step, input string, index int) outcome {
	v := outcome{Index: index, Status: "uncertain"}
	if !s.authorized() {
		v.Status = "denied"
		return v
	}
	if ctx.Err() != nil {
		v.Status = status(ctx.Err())
		return v
	}
	db := s.host.DB
	const verifier = "mcp-exact-v1"
	ref, e := ledger.Start(ctx, db, s.host.Project, "", fmt.Sprintf("%s.%d", name, index), verifier, "execute")
	if e != nil {
		return v
	}
	v.Task, v.Run, v.Step = ref.Task, ref.Run, ref.Step
	start := time.Now()
	result, e := s.host.InvokeGuarded(ctx, step.Pin, step.Action, input, s.authorized)
	if ctx.Err() != nil {
		e = ctx.Err()
	}
	ms := time.Since(start).Milliseconds()
	o := ledger.Outcome{Status: status(e), Duration: &ms}
	if o.Status == "denied" {
		o.Status = "failed"
	}
	if e == nil {
		o.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(*result.Output)))
	}
	finish := context.WithoutCancel(ctx)
	if ledger.Finish(finish, db, ref, o) != nil {
		return v
	}
	if e != nil {
		v.Status = status(e)
		return v
	}
	check, digest, e := ledger.BeginCheck(finish, db, ref.Project, ref.Run, verifier)
	if e != nil {
		return v
	}
	v.Check = check.Step
	checkOutcome := ledger.Outcome{Status: "completed"}
	if *result.Output != *step.Expected {
		checkOutcome.Status = "failed"
	}
	verdict, e := ledger.EndCheck(finish, db, check, checkOutcome, digest == o.Digest && digest != "")
	if e == nil {
		switch verdict {
		case "verified":
			v.Status = "verified"
		case "failed":
			v.Status = "mismatch"
		}
	}
	return v
}
