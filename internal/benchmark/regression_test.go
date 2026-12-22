package benchmark

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type regression struct {
	ID, Version, Source, Split, Kind, Expected, Fault, Reason string
	Input                                                     []string
}

// These implementations only model the recorded failure. Tokens are inert.
func (r regression) run(faulty bool) Verdict {
	switch r.Kind {
	case "command":
		answer := "reject"
		if faulty || slices.Contains(r.Input, "--") {
			answer = "accept"
		}
		return evaluate(Bytes, answer, r.Expected)
	case "turn":
		count := 0
		for _, event := range r.Input {
			if event == "complete" && (faulty || count == 0) {
				count++
			}
		}
		return evaluate(JSON, strconv.Itoa(count), r.Expected)
	case "artifact":
		original := snapshot(r.Input[0])
		data := r.Input[0]
		if faulty {
			data = r.Input[1]
		}
		return Evaluate(Bytes, original, []byte(data), []byte(r.Expected), digest([]byte(r.Expected)), 4096)
	}
	return Verdict{}
}

func TestHistoricalRegressions(t *testing.T) {
	raw := fixture(t, "regressions")
	var cases []regression
	if !strict(raw) || json.Unmarshal(raw, &cases) != nil || len(cases) != 6 {
		t.Fatal("invalid corpus")
	}
	seen := map[string]bool{}
	coverage := map[string]bool{}
	for _, r := range cases {
		id := strings.ToLower(r.ID)
		if !studyID.MatchString(id) || seen[id] || r.Version != "1.0.0" || r.Source != "synthetic" || r.Split != "development" || len(r.Input) < 2 {
			t.Fatal("invalid provenance or identity")
		}
		seen[id] = true
		coverage[r.Kind+r.Fault] = true
		t.Run(id, func(t *testing.T) {
			if v := r.run(true); v != (Verdict{r.Fault, r.Reason}) {
				t.Fatal(v)
			}
			if v := r.run(false); v != (Verdict{"pass", "matched"}) {
				t.Fatal(v)
			}
		})
	}
	for _, key := range []string{"commandpass", "commandfail", "turnpass", "turnfail", "artifactpass", "artifacterror"} {
		if !coverage[key] {
			t.Fatal(key)
		}
	}
}
