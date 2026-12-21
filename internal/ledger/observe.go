package ledger

import (
	"context"
	"database/sql"

	"github.com/stubbies/menger/internal/observation"
)

func EndObservation(ctx context.Context, db *sql.DB, r Ref, o Outcome, source string, t observation.Totals) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = finish(tx, r, o); e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO measurements VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", r.Project, r.Run, r.Step, source, t.Samples, t.Incomplete, t.Values[0], t.Values[1], t.Values[2], t.Values[3], t.Seen[0], t.Seen[1], t.Seen[2], t.Seen[3])
	if e != nil {
		return e
	}
	return tx.Commit()
}
