package benchmark

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
)

// Baseline names point to an immutable published study, never a mutable
// "latest" alias. A successor has a new name and retains its predecessor.
type Baseline struct {
	Name, Previous, Fingerprint string
	source                      journal
}

func (b Baseline) Control() Pin { return b.source.Study.Reference }

func workload(j journal) string {
	// Candidate and study ID vary between comparisons. The full definition
	// digest includes the candidate, so compare the paired workload separately.
	return digest(encoded(struct {
		Version            int
		Dataset, Reference Pin
		Evaluators         []Pin
		Policy             Policy
		Schedule           Schedule
		Metrics            []string
		Margins            Margins
		Limits             Limits
		Slots              []Slot
	}{j.Version, j.Study.Dataset, j.Study.Reference, j.Study.Evaluators, j.Policy, j.Schedule, j.Metrics, j.Margins, j.Limits, j.Slots}))
}

// Drift returns field names only. The caller must pass the fresh session
// through this check before using its paired measurements.
func (b Baseline) Drift(s *Session) []string {
	a, c := b.source, s.j
	var reasons []string
	check := func(same bool, field string) {
		if !same {
			reasons = append(reasons, field)
		}
	}
	check(a.Study.Project == c.Study.Project, "project")
	check(a.Study.Reference == c.Study.Reference, "reference")
	check(a.Study.Dataset == c.Study.Dataset, "dataset")
	check(a.Policy.Configuration == c.Policy.Configuration, "configuration")
	check(a.Policy.Environment == c.Policy.Environment, "environment")
	check(a.Policy.Pricing == c.Policy.Pricing && reflect.DeepEqual(a.Policy.ExecutionPrice, c.Policy.ExecutionPrice) && reflect.DeepEqual(a.Policy.CheckPrice, c.Policy.CheckPrice), "pricing")
	check(a.Policy.Cache == c.Policy.Cache, "cache")
	check(slices.Equal(a.Study.Evaluators, c.Study.Evaluators) && a.Policy.Assertion == c.Policy.Assertion && a.Policy.Verification == c.Policy.Verification, "evaluator")
	check(slices.Equal(a.Metrics, c.Metrics) && a.Margins == c.Margins, "metrics")
	check(a.Schedule == c.Schedule && a.Limits == c.Limits && slices.Equal(a.Slots, c.Slots), "workload")
	check(slices.Equal(a.Rules, c.Rules) && reflect.DeepEqual(a.Strata, c.Strata), "analysis_policy")
	if len(reasons) == 0 && workload(c) != b.Fingerprint {
		return []string{"fingerprint"}
	}
	return reasons
}

func PinBaseline(ctx context.Context, s *Session, name, previous string) error {
	if !s.sealed || !studyID.MatchString(name) || name == previous || s.j.Pending != "" {
		return ErrInvalid
	}
	j := s.j
	if slices.Contains(j.Metrics, "cost") && (j.Policy.ExecutionPrice == nil || j.Policy.CheckPrice == nil) {
		return ErrInvalid
	}
	if !paired(j) || len(j.Study.Trials) != len(j.Slots) {
		return ErrInvalid
	}
	for _, t := range j.Study.Trials {
		if t.Arm != "reference" {
			continue
		}
		for _, a := range t.Attempts {
			if a.Status != "completed" || len(a.Checks) != 1 || a.Checks[0].DurationNS == nil || a.Measurements.ExecutionNS == nil || a.Measurements.EndToEndNS == nil {
				return ErrInvalid
			}
			if v := a.Checks[0].Verdict; v != "pass" && v != "fail" {
				return ErrInvalid
			}
		}
	}
	_, e := s.db.ExecContext(ctx, `INSERT INTO benchmark_baselines VALUES(?,?,?,?,?,NULLIF(?,''))`,
		j.Study.Project, name, j.Study.ID, workload(j), digest(encoded(j.Study)), previous)
	return e
}

func LoadBaseline(ctx context.Context, db *sql.DB, project, name string) (Baseline, error) {
	var id, fp, hash, prev string
	e := db.QueryRowContext(ctx, "SELECT study,fingerprint,evidence_digest,COALESCE(previous,'') FROM benchmark_baselines WHERE project=? AND name=?", project, name).Scan(&id, &fp, &hash, &prev)
	if e != nil {
		return Baseline{}, e
	}
	s, e := OpenSession(ctx, db, project, id)
	if e != nil {
		return Baseline{}, e
	}
	study, e := LoadStudy(ctx, db, project, id)
	if e != nil || !s.sealed || hash != digest(encoded(study)) || hash != digest(encoded(s.j.Study)) || workload(s.j) != fp {
		return Baseline{}, ErrInvalid
	}
	return Baseline{name, prev, fp, s.j}, nil
}

// Run checks compatibility before any fresh control or candidate can launch.
func (b Baseline) Run(ctx context.Context, w Worker, s *Session) error {
	if b.source.Study.ID == s.j.Study.ID || len(b.Drift(s)) != 0 {
		return ErrInvalid
	}
	return w.Run(ctx, s)
}

func (b Baseline) Compare(s *Session) (Comparison, error) {
	if b.source.Study.ID == s.j.Study.ID || len(b.Drift(s)) != 0 {
		return Comparison{}, ErrInvalid
	}
	return Summarize(s)
}
