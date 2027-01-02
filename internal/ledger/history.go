package ledger

import (
	"context"
	"database/sql"
	"syscall"

	"github.com/stubbies/menger/internal/contracts"
)

type Summary struct {
	Cursor  int64  `json:"cursor"`
	Task    string `json:"task_id"`
	Run     string `json:"run_id"`
	Attempt int    `json:"attempt"`
	Started string `json:"started"`
	Status  string `json:"status"`
	Verdict string `json:"verdict"`
}

const latest = `coalesce((SELECT verdict FROM evaluations v WHERE v.project=r.project AND v.run=r.id ORDER BY v.rowid DESC LIMIT 1),'pending')`

func History(ctx context.Context, db *sql.DB, p string, after int64, limit int) ([]Summary, error) {
	if p == "" || after < 0 || limit < 1 || limit > 100 {
		return nil, Conflict
	}
	rows, e := db.QueryContext(ctx, `SELECT r.seq,r.task,r.id,r.attempt,r.started,s.status,`+latest+`
 FROM runs r JOIN steps s ON s.project=r.project AND s.run=r.id AND s.role!='verify'
 WHERE r.project=? AND r.seq>? ORDER BY r.seq LIMIT ?`, p, after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		var v Summary
		if e = rows.Scan(&v.Cursor, &v.Task, &v.Run, &v.Attempt, &v.Started, &v.Status, &v.Verdict); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type Detail struct {
	Model           *Model `json:"inference,omitempty"`
	contracts.Event `json:"event"`
	Verdict         string `json:"verdict,omitempty"`
	Exit            *int   `json:"exit_code,omitempty"`
}

func Inspect(ctx context.Context, db *sql.DB, p, run string) ([]Detail, error) {
	rows, e := db.QueryContext(ctx, `SELECT e.task,e.step,e.id,e.kind,e.occurred,e.duration,coalesce(v.verdict,''),s.exit_code,coalesce(i.provider,''),coalesce(i.model,''),coalesce(i.digest,''),coalesce(i.pin,'')
FROM events e JOIN steps s ON s.project=e.project AND s.run=e.run AND s.id=e.step
LEFT JOIN inference_attempts i ON i.project=e.project AND i.run=e.run AND i.step=e.step AND e.kind='execute.started'
LEFT JOIN evaluations v ON v.project=e.project AND v.run=e.run AND v.step=e.step
WHERE e.project=? AND e.run=? ORDER BY e.seq`, p, run)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Detail
	for rows.Next() {
		var v Detail
		var model Model
		v.SchemaVersion = 1
		v.ProjectID = p
		v.RunID = run
		if e = rows.Scan(&v.TaskID, &v.StepID, &v.ID, &v.Kind, &v.OccurredAt, &v.DurationMs, &v.Verdict, &v.Exit, &model.Provider, &model.Name, &model.ModelDigest, &model.Pin); e != nil {
			return nil, e
		}
		if model.Pin != "" {
			v.Model = &model
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, sql.ErrNoRows
	}
	return out, rows.Err()
}

func Reconcile(ctx context.Context, db *sql.DB, p, run string) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r := Ref{Project: p, Run: run}
	var pid int
	e = tx.QueryRow(`SELECT task,s.id,s.owner FROM runs r JOIN steps s ON s.project=r.project AND s.run=r.id WHERE r.project=? AND r.id=? AND s.status='running'`, p, run).Scan(&r.Task, &r.Step, &pid)
	if e != nil {
		return e
	}
	// PID reuse or missing permissions must fail closed.
	if pid <= 0 || syscall.Kill(pid, 0) != syscall.ESRCH {
		return Conflict
	}
	if e = finish(tx, r, Outcome{Status: "interrupted"}); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE evaluations SET verdict='error' WHERE project=? AND run=? AND step=?", p, run, r.Step); e != nil {
		return e
	}
	return tx.Commit()
}
