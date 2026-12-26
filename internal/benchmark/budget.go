package benchmark

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"
)

var ErrBudget = errors.New("experiment budget unavailable")

// Budget is an explicitly approved cumulative project ceiling in one
// currency/category. WallMS sums worker deadlines, including parallel work.
type Budget struct {
	Runs, WallMS, Micros int64
	Basis                string
}

type Allocation struct {
	Ceiling                Budget
	WallMS, OverheadMicros int64
}

func (a Allocation) price(j journal) (int64, error) {
	cap := a.Ceiling
	n := int64(len(j.Slots))
	if n < 1 || n > cap.Runs || a.WallMS <= 0 || a.WallMS > cap.WallMS || a.WallMS > math.MaxInt64/int64(time.Millisecond) || a.OverheadMicros < 0 || a.OverheadMicros > cap.Micros {
		return 0, ErrBudget
	}
	total := a.OverheadMicros
	for _, c := range []*Charge{j.Policy.ExecutionPrice, j.Policy.CheckPrice} {
		if c == nil || c.Currency+"/"+c.Category != cap.Basis || c.Micros < 0 || c.Micros > (cap.Micros-total)/n {
			return 0, ErrBudget
		}
		total += n * c.Micros
	}
	return total, nil
}

// The immediate writer transaction also holds the lock for proposal validation.
// Advancing the schedule revision invalidates every pre-reservation handle.
func (a Allocation) reserve(ctx context.Context, tx *sql.Tx, s *Session, grant ExperimentGrant, maxPrice int64) error {
	price, err := a.price(s.j)
	if err != nil {
		return err
	}
	if price > maxPrice {
		return ErrBudget
	}
	h := s.j.Study
	if grant.Project != h.Project || grant.Study != h.ID {
		return ErrInvalid
	}
	if s.rev != 0 || s.sealed || len(h.Trials) != 0 || s.j.Pending != "" {
		return ErrInvalid
	}
	var runs, wall, micros, mixed int64
	cap := a.Ceiling
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(runs),0),coalesce(sum(wall_ms),0),
 coalesce(sum(micros),0),coalesce(max(basis<>?),0)
 FROM experiment_reservations WHERE project=?`, cap.Basis, h.Project).Scan(&runs, &wall, &micros, &mixed)
	if err != nil {
		return err
	}
	n := int64(len(s.j.Slots))
	if mixed != 0 || runs > cap.Runs-n || wall > cap.WallMS-a.WallMS || micros > cap.Micros-price {
		return ErrBudget
	}
	res, err := tx.ExecContext(ctx, `UPDATE benchmark_schedules SET revision=revision+1
 WHERE project=? AND study=? AND revision=0 AND document=?`, h.Project, h.ID, encoded(s.j))
	if err != nil {
		return err
	}
	if count, e := res.RowsAffected(); e != nil || count != 1 {
		return ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO experiment_reservations VALUES(?,?,?,?,?,?,?)`, h.Project, h.ID, n, a.WallMS, price, cap.Basis, encoded(grant))
	return err
}
