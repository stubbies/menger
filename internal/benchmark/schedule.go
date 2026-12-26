package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"time"
)

var currency = regexp.MustCompile(`^[A-Z]{3}$`)

// Policy freezes the controller's approved execution context and flat prices
// per invocation. Missing prices remain unknown, including on partial retries.
type Policy struct {
	Configuration, Environment, Pricing Pin
	Cache                               string
	Assertion                           Assertion
	Verification                        Limits
	ExecutionPrice, CheckPrice          *Charge
}

type Slot struct {
	ID, Arm, Case string
	Repetition    int
	Warmup        bool
}

type Receipt struct {
	Reason                  string
	Execution, Verification *Charge
}

type journal struct {
	Version  int
	Strata   map[string]string `json:",omitempty"`
	Rules    []Rule            `json:",omitempty"`
	Policy   Policy
	Schedule Schedule
	Metrics  []string
	Margins  Margins
	Limits   Limits
	Slots    []Slot
	Study    Study
	Pending  string
	Receipts map[string]Receipt
}

type Runner interface {
	approved(Study) bool
	Execute(context.Context, Pin, []byte, Limits) Process
	Verify(context.Context, Pin, Artifact, []byte, Limits) Verdict
}

// Session is a single-writer handle. A stale copy loses the revision check
// before it can launch work. Reload after any storage or concurrency error.
type Session struct {
	db               *sql.DB
	rev              int
	j                journal
	sealed           bool
	retained         map[string][]byte
	expires          *int64
	retainedBytes    int
	experimentLocked bool
}

func (s *Session) Slots() []Slot { return slices.Clone(s.j.Slots) }

// Receipt returns a detached copy of the charge split and safe outcome reason.
func (s *Session) Receipt(id string) (Receipt, bool) {
	r, ok := s.j.Receipts[id]
	if r.Execution != nil {
		c := *r.Execution
		r.Execution = &c
	}
	if r.Verification != nil {
		c := *r.Verification
		r.Verification = &c
	}
	return r, ok
}

func slots(d Definition, ds Dataset) ([]Slot, error) {
	plan, e := d.Plan(int64(len(ds.order)))
	// Bound the entire v1 evidence snapshot including explicit retries.
	if e != nil || d.Limits.MaxTrials > 256 || d.Dataset != ds.pin || d.Schedule.Split != ds.split {
		return nil, ErrInvalid
	}
	ids := ds.IDs()
	rng := rand.New(rand.NewPCG(uint64(d.Schedule.Seed), 1))
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	out := make([]Slot, 0, plan.Total)
	for _, warm := range []bool{true, false} {
		n := d.Schedule.Repetitions
		if warm {
			n = d.Schedule.Warmups
		}
		for i, id := range ids {
			for rep := 1; rep <= int(n); rep++ {
				arms := [2]string{"reference", "candidate"}
				if (int64(i+rep-1)+d.Schedule.Seed)&1 == 1 {
					arms[0], arms[1] = arms[1], arms[0]
				}
				for _, arm := range arms {
					out = append(out, Slot{fmt.Sprintf("slot-%d", len(out)+1), arm, id, rep, warm})
				}
			}
		}
	}
	return out, nil
}

func NewSession(ctx context.Context, db *sql.DB, project, id string, raw []byte, ds Dataset, p Policy) (*Session, error) {
	d, e := ReadDefinition(bytes.NewReader(raw))
	if e != nil || d.Project != project || len(d.Evaluators) != 1 || p.Cache != "cold" {
		return nil, ErrInvalid
	}
	switch p.Assertion {
	case Bytes, JSON, Schema:
	case "command":
		if p.Verification.TimeoutMS < 1 || p.Verification.TimeoutMS > 86400000 || p.Verification.OutputBytes < 1 || p.Verification.OutputBytes > 16<<20 {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	order, e := slots(d, ds)
	if e != nil {
		return nil, e
	}
	header := Study{SchemaVersion: 1, ID: id, Project: project, Benchmark: Pin{d.ID, d.Version, digest(raw)}, Dataset: d.Dataset, Reference: d.Reference, Candidate: d.Candidate, Evaluators: d.Evaluators, Configuration: p.Configuration, Environment: p.Environment, Pricing: p.Pricing}
	// Validate controller-supplied pins against the publication schema.
	schema, err := evidenceSchema()
	if err != nil {
		return nil, err
	}
	for _, pin := range []Pin{p.Configuration, p.Environment, p.Pricing} {
		doc, ok := value(encoded(pin))
		if !ok || schema.Properties["environment"].Validate(doc) != nil {
			return nil, ErrInvalid
		}
	}
	for _, price := range []*Charge{p.ExecutionPrice, p.CheckPrice} {
		if price == nil {
			continue
		}
		if price.Micros < 0 || price.Micros > math.MaxInt64/512 || !currency.MatchString(price.Currency) {
			return nil, ErrInvalid
		}
		switch price.Category {
		case "actual", "estimated", "allocated", "hypothetical":
		default:
			return nil, ErrInvalid
		}
	}
	rules, err := guardrails(d.RequiredMetrics, d.Margins)
	if err != nil {
		return nil, err
	}
	for _, id := range ds.order {
		if ds.strata[id] == "" {
			return nil, ErrInvalid
		}
	}
	j := journal{Version: 1, Strata: ds.strata, Rules: rules, Policy: p, Schedule: d.Schedule, Metrics: d.RequiredMetrics, Margins: d.Margins, Limits: d.Limits, Slots: order, Study: header, Receipts: map[string]Receipt{}}
	if e = begin(ctx, db, project, id, raw, encoded(j)); e != nil {
		return nil, e
	}
	return OpenSession(ctx, db, project, id)
}

// encoded is used only for the closed set of JSON-safe record structs here.
func encoded(v any) []byte {
	data, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return data
}

func OpenSession(ctx context.Context, db *sql.DB, project, id string) (*Session, error) {
	s := &Session{db: db}
	var raw []byte
	e := db.QueryRowContext(ctx, `SELECT revision,document,evidence IS NOT NULL,
 EXISTS(SELECT 1 FROM experiment_reservations r WHERE r.project=benchmark_schedules.project AND r.study=benchmark_schedules.study)
 FROM benchmark_schedules
 JOIN benchmark_studies USING(project,study) WHERE project=? AND study=?`, project, id).Scan(&s.rev, &raw, &s.sealed, &s.experimentLocked)
	if e != nil {
		return nil, e
	}
	if len(raw) > maxDocument || !strict(raw) || json.Unmarshal(raw, &s.j) != nil || s.j.Receipts == nil || !paired(s.j) || s.j.Version != 1 || s.j.Study.Project != project || s.j.Study.ID != id {
		return nil, ErrInvalid
	}
	return s, nil
}

func (s *Session) save(ctx context.Context) error {
	res, e := s.db.ExecContext(ctx, `UPDATE benchmark_schedules SET document=?,revision=revision+1
 WHERE project=? AND study=? AND revision=?`, encoded(s.j), s.j.Study.Project, s.j.Study.ID, s.rev)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrInvalid
	}
	s.rev++
	return nil
}

// Recover must be called only after the previous worker has stopped.
// In-flight records already carry the conservative interrupted status.
func (s *Session) Recover(ctx context.Context) error {
	if s.j.Pending == "" || s.sealed {
		return ErrInvalid
	}
	r := s.j.Receipts[s.j.Pending]
	r.Reason = "interrupted"
	s.j.Receipts[s.j.Pending] = r
	s.j.Pending = ""
	return s.save(ctx)
}

func (s *Session) Seal(ctx context.Context) error {
	if s.sealed || s.j.Pending != "" {
		return ErrInvalid
	}
	study := s.j.Study
	if e := publish(ctx, s.db, study.Project, study.ID, encoded(study), s.retained, s.rev, s.expires); e != nil {
		return e
	}
	s.sealed = true
	s.retained = nil
	return nil
}

type Worker struct {
	Runner  Runner
	Now     func() time.Time
	Data    Dataset
	Answers Answers
}

func (w Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Run visits unstarted slots once. It never replays an interrupted launch.
func (w Worker) Run(ctx context.Context, s *Session) error {
	if s.sealed || s.j.Pending != "" {
		return ErrInvalid
	}
	for i := len(s.j.Study.Trials); i < len(s.j.Slots); i++ {
		if e := w.attempt(ctx, s, i); e != nil {
			return e
		}
	}
	return ctx.Err()
}

// Retry is explicit and consumes one unit of the same frozen work budget.
func (w Worker) Retry(ctx context.Context, s *Session, id string) error {
	for i, t := range s.j.Study.Trials {
		if t.ID == id && !verified(t.Attempts[len(t.Attempts)-1]) {
			return w.attempt(ctx, s, i)
		}
	}
	return ErrInvalid
}

func (w Worker) attempt(ctx context.Context, s *Session, i int) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	j := &s.j
	h := &j.Study
	if s.experimentLocked || !validRules(*j) || s.sealed || j.Pending != "" || w.Runner == nil || !w.Runner.approved(*h) || w.Data.pin != h.Dataset || w.Data.split != j.Schedule.Split || len(j.Receipts) >= int(j.Limits.MaxTrials) {
		return ErrInvalid
	}
	slot := j.Slots[i]
	input, e := w.Data.Input(slot.Case)
	if e != nil {
		return e
	}
	var answer []byte
	if j.Policy.Assertion != "command" {
		if w.Answers.pin != h.Dataset {
			return ErrInvalid
		}
		answer, e = w.Answers.Expected(slot.Case)
		if e != nil {
			return e
		}
	}
	pin := h.Candidate
	if slot.Arm == "reference" {
		pin = h.Reference
	}
	if i == len(h.Trials) {
		h.Trials = append(h.Trials, Trial{ID: slot.ID, Arm: slot.Arm, Case: slot.Case, Repetition: slot.Repetition, Warmup: slot.Warmup})
	}
	t := &h.Trials[i]
	start := w.now()
	stamp := start.UTC().Format(time.RFC3339Nano)
	id := fmt.Sprintf("attempt-%d", len(j.Receipts)+1)
	t.Attempts = append(t.Attempts, Attempt{ID: id, Started: stamp, Ended: stamp, Status: "interrupted", Checks: []Check{}})
	a := &t.Attempts[len(t.Attempts)-1]
	j.Pending = id
	j.Receipts[id] = Receipt{Reason: "interrupted"}
	if e = s.save(ctx); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	before := w.now()
	result := w.Runner.Execute(ctx, pin, input, j.Limits)
	elapsed := w.now().Sub(before).Nanoseconds()
	a.Measurements.ExecutionNS = &elapsed
	receipt := Receipt{Execution: j.Policy.ExecutionPrice, Reason: result.Status}
	a.Status = result.Status
	switch a.Status {
	case "completed", "failed", "timed_out", "cancelled", "start_failed":
	case "output_limit", "cleanup_failed", "isolation_violation":
		a.Status = "failed"
	default:
		a.Status = "failed"
		receipt.Reason = "invalid_status"
	}
	if a.Status == "completed" && int64(len(result.Output)) > j.Limits.OutputBytes {
		a.Status = "failed"
		receipt.Reason = "output_limit"
	}
	// A cancellation cannot prevent recording a terminal outcome.
	persist := context.WithoutCancel(ctx)
	if a.Status == "completed" {
		artifact := Artifact{id, digest(result.Output), int64(len(result.Output))}
		a.Artifact = &artifact
		if s.retained != nil && time.Now().Unix() < *s.expires && s.retainedBytes+len(result.Output) <= maxDataset {
			data := make([]byte, len(result.Output))
			copy(data, result.Output)
			s.retained[id] = data
			s.retainedBytes += len(data)
		}
		// A crash during verification preserves the execution cost and identity.
		a.Status = "interrupted"
		a.Measurements.Charges = charges(receipt)
		receipt.Reason = "verifying"
		j.Receipts[id] = receipt
		if e = s.save(persist); e != nil {
			return e
		}
		evaluator := h.Evaluators[0]
		checkStart := w.now()
		var v Verdict
		if ctx.Err() != nil {
			v = Verdict{"error", "cancelled"}
		} else {
			if j.Policy.Assertion == "command" {
				v = w.Runner.Verify(ctx, evaluator, artifact, result.Output, j.Policy.Verification)
			} else {
				v = Evaluate(j.Policy.Assertion, artifact, result.Output, answer, digest(answer), j.Limits.OutputBytes)
			}
			receipt.Verification = j.Policy.CheckPrice
		}
		duration := w.now().Sub(checkStart).Nanoseconds()
		a.Status = "completed"
		if (ctx.Err() != nil || v.Reason == "cancelled") && v.Reason != "cleanup_failed" {
			a.Status = "cancelled"
			v = Verdict{"error", "cancelled"}
		}
		receipt.Reason = v.Reason
		a.Checks = []Check{{Evaluator: evaluator, Verdict: v.Status, ArtifactSHA256: artifact.SHA256, DurationNS: &duration}}
	}
	end := w.now()
	a.Ended = end.UTC().Format(time.RFC3339Nano)
	total := end.Sub(start).Nanoseconds()
	a.Measurements.EndToEndNS = &total
	a.Measurements.Charges = charges(receipt)
	j.Receipts[id] = receipt
	j.Pending = ""
	if e = s.save(persist); e != nil {
		return e
	}
	if receipt.Reason == "cancelled" {
		return context.Canceled
	}
	if receipt.Reason == "cleanup_failed" || receipt.Reason == "isolation_violation" {
		return ErrInvalid
	}
	return ctx.Err()
}

func charges(r Receipt) []Charge {
	var out []Charge
	if r.Execution != nil {
		out = append(out, *r.Execution)
	}
	if c := r.Verification; c != nil {
		if len(out) > 0 && out[0].Category == c.Category && out[0].Currency == c.Currency {
			out[0].Micros += c.Micros
		} else {
			out = append(out, *c)
		}
	}
	return out
}
