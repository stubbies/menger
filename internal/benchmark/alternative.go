package benchmark

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ExperimentResult separates the full budget debit from observed charges.
// The embedded report includes both arms, failures and warmups.
type ExperimentResult struct {
	Report
	Kind           string
	Reserved       Budget
	OverheadMicros int64
}

// EvaluateExperiment uses only sealed evidence and the baseline selected
// before execution. It cannot grant retries, change policy or activate code.
func EvaluateExperiment(ctx context.Context, db *sql.DB, project, study string) (ExperimentResult, error) {
	var raw []byte
	var reserved Budget
	err := db.QueryRowContext(ctx, `SELECT approval,runs,wall_ms,micros,basis FROM experiment_reservations
 WHERE project=? AND study=?`, project, study).Scan(&raw, &reserved.Runs, &reserved.WallMS, &reserved.Micros, &reserved.Basis)
	if err != nil {
		return ExperimentResult{}, err
	}
	var g ExperimentGrant
	if json.Unmarshal(raw, &g) != nil || g.Project != project || g.Study != study {
		return ExperimentResult{}, ErrInvalid
	}
	b, err := LoadBaseline(ctx, db, project, g.Baseline)
	if err != nil {
		return ExperimentResult{}, err
	}
	result, err := Replay(ctx, db, project, study, ReplayRequest{Baseline: &b})
	if err != nil {
		return ExperimentResult{}, err
	}
	return ExperimentResult{Report: result.Report, Kind: g.Kind, Reserved: reserved, OverheadMicros: g.Allocation.OverheadMicros}, nil
}
