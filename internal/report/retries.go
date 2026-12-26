package report

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"io"
	"slices"

	"github.com/stubbies/menger/internal/ledger"
)

type FailurePattern struct {
	Role          string `json:"role"`
	Status        string `json:"status"`
	Occurrences   int    `json:"occurrences"`
	Tasks         int    `json:"tasks"`
	RepeatedTasks int    `json:"repeated_tasks"`
}

type RetryReport struct {
	Version            int              `json:"schema_version"`
	From               string           `json:"from"`
	Until              string           `json:"until"`
	Tasks              int              `json:"tasks"`
	RetriedTasks       int              `json:"retried_tasks"`
	AdditionalAttempts int              `json:"additional_attempts"`
	ActiveRetries      int              `json:"active_retries"`
	TimedRetries       int              `json:"timed_retries"`
	RetryMS            *int64           `json:"retry_ms"`
	Checks             int              `json:"verification_steps"`
	Failures           []FailurePattern `json:"failure_patterns"`
}

// Facts streams attempts in task order. Retain only the current task's
// counters and a bounded set of known role/status combinations.
func Retries(ctx context.Context, db *sql.DB, project, from, until string) (RetryReport, error) {
	r := RetryReport{Version: 1, From: from, Until: until, Failures: []FailurePattern{}}
	var elapsed int64
	var task string
	var retried bool
	type key struct{ role, status string }
	indexes := map[key]int{}
	counts := map[key]int{}
	err := ledger.Facts(ctx, db, project, from, until, func(f ledger.Fact) error {
		switch f.Role {
		case "verify":
			r.Checks++
			return nil
		case "execute", "observe":
		default:
			return ledger.Conflict
		}
		if task != f.Task {
			task = f.Task
			clear(counts)
			retried = false
			r.Tasks++
		}
		if f.Attempt > 1 {
			if !retried {
				r.RetriedTasks++
				retried = true
			}
			r.AdditionalAttempts++
			if f.Status == "running" {
				r.ActiveRetries++
			} else if f.Duration != nil {
				total, e := add(elapsed, *f.Duration)
				if e != nil {
					return e
				}
				elapsed = total
				r.TimedRetries++
			}
		}
		switch f.Status {
		case "completed", "running":
			return nil
		case "failed", "start_failed", "timed_out", "cancelled", "interrupted", "incomplete":
		default:
			return ledger.Conflict
		}
		k := key{f.Role, f.Status}
		i, ok := indexes[k]
		if !ok {
			i = len(r.Failures)
			indexes[k] = i
			r.Failures = append(r.Failures, FailurePattern{Role: f.Role, Status: f.Status})
		}
		p := &r.Failures[i]
		p.Occurrences++
		counts[k]++
		switch counts[k] {
		case 1:
			p.Tasks++
		case 2:
			p.RepeatedTasks++
		}
		return nil
	})
	if err != nil {
		return RetryReport{}, err
	}
	if r.TimedRetries > 0 {
		r.RetryMS = &elapsed
	}
	slices.SortFunc(r.Failures, func(a, b FailurePattern) int {
		return cmp.Or(cmp.Compare(b.RepeatedTasks, a.RepeatedTasks), cmp.Compare(b.Tasks, a.Tasks), cmp.Compare(a.Role, b.Role), cmp.Compare(a.Status, b.Status))
	})
	return r, nil
}

func (r RetryReport) Print(w io.Writer) error {
	elapsed := "unavailable"
	if r.RetryMS != nil {
		elapsed = fmt.Sprintf("%d ms", *r.RetryMS)
	}
	if _, e := fmt.Fprintf(w, "Retried tasks %d/%d  Additional attempts %d (%d active)  Verification steps %d\nMeasured retry time %s (%d/%d retries timed)\n", r.RetriedTasks, r.Tasks, r.AdditionalAttempts, r.ActiveRetries, r.Checks, elapsed, r.TimedRetries, r.AdditionalAttempts); e != nil {
		return e
	}
	for _, p := range r.Failures {
		if _, e := fmt.Fprintf(w, "%s %s  Events %d  Affected tasks %d  Tasks with repeats %d\n", p.Role, p.Status, p.Occurrences, p.Tasks, p.RepeatedTasks); e != nil {
			return e
		}
	}
	return nil
}
