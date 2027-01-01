package ledger

import (
	"context"
	"database/sql"

	"github.com/stubbies/menger/internal/observation"
)

func EndObservation(ctx context.Context, db *sql.DB, r Ref, o Outcome, source string, t observation.Totals) error {
	_, e := RecordObservation(ctx, db, r, o, source, t, nil)
	return e
}

// Follow the receipt to the first measurement, which can belong to a
// separate passive attempt. SQLite IS distinguishes missing counts from zero.
func usageReplay(tx *sql.Tx, project, receipt, source string, t observation.Totals) (bool, error) {
	var same bool
	e := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM measurements m
 WHERE m.project=a.project AND m.run=a.run AND m.step=a.step AND m.source=?
 AND m.samples=? AND m.incomplete=?
 AND m.input IS ? AND m.cached IS ? AND m.output IS ? AND m.reasoning IS ?
 AND m.input_seen=? AND m.cached_seen=? AND m.output_seen=? AND m.reasoning_seen=?)
 FROM events a WHERE a.project=? AND a.id=? AND a.kind='client.usage'`,
		source, t.Samples, t.Incomplete, t.Values[0], t.Values[1], t.Values[2], t.Values[3],
		t.Seen[0], t.Seen[1], t.Seen[2], t.Seen[3], project, receipt).Scan(&same)
	if e == sql.ErrNoRows {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !same {
		return false, Conflict
	}
	return true, nil
}

// RecordObservation finishes a passive attempt or, when only the project
// is supplied, annotates a checked tool execution. Never update an existing
// execution, evaluation, charge or measurement from client input.
func RecordObservation(ctx context.Context, db *sql.DB, r Ref, o Outcome, source string, t observation.Totals, call *observation.ToolCall) (Ref, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	linked := r.Run == ""
	if call != nil {
		var match bool
		e = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM runs r
 JOIN tasks t ON t.project=r.project AND t.id=r.task
 JOIN steps s ON s.project=r.project AND s.run=r.id AND s.role='execute'
 JOIN events a ON a.project=s.project AND a.run=s.run AND a.step=s.id AND a.kind='tool.invoked'
 JOIN evaluations v ON v.project=r.project AND v.run=r.id
 WHERE r.project=? AND r.task=? AND r.id=? AND s.id=? AND v.step=?
 AND t.label=? AND v.verifier=t.check_label
 AND v.verdict IN ('verified','failed'))`, r.Project, call.Task, call.Run, call.Step, call.Check, call.Name+".1").Scan(&match)
		if e != nil {
			return r, e
		}
		if !match {
			call = nil
		}
	}
	var receipt string
	var replay bool
	if call != nil {
		receipt = "client.usage." + call.Run
		replay, e = usageReplay(tx, r.Project, receipt, source, t)
		if e == Conflict && !linked {
			// A passive import already opened an attempt before reading stdin.
			// Close it without accepting the conflicting measurement or artifact.
			if e = finish(tx, r, Outcome{Status: "incomplete", Duration: o.Duration}); e != nil {
				return r, e
			}
			if e = appendEvent(tx, r.event("client.conflict", Now(), nil)); e != nil {
				return r, e
			}
			if e = tx.Commit(); e != nil {
				return r, e
			}
			return r, Conflict
		}
		if e != nil {
			return r, e
		}
	}
	if linked {
		if call == nil {
			return r, Conflict
		}
		r.Task, r.Run, r.Step = call.Task, call.Run, call.Step
		switch o.Status {
		case "completed", "incomplete", "cancelled", "failed":
		default:
			return r, Conflict
		}
		v := r.event("client."+o.Status, Now(), nil)
		v.ID = "client.result." + r.Run
		var prior string
		e = tx.QueryRow("SELECT kind FROM events WHERE project=? AND id=?", r.Project, v.ID).Scan(&prior)
		if e == nil {
			if prior != v.Kind || !replay {
				return r, Conflict
			}
			return r, nil
		}
		if e != sql.ErrNoRows {
			return r, e
		}
		if e = appendEvent(tx, v); e != nil {
			return r, e
		}
	} else if e = finish(tx, r, o); e != nil {
		return r, e
	}

	if call != nil {
		// Passive and cooperative copies share one project-local receipt.
		// Keep the first attribution stable even after accounting has run.
		if replay {
			if e = appendEvent(tx, r.event("client.overlap", Now(), nil)); e != nil {
				return r, e
			}
			return r, tx.Commit()
		}
		v := r.event("client.usage", Now(), nil)
		v.ID = receipt
		if e = appendEvent(tx, v); e != nil {
			return r, e
		}
	}
	_, e = tx.Exec("INSERT INTO measurements VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", r.Project, r.Run, r.Step, source, t.Samples, t.Incomplete, t.Values[0], t.Values[1], t.Values[2], t.Values[3], t.Seen[0], t.Seen[1], t.Seen[2], t.Seen[3])
	if e != nil {
		return r, e
	}
	return r, tx.Commit()
}
