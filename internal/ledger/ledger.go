package ledger

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"regexp"
	"time"

	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/projects"
)

var Conflict = errors.New("invalid ledger transition")

type Ref struct {
	Project string `json:"project_id"`
	Task    string `json:"task_id"`
	Run     string `json:"run_id"`
	Step    string `json:"step_id"`
}

type Outcome struct {
	Status   string `json:"status"`
	Duration *int64 `json:"duration_ms,omitempty"`
	Exit     *int   `json:"exit_code,omitempty"`
	Digest   string `json:"-"`
}

func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z") }

func Start(ctx context.Context, db *sql.DB, p, task, label, check, role string) (Ref, error) {
	return start(ctx, db, p, task, label, check, role, startOptions{})
}

// StartCommand binds callback consent to this execution only, before launch.
func StartCommand(ctx context.Context, db *sql.DB, p, task, label, check string, hooks bool) (Ref, error) {
	return start(ctx, db, p, task, label, check, "execute", startOptions{hooks: hooks})
}

var bindingDigest = regexp.MustCompile("^[0-9a-f]{64}$")

// StartMeasured commits the exact component and workload digests with launch
// intent. Historical tasks and uninstrumented retries cannot be tagged later.
func StartMeasured(ctx context.Context, db *sql.DB, p, task, label, check, role, component, workload string) (Ref, error) {
	if !bindingDigest.MatchString(component) || !bindingDigest.MatchString(workload) {
		return Ref{}, Conflict
	}
	return start(ctx, db, p, task, label, check, role, startOptions{component: component, workload: workload})
}

// StartTool records the origin atomically. User-supplied labels alone
// cannot make an ordinary execution eligible for client attribution.
func StartTool(ctx context.Context, db *sql.DB, p, label, check string) (Ref, error) {
	return start(ctx, db, p, "", label, check, "execute", startOptions{tool: true})
}

type startOptions struct {
	inference           *Reservation
	component, workload string
	tool, hooks         bool
}

func start(ctx context.Context, db *sql.DB, p, task, label, check, role string, options startOptions) (Ref, error) {
	r := Ref{p, task, rand.Text(), rand.Text()}
	if role != "execute" && role != "observe" {
		return r, Conflict
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	if task == "" {
		if !projects.Label(label) || !projects.Label(check) {
			return r, Conflict
		}
		r.Task = rand.Text()
		if _, e = tx.Exec("INSERT INTO tasks VALUES(?,?,?,?)", p, r.Task, label, check); e != nil {
			return r, e
		}
	} else if label != "" || check != "" {
		return r, Conflict
	}
	stamp := Now()
	_, e = tx.Exec(`INSERT INTO runs(project,task,id,attempt,started)
 SELECT ?,?,?,coalesce(max(attempt),0)+1,? FROM runs WHERE project=? AND task=?`, p, r.Task, r.Run, stamp, p, r.Task)
	if e != nil {
		return r, e
	}
	if options.component != "" {
		if _, e = tx.Exec("INSERT INTO attempt_bindings VALUES(?,?,?,?)", p, r.Run, options.component, options.workload); e != nil {
			return r, e
		}
	}
	if e = startStep(tx, r, role, stamp); e != nil {
		return r, e
	}
	if options.inference != nil {
		if e = options.inference.reserve(tx, r); e != nil {
			return r, e
		}
	}
	if options.tool {
		if e = appendEvent(tx, r.event("tool.invoked", stamp, nil)); e != nil {
			return r, e
		}
	}
	if options.hooks {
		if e = appendEvent(tx, r.event("hook.enabled", stamp, nil)); e != nil {
			return r, e
		}
	}
	return r, tx.Commit()
}

func startStep(tx *sql.Tx, r Ref, role, stamp string) error {
	_, e := tx.Exec(`INSERT INTO steps(project,run,id,role,status,started,owner) VALUES(?,?,?,?,'running',?,?)`, r.Project, r.Run, r.Step, role, stamp, os.Getpid())
	if e != nil {
		return e
	}
	return appendEvent(tx, r.event(role+".started", stamp, nil))
}

func (r Ref) event(kind, stamp string, ms *int64) contracts.Event {
	return contracts.Event{SchemaVersion: 1, ID: rand.Text(), ProjectID: r.Project, TaskID: r.Task, RunID: r.Run, StepID: &r.Step, Kind: kind, OccurredAt: stamp, DurationMs: ms}
}

func appendEvent(tx *sql.Tx, v contracts.Event) error {
	res, e := tx.Exec(`INSERT INTO events(project,task,run,step,id,kind,occurred,duration)
VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(project,id) DO NOTHING`, v.ProjectID, v.TaskID, v.RunID, v.StepID, v.ID, v.Kind, v.OccurredAt, v.DurationMs)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil || n == 1 {
		return e
	}
	var same bool
	e = tx.QueryRow(`SELECT task=? AND run=? AND step=? AND kind=? AND occurred=? AND duration IS ? FROM events WHERE project=? AND id=?`, v.TaskID, v.RunID, v.StepID, v.Kind, v.OccurredAt, v.DurationMs, v.ProjectID, v.ID).Scan(&same)
	if e != nil {
		return e
	}
	if !same {
		return Conflict
	}
	return nil
}

func Finish(ctx context.Context, db *sql.DB, r Ref, o Outcome) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = finish(tx, r, o); e != nil {
		return e
	}
	return tx.Commit()
}

func finish(tx *sql.Tx, r Ref, o Outcome) error {
	switch o.Status {
	case "completed", "failed", "start_failed", "timed_out", "cancelled", "interrupted", "incomplete":
	default:
		return Conflict
	}
	stamp := Now()
	var role string
	e := tx.QueryRow(`UPDATE steps SET status=?,ended=?,duration=?,exit_code=?,digest=nullif(?,'')
 WHERE project=? AND run=? AND id=? AND status='running' RETURNING role`, o.Status, stamp, o.Duration, o.Exit, o.Digest, r.Project, r.Run, r.Step).Scan(&role)
	if e != nil {
		return e
	}
	return appendEvent(tx, r.event(role+"."+o.Status, stamp, o.Duration))
}
