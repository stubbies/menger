package benchmark

import (
	"context"
	"database/sql"
	"math"
	"strings"
)

type Cohort struct {
	FailedChecks                       int
	Tasks, Verified, Eligible, Running int
	Steps, PricedSteps                 int
	Untracked, ChangedWorkload         int
	Micros                             int64
}

func (c Cohort) complete(n int) bool {
	return c.Tasks == n && c.Eligible == n && c.PricedSteps == c.Steps
}

// Select by first attempt before checking eligibility. Never fill gaps by
// skipping failures. Include all attempts, checks and their charges.
func measureCohort(ctx context.Context, tx *sql.Tx, r Review, after int64, baseline bool) (Cohort, error) {
	g := r.Grant
	from, until, component := "", "", g.Candidate.SHA256
	if baseline {
		from, until, component = g.From, g.Until, r.Control.SHA256
	}
	currency, category, _ := strings.Cut(g.Allocation.Ceiling.Basis, "/")
	rows, err := tx.QueryContext(ctx, `WITH cohort AS (
 SELECT project,task FROM runs WHERE project=? AND attempt=1 AND seq>?
 AND started>=? AND (?='' OR started<?) ORDER BY seq LIMIT ?
 )
 SELECT count(*),count(c.micros),coalesce(sum(c.micros),0),
 max(s.status='running'),max(b.component IS NULL OR b.component<>?),
 max(b.workload IS NOT NULL AND b.workload<>?),
 max(coalesce((SELECT CASE v.verdict WHEN 'verified' THEN 2 WHEN 'failed' THEN 1 ELSE 0 END FROM evaluations v
 JOIN steps checkstep ON checkstep.project=v.project AND checkstep.run=v.run AND checkstep.id=v.step
 WHERE v.project=r.project AND v.run=r.id ORDER BY checkstep.rowid DESC LIMIT 1),0))
 FROM cohort t JOIN runs r USING(project,task)
 JOIN steps s ON s.project=r.project AND s.run=r.id
 LEFT JOIN attempt_bindings b ON b.project=r.project AND b.run=r.id
 LEFT JOIN charges c ON c.project=s.project AND c.run=s.run AND c.step=s.id AND c.currency=? AND c.category=?
 GROUP BY t.task`, g.Project, after, from, until, until, r.Policy.Tasks, component, r.Policy.Workload, currency, category)
	if err != nil {
		return Cohort{}, err
	}
	defer rows.Close()
	var c Cohort
	for rows.Next() {
		var steps, priced int
		var cost int64
		var active, untracked, changed bool
		var verdict int
		if err = rows.Scan(&steps, &priced, &cost, &active, &untracked, &changed, &verdict); err != nil {
			return Cohort{}, err
		}
		if cost < 0 || cost > math.MaxInt64-c.Micros {
			return Cohort{}, ErrInvalid
		}
		c.Tasks++
		c.Steps += steps
		c.PricedSteps += priced
		c.Micros += cost
		verified := verdict == 2
		if verdict == 1 {
			c.FailedChecks++
		}
		if verified {
			c.Verified++
		}
		if active {
			c.Running++
		}
		if untracked {
			c.Untracked++
		}
		if changed {
			c.ChangedWorkload++
		}
		if !active && verified && !changed && !untracked {
			c.Eligible++
		}
	}
	return c, rows.Err()
}
