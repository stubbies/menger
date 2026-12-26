package benchmark

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

func measuredTask(t *testing.T, db *sql.DB, component, workload string, n int64, retry, pass bool) {
	t.Helper()
	ctx := t.Context()
	charge := func(ref ledger.Ref) {
		if n < 0 {
			return
		}
		requireOK(t, ledger.Charge(ctx, db, "example", ref.Step, accounting.Price{Version: 1, Source: "test", Category: "actual", Currency: "USD", Unit: "step", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Micros: &n}))
	}
	start := func(task, label string) ledger.Ref {
		var ref ledger.Ref
		var err error
		if component == "" {
			ref, err = ledger.Start(ctx, db, "example", task, label, label, "execute")
		} else {
			ref, err = ledger.StartMeasured(ctx, db, "example", task, label, label, "execute", component, workload)
		}
		requireOK(t, err)
		return ref
	}
	ref := start("", "case")
	if retry {
		requireOK(t, ledger.Finish(ctx, db, ref, ledger.Outcome{Status: "failed"}))
		charge(ref)
		ref = start(ref.Task, "")
	}
	requireOK(t, ledger.Finish(ctx, db, ref, ledger.Outcome{Status: "completed"}))
	charge(ref)
	check, _, err := ledger.BeginCheck(ctx, db, "example", ref.Run, "verifier")
	requireOK(t, err)
	status := "completed"
	if !pass {
		status = "failed"
	}
	_, err = ledger.EndCheck(ctx, db, check, ledger.Outcome{Status: status}, true)
	requireOK(t, err)
	charge(check)
}

func proposed(t *testing.T) (*sql.DB, Review, []byte) {
	t.Helper()
	ctx := t.Context()
	x, g, data := prepared(t)
	policy := SelectionPolicy{Enabled: true, Control: x.d.Reference, Authority: digest([]byte("reviewer")), Workload: digest([]byte("workload")), Tasks: 2, MaxLossMicros: 10}
	g.From = ledger.Now()
	measuredTask(t, x.db, x.d.Reference.SHA256, policy.Workload, 100, true, true)
	measuredTask(t, x.db, x.d.Reference.SHA256, policy.Workload, 100, false, true)
	snapshot, err := report.Proposals(ctx, x.db, g.Project, g.From, "", nil)
	requireOK(t, err)
	var plan contracts.ProposalPlan
	requireOK(t, json.Unmarshal(data, &plan))
	plan.Baseline = snapshot.Baseline
	data = encoded(plan)
	g.PlanSHA256 = digest(data)
	now := time.Unix(100000, 0)
	x.w.Now = func() time.Time { return now }
	x.f.run = func(p Pin) Process {
		i := len(x.f.calls) - 1
		if p != g.Candidate {
			now = now.Add(time.Duration(10+i) * time.Millisecond)
		}
		return Process{Status: "completed", Output: bytes.ToUpper([]byte(x.f.inputs[i]))}
	}
	requireOK(t, RunExperiment(ctx, x.db, x.w, g, data))
	s, e := OpenSession(ctx, x.db, g.Project, g.Study)
	requireOK(t, e)
	requireOK(t, s.Seal(ctx))
	r, e := ProposeSelection(ctx, x.db, g.Project, g.Study, data, policy)
	requireOK(t, e)
	return x.db, r, data
}

func approve(t *testing.T, db *sql.DB, r Review) {
	t.Helper()
	requireOK(t, DecideSelection(t.Context(), db, r.Grant.Project, r.ID(), r.Policy.Authority, true, time.Now().Add(time.Hour)))
}

func TestSelectionLifecycle(t *testing.T) {
	db, r, plan := proposed(t)
	ctx := t.Context()
	p := r.Grant.Project
	check := func(active bool) {
		pin, on, err := Selected(ctx, db, p, r.Control, r.Policy)
		requireOK(t, err)
		if on != active || active && pin != r.Grant.Candidate || !active && pin != r.Control {
			t.Fatal(pin, on)
		}
	}
	check(false)
	if DecideSelection(ctx, db, p, r.ID(), "unknown", true, time.Now().Add(time.Hour)) == nil || DecideSelection(ctx, db, p, r.ID(), r.Policy.Authority, true, time.Now().Add(-time.Hour)) == nil {
		t.Fatal("invalid approval")
	}
	requireOK(t, DecideSelection(ctx, db, p, r.ID(), r.Policy.Authority, false, time.Time{}))
	if ActivateSelection(ctx, db, p, r.ID(), r.Policy) == nil {
		t.Fatal("denial ignored")
	}
	next := func() Review {
		q, err := ProposeSelection(ctx, db, p, r.Grant.Study, plan, r.Policy)
		requireOK(t, err)
		return q
	}
	r = next()
	approve(t, db, r)
	stale := r.ID()
	r = next()
	approve(t, db, r)
	if activateSelection(ctx, db, p, r.ID(), r.Policy, func() time.Time { return time.Now().Add(2 * time.Hour) }) == nil {
		t.Fatal("expired approval")
	}
	changed := r.Policy
	changed.MaxLossMicros++
	if ActivateSelection(ctx, db, p, stale, r.Policy) == nil || ActivateSelection(ctx, db, p, r.ID(), changed) == nil || ActivateSelection(ctx, db, "other", r.ID(), r.Policy) == nil {
		t.Fatal("stale authorization")
	}
	_, err := db.Exec("CREATE TRIGGER stop_write AFTER INSERT ON selection_history WHEN NEW.kind='activated' BEGIN SELECT RAISE(ABORT,'stop'); END")
	requireOK(t, err)
	if ActivateSelection(ctx, db, p, r.ID(), r.Policy) == nil {
		t.Fatal("partial write")
	}
	check(false)
	_, err = db.Exec("DROP TRIGGER stop_write")
	requireOK(t, err)
	requireOK(t, ActivateSelection(ctx, db, p, r.ID(), r.Policy))
	check(true)
	if pin, on, e := Selected(ctx, db, p, r.Control, SelectionPolicy{}); on || pin != r.Control || e != nil {
		t.Fatal("default enabled")
	}
	if _, err = db.Exec("UPDATE selection_history SET recorded='changed'"); err == nil {
		t.Fatal("history rewrite")
	}
	if _, err = db.Exec("DELETE FROM selection_history"); err == nil {
		t.Fatal("history deletion")
	}
	requireOK(t, RollbackSelection(ctx, db, p, r.ID()))
	check(false)
	if ActivateSelection(ctx, db, p, r.ID(), r.Policy) == nil {
		t.Fatal("replayed approval")
	}
	counts, err := ledger.Purge(ctx, db, p, p)
	requireOK(t, err)
	if counts["selection_history"] != 8 || counts["attempt_bindings"] != 3 {
		t.Fatal(counts)
	}
}

func TestSelectionDrift(t *testing.T) {
	db, r, _ := proposed(t)
	approve(t, db, r)
	measuredTask(t, db, r.Control.SHA256, r.Policy.Workload, 10, false, true)
	if ActivateSelection(t.Context(), db, "example", r.ID(), r.Policy) == nil {
		t.Fatal("cohort drift")
	}
}

func TestSelectionBaselineSuperseded(t *testing.T) {
	db, r, _ := proposed(t)
	approve(t, db, r)
	ctx := t.Context()
	s, err := OpenSession(ctx, db, "example", "fresh")
	requireOK(t, err)
	requireOK(t, PinBaseline(ctx, s, "replacement", "frozen"))
	if ActivateSelection(ctx, db, "example", r.ID(), r.Policy) == nil {
		t.Fatal("superseded baseline")
	}
}

func TestConcurrentActivation(t *testing.T) {
	db, r, _ := proposed(t)
	approve(t, db, r)
	db.SetMaxOpenConns(2)
	ctx := t.Context()
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- ActivateSelection(ctx, db, "example", r.ID(), r.Policy) }()
	}
	a, b := <-done, <-done
	if (a == nil) == (b == nil) {
		t.Fatal(a, b)
	}
	saved, kind, e := CurrentReview(ctx, db, "example")
	requireOK(t, e)
	if saved.ID() != r.ID() || kind != "activated" {
		t.Fatal("wrong selection")
	}
	requireOK(t, RollbackSelection(ctx, db, "example", saved.ID()))
}
