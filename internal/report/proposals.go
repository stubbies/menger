package report

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
)

type ProposalReport struct {
	Version        int     `json:"schema_version"`
	Baseline       string  `json:"baseline_sha256"`
	Evidence       string  `json:"evidence_sha256"`
	Usage          Report  `json:"usage"`
	RetryAttempts  int     `json:"retry_attempts"`
	Observations   int     `json:"observations"`
	Eligible       int     `json:"completed_first_observations"`
	CompleteInputs int     `json:"complete_inputs"`
	Basis          string  `json:"cost_basis,omitempty"`
	Status         string  `json:"status"`
	Guardrail      string  `json:"guardrail"`
	Drafts         []Draft `json:"drafts"`
}

type Draft struct {
	Alternative contracts.Alternative `json:"alternative"`
	NetLow      *int64                `json:"net_low_micros"`
	NetHigh     *int64                `json:"net_high_micros"`
}

// Hash the same ordered snapshot used for totals. A second query could
// observe a new retry or charge between computing coverage and binding it.
func Proposals(ctx context.Context, db *sql.DB, p, from, until string, in io.Reader) (ProposalReport, error) {
	var plan contracts.ProposalPlan
	if in != nil {
		const limit = 65536
		data, err := io.ReadAll(io.LimitReader(in, limit+1))
		if err != nil || len(data) > limit || json.Unmarshal(data, &plan) != nil {
			return ProposalReport{}, ledger.Conflict
		}
	}
	r := ProposalReport{Version: 1, Status: "baseline", Guardrail: "no_verified_task_regressions", Drafts: []Draft{}}
	h := sha256.New()
	enc := json.NewEncoder(h)
	var coverage OperationReport
	var running bool
	usage, err := build(ctx, db, p, from, until, func(f ledger.Fact) error {
		running = running || f.Status == "running"
		if f.Role == "observe" {
			r.Observations++
			if f.Attempt == 1 && f.Status == "completed" {
				r.Eligible++
			}
			if e := coverage.measure(f.Tokens); e != nil {
				return e
			}
		}
		return enc.Encode(f)
	})
	if err != nil {
		return ProposalReport{}, err
	}
	r.Usage = usage
	r.RetryAttempts = usage.Attempts - usage.Tasks
	r.CompleteInputs = coverage.Complete
	r.Evidence = fmt.Sprintf("%x", h.Sum(nil))
	// Bind empty windows and the reporting policy too, even if the same
	// underlying facts appear in several different cohorts.
	data, err := json.Marshal(r)
	if err != nil {
		return ProposalReport{}, err
	}
	r.Baseline = fmt.Sprintf("%x", sha256.Sum256(data))
	if in == nil {
		return r, nil
	}
	if plan.Baseline != r.Baseline {
		return ProposalReport{}, ledger.Conflict
	}
	r.Basis = plan.Basis
	cost := usage.Costs[plan.Basis]
	r.Status = "ranked"
	if running || cost == nil || cost.Covered != usage.Steps || usage.Steps == 0 {
		r.Status = "insufficient_evidence"
	}
	// Keep the comparison set intact. If any hypothesis lacks support,
	// do not rank a selectively filtered subset.
	for _, a := range plan.Alternatives {
		switch a.Hypothesis {
		case "reduce_retries":
			if r.RetryAttempts == 0 {
				r.Status = "insufficient_evidence"
			}
		case "reduce_input":
			if r.Observations == 0 || r.CompleteInputs != r.Observations || coverage.Input == nil || *coverage.Input == 0 {
				r.Status = "insufficient_evidence"
			}
		case "replace_repeated_operation":
			if r.Eligible < 2 {
				r.Status = "insufficient_evidence"
			}
		}
		r.Drafts = append(r.Drafts, Draft{Alternative: a})
	}
	if r.Status == "ranked" {
		for i := range r.Drafts {
			d := &r.Drafts[i]
			a := d.Alternative
			low := cost.Micros - (a.High + a.Overhead)
			high := cost.Micros - (a.Low + a.Overhead)
			d.NetLow, d.NetHigh = &low, &high
		}
	}
	sort.Slice(r.Drafts, func(i, j int) bool {
		a, b := r.Drafts[i], r.Drafts[j]
		if a.NetLow != nil && *a.NetLow != *b.NetLow {
			return *a.NetLow > *b.NetLow
		}
		return a.Alternative.Variant < b.Alternative.Variant
	})
	return r, nil
}
