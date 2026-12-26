package report

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
)

func TestProposalSnapshotAndRanking(t *testing.T) {
	db, p := retryDB(t)
	ctx := t.Context()
	other, err := projects.Register(ctx, db, t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	first := retryStep(t, db, p, "", "execute", "failed", nil)
	second := retryStep(t, db, p, first.Task, "execute", "completed", nil)
	charge := func(step, category, currency string, n int64) {
		t.Helper()
		err := ledger.Charge(ctx, db, p, step, accounting.Price{Version: 1, Source: "SECRET", Category: category, Currency: currency, Unit: "step", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Micros: &n})
		if err != nil {
			t.Fatal(err)
		}
	}
	charge(first.Step, "actual", "USD", 100)
	charge(second.Step, "estimated", "EUR", 999)
	baseline := func() ProposalReport {
		t.Helper()
		r, e := Proposals(ctx, db, p, "", "", nil)
		if e != nil || r.RetryAttempts != 1 || r.Status != "baseline" {
			t.Fatal(e, r)
		}
		return r
	}
	alt := func(id string, high int64) contracts.Alternative {
		return contracts.Alternative{Hypothesis: "reduce_retries", Variant: strings.Repeat(id, 64), Low: 80, High: high, Overhead: 10}
	}
	plan := contracts.ProposalPlan{Version: 1, Basis: "USD/actual", Baseline: baseline().Baseline, Alternatives: []contracts.Alternative{alt("a", 150), alt("c", 100), alt("b", 100)}}
	run := func(project string, want error) ProposalReport {
		t.Helper()
		data, e := json.Marshal(plan)
		if e != nil {
			t.Fatal(e)
		}
		r, e := Proposals(ctx, db, project, "", "", strings.NewReader(string(data)))
		if !errors.Is(e, want) {
			t.Fatal(e, want)
		}
		return r
	}
	partial := run(p, nil)
	if partial.Status != "insufficient_evidence" || partial.Drafts[0].NetLow != nil || partial.Drafts[0].NetHigh != nil || partial.Usage.Costs["USD/actual"].Covered != 1 {
		t.Fatal(partial)
	}
	slices.Reverse(plan.Alternatives)
	if !reflect.DeepEqual(partial, run(p, nil)) {
		t.Fatal("unstable partial ordering")
	}
	run(other, ledger.Conflict)
	charge(second.Step, "actual", "USD", 20)
	run(p, ledger.Conflict)
	plan.Baseline = baseline().Baseline
	if _, e := db.Exec("PRAGMA query_only=ON"); e != nil {
		t.Fatal(e)
	}
	ranked := run(p, nil)
	if ranked.Status != "ranked" || len(ranked.Drafts) != 3 || ranked.Drafts[0].Alternative.Variant != strings.Repeat("b", 64) || *ranked.Drafts[0].NetLow != 10 || *ranked.Drafts[0].NetHigh != 30 || *ranked.Drafts[2].NetLow != -40 {
		t.Fatal(ranked)
	}
	slices.Reverse(plan.Alternatives)
	if !reflect.DeepEqual(ranked, run(p, nil)) {
		t.Fatal("unstable ranking")
	}
	data, e := json.Marshal(ranked)
	if e != nil || strings.Contains(string(data), "SECRET") || strings.Contains(string(data), first.Step) {
		t.Fatal("private evidence in output", e)
	}
	var decoded ProposalReport
	if err := json.Unmarshal(data, &decoded); err != nil || !reflect.DeepEqual(decoded, ranked) {
		t.Fatal("draft round trip", err)
	}
	plan.Alternatives[0].Hypothesis = "reduce_input"
	if run(p, nil).Status != "insufficient_evidence" {
		t.Fatal("missing input evidence")
	}
	plan.Alternatives[0].Hypothesis = "replace_repeated_operation"
	run(p, ledger.Conflict)
	plan.Alternatives[0].RepeatEvidence = strings.Repeat("f", 64)
	if run(p, nil).Status != "insufficient_evidence" {
		t.Fatal("missing repeat support")
	}
	plan.Alternatives[0] = alt("a", 150)
	plan.Basis = "EUR/estimated"
	if run(p, nil).Status != "insufficient_evidence" {
		t.Fatal("mixed costs")
	}
}
