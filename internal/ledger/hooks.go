package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
)

// Hook records metadata only. The project and run come from the operator,
// never the callback. A terminal event cannot replace another terminal.
func Hook(ctx context.Context, db *sql.DB, project, run, source, call, kind string) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r := Ref{Project: project, Run: run}
	var active bool
	e = tx.QueryRow(`SELECT a.task,s.id,s.status='running' FROM events a JOIN steps s
 ON s.project=a.project AND s.run=a.run AND s.id=a.step
 WHERE a.project=? AND a.run=? AND a.kind='hook.enabled' AND s.role='execute'`, project, run).Scan(&r.Task, &r.Step, &active)
	if e != nil {
		return e
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(project+"\x00"+run+"\x00"+source+"\x00"+call)))
	var started bool
	var terminal string
	e = tx.QueryRow(`SELECT count(*) FILTER(WHERE id=?),coalesce(max(kind) FILTER(WHERE id=?),'')
 FROM events WHERE project=? AND id IN (?,?)`, key+".begin", key+".end", project, key+".begin", key+".end").Scan(&started, &terminal)
	if e != nil {
		return e
	}
	id := key + ".end"
	switch kind {
	case "started":
		if started {
			return nil
		}
		id = key + ".begin"
	case "completed", "failed", "cancelled":
		if terminal == "hook."+kind {
			return nil
		}
	case "gap":
	default:
		return Conflict
	}
	if !active || kind == "gap" || terminal != "" || (kind != "started" && !started) {
		// At most one coverage warning per run, even under malformed floods.
		kind = "gap"
		id = "hook.gap." + run
		var seen bool
		if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM events WHERE project=? AND id=?)", project, id).Scan(&seen); e != nil || seen {
			return e
		}
	}
	v := r.event("hook."+kind, Now(), nil)
	v.ID = id
	if e = appendEvent(tx, v); e != nil {
		return e
	}
	return tx.Commit()
}
