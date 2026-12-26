package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"time"
)

// RetainUntil is an explicit, in-memory opt-in for the current worker.
// A restarted session never implicitly re-enables it.
func (s *Session) RetainUntil(expiry time.Time) error {
	sec := expiry.Unix()
	if s.sealed || s.rev != 0 || s.retained != nil || sec <= time.Now().Unix() || s.j.Schedule.Split != "development" {
		return ErrInvalid
	}
	s.retained = map[string][]byte{}
	s.expires = &sec
	return nil
}

type ReplayRequest struct {
	Mode, NewID, Attempt string
	// Grants are issued by the controller for a specific source and operation.
	Grant    *ReplayGrant
	Worker   Worker
	Baseline *Baseline
}

type ReplayGrant struct {
	Project, Study, Mode, Attempt, NewID string
	Until                                time.Time
	ExternalEffects                      bool
}

type ReplayResult struct {
	Report Report
	Check  Verdict
}

type isolated interface {
	Runner
	ready(context.Context, Study, Policy) bool
}

func (p DockerProfile) ready(ctx context.Context, h Study, policy Policy) bool {
	if !p.approved(h) || !p.available(ctx) {
		return false
	}
	if policy.Assertion == "command" {
		v := h.Evaluators[0]
		code := p.Verifiers[v]
		return len(code) > 0 && len(code) <= maxRecord && digest(code) == v.SHA256
	}
	return true
}

func Replay(ctx context.Context, db *sql.DB, project, id string, q ReplayRequest) (ReplayResult, error) {
	var out ReplayResult
	s, e := OpenSession(ctx, db, project, id)
	if e != nil {
		return out, e
	}
	if !s.sealed || !validRules(s.j) {
		return out, ErrInvalid
	}
	h, e := LoadStudy(ctx, db, project, id)
	if e != nil || !bytes.Equal(encoded(h), encoded(s.j.Study)) {
		return out, ErrInvalid
	}
	if q.Mode == "" || q.Mode == "analysis" {
		out.Report, e = analyze(ctx, s, q.Baseline)
		return out, e
	}
	// Experiment grants never authorize another execution. A fresh study
	// must go through admission even when the previous evidence is sealed.
	if s.experimentLocked {
		return out, ErrInvalid
	}
	g := q.Grant
	if g == nil || g.ExternalEffects || g.Project != project || g.Study != id || g.Mode != q.Mode || g.Attempt != q.Attempt || g.NewID != q.NewID || !studyID.MatchString(q.NewID) || !time.Now().Before(g.Until) || s.j.Schedule.Split != "development" {
		return out, ErrInvalid
	}
	switch q.Mode {
	case "recheck":
		out.Check, e = s.recheck(ctx, q)
		return out, e
	case "rerun":
		if q.Attempt != "" || id == q.NewID {
			return out, ErrInvalid
		}
		w := q.Worker
		runner, ok := w.Runner.(isolated)
		if !ok || w.Data.pin != h.Dataset || w.Data.split != s.j.Schedule.Split {
			return out, ErrInvalid
		}
		var raw []byte
		e = db.QueryRowContext(ctx, "SELECT document FROM benchmark_definitions WHERE project=? AND digest=?", project, h.Benchmark.SHA256).Scan(&raw)
		if e != nil || digest(raw) != h.Benchmark.SHA256 {
			return out, ErrInvalid
		}
		d, e := ReadDefinition(bytes.NewReader(raw))
		if e != nil {
			return out, e
		}
		order, e := slots(d, w.Data)
		if e != nil || !bytes.Equal(encoded(order), encoded(s.j.Slots)) {
			return out, ErrInvalid
		}
		for _, key := range w.Data.order {
			if _, e = w.Data.Input(key); e != nil {
				return out, ErrInvalid
			}
			if s.j.Policy.Assertion != "command" {
				if w.Answers.pin != h.Dataset {
					return out, ErrInvalid
				}
				if _, e = w.Answers.Expected(key); e != nil {
					return out, ErrInvalid
				}
			}
		}
		launch, cancel := context.WithDeadline(ctx, g.Until)
		defer cancel()
		if !runner.ready(launch, h, s.j.Policy) {
			return out, ErrInvalid
		}
		fresh, e := NewSession(launch, db, project, q.NewID, raw, w.Data, s.j.Policy)
		if e != nil {
			return out, e
		}
		if e = w.Run(launch, fresh); e != nil {
			return out, e
		}
		if e = fresh.Seal(ctx); e != nil {
			return out, e
		}
		out.Report, e = analyze(ctx, fresh, nil)
		return out, e
	default:
		return out, ErrInvalid
	}
}

// Only offline assertions may be rechecked. This path never resolves a child.
func (s *Session) recheck(ctx context.Context, q ReplayRequest) (Verdict, error) {
	h := s.j.Study
	if s.j.Policy.Assertion == "command" || q.Worker.Answers.pin != h.Dataset {
		return Verdict{}, ErrInvalid
	}
	for _, t := range h.Trials {
		for _, a := range t.Attempts {
			if a.ID != q.Attempt || a.Artifact == nil || a.Status != "completed" {
				continue
			}
			answer, e := q.Worker.Answers.Expected(t.Case)
			if e != nil {
				return Verdict{}, e
			}
			tx, e := s.db.BeginTx(ctx, nil)
			if e != nil {
				return Verdict{}, e
			}
			defer tx.Rollback()
			var data []byte
			var expires int64
			e = tx.QueryRowContext(ctx, `SELECT content,expires_at FROM benchmark_artifacts
 WHERE project=? AND study=? AND attempt=? AND expires_at>?`, h.Project, h.ID, a.ID, time.Now().Unix()).Scan(&data, &expires)
			if e != nil || digest(data) != a.Artifact.SHA256 || int64(len(data)) != a.Artifact.Size {
				return Verdict{}, ErrInvalid
			}
			v := Evaluate(s.j.Policy.Assertion, *a.Artifact, data, answer, digest(answer), s.j.Limits.OutputBytes)
			now := time.Now()
			if now.Unix() >= expires || !now.Before(q.Grant.Until) {
				return Verdict{}, ErrInvalid
			}
			_, e = tx.ExecContext(ctx, "INSERT INTO benchmark_rechecks VALUES(?,?,?,?,?,?,?,?)", h.Project, h.ID, a.ID, q.NewID, encoded(h.Evaluators[0]), v.Status, v.Reason, now.Unix())
			if e != nil {
				return Verdict{}, e
			}
			return v, tx.Commit()
		}
	}
	return Verdict{}, ErrInvalid
}
