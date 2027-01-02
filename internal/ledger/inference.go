package ledger

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrGrant  = errors.New("inference grant unavailable")
	ErrBudget = errors.New("inference budget unavailable")
)

type Model struct {
	Provider    string `json:"provider"`
	Name        string `json:"model"`
	ModelDigest string `json:"model_digest,omitempty"`
	Pin         string `json:"grant_pin"`
}

type Reservation struct {
	Model
	MaxCalls                    int64
	BudgetMicros, MaxCallMicros *int64
}

func StartInference(ctx context.Context, db *sql.DB, p, task, label, check string, reservation Reservation) (Ref, error) {
	return start(ctx, db, p, task, label, check, "execute", startOptions{inference: &reservation})
}

// Admission, the reservation and the run share a single immediate transaction.
// One pin fixes the ceiling and the per-attempt bound, so no sum or
// multiplication can overflow. Failed and interrupted calls retain their slot.
func (a Reservation) reserve(tx *sql.Tx, r Ref) error {
	var enabled bool
	var used int64
	e := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM inference_grants WHERE project=? AND pin=?),
 (SELECT count(*) FROM inference_attempts WHERE project=? AND pin=?)`, r.Project, a.Pin, r.Project, a.Pin).Scan(&enabled, &used)
	if e != nil {
		return e
	}
	if !enabled {
		return ErrGrant
	}
	price := a.MaxCallMicros
	if used >= a.MaxCalls || price != nil && *price < 0 {
		return ErrBudget
	}
	if cap := a.BudgetMicros; cap != nil {
		if price == nil || *cap < 0 || *price > *cap/(used+1) {
			return ErrBudget
		}
	}
	_, e = tx.Exec(`INSERT INTO inference_attempts(project,run,step,pin,provider,model,digest,reserved_micros)
 VALUES(?,?,?,?,?,?,?,?)`, r.Project, r.Run, r.Step, a.Pin, a.Provider, a.Name, a.ModelDigest, price)
	return e
}
