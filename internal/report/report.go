package report

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"math"
	"sort"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
)

type Cost struct {
	Covered int    `json:"covered_steps"`
	Micros  int64  `json:"subtotal_micros"`
	Quota   *int64 `json:"quota,omitempty"`
	Ratio   *int64 `json:"micros_per_success"`
}

type Report struct {
	Version   int                `json:"schema_version"`
	Project   string             `json:"project_id"`
	From      string             `json:"from"`
	Until     string             `json:"until"`
	Tasks     int                `json:"tasks"`
	Attempts  int                `json:"attempts"`
	Steps     int                `json:"steps"`
	Verified  int                `json:"verified_tasks"`
	FirstPass int                `json:"first_pass"`
	Failures  map[string]int     `json:"failures"`
	Elapsed   int64              `json:"elapsed_ms"`
	Timed     int                `json:"timed_steps"`
	Observed  int                `json:"observed_steps"`
	Tokens    observation.Totals `json:"tokens"`
	Costs     map[string]*Cost   `json:"costs"`
}

func add(a, b int64) (int64, error) {
	if b < 0 || a > math.MaxInt64-b {
		return 0, accounting.Invalid
	}
	return a + b, nil
}

func (r *Report) collect(f ledger.Fact) error {
	r.Steps++
	if f.Role != "verify" {
		r.Attempts++
	}
	if f.Status != "completed" && f.Status != "running" {
		r.Failures[f.Status]++
	} else if f.Verdict == "unbound" {
		r.Failures["unbound"]++
	}
	var e error
	if f.Duration != nil {
		r.Timed++
		r.Elapsed, e = add(r.Elapsed, *f.Duration)
		if e != nil {
			return e
		}
	}
	if t := f.Tokens; t != nil {
		r.Observed++
		r.Tokens.Incomplete = r.Tokens.Incomplete || t.Incomplete
		r.Tokens.Samples += t.Samples
		for i, v := range t.Values {
			if v == nil {
				continue
			}
			var n int64
			if r.Tokens.Values[i] != nil {
				n = *r.Tokens.Values[i]
			}
			n, e = add(n, *v)
			if e != nil {
				return e
			}
			r.Tokens.Values[i] = &n
			r.Tokens.Seen[i] += t.Seen[i]
		}
	}
	for _, c := range f.Charges {
		key := c.Currency + "/" + c.Category
		if r.Costs[key] == nil {
			r.Costs[key] = &Cost{}
		}
		a := r.Costs[key]
		if c.Micros != nil {
			a.Covered++
			a.Micros, e = add(a.Micros, *c.Micros)
			if e != nil {
				return e
			}
		}
		if c.Quota != nil {
			if a.Quota == nil {
				a.Quota = new(int64)
			}
			*a.Quota, e = add(*a.Quota, *c.Quota)
			if e != nil {
				return e
			}
		}
	}
	return nil
}

func Build(ctx context.Context, db *sql.DB, p, from, until string) (Report, error) {
	return build(ctx, db, p, from, until, nil)
}

func build(ctx context.Context, db ledger.FactReader, p, from, until string, visit func(ledger.Fact) error) (Report, error) {
	r := Report{Version: 1, Project: p, From: from, Until: until, Costs: map[string]*Cost{}, Failures: map[string]int{}}
	var task, run string
	var success, first, passed bool
	closeRun := func() { success = success || passed; passed = false }
	closeTask := func() {
		if success {
			r.Verified++
		}
		if first && success {
			r.FirstPass++
		}
		success = false
		first = false
	}
	checks := 0
	e := ledger.Facts(ctx, db, p, from, until, func(f ledger.Fact) error {
		if visit != nil {
			if err := visit(f); err != nil {
				return err
			}
		}
		if f.Run != run {
			closeRun()
			run = f.Run
		}
		if f.Task != task {
			closeTask()
			task = f.Task
			r.Tasks++
			checks = 0
		}
		if f.Role == "verify" {
			checks++
			passed = f.Verdict == "verified"
			if checks == 1 && f.Attempt == 1 && passed {
				first = true
			}
		}
		return r.collect(f)
	})
	if e != nil {
		return r, e
	}
	closeRun()
	closeTask()
	r.Tokens.Incomplete = r.Tokens.Incomplete || r.Observed < r.Steps
	for _, c := range r.Costs {
		if c.Covered == r.Steps && r.Verified > 0 {
			q := c.Micros / int64(r.Verified)
			if c.Micros%int64(r.Verified) >= (int64(r.Verified)+1)/2 {
				q++
			}
			c.Ratio = &q
		}
	}
	return r, nil
}

func (r Report) Print(w io.Writer) error {
	if _, e := fmt.Fprintf(w, "Tasks %d  Verified %d  First pass %d  Attempts %d  Failures %v\nElapsed %d ms (%d/%d steps)  Observed %d/%d steps\n", r.Tasks, r.Verified, r.FirstPass, r.Attempts, r.Failures, r.Elapsed, r.Timed, r.Steps, r.Observed, r.Steps); e != nil {
		return e
	}
	for i, name := range []string{"input", "cached", "output", "reasoning"} {
		if _, e := fmt.Fprintf(w, "%s tokens %s (%d/%d samples)\n", name, display(r.Tokens.Values[i]), r.Tokens.Seen[i], r.Tokens.Samples); e != nil {
			return e
		}
	}
	if len(r.Costs) == 0 {
		_, e := fmt.Fprintln(w, "Cost per verified task unavailable")
		return e
	}
	var keys []string
	for k := range r.Costs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := r.Costs[k]
		if _, e := fmt.Fprintf(w, "%s %d millionths (%d/%d steps)  Per verified task %s  Quota %s\n", k, c.Micros, c.Covered, r.Steps, display(c.Ratio), display(c.Quota)); e != nil {
			return e
		}
	}
	return nil
}

func display(n *int64) string {
	if n == nil {
		return "unavailable"
	}
	return fmt.Sprint(*n)
}
