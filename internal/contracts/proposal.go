package contracts

import (
	"math"
	"regexp"
)

// ProposalPlan describes alternatives for one cohort and one cost basis.
type ProposalPlan struct {
	Version      int           `json:"schema_version"`
	Baseline     string        `json:"baseline_sha256"`
	Basis        string        `json:"cost_basis"`
	Alternatives []Alternative `json:"alternatives"`
}

type Alternative struct {
	RepeatEvidence string `json:"repeat_evidence_sha256,omitempty"`
	Hypothesis     string `json:"hypothesis"`
	Variant        string `json:"variant_sha256"`
	Low            int64  `json:"low_cost_micros"`
	High           int64  `json:"high_cost_micros"`
	Overhead       int64  `json:"experiment_micros"`
}

var proposalDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var costBasis = regexp.MustCompile("^[A-Z]{3}/(actual|allocated|estimated|hypothetical)$")

func (p *ProposalPlan) UnmarshalJSON(data []byte) error {
	var v ProposalPlan
	if decode(data, map[string]any{
		"schema_version": &v.Version, "baseline_sha256": &v.Baseline,
		"cost_basis": &v.Basis, "alternatives": &v.Alternatives,
	}) != nil || v.Version != 1 || !proposalDigest.MatchString(v.Baseline) || !costBasis.MatchString(v.Basis) || len(v.Alternatives) == 0 || len(v.Alternatives) > 100 {
		return invalid
	}
	seen := map[string]bool{}
	for _, a := range v.Alternatives {
		if seen[a.Variant] {
			return invalid
		}
		seen[a.Variant] = true
	}
	*p = v
	return nil
}

func (a *Alternative) UnmarshalJSON(data []byte) error {
	v := Alternative{Low: -1, High: -1, Overhead: -1}
	if decode(data, map[string]any{
		"repeat_evidence_sha256": &v.RepeatEvidence,
		"hypothesis":             &v.Hypothesis, "variant_sha256": &v.Variant,
		"low_cost_micros": &v.Low, "high_cost_micros": &v.High, "experiment_micros": &v.Overhead,
	}) != nil || !proposalDigest.MatchString(v.Variant) || v.Low < 0 || v.High < v.Low || v.Overhead < 0 || v.High > math.MaxInt64-v.Overhead {
		return invalid
	}
	switch v.Hypothesis {
	case "reduce_retries", "reduce_input":
		if v.RepeatEvidence != "" {
			return invalid
		}
	case "replace_repeated_operation":
		if !proposalDigest.MatchString(v.RepeatEvidence) {
			return invalid
		}
	default:
		return invalid
	}
	*a = v
	return nil
}
