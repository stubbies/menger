package benchmark

import (
	"math"
	"slices"
)

type Billing struct{ Category, Currency string }
type Cost struct {
	Micros          int64
	CoveredAttempts int
	PerVerified     *float64
}

type Timing struct {
	ExecutionNS, EvaluationNS, EndToEndNS          int64
	ExecutionCount, EvaluationCount, EndToEndCount int
}

type ArmSummary struct {
	Scheduled, Started, Completed, FirstVerified, Verified, Missing                int
	Attempts, StartFailed, Failures, Timeouts, Interrupted, Cancelled, Unevaluable int
	Total, Unsuccessful                                                            Timing
	Costs                                                                          map[Billing]Cost
}

type Pair struct {
	Case                                 string
	Repetition                           int
	ReferenceVerified, CandidateVerified bool
	// Candidate minus reference, including all attempts through success.
	DeltaNS, ExecutionDeltaNS, EvaluationDeltaNS *int64
	Exclusion                                    string
}

type Summary struct {
	Reference, Candidate      ArmSummary
	Pairs                     []Pair
	JointlyVerified, Excluded int
}

type Comparison struct{ Measured, Warmups Summary }

func paired(j journal) bool {
	h := j.Study
	if !h.consistent() || len(j.Slots)%2 != 0 || len(j.Slots) == 0 || len(h.Trials) > len(j.Slots) {
		return false
	}
	seen := map[Slot]bool{}
	for i, slot := range j.Slots {
		key := slot
		key.ID = ""
		if seen[key] || slot.Arm != "reference" && slot.Arm != "candidate" {
			return false
		}
		seen[key] = true
		if i%2 == 1 {
			prev := j.Slots[i-1]
			if slot.Case != prev.Case || slot.Repetition != prev.Repetition || slot.Warmup != prev.Warmup || slot.Arm == prev.Arm {
				return false
			}
		}
		if i < len(h.Trials) {
			t := h.Trials[i]
			if len(t.Attempts) == 0 || slot != (Slot{t.ID, t.Arm, t.Case, t.Repetition, t.Warmup}) {
				return false
			}
		}
	}
	return true
}

func verified(a Attempt) bool {
	return a.Status == "completed" && len(a.Checks) == 1 && a.Checks[0].Verdict == "pass"
}

func addTime(t *Timing, a Attempt) bool {
	add := func(sum *int64, count *int, n *int64) bool {
		if n == nil {
			return true
		}
		if *n < 0 || *sum > math.MaxInt64-*n {
			return false
		}
		*sum += *n
		*count++
		return true
	}
	for _, c := range a.Checks {
		if !add(&t.EvaluationNS, &t.EvaluationCount, c.DurationNS) {
			return false
		}
	}
	return add(&t.ExecutionNS, &t.ExecutionCount, a.Measurements.ExecutionNS) && add(&t.EndToEndNS, &t.EndToEndCount, a.Measurements.EndToEndNS)
}

type outcome struct {
	pass, missing                  bool
	elapsed, execution, evaluation *int64
}

func (arm *ArmSummary) record(j journal, i int) (outcome, error) {
	arm.Scheduled++
	if i >= len(j.Study.Trials) {
		arm.Missing++
		return outcome{missing: true}, nil
	}
	t := j.Study.Trials[i]
	started := false
	if verified(t.Attempts[0]) {
		arm.FirstVerified++
	}
	var elapsed Timing
	var result outcome
	completed := false
	for n, a := range t.Attempts {
		arm.Attempts++
		if a.Status == "start_failed" {
			arm.StartFailed++
		} else {
			started = true
		}
		if !addTime(&arm.Total, a) || !addTime(&elapsed, a) {
			return outcome{}, ErrInvalid
		}
		r, ok := j.Receipts[a.ID]
		if !ok || !slices.Equal(charges(r), a.Measurements.Charges) {
			return outcome{}, ErrInvalid
		}
		if arm.Costs == nil {
			arm.Costs = map[Billing]Cost{}
		}
		for _, c := range a.Measurements.Charges {
			key := Billing{c.Category, c.Currency}
			cost := arm.Costs[key]
			if c.Micros < 0 || cost.Micros > math.MaxInt64-c.Micros {
				return outcome{}, ErrInvalid
			}
			cost.Micros += c.Micros
			// A known execution price alone cannot stand in for unknown validation.
			if r.Execution != nil && (len(a.Checks) == 0 || r.Verification != nil) && a.Status != "interrupted" {
				cost.CoveredAttempts++
			}
			arm.Costs[key] = cost
		}
		switch a.Status {
		case "completed":
			completed = true
		case "timed_out":
			arm.Timeouts++
		case "interrupted":
			arm.Interrupted++
		case "cancelled":
			arm.Cancelled++
		}
		if r.Reason == "timed_out" && a.Status != "timed_out" {
			arm.Timeouts++
		}
		if a.Status == "completed" && (len(a.Checks) == 0 || a.Checks[0].Verdict == "error" || a.Checks[0].Verdict == "unavailable") {
			arm.Unevaluable++
		}
		if !verified(a) {
			arm.Failures++
			if !addTime(&arm.Unsuccessful, a) {
				return outcome{}, ErrInvalid
			}
		} else if !result.pass {
			result.pass = true
			arm.Verified++
			if elapsed.ExecutionCount == n+1 {
				v := elapsed.ExecutionNS
				result.execution = &v
			}
			if elapsed.EvaluationCount == n+1 {
				v := elapsed.EvaluationNS
				result.evaluation = &v
			}
			if elapsed.EndToEndCount == n+1 {
				v := elapsed.EndToEndNS
				result.elapsed = &v
			}
		}
	}
	if started {
		arm.Started++
	}
	if completed {
		arm.Completed++
	}
	return result, nil
}

func (a *ArmSummary) finish() {
	for k, c := range a.Costs {
		if a.Missing == 0 && a.Verified > 0 && c.CoveredAttempts == a.Attempts {
			v := float64(c.Micros) / float64(a.Verified)
			c.PerVerified = &v
			a.Costs[k] = c
		}
	}
}

// Summarize includes missing slots even for an interrupted or partial schedule.
func Summarize(s *Session) (Comparison, error) {
	j := s.j
	if !paired(j) {
		return Comparison{}, ErrInvalid
	}
	var out Comparison
	for i := 0; i < len(j.Slots); i += 2 {
		slot := j.Slots[i]
		part := &out.Measured
		if slot.Warmup {
			part = &out.Warmups
		}
		ref, cand := i, i+1
		if slot.Arm == "candidate" {
			ref, cand = cand, ref
		}
		a, e := part.Reference.record(j, ref)
		if e != nil {
			return Comparison{}, e
		}
		b, e := part.Candidate.record(j, cand)
		if e != nil {
			return Comparison{}, e
		}
		pair := Pair{Case: slot.Case, Repetition: slot.Repetition, ReferenceVerified: a.pass, CandidateVerified: b.pass}
		if a.pass && b.pass {
			part.JointlyVerified++
		}
		switch {
		case a.missing || b.missing:
			pair.Exclusion = "missing"
		case !a.pass || !b.pass:
			pair.Exclusion = "unverified"
		case a.elapsed == nil || b.elapsed == nil:
			pair.Exclusion = "missing_duration"
		default:
			delta := *b.elapsed - *a.elapsed
			pair.DeltaNS = &delta
			if a.execution != nil && b.execution != nil {
				v := *b.execution - *a.execution
				pair.ExecutionDeltaNS = &v
			}
			if a.evaluation != nil && b.evaluation != nil {
				v := *b.evaluation - *a.evaluation
				pair.EvaluationDeltaNS = &v
			}
		}
		if pair.Exclusion != "" {
			part.Excluded++
		}
		part.Pairs = append(part.Pairs, pair)
	}
	for _, part := range []*Summary{&out.Measured, &out.Warmups} {
		part.Reference.finish()
		part.Candidate.finish()
	}
	return out, nil
}
