package ledger

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/observation"
)

func Charge(ctx context.Context, db *sql.DB, p, step string, price accounting.Price) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var run, at string
	var t observation.Totals
	e = tx.QueryRow(`SELECT s.run,s.started,coalesce(m.samples,0),coalesce(m.incomplete,0),m.input,m.output,coalesce(m.input_seen,0),coalesce(m.output_seen,0)
 FROM steps s LEFT JOIN measurements m ON s.project=m.project AND s.run=m.run AND s.id=m.step
 WHERE s.project=? AND s.id=? AND s.status!='running'`, p, step).Scan(&run, &at, &t.Samples, &t.Incomplete, &t.Values[0], &t.Values[2], &t.Seen[0], &t.Seen[2])
	if e != nil {
		return e
	}
	amount, e := price.Amount(at, t)
	if e != nil {
		return e
	}
	if price.Category == "allocated" {
		var prior int64
		var mismatch bool
		e = tx.QueryRow(`SELECT coalesce(sum(json_extract(snapshot,'$.units')),0),
 coalesce(max(json_extract(snapshot,'$.micros')!=? OR json_extract(snapshot,'$.denominator') IS NOT ?),0)
 FROM charges WHERE project=? AND category='allocated' AND currency=?
 AND json_extract(snapshot,'$.source')=? AND json_extract(snapshot,'$.from')=? AND json_extract(snapshot,'$.until')=?`,
			price.Micros, price.Denominator, p, price.Currency, price.Source, price.From, price.Until).Scan(&prior, &mismatch)
		if e != nil {
			return e
		}
		if mismatch {
			return accounting.Invalid
		}
		amount, e = price.Allocation(prior)
		if e != nil {
			return e
		}
	}
	snap, e := json.Marshal(price)
	if e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO charges VALUES(?,?,?,?,?,?,?)", p, run, step, price.Category, price.Currency, amount, string(snap))
	if e != nil {
		return e
	}
	return tx.Commit()
}
