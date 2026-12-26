package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"slices"
)

var studyID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)

// BeginStudy reserves an identity before work starts. A failed publication
// leaves the reservation active for retry or explicit abandonment.
func BeginStudy(ctx context.Context, db *sql.DB, project, id string, definition []byte) error {
	return begin(ctx, db, project, id, definition, nil)
}
func begin(ctx context.Context, db *sql.DB, project, id string, definition, plan []byte) error {
	d, err := ReadDefinition(bytes.NewReader(definition))
	if err != nil || d.Project != project || !studyID.MatchString(id) {
		return ErrInvalid
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hash := digest(definition)
	if _, err = tx.ExecContext(ctx, "INSERT INTO benchmark_definitions VALUES(?,?,?) ON CONFLICT DO NOTHING", project, hash, definition); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO benchmark_studies(project,study,definition) VALUES(?,?,?)", project, id, hash); err != nil {
		return err
	}
	if plan != nil {
		if _, err = tx.ExecContext(ctx, "INSERT INTO benchmark_schedules VALUES(?,?,0,?)", project, id, plan); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func AbandonStudy(ctx context.Context, db *sql.DB, project, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM benchmark_studies WHERE project=? AND study=? AND evidence IS NULL AND NOT EXISTS(SELECT 1 FROM benchmark_schedules WHERE project=? AND study=? AND revision>0
 AND NOT (revision=1 AND EXISTS(SELECT 1 FROM experiment_reservations WHERE project=? AND study=?)))`, project, id, project, id, project, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrInvalid
	}
	return nil
}

// PublishStudy writes the authoritative v1 snapshot and its indexes atomically.
// Retention is opt-in by attempt ID. No external files are staged.
func PublishStudy(ctx context.Context, db *sql.DB, project, id string, evidence []byte, retain map[string][]byte) error {
	return publish(ctx, db, project, id, evidence, retain, -1, nil)
}
func publish(ctx context.Context, db *sql.DB, project, id string, evidence []byte, retain map[string][]byte, revision int, expires *int64) error {
	s, err := ReadEvidence(bytes.NewReader(evidence), project)
	if err != nil || s.ID != id {
		return ErrInvalid
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM benchmark_schedules WHERE project=? AND study=?),-1)", project, id).Scan(&current); err != nil {
		return err
	}
	if current != revision {
		return ErrInvalid
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT document FROM benchmark_definitions d JOIN benchmark_studies s
 ON d.project=s.project AND d.digest=s.definition WHERE s.project=? AND s.study=? AND s.evidence IS NULL`, project, id).Scan(&raw)
	if err != nil {
		return err
	}
	d, err := ReadDefinition(bytes.NewReader(raw))
	if err != nil || d.Project != project || s.Benchmark != (Pin{d.ID, d.Version, digest(raw)}) ||
		d.Dataset != s.Dataset || d.Reference != s.Reference || d.Candidate != s.Candidate || !slices.Equal(d.Evaluators, s.Evaluators) {
		return ErrInvalid
	}

	// Stop issuing writes after the first error. Rollback includes retained bytes.
	insert := func(query string, args ...any) {
		if err == nil {
			_, err = tx.ExecContext(ctx, query, append([]any{project, id}, args...)...)
		}
	}
	pin := func(role string, p Pin) {
		insert("INSERT INTO benchmark_pins VALUES(?,?,?,?,?,?)", role, p.ID, p.Version, p.SHA256)
	}
	pin("benchmark", s.Benchmark)
	pin("dataset", s.Dataset)
	pin("reference", s.Reference)
	pin("candidate", s.Candidate)
	pin("configuration", s.Configuration)
	pin("environment", s.Environment)
	pin("pricing", s.Pricing)
	for _, p := range s.Evaluators {
		pin("evaluator", p)
	}
	stored, total := 0, 0
	for _, t := range s.Trials {
		insert("INSERT INTO benchmark_slots VALUES(?,?,?,?,?,?,?)", t.ID, t.Arm, t.Case, t.Repetition, t.Warmup)
		for i, a := range t.Attempts {
			insert("INSERT INTO benchmark_attempts VALUES(?,?,?,?,?,?)", t.ID, a.ID, i+1, a.Status)
			for _, c := range a.Checks {
				insert("INSERT INTO benchmark_checks VALUES(?,?,?,?,?)", a.ID, c.Evaluator.ID, c.Verdict)
			}
			m, e := json.Marshal(a.Measurements)
			if e != nil {
				return e
			}
			insert("INSERT INTO benchmark_measurements VALUES(?,?,?,?)", a.ID, m)
			if data, ok := retain[a.ID]; ok {
				if a.Artifact == nil || int64(len(data)) > d.Limits.OutputBytes || int64(len(data)) != a.Artifact.Size || digest(data) != a.Artifact.SHA256 {
					return ErrInvalid
				}
				total += len(data)
				if total > maxDataset {
					return ErrInvalid
				}
				insert("INSERT INTO benchmark_artifacts VALUES(?,?,?,?,?)", a.ID, data, expires)
				stored++
			}
			if err != nil {
				return err
			}
		}
	}
	if stored != len(retain) {
		return ErrInvalid
	}
	res, err := tx.ExecContext(ctx, "UPDATE benchmark_studies SET evidence=? WHERE project=? AND study=? AND evidence IS NULL", evidence, project, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrInvalid
	}
	return tx.Commit()
}

func LoadStudy(ctx context.Context, db *sql.DB, project, id string) (Study, error) {
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT evidence FROM benchmark_studies WHERE project=? AND study=? AND evidence IS NOT NULL", project, id).Scan(&raw); err != nil {
		return Study{}, err
	}
	return ReadEvidence(bytes.NewReader(raw), project)
}
