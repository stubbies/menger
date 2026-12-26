package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
	"github.com/stubbies/menger/internal/projects"
)

func TestOperations(t *testing.T) {
	db, p := retryDB(t)
	ctx := t.Context()
	other, err := projects.Register(ctx, db, t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	observe := func(task string, n int64, partial bool) ledger.Ref {
		ref := retryStep(t, db, p, task, "observe", "running", nil)
		v := observation.Totals{Samples: 1, Incomplete: partial}
		v.Values[observation.Input] = &n
		v.Seen[observation.Input] = 1
		if err := ledger.EndObservation(ctx, db, ref, ledger.Outcome{Status: "completed"}, "codex", v); err != nil {
			t.Fatal(err)
		}
		return ref
	}
	a := observe("", 0, false)
	b := observe("", 11, false)
	retry := observe(a.Task, 10, false)
	observe("", 12, true)
	failed := retryStep(t, db, p, "", "observe", "failed", nil)
	exec := retryStep(t, db, p, "", "execute", "completed", nil)
	foreign := retryStep(t, db, other, "", "observe", "completed", nil)
	if _, err = db.Exec("PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	key, evidence := strings.Repeat("a", 64), strings.Repeat("b", 64)
	line := func(ref ledger.Ref, k, e string) string { return ref.Step + "\t" + k + "\t" + e + "\n" }
	first := line(a, key, evidence)
	for _, tc := range []struct {
		name, input string
		groups      int
		candidate   bool
	}{
		{"opt out", "", 0, false},
		{"retry and failure", first + line(retry, key, evidence) + line(failed, key, evidence), 0, false},
		{"different operation", first + line(b, evidence, evidence), 0, false},
		{"missing evidence", first + line(b, key, "-"), 1, false},
		{"conflicting evidence", first + line(b, key, key), 1, false},
		{"supported", first + line(b, key, evidence) + line(retry, key, "-"), 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in io.Reader
			if tc.input != "" {
				in = strings.NewReader(tc.input)
			}
			r, err := Operations(ctx, db, p, "", "", 10, in)
			if err != nil || r.Observations != 5 || r.Retries != 1 || r.Complete != 3 || r.Partial != 1 || r.Above != 1 || r.Input == nil || *r.Input != 33 || len(r.Repeats) != tc.groups {
				t.Fatal(r, err)
			}
			if tc.groups > 0 && r.Repeats[0] != (Repeat{1, 2, tc.candidate}) {
				t.Fatal(r)
			}
			var out bytes.Buffer
			if err = r.Print(&out); err != nil {
				t.Fatal(err)
			}
			if err = json.NewEncoder(&out).Encode(r); err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{"SECRET", p, a.Step, key, evidence} {
				if strings.Contains(out.String(), marker) {
					t.Fatal("private marker")
				}
			}
		})
	}
	for _, bad := range []string{"", "SECRET", first + first, line(foreign, key, evidence), line(exec, key, evidence), line(a, key, "SECRET"), strings.Repeat("x", 257)} {
		if _, err := Operations(ctx, db, p, "", "", 10, strings.NewReader(bad)); !errors.Is(err, ledger.Conflict) {
			t.Fatal(err)
		}
	}
	r, err := Operations(ctx, db, other, "", "", 10, nil)
	if err != nil || r.Input != nil || r.Observations != 1 {
		t.Fatal(r, err)
	}
}

func TestOperationCoverage(t *testing.T) {
	r := OperationReport{Limit: 1}
	n := int64(0)
	v := observation.Totals{Samples: 2}
	v.Values[observation.Input] = &n
	v.Seen[observation.Input] = 1
	if err := r.measure(&v); err != nil || r.Input == nil || *r.Input != 0 || r.Partial != 1 {
		t.Fatal(r, err)
	}
	n = math.MaxInt64
	if err := r.measure(&v); err != nil {
		t.Fatal(err)
	}
	if err := r.measure(&v); err == nil {
		t.Fatal("overflow")
	}
}
