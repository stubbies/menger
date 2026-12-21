package ledger

import (
	"context"
	"crypto/rand"
	"database/sql"

	"github.com/stubbies/menger/internal/projects"
)

func BeginCheck(ctx context.Context, db *sql.DB, p, run, verifier string) (Ref, string, error) {
	r := Ref{Project: p, Run: run, Step: rand.Text()}
	if !projects.Label(verifier) {
		return r, "", Conflict
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return r, "", e
	}
	defer tx.Rollback()
	var digest string
	e = tx.QueryRow(`SELECT task,coalesce(digest,'') FROM runs JOIN steps ON runs.project=steps.project AND runs.id=steps.run
 WHERE runs.project=? AND runs.id=? AND role!='verify' AND status='completed'`, p, run).Scan(&r.Task, &digest)
	if e != nil {
		return r, "", e
	}
	if e = startStep(tx, r, "verify", Now()); e != nil {
		return r, "", e
	}
	if _, e = tx.Exec("INSERT INTO evaluations VALUES(?,?,?,?,'pending')", p, run, r.Step, verifier); e != nil {
		return r, "", e
	}
	return r, digest, tx.Commit()
}

func EndCheck(ctx context.Context, db *sql.DB, r Ref, o Outcome, bound bool) (string, error) {
	verdict := "error"
	switch o.Status {
	case "completed":
		verdict = "unbound"
		if bound {
			verdict = "verified"
		}
	case "failed":
		verdict = "failed"
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = finish(tx, r, o); e != nil {
		return "", e
	}
	var id string
	e = tx.QueryRow("UPDATE evaluations SET verdict=? WHERE project=? AND run=? AND step=? RETURNING step", verdict, r.Project, r.Run, r.Step).Scan(&id)
	if e != nil {
		return "", e
	}
	return verdict, tx.Commit()
}
