package benchmark

import (
	"bytes"
	"testing"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

func prepared(t *testing.T) (experiment, ExperimentGrant, []byte) {
	t.Helper()
	ctx := t.Context()
	x := setupStudy(t)
	// Four independent cases with one warmup and one measured pair each.
	x.d.Schedule.Repetitions = 1
	x.d.RequiredMetrics = []string{"correctness", "latency"}
	for _, id := range []string{"third", "fourth"} {
		x.w.Data.order = append(x.w.Data.order, id)
		x.w.Data.inputs[id] = []byte(id)
		x.w.Answers.values[id] = bytes.ToUpper([]byte(id))
	}
	for _, id := range x.w.Data.order {
		x.w.Data.strata[id] = "all"
	}
	base := x.new(t, "control")
	requireOK(t, x.w.Run(ctx, base))
	requireOK(t, base.Seal(ctx))
	requireOK(t, PinBaseline(ctx, base, "frozen", ""))
	x.f = &fakeRunner{}
	x.w.Runner = &spy{fakeRunner: x.f, available: true}
	x.new(t, "fresh")
	first, e := ledger.Start(ctx, x.db, "example", "", "task", "check", "execute")
	requireOK(t, e)
	complete := func(ref ledger.Ref, status string) {
		requireOK(t, ledger.Finish(ctx, x.db, ref, ledger.Outcome{Status: status}))
		n := int64(100)
		requireOK(t, ledger.Charge(ctx, x.db, "example", ref.Step, accounting.Price{Version: 1, Source: "test", Category: "actual", Currency: "USD", Unit: "step", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Micros: &n}))
	}
	complete(first, "failed")
	retry, e := ledger.Start(ctx, x.db, "example", first.Task, "", "", "execute")
	requireOK(t, e)
	complete(retry, "completed")
	r, e := report.Proposals(ctx, x.db, "example", "", "", nil)
	requireOK(t, e)
	plan := encoded(contracts.ProposalPlan{Version: 1, Baseline: r.Baseline, Basis: "USD/actual", Alternatives: []contracts.Alternative{{Hypothesis: "reduce_retries", Variant: x.d.Candidate.SHA256, Low: 50, High: 100, Overhead: 55}}})
	g := ExperimentGrant{Project: "example", Study: "fresh", Baseline: "frozen", Kind: "deterministic", PlanSHA256: digest(plan), Candidate: x.d.Candidate, Allocation: Allocation{Budget{16, 5000, 55, "USD/actual"}, 5000, 7}}
	return x, g, plan
}
