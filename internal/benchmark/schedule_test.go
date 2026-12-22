package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/storage"
)

type fakeRunner struct {
	calls  []Pin
	inputs []string
	run    func(Pin) Process
	check  func() Verdict
}

func (*fakeRunner) approved(Study) bool { return true }

func (f *fakeRunner) Execute(_ context.Context, p Pin, b []byte, l Limits) Process {
	f.calls = append(f.calls, p)
	f.inputs = append(f.inputs, string(b))
	if f.run != nil {
		return f.run(p)
	}
	return Process{Status: "completed", Output: bytes.ToUpper(b)}
}
func (f *fakeRunner) Verify(_ context.Context, p Pin, a Artifact, b []byte, l Limits) Verdict {
	if f.check != nil {
		return f.check()
	}
	return match(true)
}
func requireOK(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type experiment struct {
	db *sql.DB
	d  Definition
	p  Policy
	w  Worker
	f  *fakeRunner
}

func setupStudy(t testing.TB) experiment {
	ctx := t.Context()
	db, e := storage.Open(ctx, t.TempDir())
	requireOK(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(ctx, db)
	requireOK(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('example','example','sample')")
	requireOK(t, e)
	d := definition(t)
	d.Limits.MaxTrials = 18
	data, answers, e := d.Resolve(bytes.NewReader(fixture(t, "dataset")), "testdata/inputs", "testdata/answers")
	requireOK(t, e)
	h, e := ReadEvidence(bytes.NewReader(fixture(t, "evidence")), "example")
	requireOK(t, e)
	p := Policy{Configuration: h.Configuration, Environment: h.Environment, Pricing: h.Pricing, Cache: "cold", Assertion: Bytes, ExecutionPrice: &Charge{"actual", "USD", 2}, CheckPrice: &Charge{"actual", "USD", 1}}
	now := time.Unix(100000, 0)
	f := &fakeRunner{}
	return experiment{db, d, p, Worker{f, func() time.Time { now = now.Add(time.Nanosecond); return now }, data, answers}, f}
}
func (x experiment) new(t testing.TB, id string) *Session {
	t.Helper()
	s, e := NewSession(t.Context(), x.db, "example", id, encoded(x.d), x.w.Data, x.p)
	requireOK(t, e)
	return s
}

func TestScheduleAndBaseline(t *testing.T) {
	ctx := t.Context()
	x := setupStudy(t)
	first := x.new(t, "first")
	second := x.new(t, "second")
	order := first.Slots()
	if len(order) != 16 || !slices.Equal(order, second.Slots()) || order[4].Arm == order[6].Arm || order[4].Arm != order[8].Arm || order[4].Arm == order[10].Arm {
		t.Fatal(order)
	}
	x.p.ExecutionPrice.Micros = 100
	requireOK(t, x.w.Run(ctx, first))
	if len(x.f.calls) != 16 {
		t.Fatal("launch count")
	}
	for i := 0; i < len(order); i += 2 {
		if x.f.inputs[i] != x.f.inputs[i+1] || x.f.calls[i] == x.f.calls[i+1] {
			t.Fatal("unequal pair")
		}
	}
	c, e := Summarize(first)
	requireOK(t, e)
	if c.Measured.JointlyVerified != 6 || c.Warmups.JointlyVerified != 2 || c.Measured.Reference.Total.ExecutionNS != 6 || c.Measured.Candidate.Total.EvaluationNS != 6 || c.Measured.Reference.Total.EndToEndNS != 30 || c.Measured.Reference.Costs[Billing{"actual", "USD"}].Micros != 18 {
		t.Fatal(c)
	}
	if PinBaseline(ctx, first, "base", "") == nil {
		t.Fatal("unsealed baseline")
	}
	requireOK(t, first.Seal(ctx))
	requireOK(t, PinBaseline(ctx, first, "base", ""))
	b, e := LoadBaseline(ctx, x.db, "example", "base")
	requireOK(t, e)
	if _, e = b.Compare(first); e == nil {
		t.Fatal("historical control")
	}
	if len(b.Drift(second)) != 0 {
		t.Fatal("drift")
	}
	requireOK(t, b.Run(ctx, x.w, second))
	for i, slot := range order {
		if slot.Arm == "reference" && x.f.calls[16+i] != b.Control() {
			t.Fatal("wrong control")
		}
	}
	requireOK(t, second.Seal(ctx))
	if _, e = b.Compare(second); e != nil {
		t.Fatal(e)
	}
	if PinBaseline(ctx, second, "base", "") == nil {
		t.Fatal("reused pin")
	}
	requireOK(t, PinBaseline(ctx, second, "next", "base"))
	again, e := LoadBaseline(ctx, x.db, "example", "base")
	requireOK(t, e)
	if again.source.Study.ID != "first" || x.w.Retry(ctx, first, order[0].ID) == nil {
		t.Fatal("changed prior reference")
	}
	for key, mutate := range map[string]func(*journal){
		"dataset":       func(j *journal) { j.Study.Dataset.ID = "other" },
		"configuration": func(j *journal) { j.Policy.Configuration.ID = "other" },
		"pricing":       func(j *journal) { j.Policy.Pricing.ID = "other" },
		"environment":   func(j *journal) { j.Policy.Environment.ID = "other" },
		"evaluator":     func(j *journal) { j.Policy.Assertion = Schema },
		"cache":         func(j *journal) { j.Policy.Cache = "warm" },
		"reference":     func(j *journal) { j.Study.Reference.ID = "other" },
		"workload":      func(j *journal) { j.Schedule.Seed++ },
	} {
		modified := *second
		mutate(&modified.j)
		if !slices.Equal(b.Drift(&modified), []string{key}) {
			t.Fatal(key, b.Drift(&modified))
		}
		if b.Run(ctx, x.w, &modified) == nil {
			t.Fatal("launched incompatible control")
		}
		if _, e = b.Compare(&modified); e == nil {
			t.Fatal(key)
		}
	}
	counts, e := ledger.Purge(ctx, x.db, "example", "example")
	requireOK(t, e)
	if counts["benchmark_schedules"] != 2 || counts["benchmark_baselines"] != 2 {
		t.Fatal(counts)
	}
}

func TestCrashAndExplicitRetry(t *testing.T) {
	ctx := t.Context()
	x := setupStudy(t)
	x.p.Assertion = "command"
	x.p.Verification = x.d.Limits
	s := x.new(t, "crash")
	stale, e := OpenSession(ctx, x.db, "example", "crash")
	requireOK(t, e)
	x.f.check = func() Verdict { panic("power loss") }
	func() {
		defer func() {
			if recover() != "power loss" {
				t.Fatal("expected interruption")
			}
		}()
		_ = x.w.Run(ctx, s)
	}()
	s, e = OpenSession(ctx, x.db, "example", "crash")
	requireOK(t, e)
	if s.j.Pending == "" || s.j.Receipts[s.j.Pending].Execution.Micros != 2 || x.w.Run(ctx, s) == nil || x.w.Run(ctx, stale) == nil || len(x.f.calls) != 1 {
		t.Fatal("lost intent or automatic launch")
	}
	requireOK(t, s.Recover(ctx))
	x.f.check = nil
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, x.w.Retry(ctx, s, "slot-1"))
	requireOK(t, s.Seal(ctx))
	saved, e := LoadStudy(ctx, x.db, "example", "crash")
	requireOK(t, e)
	a := saved.Trials[0].Attempts
	if len(a) != 2 || a[0].Status != "interrupted" || a[1].Status != "completed" || len(x.f.calls) != 17 {
		t.Fatal(a)
	}
	if PinBaseline(ctx, s, "bad", "") == nil {
		t.Fatal("incomplete reference")
	}
}

func TestCancellationBetweenArms(t *testing.T) {
	x := setupStudy(t)
	s := x.new(t, "cancel")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x.f.run = func(Pin) Process { cancel(); return Process{Status: "timed_out"} }
	if !errors.Is(x.w.Run(ctx, s), context.Canceled) || len(x.f.calls) != 1 {
		t.Fatal("ran second arm")
	}
	c, e := Summarize(s)
	requireOK(t, e)
	if c.Warmups.Reference.Timeouts != 1 || c.Warmups.Candidate.Missing != 2 || c.Measured.Excluded != 6 {
		t.Fatal(c)
	}
	requireOK(t, s.Seal(t.Context()))
	if PinBaseline(t.Context(), s, "bad", "") == nil {
		t.Fatal("partial baseline")
	}
}

func TestCostAndCoverage(t *testing.T) {
	for _, tc := range []struct {
		name        string
		exec, check *Charge
		successes   int
		ratio       float64
	}{
		{"nine over two", &Charge{"actual", "USD", 2}, &Charge{"actual", "USD", 1}, 2, 4.5},
		{"zero successes", &Charge{"actual", "USD", 2}, &Charge{"actual", "USD", 1}, 0, -1},
		{"zero cost", &Charge{"actual", "USD", 0}, &Charge{"actual", "USD", 0}, 3, 0},
		{"partial", &Charge{"actual", "USD", 2}, nil, 2, -1},
		{"currencies", &Charge{"actual", "USD", 2}, &Charge{"actual", "EUR", 1}, 2, 3},
		{"categories", &Charge{"actual", "USD", 2}, &Charge{"estimated", "USD", 1}, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := setupStudy(t)
			x.d.Schedule.Split = "holdout"
			x.d.Schedule.Warmups = 0
			var e error
			x.w.Data, x.w.Answers, e = x.d.Resolve(bytes.NewReader(fixture(t, "dataset")), "testdata/inputs", "testdata/answers")
			requireOK(t, e)
			x.p.Assertion = "command"
			x.p.Verification = x.d.Limits
			x.p.ExecutionPrice, x.p.CheckPrice = tc.exec, tc.check
			s := x.new(t, "cost")
			n := 0
			x.f.check = func() Verdict {
				if x.f.calls[len(x.f.calls)-1] == x.d.Candidate {
					n++
					return match(n <= tc.successes)
				}
				return match(true)
			}
			requireOK(t, x.w.Run(t.Context(), s))
			c, e := Summarize(s)
			requireOK(t, e)
			arm := c.Measured.Candidate
			cost := arm.Costs[Billing{"actual", "USD"}]
			if arm.FirstVerified != tc.successes || arm.Unsuccessful.EndToEndNS != int64(3-tc.successes)*5 || c.Measured.Excluded != 3-tc.successes {
				t.Fatal(c)
			}
			if tc.ratio < 0 && cost.PerVerified != nil || tc.ratio >= 0 && (cost.PerVerified == nil || *cost.PerVerified != tc.ratio) {
				t.Fatal(cost)
			}
			if tc.ratio == 3 {
				other := arm.Costs[Billing{tc.check.Category, tc.check.Currency}]
				if len(arm.Costs) != 2 || other.Micros != 3 || *other.PerVerified != 1.5 {
					t.Fatal(arm.Costs)
				}
			}
			if tc.name == "nine over two" {
				x.f.check = nil
				for _, slot := range s.Slots() {
					if slot.Arm == "candidate" && slot.Repetition == 3 {
						requireOK(t, x.w.Retry(t.Context(), s, slot.ID))
					}
				}
				c, e = Summarize(s)
				requireOK(t, e)
				arm = c.Measured.Candidate
				if arm.Verified != 3 || arm.FirstVerified != 2 || arm.Attempts != 4 || *arm.Costs[Billing{"actual", "USD"}].PerVerified != 4 || *c.Measured.Pairs[2].DeltaNS != 5 {
					t.Fatal(c)
				}
			}
			s.j.Study.Trials[1].Case = "other"
			if _, e = Summarize(s); e == nil {
				t.Fatal("mismatch")
			}
			s.j.Study.Trials[1] = s.j.Study.Trials[0]
			if _, e = Summarize(s); e == nil {
				t.Fatal("duplicate")
			}
		})
	}
}

func TestInvalidPlan(t *testing.T) {
	x := setupStudy(t)
	x.p.Cache = "unknown"
	if _, e := NewSession(t.Context(), x.db, "example", "bad", encoded(x.d), x.w.Data, x.p); e == nil || strings.Contains(e.Error(), "unknown") {
		t.Fatal(e)
	}
}

func TestIntentAndWorkBound(t *testing.T) {
	x := setupStudy(t)
	ctx := t.Context()
	x.d.Limits.MaxTrials = 16
	s := x.new(t, "bounded")
	x.f.run = func(p Pin) Process {
		current, e := OpenSession(ctx, x.db, "example", "bounded")
		requireOK(t, e)
		if current.j.Pending == "" || current.j.Receipts[current.j.Pending].Reason != "interrupted" {
			t.Fatal("no durable intent")
		}
		return Process{Status: "timed_out"}
	}
	requireOK(t, x.w.Run(ctx, s))
	if x.w.Retry(ctx, s, "slot-1") == nil || len(x.f.calls) != 16 {
		t.Fatal("exceeded work bound")
	}
	if AbandonStudy(ctx, x.db, "example", "bounded") == nil {
		t.Fatal("discarded work")
	}
	if PublishStudy(ctx, x.db, "example", "bounded", encoded(s.j.Study), nil) == nil {
		t.Fatal("bypassed journal")
	}
	requireOK(t, s.Seal(ctx))
}

func TestCancelAfterFirstArm(t *testing.T) {
	x := setupStudy(t)
	s := x.new(t, "half")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ticks := 0
	x.w.Now = func() time.Time {
		ticks++
		if ticks == 6 {
			cancel()
		}
		return time.Unix(1, int64(ticks))
	}
	if !errors.Is(x.w.Run(ctx, s), context.Canceled) {
		t.Fatal("expected cancellation")
	}
	reloaded, e := OpenSession(t.Context(), x.db, "example", "half")
	requireOK(t, e)
	c, e := Summarize(reloaded)
	requireOK(t, e)
	if len(x.f.calls) != 1 || c.Warmups.Reference.Verified != 1 || c.Warmups.Candidate.Started != 0 {
		t.Fatal(c)
	}
}

func BenchmarkPairedSummary(b *testing.B) {
	x := setupStudy(b)
	s := x.new(b, "bench")
	requireOK(b, x.w.Run(b.Context(), s))
	for b.Loop() {
		if _, e := Summarize(s); e != nil {
			b.Fatal(e)
		}
	}
}
