package benchmark

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

// SelectionPolicy comes from the trusted controller, never the candidate.
// Authority and Workload are digests of the reviewer identity and task policy.
type SelectionPolicy struct {
	Enabled             bool
	Control             Pin
	Authority, Workload string
	Tasks               int
	MaxLossMicros       int64
}

type Review struct {
	Version                                       int
	Grant                                         ExperimentGrant
	Policy                                        SelectionPolicy
	Control                                       Pin
	ReferenceEvidence                             string
	Evidence, UsageBaseline, WorkloadFingerprint  string
	Baseline                                      Cohort
	PredictedLow, PredictedHigh, ExperimentMicros int64
	Previous                                      int64
}

type selectionEvent struct {
	Review   Review
	Reviewer string
	Expires  int64
	After    int64
}

type selectionReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var identityDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func (r Review) ID() string { return digest(encoded(r)) }

func latest(ctx context.Context, db selectionReader, p string) (selectionEvent, string, int64, error) {
	var event selectionEvent
	var id, kind string
	var seq int64
	var raw []byte
	err := db.QueryRowContext(ctx, "SELECT seq,review,kind,document FROM selection_history WHERE project=? ORDER BY seq DESC LIMIT 1", p).Scan(&seq, &id, &kind, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return event, "", 0, nil
	}
	if err != nil {
		return event, "", 0, err
	}
	if json.Unmarshal(raw, &event) != nil || event.Review.Version != 1 || event.Review.Grant.Project != p || event.Review.ID() != id {
		return selectionEvent{}, "", 0, ErrInvalid
	}
	return event, kind, seq, nil
}

func (e selectionEvent) record(ctx context.Context, tx *sql.Tx, kind string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO selection_history(project,review,kind,recorded,document) VALUES(?,?,?,?,?)", e.Review.Grant.Project, e.Review.ID(), kind, ledger.Now(), encoded(e))
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Check both immutable benchmark snapshots, supersession and the original
// proposal cohort under the writer lock immediately before activation.
func (r Review) current(ctx context.Context, tx *sql.Tx) error {
	g := r.Grant
	var raw []byte
	var ok bool
	var historical []byte
	err := tx.QueryRowContext(ctx, `SELECT s.evidence,h.evidence,b.evidence_digest=? AND b.fingerprint=? AND NOT EXISTS
 (SELECT 1 FROM benchmark_baselines n WHERE n.project=b.project AND n.previous=b.name)
 FROM benchmark_studies s JOIN benchmark_baselines b ON b.project=s.project
 JOIN benchmark_studies h ON h.project=b.project AND h.study=b.study
 WHERE s.project=? AND s.study=? AND b.name=?`, r.ReferenceEvidence, r.WorkloadFingerprint, g.Project, g.Study, g.Baseline).Scan(&raw, &historical, &ok)
	if err != nil {
		return err
	}
	if !ok || digest(historical) != r.ReferenceEvidence || digest(raw) != r.Evidence {
		return ErrInvalid
	}
	snapshot, err := report.Proposals(ctx, tx, g.Project, g.From, g.Until, nil)
	if err != nil {
		return err
	}
	if snapshot.Baseline != r.UsageBaseline {
		return ErrInvalid
	}
	return nil
}

// ProposeSelection admits only an improved, sealed experiment. Store a
// frozen summary and exact hashes, never the submitted plan or task inputs.
func ProposeSelection(ctx context.Context, db *sql.DB, p, study string, plan []byte, policy SelectionPolicy) (Review, error) {
	if !policy.Enabled || !identityDigest.MatchString(policy.Authority) || !identityDigest.MatchString(policy.Workload) || policy.Tasks < 2 || policy.Tasks > 10000 || policy.MaxLossMicros < 0 || len(plan) > 65536 {
		return Review{}, ErrInvalid
	}
	result, err := EvaluateExperiment(ctx, db, p, study)
	if err != nil {
		return Review{}, err
	}
	if result.Decision != "improved" {
		return Review{}, ErrInvalid
	}
	s, err := OpenSession(ctx, db, p, study)
	if err != nil {
		return Review{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback()
	_, kind, seq, err := latest(ctx, tx, p)
	if err != nil {
		return Review{}, err
	}
	if kind == "activated" || policy.Control != s.j.Study.Reference {
		return Review{}, ErrInvalid
	}
	var raw []byte
	if err = tx.QueryRowContext(ctx, "SELECT approval FROM experiment_reservations WHERE project=? AND study=?", p, study).Scan(&raw); err != nil {
		return Review{}, err
	}
	var g ExperimentGrant
	if json.Unmarshal(raw, &g) != nil || g.Project != p || g.Study != study || g.PlanSHA256 != digest(plan) || g.Candidate != s.j.Study.Candidate {
		return Review{}, ErrInvalid
	}
	proposal, err := report.Proposals(ctx, tx, p, g.From, g.Until, bytes.NewReader(plan))
	if err != nil {
		return Review{}, err
	}
	if proposal.Status != "ranked" || proposal.Usage.Tasks != policy.Tasks {
		return Review{}, ErrInvalid
	}
	r := Review{Version: 1, Grant: g, Policy: policy, Previous: seq, Control: s.j.Study.Reference, Evidence: digest(encoded(s.j.Study)), UsageBaseline: proposal.Baseline, WorkloadFingerprint: workload(s.j)}
	if err = tx.QueryRowContext(ctx, "SELECT evidence_digest FROM benchmark_baselines WHERE project=? AND name=?", p, g.Baseline).Scan(&r.ReferenceEvidence); err != nil {
		return Review{}, err
	}
	if err = r.current(ctx, tx); err != nil {
		return Review{}, err
	}
	r.Baseline, err = measureCohort(ctx, tx, r, 0, true)
	if err != nil {
		return Review{}, err
	}
	if !r.Baseline.complete(policy.Tasks) {
		return Review{}, ErrInvalid
	}
	r.ExperimentMicros = result.OverheadMicros
	for _, receipt := range s.j.Receipts {
		for _, price := range []*Charge{receipt.Execution, receipt.Verification} {
			if price == nil || price.Micros < 0 || price.Micros > result.Reserved.Micros-r.ExperimentMicros {
				return Review{}, ErrInvalid
			}
			r.ExperimentMicros += price.Micros
		}
	}
	for _, d := range proposal.Drafts {
		if d.Alternative.Variant == g.Candidate.SHA256 {
			r.PredictedLow, r.PredictedHigh = *d.NetLow, *d.NetHigh
			if err = (selectionEvent{Review: r}).record(ctx, tx, "proposed"); err != nil {
				return Review{}, err
			}
			return r, nil
		}
	}
	return Review{}, ErrInvalid
}

// DecideSelection records the authenticated operator's explicit decision.
// The caller authenticates the human and passes the reviewed digest back.
func DecideSelection(ctx context.Context, db *sql.DB, p, id, reviewer string, approve bool, until time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, kind, _, err := latest(ctx, tx, p)
	if err != nil {
		return err
	}
	if kind != "proposed" || e.Review.ID() != id || reviewer != e.Review.Policy.Authority {
		return ErrInvalid
	}
	e.Reviewer = reviewer
	if !approve {
		return e.record(ctx, tx, "denied")
	}
	e.Expires = until.Unix()
	if e.Expires <= time.Now().Unix() {
		return ErrInvalid
	}
	return e.record(ctx, tx, "approved")
}

func ActivateSelection(ctx context.Context, db *sql.DB, p, id string, policy SelectionPolicy) error {
	return activateSelection(ctx, db, p, id, policy, time.Now)
}

func activateSelection(ctx context.Context, db *sql.DB, p, id string, policy SelectionPolicy, now func() time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, kind, _, err := latest(ctx, tx, p)
	if err != nil {
		return err
	}
	if kind != "approved" || e.Review.ID() != id || !policy.Enabled || policy != e.Review.Policy || e.Reviewer != policy.Authority {
		return ErrInvalid
	}
	if err = e.Review.current(ctx, tx); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM runs WHERE project=?", p).Scan(&e.After); err != nil {
		return err
	}
	if now().Unix() >= e.Expires {
		return ErrInvalid
	}
	return e.record(ctx, tx, "activated")
}

// CurrentReview lets a controller recover the local review ID after a restart.
func CurrentReview(ctx context.Context, db *sql.DB, p string) (Review, string, error) {
	e, kind, _, err := latest(ctx, db, p)
	return e.Review, kind, err
}

// Selected returns the caller's known-good control on any mismatch. The
// active flag is true only for the exact policy and reference reviewed.
func Selected(ctx context.Context, db *sql.DB, p string, control Pin, policy SelectionPolicy) (Pin, bool, error) {
	if !policy.Enabled {
		return control, false, nil
	}
	e, kind, _, err := latest(ctx, db, p)
	if err != nil || kind != "activated" {
		return control, false, err
	}
	if e.Review.Control != control || e.Review.Policy != policy {
		return control, false, ErrInvalid
	}
	return e.Review.Grant.Candidate, true, nil
}

func RollbackSelection(ctx context.Context, db *sql.DB, p, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, kind, _, err := latest(ctx, tx, p)
	if err != nil {
		return err
	}
	if kind != "activated" || e.Review.ID() != id {
		return ErrInvalid
	}
	return e.record(ctx, tx, "rolled_back")
}
