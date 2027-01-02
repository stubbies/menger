package ledger

import (
	"context"
	"database/sql"
)

// Purge previews by default. The immediate transaction serializes confirmation
// and deletion with new writers, including verifier starts.
func Purge(ctx context.Context, db *sql.DB, p, confirm string) (map[string]int64, error) {
	if p == "" || confirm != "" && confirm != p {
		return nil, Conflict
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var id string
	if e = tx.QueryRow("SELECT id FROM projects WHERE id=?", p).Scan(&id); e != nil {
		return nil, e
	}
	counts := map[string]int64{}
	for _, table := range []string{"tasks", "runs", "steps", "events", "evaluations", "measurements", "charges",
		"benchmark_definitions", "benchmark_studies", "benchmark_pins", "benchmark_slots", "benchmark_attempts",
		"benchmark_checks", "benchmark_measurements", "benchmark_artifacts", "benchmark_schedules", "benchmark_baselines", "benchmark_rechecks", "experiment_reservations", "selection_history", "attempt_bindings",
		"plugin_grants", "skills", "inference_grants", "inference_attempts"} {
		var n int64
		if e = tx.QueryRow("SELECT count(*) FROM "+table+" WHERE project=?", p).Scan(&n); e != nil {
			return nil, e
		}
		counts[table] = n
	}
	if confirm != "" {
		res, e := tx.Exec(`DELETE FROM projects WHERE id=? AND NOT EXISTS(SELECT 1 FROM steps WHERE project=? AND status='running') AND NOT EXISTS(SELECT 1 FROM benchmark_studies WHERE project=? AND evidence IS NULL)`, p, p, p)
		if e != nil {
			return nil, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return nil, Conflict
		}
	}
	return counts, tx.Commit()
}
