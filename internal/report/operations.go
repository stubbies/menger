package report

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
)

type OperationReport struct {
	Version       int      `json:"schema_version"`
	From          string   `json:"from"`
	Until         string   `json:"until"`
	Observations  int      `json:"observations"`
	Retries       int      `json:"retry_observations"`
	Complete      int      `json:"complete_inputs"`
	Partial       int      `json:"partial_inputs"`
	Input         *int64   `json:"measured_input_tokens"`
	Limit         int64    `json:"input_limit"`
	Above         int      `json:"complete_above_limit"`
	Fingerprinted int      `json:"fingerprinted"`
	Repeats       []Repeat `json:"repeats"`
}

type Repeat struct {
	Line      int  `json:"first_line"`
	Tasks     int  `json:"tasks"`
	Candidate bool `json:"replacement_candidate"`
}

type signature struct {
	key, evidence string
	line          int
}

var digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")

// Keep joins ephemeral and bounded. Never include a rejected line in errors.
func signatures(in io.Reader) (map[string]signature, error) {
	if in == nil {
		return nil, nil
	}
	rows := map[string]signature{}
	s := bufio.NewScanner(in)
	s.Buffer(make([]byte, 256), 256)
	for s.Scan() {
		fields := strings.Split(s.Text(), "\t")
		if len(rows) >= 10000 || len(fields) != 3 || !digestPattern.MatchString(fields[1]) || (fields[2] != "-" && !digestPattern.MatchString(fields[2])) {
			return nil, ledger.Conflict
		}
		if _, ok := rows[fields[0]]; ok {
			return nil, ledger.Conflict
		}
		rows[fields[0]] = signature{fields[1], fields[2], len(rows) + 1}
	}
	if s.Err() != nil || len(rows) == 0 {
		return nil, ledger.Conflict
	}
	return rows, nil
}

func Operations(ctx context.Context, db *sql.DB, project, from, until string, limit int64, in io.Reader) (OperationReport, error) {
	if limit <= 0 {
		return OperationReport{}, ledger.Conflict
	}
	rows, err := signatures(in)
	if err != nil {
		return OperationReport{}, err
	}
	r := OperationReport{Version: 1, From: from, Until: until, Limit: limit, Repeats: []Repeat{}}
	type group struct {
		Repeat
		evidence string
	}
	groups := map[string]*group{}
	var ordered []*group
	err = ledger.Facts(ctx, db, project, from, until, func(f ledger.Fact) error {
		if f.Role != "observe" {
			return nil
		}
		r.Observations++
		if err := r.measure(f.Tokens); err != nil {
			return err
		}
		sig, ok := rows[f.Step]
		if ok {
			delete(rows, f.Step)
			r.Fingerprinted++
		}
		// There is at most one first observation per task. Never count retries
		// or unfinished operations as independent support for a replacement.
		if f.Attempt > 1 {
			r.Retries++
			return nil
		}
		if !ok || f.Status != "completed" {
			return nil
		}
		g := groups[sig.key]
		if g == nil {
			g = &group{Repeat: Repeat{Line: sig.line, Candidate: sig.evidence != "-"}, evidence: sig.evidence}
			groups[sig.key] = g
			ordered = append(ordered, g)
		}
		g.Line = min(g.Line, sig.line)
		g.Tasks++
		g.Candidate = g.Candidate && g.evidence == sig.evidence
		return nil
	})
	if err != nil {
		return OperationReport{}, err
	}
	if len(rows) != 0 {
		return OperationReport{}, ledger.Conflict
	}
	for _, g := range ordered {
		if g.Tasks > 1 {
			r.Repeats = append(r.Repeats, g.Repeat)
		}
	}
	return r, nil
}

func (r *OperationReport) measure(t *observation.Totals) error {
	if t == nil || t.Values[observation.Input] == nil {
		return nil
	}
	n := *t.Values[observation.Input]
	if r.Input == nil {
		r.Input = new(int64)
	}
	sum, err := add(*r.Input, n)
	if err != nil {
		return err
	}
	*r.Input = sum
	if t.Incomplete || t.Samples <= 0 || t.Seen[observation.Input] != t.Samples {
		r.Partial++
	} else {
		r.Complete++
		if n > r.Limit {
			r.Above++
		}
	}
	return nil
}

func (r OperationReport) Print(w io.Writer) error {
	tokens := "unknown"
	if r.Input != nil {
		tokens = fmt.Sprint(*r.Input)
	}
	_, err := fmt.Fprintf(w, "Observations %d (retries %d, fingerprinted %d)\nMeasured input tokens %s (complete %d, partial %d, missing %d)\nComplete observations above %d input tokens: %d\nRepeated groups %d\n", r.Observations, r.Retries, r.Fingerprinted, tokens, r.Complete, r.Partial, r.Observations-r.Complete-r.Partial, r.Limit, r.Above, len(r.Repeats))
	for _, g := range r.Repeats {
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "First line %d: %d tasks, replacement candidate %t\n", g.Line, g.Tasks, g.Candidate)
	}
	return err
}
