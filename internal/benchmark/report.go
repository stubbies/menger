package benchmark

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

func (b Billing) MarshalText() ([]byte, error) { return []byte(b.Category + "/" + b.Currency), nil }

// Report contains only aggregate fields. Trial identifiers, pins, free text,
// timestamps and artifact digests stay in the local ledger.
type Report struct {
	Version                          int
	EvidenceVersion                  int
	AlgorithmVersions                map[string]string `json:",omitempty"`
	Estimator, Definitions, Decision string
	Rules                            []Rule
	Reasons                          []string
	Intervals                        map[string]Interval
	Measured, Warmups                Summary
	Exclusions                       map[string]int
}

func metricReady(metric string, c Summary) bool {
	for _, a := range []ArmSummary{c.Reference, c.Candidate} {
		if a.Missing+a.Interrupted+a.Cancelled+a.Unevaluable+a.StartFailed > 0 {
			return false
		}
		if metric == "latency" && a.Total.EndToEndCount != a.Attempts {
			return false
		}
		if metric == "cost" {
			if len(a.Costs) != 1 {
				return false
			}
			for k, v := range a.Costs {
				if v.CoveredAttempts != a.Attempts {
					return false
				}
				if _, ok := c.Reference.Costs[k]; !ok {
					return false
				}
			}
		}
	}
	return true
}

func analyze(ctx context.Context, s *Session, baseline *Baseline) (Report, error) {
	if e := ctx.Err(); e != nil {
		return Report{}, e
	}
	j := s.j
	if !s.sealed || !validRules(j) {
		return Report{}, ErrInvalid
	}
	for _, slot := range j.Slots {
		if j.Strata[slot.Case] == "" {
			return Report{}, ErrInvalid
		}
	}
	report := Report{Version: 1, EvidenceVersion: j.Study.SchemaVersion, Estimator: estimator, Rules: slices.Clone(j.Rules), Decision: "inconclusive",
		Definitions: "Candidate minus reference. Reliability in basis points, end-to-end latency in ns, cost in currency millionths per verified slot. Paired stratified case bootstrap, 10000 draws, 95% nearest-rank interval.",
		Intervals:   map[string]Interval{}, Exclusions: map[string]int{}}
	if j.Schedule.Split == "development" {
		report.AlgorithmVersions = map[string]string{}
		for name, pin := range map[string]Pin{"reference": j.Study.Reference, "candidate": j.Study.Candidate, "evaluator": j.Study.Evaluators[0], "dataset": j.Study.Dataset} {
			// Omit private build metadata and prerelease labels.
			report.AlgorithmVersions[name], _, _ = strings.Cut(strings.SplitN(pin.Version, "+", 2)[0], "-")
		}
	}
	if baseline != nil {
		report.Reasons = baseline.Drift(s)
		if baseline.source.Study.ID == j.Study.ID {
			report.Reasons = append(report.Reasons, "historical_control")
		}
		if len(report.Reasons) > 0 {
			report.Decision = "incompatible"
			return report, nil
		}
	}
	c, e := Summarize(s)
	if e != nil {
		return Report{}, e
	}
	report.Measured, report.Warmups = c.Measured, c.Warmups
	report.Measured.Pairs = nil
	report.Warmups.Pairs = nil
	hard, incomplete, harm, benefit, uncertain := false, false, false, false, false
	for _, r := range j.Receipts {
		if r.Reason == "cleanup_failed" || r.Reason == "isolation_violation" {
			hard = true
			report.Reasons = append(report.Reasons, "isolation")
			break
		}
	}
	for _, p := range c.Measured.Pairs {
		if p.Exclusion != "" {
			report.Exclusions[p.Exclusion]++
		}
	}
	// Preserve a new deterministic failure even when a later retry passes.
	for i := 0; i+1 < len(j.Study.Trials); i += 2 {
		a, b := j.Study.Trials[i], j.Study.Trials[i+1]
		if a.Warmup {
			continue
		}
		if a.Arm == "candidate" {
			a, b = b, a
		}
		if !verified(a.Attempts[0]) {
			continue
		}
		x := b.Attempts[0]
		if x.Status == "timed_out" || x.Status == "failed" || len(x.Checks) == 1 && x.Checks[0].Verdict == "fail" {
			hard = true
			report.Reasons = append(report.Reasons, "new_failure")
			break
		}
	}
	rows := clusters(j, c)
	for _, r := range j.Rules {
		if !metricReady(r.Metric, c.Measured) {
			incomplete = true
			report.Reasons = append(report.Reasons, "missing_"+r.Metric)
			continue
		}
		if r.Metric == "correctness" {
			continue
		}
		ci, e := estimate(ctx, rows, r)
		if e != nil {
			return Report{}, e
		}
		report.Intervals[r.Metric] = ci
		switch ci.Finding {
		case "regressed":
			harm = true
		case "improved":
			benefit = true
		default:
			uncertain = true
		}
	}
	switch {
	case hard:
		report.Decision = "regressed"
	case incomplete:
		report.Decision = "incomplete"
	case harm:
		report.Decision = "regressed"
	case benefit && !uncertain:
		report.Decision = "improved"
	}
	return report, nil
}

func writeAll(ctx context.Context, w io.Writer, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n, e := w.Write(data)
	if e == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return e
}

func (r Report) Write(ctx context.Context, w io.Writer, format string) error {
	if format == "json" {
		return writeAll(ctx, w, append(encoded(r), '\n'))
	}
	if format != "" && format != "text" {
		return ErrInvalid
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "Comparison v%d  %s  %s\n%s\n", r.Version, r.Estimator, r.Decision, r.Definitions)
	for _, key := range slices.Sorted(maps.Keys(r.AlgorithmVersions)) {
		fmt.Fprintf(&b, "%s v%s  ", key, r.AlgorithmVersions[key])
	}
	if len(r.AlgorithmVersions) > 0 {
		fmt.Fprintln(&b)
	}
	for _, part := range []struct {
		name string
		s    Summary
	}{{"Measured", r.Measured}, {"Warmup", r.Warmups}} {
		fmt.Fprintf(&b, "%s pairs  %d jointly verified, %d excluded\n", part.name, part.s.JointlyVerified, part.s.Excluded)
		for _, arm := range []struct {
			name string
			a    ArmSummary
		}{{"reference", part.s.Reference}, {"candidate", part.s.Candidate}} {
			a := arm.a
			fmt.Fprintf(&b, "  %s  %d/%d verified, %d first pass, %d missing, %d failed attempts, %d timeouts\n", arm.name, a.Verified, a.Scheduled, a.FirstVerified, a.Missing, a.Failures, a.Timeouts)
			fmt.Fprintf(&b, "    ns total %d, execution %d, evaluation %d, unsuccessful %d\n", a.Total.EndToEndNS, a.Total.ExecutionNS, a.Total.EvaluationNS, a.Unsuccessful.EndToEndNS)
			if len(a.Costs) == 0 && a.Scheduled > 0 {
				fmt.Fprintln(&b, "    Cost unavailable")
			}
			for _, unit := range slices.SortedFunc(maps.Keys(a.Costs), func(x, y Billing) int { return cmp.Compare(x.Category+x.Currency, y.Category+y.Currency) }) {
				cost := a.Costs[unit]
				fmt.Fprintf(&b, "    %s %s  %d millionths, %d/%d attempts priced", unit.Category, unit.Currency, cost.Micros, cost.CoveredAttempts, a.Attempts)
				if cost.PerVerified != nil {
					fmt.Fprintf(&b, ", %g per verified slot", *cost.PerVerified)
				}
				fmt.Fprintln(&b)
			}
		}
	}
	for _, rule := range r.Rules {
		if ci, ok := r.Intervals[rule.Metric]; ok {
			fmt.Fprintf(&b, "%s  %s (%d cases)  %s", rule.Metric, ci.Finding, ci.Support, ci.Limitation)
			if ci.Estimate != nil {
				fmt.Fprintf(&b, " estimate %g", *ci.Estimate)
			}
			if ci.Low != nil {
				fmt.Fprintf(&b, " [%g, %g]", *ci.Low, *ci.High)
			}
			fmt.Fprintln(&b)
		}
	}
	fmt.Fprintf(&b, "Exclusions %s\nReasons %s\n", encoded(r.Exclusions), strings.Join(r.Reasons, ", "))
	return writeAll(ctx, w, b.Bytes())
}

// PublicGrant is supplied by the controller only for approved synthetic
// exact-byte fixtures. Holdout facts are never eligible for export.
type PublicGrant struct {
	Project, Study string
	Dataset        Pin
	Synthetic      bool
	Answers        Answers
}
type Manifest struct {
	Version, Count int
	SHA256         string
}
type fact struct {
	Case, Stratum, Repetition int
	Warmup                    bool
	Arm                       string
	Attempts                  []publicAttempt
}
type publicAttempt struct {
	Status, Expected, Result, Verdict     string
	IsolationViolation                    bool
	ExecutionNS, EvaluationNS, EndToEndNS *int64
	Execution, Verification               *Charge
}
type bundle struct {
	Version int
	Rules   []Rule
	Facts   []fact
	Report  Report
}

func ordinal(m map[string]int, key string) int {
	if m[key] == 0 {
		m[key] = len(m) + 1
	}
	return m[key]
}

func (s *Session) Export(ctx context.Context, g PublicGrant, w io.Writer) (Manifest, error) {
	j := s.j
	if !g.Synthetic || g.Project != j.Study.Project || g.Study != j.Study.ID || g.Dataset != j.Study.Dataset || g.Answers.pin != g.Dataset || j.Schedule.Split != "development" || j.Policy.Assertion != Bytes {
		return Manifest{}, ErrInvalid
	}
	r, e := analyze(ctx, s, nil)
	if e != nil {
		return Manifest{}, e
	}
	b := bundle{Version: 1, Rules: r.Rules, Report: r}
	ids, strata := map[string]int{}, map[string]int{}
	for i, slot := range j.Slots {
		f := fact{Case: ordinal(ids, slot.Case), Stratum: ordinal(strata, j.Strata[slot.Case]), Warmup: slot.Warmup, Arm: slot.Arm, Repetition: slot.Repetition}
		answer, e := g.Answers.Expected(slot.Case)
		if e != nil {
			return Manifest{}, e
		}
		if i < len(j.Study.Trials) {
			for _, a := range j.Study.Trials[i].Attempts {
				receipt := j.Receipts[a.ID]
				x := publicAttempt{Status: a.Status, IsolationViolation: receipt.Reason == "isolation_violation" || receipt.Reason == "cleanup_failed", ExecutionNS: a.Measurements.ExecutionNS, EndToEndNS: a.Measurements.EndToEndNS, Execution: receipt.Execution, Verification: receipt.Verification}
				if a.Artifact != nil {
					x.Result = a.Artifact.SHA256
					x.Expected = digest(answer)
				}
				if len(a.Checks) == 1 {
					x.EvaluationNS = a.Checks[0].DurationNS
					x.Verdict = a.Checks[0].Verdict
				}
				f.Attempts = append(f.Attempts, x)
			}
		}
		b.Facts = append(b.Facts, f)
	}
	data := append(encoded(b), '\n')
	if e = writeAll(ctx, w, data); e != nil {
		return Manifest{}, e
	}
	return Manifest{1, len(b.Facts), digest(data)}, nil
}

// CheckExport authenticates the exact ordered bytes against an independently
// retained manifest. The independent reader also recomputes the statistics.
func CheckExport(r io.Reader, m Manifest) error {
	data, e := bounded(r, maxDocument)
	if e != nil || m.Version != 1 || m.Count < 1 || digest(data) != m.SHA256 {
		return ErrInvalid
	}
	var b struct {
		Version int
		Facts   []fact
	}
	if json.Unmarshal(data, &b) != nil || b.Version != 1 || len(b.Facts) != m.Count {
		return ErrInvalid
	}
	return nil
}
