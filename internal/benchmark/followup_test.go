package benchmark

import (
	"math"
	"slices"
	"testing"
)

func TestFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name, reason, decision string
		cost                   int64
	}{
		{"gain", "", "observed_gain", 50}, {"miss", "missing_costs", "incomplete", -1},
		{"untracked", "selection_bias", "incomplete", 50}, {"changed", "workload_changed", "incomplete", 50},
		{"regression", "loss_limit", "rollback", 120}, {"failure", "verification_regression", "rollback", 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db, r, _ := proposed(t)
			approve(t, db, r)
			requireOK(t, ActivateSelection(ctx, db, "example", r.ID(), r.Policy))
			inspect := func() FollowUp { v, e := MonitorSelection(ctx, db, "example", r.ID()); requireOK(t, e); return v }
			component, workload := r.Grant.Candidate.SHA256, r.Policy.Workload
			measuredTask(t, db, component, workload, tc.cost, false, true)
			if v := inspect(); v.NetMicros != nil || !slices.Contains(v.Reasons, "insufficient_support") {
				t.Fatal(v)
			}
			if tc.name == "changed" {
				workload = digest([]byte("other"))
			}
			if tc.name == "untracked" {
				component = ""
			}
			measuredTask(t, db, component, workload, tc.cost, false, tc.name != "failure")
			measuredTask(t, db, component, workload, 999, false, true)
			v := inspect()
			if v.Decision != tc.decision || tc.reason != "" && !slices.Contains(v.Reasons, tc.reason) || v.Observed.Tasks != 2 {
				t.Fatal(v)
			}
			if tc.name == "gain" && (*v.GrossMicros != 300 || *v.NetMicros != 245 || v.PredictedLow != 345 || v.PredictedHigh != 395) {
				t.Fatal(v)
			}
			if tc.decision == "incomplete" && v.NetMicros != nil {
				t.Fatal("unsupported gain")
			}
			if tc.decision == "rollback" {
				requireOK(t, RollbackSelection(ctx, db, "example", r.ID()))
			}
		})
	}
}

func TestFollowUpBoundaries(t *testing.T) {
	r := Review{Policy: SelectionPolicy{Tasks: 2, MaxLossMicros: 10}, Baseline: Cohort{Micros: 100}, ExperimentMicros: 10}
	r.Grant.Allocation.Ceiling.Basis = "USD/estimated"
	c := Cohort{Tasks: 2, Verified: 2, Eligible: 2, Steps: 4, PricedSteps: 4, Micros: 50}
	f, e := reconcile(r, c)
	requireOK(t, e)
	if f.Decision != "modeled_gain" {
		t.Fatal(f)
	}
	c.Micros = 100
	f, e = reconcile(r, c)
	requireOK(t, e)
	if f.Decision != "no_gain" || *f.NetMicros != -10 {
		t.Fatal(f)
	}
	c.Micros = math.MaxInt64
	r.ExperimentMicros = 200
	if _, e = reconcile(r, c); e == nil {
		t.Fatal("overflow")
	}
	c.Eligible, c.Verified = 1, 1
	f, e = reconcile(r, c)
	requireOK(t, e)
	if f.Decision != "incomplete" || f.NetMicros != nil {
		t.Fatal("missing verification treated as failure")
	}
}
