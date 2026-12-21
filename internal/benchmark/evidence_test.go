package benchmark

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEvidence(t *testing.T) {
	raw := fixture(t, "evidence")
	s, e := ReadEvidence(bytes.NewReader(raw), "example")
	if e != nil {
		t.Fatal(e)
	}
	roundTrip(t, raw, s)
	m := s.Trials[0].Attempts[0].Measurements
	if m.InputTokens == nil || *m.InputTokens != 0 || m.OutputTokens != nil || m.ExecutionNS == nil || *m.ExecutionNS != 0 {
		t.Fatal("measurement presence lost")
	}
	if _, e = ReadEvidence(bytes.NewReader(raw), "foreign"); e == nil {
		t.Fatal("wrong project")
	}
	for _, verdict := range []string{"pass", "fail", "error", "unavailable"} {
		a := &s.Trials[0].Attempts[0]
		a.Checks[0].Verdict = verdict
		if verdict == "unavailable" || verdict == "error" {
			a.Artifact = nil
			a.Checks[0].ArtifactSHA256 = ""
			a.Status = "timed_out"
		}
		s.Trials[0].Model = &VersionedID{"demo", "m1"}
		s.Trials[0].Provider = &VersionedID{"local", "v1"}
		b, _ := json.Marshal(s)
		got, e := ReadEvidence(bytes.NewReader(b), "example")
		if e != nil {
			t.Fatal(verdict, e)
		}
		roundTrip(t, b, got)
	}
}

func TestRejectInvalidEvidence(t *testing.T) {
	raw := fixture(t, "evidence")
	for _, pair := range [][2]string{
		{`"schema_version": 1`, `"schema_version":2`},
		{`"case_id":`, `"project_id":"foreign","case_id":`},
		{`"execution_ns": 0`, `"execution_ns":-1`},
		{`"input_tokens": 0`, `"input_tokens":null`},
		{`"micros": 0`, `"micros":-1`},
		{`"duration_ns": 0`, `"duration_ns":1,"duration_ns":0`},
		{"2026-01-01T10:00:00Z", "2026-02-30T10:00:00Z"},
		{"2026-01-01T10:00:01Z", "2025-01-01T10:00:00Z"},
		{`"completed"`, `"failed"`},
		{`"pass"`, `"completed"`},
		{`"evaluator":`, `"other":`},
	} {
		if _, e := ReadEvidence(bytes.NewReader(change(t, raw, pair[0], pair[1])), "example"); e == nil {
			t.Errorf("accepted %s", pair[1])
		}
	}
	for name, edit := range map[string]func(*Attempt){
		"missing artifact": func(a *Attempt) { a.Artifact = nil },
		"no binding":       func(a *Attempt) { a.Checks[0].ArtifactSHA256 = "" },
		"wrong result":     func(a *Attempt) { a.Artifact.SHA256 = strings.Repeat("a", 64) },
		"wrong evaluator":  func(a *Attempt) { a.Checks[0].Evaluator.Version = "2.0.0" },
		"no evaluator":     func(a *Attempt) { a.Checks[0].Evaluator = Pin{} },
		"duplicate check":  func(a *Attempt) { a.Checks = append(a.Checks, a.Checks[0]) },
		"double charge":    func(a *Attempt) { a.Measurements.Charges = append(a.Measurements.Charges, a.Measurements.Charges[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			var s Study
			if e := json.Unmarshal(raw, &s); e != nil {
				t.Fatal(e)
			}
			edit(&s.Trials[0].Attempts[0])
			b, _ := json.Marshal(s)
			if _, e := ReadEvidence(bytes.NewReader(b), "example"); e == nil {
				t.Fatal("invalid binding accepted")
			}
		})
	}
}
