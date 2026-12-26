package benchmark

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/ledger"
)

func TestExperimentOutcomes(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{
		{"deterministic", "improved"}, {"prompt", "regressed"}, {"tool", "incomplete"}, {"model", "improved"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			x, g, plan := prepared(t)
			ctx := t.Context()
			g.Kind = tc.kind
			now := time.Unix(100000, 0)
			x.w.Now = func() time.Time { return now }
			x.f.run = func(p Pin) Process {
				i := len(x.f.calls) - 1
				if p == g.Candidate {
					switch tc.want {
					case "regressed":
						return Process{Status: "completed", Output: []byte("wrong")}
					case "incomplete":
						return Process{Status: "start_failed"}
					}
				} else {
					now = now.Add(time.Duration(10+i) * time.Millisecond)
				}
				return Process{Status: "completed", Output: bytes.ToUpper([]byte(x.f.inputs[i]))}
			}
			requireOK(t, RunExperiment(ctx, x.db, x.w, g, plan))
			if len(x.f.calls) != 16 {
				t.Fatal("launch count")
			}
			for i := 0; i < 16; i += 2 {
				if x.f.inputs[i] != x.f.inputs[i+1] || x.f.calls[i] == x.f.calls[i+1] {
					t.Fatal("unpaired")
				}
			}
			s, e := OpenSession(ctx, x.db, g.Project, g.Study)
			requireOK(t, e)
			if x.w.Retry(ctx, s, s.Slots()[0].ID) == nil {
				t.Fatal("retry bypass")
			}
			requireOK(t, s.Seal(ctx))
			r, e := EvaluateExperiment(ctx, x.db, g.Project, g.Study)
			requireOK(t, e)
			if r.Reserved != g.Allocation.Ceiling || r.OverheadMicros != 7 || r.Kind != g.Kind {
				t.Fatal(r.Reserved)
			}
			grant := &ReplayGrant{Project: g.Project, Study: g.Study, Mode: "rerun", NewID: "again", Until: time.Now().Add(time.Minute)}
			if _, e = Replay(ctx, x.db, g.Project, g.Study, ReplayRequest{Mode: "rerun", NewID: "again", Grant: grant, Worker: x.w}); e == nil {
				t.Fatal("unbudgeted replay")
			}
			if r.Decision != tc.want || len(x.f.calls) != 16 {
				t.Fatal(r.Decision, r.Reasons, r.Intervals)
			}
			counts, e := ledger.Purge(ctx, x.db, g.Project, g.Project)
			requireOK(t, e)
			if counts["experiment_reservations"] != 1 {
				t.Fatal(counts)
			}
		})
	}
}

func TestExperimentRefusals(t *testing.T) {
	x, g, plan := prepared(t)
	ctx := t.Context()
	for _, change := range []func(*ExperimentGrant){
		func(v *ExperimentGrant) { v.Allocation.Ceiling.Runs-- },
		func(v *ExperimentGrant) { v.Allocation.Ceiling.Micros-- },
		func(v *ExperimentGrant) { v.Allocation.Ceiling.WallMS-- },
		func(v *ExperimentGrant) { v.Allocation.OverheadMicros++; v.Allocation.Ceiling.Micros++ },
		func(v *ExperimentGrant) { v.Candidate.Version = "2.0.0" },
		func(v *ExperimentGrant) { v.Kind = "unknown" },
		func(v *ExperimentGrant) { v.PlanSHA256 = strings.Repeat("0", 64) },
	} {
		v := g
		change(&v)
		if RunExperiment(ctx, x.db, x.w, v, plan) == nil {
			t.Fatal(v)
		}
	}
	x.p.Assertion = JSON
	x.new(t, "drift")
	drift := g
	drift.Study = "drift"
	if RunExperiment(ctx, x.db, x.w, drift, plan) == nil {
		t.Fatal("policy drift")
	}
	_, e := ledger.Start(ctx, x.db, "example", "", "changed", "check", "execute")
	requireOK(t, e)
	if RunExperiment(ctx, x.db, x.w, g, plan) == nil || x.w.Runner.(*spy).probes != 0 || len(x.f.calls) != 0 {
		t.Fatal("stale or unauthorized launch")
	}
}

func TestExperimentInterrupted(t *testing.T) {
	x, g, plan := prepared(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x.f.run = func(Pin) Process { cancel(); return Process{Status: "cancelled"} }
	if !errors.Is(RunExperiment(ctx, x.db, x.w, g, plan), context.Canceled) {
		t.Fatal("cancel")
	}
	ctx = t.Context()
	s, e := OpenSession(ctx, x.db, g.Project, g.Study)
	requireOK(t, e)
	if x.w.Run(ctx, s) == nil || x.w.Retry(ctx, s, "slot-1") == nil || len(x.f.calls) != 1 {
		t.Fatal("resume bypass")
	}
	requireOK(t, s.Seal(ctx))
	r, e := EvaluateExperiment(ctx, x.db, g.Project, g.Study)
	requireOK(t, e)
	if r.Decision != "incomplete" {
		t.Fatal(r.Decision)
	}
}
