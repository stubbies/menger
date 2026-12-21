package benchmark

import (
	"io"
	"time"
)

// Study is the project boundary. Nested records inherit that scope and cannot
// supply external project, study or run references.
type Study struct {
	SchemaVersion int     `json:"schema_version"`
	Project       string  `json:"project_id"`
	ID            string  `json:"study_id"`
	Benchmark     Pin     `json:"benchmark"`
	Dataset       Pin     `json:"dataset"`
	Reference     Pin     `json:"reference"`
	Candidate     Pin     `json:"candidate"`
	Configuration Pin     `json:"configuration"`
	Environment   Pin     `json:"environment"`
	Pricing       Pin     `json:"pricing"`
	Evaluators    []Pin   `json:"evaluators"`
	Trials        []Trial `json:"trials"`
}

type VersionedID struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type Trial struct {
	ID         string       `json:"id"`
	Arm        string       `json:"arm"`
	Case       string       `json:"case_id"`
	Repetition int          `json:"repetition"`
	Warmup     bool         `json:"warmup"`
	Model      *VersionedID `json:"model,omitempty"`
	Provider   *VersionedID `json:"provider,omitempty"`
	Attempts   []Attempt    `json:"attempts"`
}

type Attempt struct {
	ID           string       `json:"id"`
	Status       string       `json:"status"`
	Started      string       `json:"started_at"`
	Ended        string       `json:"ended_at"`
	Artifact     *Artifact    `json:"artifact,omitempty"`
	Checks       []Check      `json:"checks"`
	Measurements Measurements `json:"measurements"`
}

type Artifact struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size_bytes"`
}

type Check struct {
	Evaluator      Pin    `json:"evaluator"`
	Verdict        string `json:"verdict"`
	ArtifactSHA256 string `json:"artifact_sha256,omitempty"`
	DurationNS     *int64 `json:"duration_ns,omitempty"`
}

type Measurements struct {
	ExecutionNS  *int64   `json:"execution_ns,omitempty"`
	EndToEndNS   *int64   `json:"end_to_end_ns,omitempty"`
	InputTokens  *int64   `json:"input_tokens,omitempty"`
	OutputTokens *int64   `json:"output_tokens,omitempty"`
	Charges      []Charge `json:"charges,omitempty"`
}

type Charge struct {
	Category string `json:"category"`
	Currency string `json:"currency"`
	Micros   int64  `json:"micros"`
}

var evidenceSchema = compile("evidence")

func ReadEvidence(r io.Reader, project string) (Study, error) {
	data, e := bounded(r, maxDocument)
	if e != nil {
		return Study{}, e
	}
	var s Study
	if e = decode(data, evidenceSchema, &s); e != nil {
		return Study{}, e
	}
	if s.Project != project || !s.consistent() {
		return Study{}, ErrInvalid
	}
	return s, nil
}

func (s Study) consistent() bool {
	evaluators := map[string]Pin{}
	for _, v := range s.Evaluators {
		if _, exists := evaluators[v.ID]; exists {
			return false
		}
		evaluators[v.ID] = v
	}
	trials, attempts := map[string]bool{}, map[string]bool{}
	type slot struct {
		arm, id string
		repeat  int
		warm    bool
	}
	slots := map[slot]bool{}
	for _, t := range s.Trials {
		key := slot{t.Arm, t.Case, t.Repetition, t.Warmup}
		if trials[t.ID] || slots[key] {
			return false
		}
		trials[t.ID], slots[key] = true, true
		for _, a := range t.Attempts {
			if attempts[a.ID] || !a.consistent(evaluators) {
				return false
			}
			attempts[a.ID] = true
		}
	}
	return true
}

func (a Attempt) consistent(evaluators map[string]Pin) bool {
	start, e := time.Parse(time.RFC3339Nano, a.Started)
	if e != nil {
		return false
	}
	end, e := time.Parse(time.RFC3339Nano, a.Ended)
	if e != nil || end.Before(start) {
		return false
	}
	m := a.Measurements
	if m.ExecutionNS != nil && m.EndToEndNS != nil && *m.ExecutionNS > *m.EndToEndNS {
		return false
	}
	billed := map[[2]string]bool{}
	for _, c := range m.Charges {
		key := [2]string{c.Category, c.Currency}
		if billed[key] {
			return false
		}
		billed[key] = true
	}
	seen := map[string]bool{}
	for _, c := range a.Checks {
		id := c.Evaluator.ID
		if seen[id] || evaluators[id] != c.Evaluator {
			return false
		}
		seen[id] = true
		if c.ArtifactSHA256 != "" && (a.Artifact == nil || a.Artifact.SHA256 != c.ArtifactSHA256) {
			return false
		}
		if c.Verdict == "pass" && a.Status != "completed" {
			return false
		}
	}
	return true
}
