package benchmark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/ledger"
)

func TestCaseBootstrap(t *testing.T) {
	r := Rule{"latency", "lower", 1, 1}
	// In two strata of two, the median is the midpoint between the maximum
	// from {2,4} and the minimum from {10,100}. Each extreme has mass 3/16.
	cases := []cluster{{stratum: "a", delays: []float64{2}}, {stratum: "a", delays: []float64{4}}, {stratum: "b", delays: []float64{10}}, {stratum: "b", delays: []float64{100}}}
	run := func() Interval { ci, e := estimate(t.Context(), cases, r); requireOK(t, e); return ci }
	ci := run()
	if *ci.Estimate != 7 || *ci.Low != 6 || *ci.High != 52 || ci.Finding != "regressed" || !reflect.DeepEqual(ci, run()) {
		t.Fatal(ci)
	}
	for i := range cases {
		cases[i].delays[0] *= -1
	}
	ci = run()
	if *ci.Low != -52 || *ci.High != -6 || ci.Finding != "improved" {
		t.Fatal(ci)
	}
	for i := range cases {
		cases[i].delays[0] = 0
	}
	if run().Limitation != "degenerate" {
		t.Fatal("identical")
	}
	cases[0].delays = nil
	if run().Limitation != "unpaired" {
		t.Fatal("missing pair")
	}
	r.Metric = "cost"
	for i := range cases {
		cases[i].success = [2]int{1, 0}
	}
	if run().Limitation != "undefined" {
		t.Fatal("zero successes")
	}
	cases[0].success[1] = 1
	if run().Limitation != "undefined_draw" {
		t.Fatal("lost undefined samples")
	}
	cases = cases[:1]
	cases[0].repetitions = 200
	if run().Limitation != "few_cases" {
		t.Fatal("repetitions increased support")
	}
}

func TestRuleBoundaries(t *testing.T) {
	for _, test := range []struct {
		lo, hi float64
		want   string
	}{{-5, -3, "improved"}, {3, 6, "regressed"}, {2, 5, "inconclusive"}, {-3, -2, "inconclusive"}, {-4, 9, "inconclusive"}} {
		if classify(Rule{"latency", "lower", 2, 1}, test.lo, test.hi) != test.want || classify(Rule{"reliability", "higher", 2, 1}, -test.hi, -test.lo) != test.want {
			t.Fatal(test)
		}
	}
	x := setupStudy(t)
	s := x.new(t, "rules")
	s.j.Rules[0].Direction = "higher"
	if x.w.Run(t.Context(), s) == nil || len(x.f.calls) > 0 {
		t.Fatal("invalid frozen policy launched")
	}
	if _, e := guardrails([]string{"cost"}, Margins{}); e == nil {
		t.Fatal("missing correctness")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestReportingBoundaries(t *testing.T) {
	ctx := t.Context()
	x := setupStudy(t)
	s := x.new(t, "SECRET")
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, s.Seal(ctx))
	g := PublicGrant{"example", "SECRET", x.d.Dataset, true, x.w.Answers}
	var buf bytes.Buffer
	m, e := s.Export(ctx, g, &buf)
	requireOK(t, e)
	requireOK(t, CheckExport(bytes.NewReader(buf.Bytes()), m))
	var other bytes.Buffer
	m2, e := s.Export(ctx, g, &other)
	requireOK(t, e)
	if m != m2 || !bytes.Equal(buf.Bytes(), other.Bytes()) {
		t.Fatal("unstable")
	}
	var obj map[string]any
	requireOK(t, json.Unmarshal(buf.Bytes(), &obj))
	facts := obj["Facts"].([]any)
	facts[0], facts[1] = facts[1], facts[0]
	for _, bad := range [][]byte{encoded(obj), buf.Bytes()[:buf.Len()-5], bytes.ReplaceAll(buf.Bytes(), []byte("completed"), []byte("failed"))} {
		if CheckExport(bytes.NewReader(bad), m) == nil {
			t.Fatal("accepted altered bytes")
		}
	}
	g.Project = "other"
	if _, e = s.Export(ctx, g, &buf); e == nil {
		t.Fatal("foreign export")
	}
	g.Project = "example"
	if _, e = s.Export(ctx, g, brokenWriter{}); !errors.Is(e, io.ErrClosedPipe) {
		t.Fatal(e)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, e = s.Export(cancelled, g, &buf); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	x.d.Schedule.Split = "holdout"
	x.w.Data, x.w.Answers, e = x.d.Resolve(bytes.NewReader(fixture(t, "dataset")), "testdata/inputs", "testdata/answers")
	requireOK(t, e)
	h := x.new(t, "restricted")
	requireOK(t, x.w.Run(ctx, h))
	requireOK(t, h.Seal(ctx))
	g.Study = "restricted"
	g.Answers = x.w.Answers
	if _, e = h.Export(ctx, g, &buf); e == nil {
		t.Fatal("holdout facts")
	}
	v, e := Replay(ctx, x.db, "example", "restricted", ReplayRequest{})
	requireOK(t, e)
	for _, format := range []string{"text", "json"} {
		buf.Reset()
		requireOK(t, v.Report.Write(ctx, &buf, format))
		for _, secret := range []string{"restricted", "hidden", "SECRET", x.d.Dataset.SHA256, h.j.Study.Trials[0].Attempts[0].Artifact.SHA256} {
			if strings.Contains(buf.String(), secret) {
				t.Fatal("leak")
			}
		}
		if !errors.Is(v.Report.Write(ctx, brokenWriter{}, format), io.ErrClosedPipe) || !errors.Is(v.Report.Write(cancelled, &buf, format), context.Canceled) {
			t.Fatal("ignored writer failure")
		}
	}
}

type spy struct {
	*fakeRunner
	probes    int
	available bool
}

func (s *spy) ready(context.Context, Study, Policy) bool { s.probes++; return s.available }

func TestReplayGrants(t *testing.T) {
	x := setupStudy(t)
	ctx := t.Context()
	s := x.new(t, "source")
	requireOK(t, s.RetainUntil(time.Now().Add(time.Hour)))
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, s.Seal(ctx))
	original := encoded(s.j.Study)
	runner := &spy{fakeRunner: &fakeRunner{}}
	x.w.Runner = runner
	q := ReplayRequest{Worker: Worker{Runner: runner}}
	replay := func() (ReplayResult, error) { return Replay(ctx, x.db, "example", "source", q) }
	refuse := func() {
		t.Helper()
		if _, e := replay(); e == nil {
			t.Fatal("unsafe replay")
		}
	}
	r, e := replay()
	requireOK(t, e)
	if r.Report.Measured.JointlyVerified != 6 || len(runner.calls) != 0 || runner.probes != 0 {
		t.Fatal("analysis touched runner")
	}
	if _, e = Replay(ctx, x.db, "example", "phase1", q); e == nil {
		t.Fatal("non-benchmark")
	}
	q.Mode = "recheck"
	q.Attempt = "attempt-1"
	q.NewID = "linked"
	q.Worker = x.w
	refuse()
	q.Grant = &ReplayGrant{"example", "source", q.Mode, q.Attempt, q.NewID, time.Now().Add(time.Minute), false}
	v, e := replay()
	requireOK(t, e)
	if v.Check.Status != "pass" || len(runner.calls) != 0 || runner.probes != 0 {
		t.Fatal(v)
	}
	refuse()
	q.NewID = "expired"
	q.Grant.NewID = q.NewID
	_, e = x.db.Exec("UPDATE benchmark_artifacts SET expires_at=1 WHERE attempt='attempt-1'")
	requireOK(t, e)
	refuse()
	q.Attempt = "attempt-2"
	q.Grant.Attempt = q.Attempt
	_, e = x.db.Exec("UPDATE benchmark_artifacts SET content=x'01' WHERE attempt='attempt-2'")
	requireOK(t, e)
	refuse()
	q.Mode = "rerun"
	q.Attempt = ""
	q.NewID = "fresh"
	refuse()
	q.Grant = &ReplayGrant{"example", "source", q.Mode, "", q.NewID, time.Now().Add(time.Minute), true}
	refuse()
	q.Grant.ExternalEffects = false
	q.Worker.Data = Dataset{}
	refuse()
	q.Worker = x.w
	if runner.probes != 0 {
		t.Fatal("premature probe")
	}
	refuse()
	if runner.probes != 1 || len(runner.calls) != 0 {
		t.Fatal("unsupported profile launched")
	}
	runner.available = true
	_, e = replay()
	requireOK(t, e)
	if len(runner.calls) != 16 {
		t.Fatal("rerun count")
	}
	old, e := LoadStudy(ctx, x.db, "example", "source")
	requireOK(t, e)
	if !bytes.Equal(original, encoded(old)) {
		t.Fatal("changed original")
	}
	counts, e := ledger.Purge(ctx, x.db, "example", "example")
	requireOK(t, e)
	if counts["benchmark_rechecks"] != 1 {
		t.Fatal(counts)
	}
}

func TestVerdictPrecedence(t *testing.T) {
	x := setupStudy(t)
	ctx := t.Context()
	s := x.new(t, "source")
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, s.Seal(ctx))
	r, e := analyze(ctx, s, nil)
	requireOK(t, e)
	if r.Decision != "inconclusive" {
		t.Fatal(r.Decision)
	}
	b := Baseline{source: s.j, Fingerprint: workload(s.j)}
	incompatible, e := analyze(ctx, s, &b)
	requireOK(t, e)
	if incompatible.Decision != "incompatible" {
		t.Fatal(incompatible)
	}
	for _, trial := range s.j.Study.Trials {
		if trial.Warmup || trial.Arm == "reference" {
			continue
		}
		a := &trial.Attempts[0]
		receipt := s.j.Receipts[a.ID]
		receipt.Reason = "isolation_violation"
		s.j.Receipts[a.ID] = receipt
		r, e = analyze(ctx, s, nil)
		requireOK(t, e)
		if r.Decision != "regressed" || !slices.Contains(r.Reasons, "isolation") {
			t.Fatal(r)
		}
		break
	}
}

func BenchmarkFrozenAnalysis(b *testing.B) {
	x := setupStudy(b)
	s := x.new(b, "analysis")
	requireOK(b, x.w.Run(b.Context(), s))
	requireOK(b, s.Seal(b.Context()))
	b.ReportAllocs()
	for b.Loop() {
		_, e := Replay(b.Context(), x.db, "example", "analysis", ReplayRequest{})
		requireOK(b, e)
	}
}

func TestFasterCheaperFailure(t *testing.T) {
	x := setupStudy(t)
	ctx := t.Context()
	s := x.new(t, "fast")
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, s.Seal(ctx))
	for _, trial := range s.j.Study.Trials {
		if trial.Arm != "candidate" {
			continue
		}
		a := &trial.Attempts[0]
		zero := int64(0)
		a.Measurements.ExecutionNS = &zero
		a.Measurements.EndToEndNS = &zero
		a.Checks[0].DurationNS = &zero
		a.Checks[0].Verdict = "fail"
		receipt := Receipt{Execution: &Charge{"actual", "USD", 0}, Verification: &Charge{"actual", "USD", 0}}
		s.j.Receipts[a.ID] = receipt
		a.Measurements.Charges = charges(receipt)
	}
	r, e := analyze(ctx, s, nil)
	requireOK(t, e)
	if r.Decision != "regressed" || !slices.Contains(r.Reasons, "new_failure") {
		t.Fatal(r.Decision)
	}
}
