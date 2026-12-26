package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"time"

	"github.com/stubbies/menger/internal/report"
)

// ExperimentGrant is issued by the trusted local controller for exactly one
// study. PlanSHA256 binds the original proposal bytes, including estimates.
type ExperimentGrant struct {
	Project, Study, Baseline, Kind string
	From, Until, PlanSHA256        string
	Candidate                      Pin
	Allocation                     Allocation
}

// RunExperiment accepts only a fresh paired session. The reservation and
// evidence check commit before even the runtime availability probe.
func RunExperiment(ctx context.Context, db *sql.DB, w Worker, g ExperimentGrant, plan []byte) error {
	switch g.Kind {
	case "deterministic", "prompt", "tool", "model":
	default:
		return ErrInvalid
	}
	runner, ok := w.Runner.(isolated)
	if !ok || len(plan) > 65536 || digest(plan) != g.PlanSHA256 {
		return ErrInvalid
	}
	s, err := OpenSession(ctx, db, g.Project, g.Study)
	if err != nil {
		return err
	}
	b, err := LoadBaseline(ctx, db, g.Project, g.Baseline)
	if err != nil {
		return err
	}
	h := s.j.Study
	if s.j.Schedule.Split != "development" || h.Candidate != g.Candidate || h.Candidate.SHA256 == h.Reference.SHA256 ||
		!validRules(s.j) || len(b.Drift(s)) != 0 || w.Data.pin != h.Dataset || w.Data.split != s.j.Schedule.Split ||
		(s.j.Policy.Assertion != "command" && w.Answers.pin != h.Dataset) || !runner.approved(h) {
		return ErrInvalid
	}
	if err = admit(ctx, s, g, plan); err != nil {
		return err
	}
	launch, cancel := context.WithTimeout(ctx, time.Duration(g.Allocation.WallMS)*time.Millisecond)
	defer cancel()
	if err = launch.Err(); err != nil {
		return err
	}
	if !runner.ready(launch, h, s.j.Policy) {
		if launch.Err() != nil {
			return launch.Err()
		}
		return ErrInvalid
	}
	return b.Run(launch, w, s)
}

func admit(ctx context.Context, s *Session, g ExperimentGrant, plan []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := report.Proposals(ctx, tx, g.Project, g.From, g.Until, bytes.NewReader(plan))
	if err != nil {
		return err
	}
	if r.Status != "ranked" || r.Basis != g.Allocation.Ceiling.Basis {
		return ErrInvalid
	}
	for _, d := range r.Drafts {
		if d.Alternative.Variant != g.Candidate.SHA256 {
			continue
		}
		if err = g.Allocation.reserve(ctx, tx, s, g, d.Alternative.Overhead); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		s.rev++
		return nil
	}
	return ErrInvalid
}
