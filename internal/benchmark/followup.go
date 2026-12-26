package benchmark

import (
	"context"
	"database/sql"
	"math"
	"strings"
)

type FollowUp struct {
	Baseline, Observed                            Cohort
	Basis                                         string
	PredictedLow, PredictedHigh, ExperimentMicros int64
	GrossMicros, NetMicros                        *int64
	Decision                                      string
	Reasons                                       []string
}

// MonitorSelection never changes the selection. A rollback signal is bound
// to the same review ID required by RollbackSelection.
func MonitorSelection(ctx context.Context, db *sql.DB, p, id string) (FollowUp, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return FollowUp{}, err
	}
	defer tx.Rollback()
	e, kind, _, err := latest(ctx, tx, p)
	if err != nil {
		return FollowUp{}, err
	}
	r := e.Review
	if kind != "activated" || r.ID() != id {
		return FollowUp{}, ErrInvalid
	}
	observed, err := measureCohort(ctx, tx, r, e.After, false)
	if err != nil {
		return FollowUp{}, err
	}
	return reconcile(r, observed)
}

func reconcile(r Review, c Cohort) (FollowUp, error) {
	f := FollowUp{Baseline: r.Baseline, Observed: c, Basis: r.Grant.Allocation.Ceiling.Basis, PredictedLow: r.PredictedLow, PredictedHigh: r.PredictedHigh, ExperimentMicros: r.ExperimentMicros, Decision: "incomplete"}
	if c.Tasks < r.Policy.Tasks || c.Running > 0 {
		f.Reasons = append(f.Reasons, "insufficient_support")
	}
	if c.Untracked > 0 || c.Verified < c.Tasks-c.Running {
		f.Reasons = append(f.Reasons, "selection_bias")
	}
	if c.ChangedWorkload > 0 {
		f.Reasons = append(f.Reasons, "workload_changed")
	}
	if c.Steps != c.PricedSteps {
		f.Reasons = append(f.Reasons, "missing_costs")
	}
	if !c.complete(r.Policy.Tasks) {
		if c.Tasks == r.Policy.Tasks && c.Running == 0 && c.FailedChecks > 0 {
			f.Decision = "rollback"
			f.Reasons = append(f.Reasons, "verification_regression")
		}
		return f, nil
	}
	gross := r.Baseline.Micros - c.Micros
	if gross < math.MinInt64+r.ExperimentMicros {
		return FollowUp{}, ErrInvalid
	}
	net := gross - r.ExperimentMicros
	f.GrossMicros, f.NetMicros = &gross, &net
	switch {
	case net < -r.Policy.MaxLossMicros:
		f.Decision = "rollback"
		f.Reasons = append(f.Reasons, "loss_limit")
	case net > 0 && !strings.HasSuffix(f.Basis, "/actual"):
		f.Decision = "modeled_gain"
	case net > 0:
		f.Decision = "observed_gain"
	default:
		f.Decision = "no_gain"
	}
	return f, nil
}
