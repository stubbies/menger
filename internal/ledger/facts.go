package ledger

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/stubbies/menger/internal/observation"
)

type ChargeFact struct {
	Category string `json:"category"`
	Currency string `json:"currency"`
	Micros   *int64 `json:"micros"`
	Quota    *int64 `json:"quota,omitempty"`
}

type Fact struct {
	Version int `json:"schema_version"`
	Ref
	Attempt int    `json:"attempt"`
	Role    string `json:"role"`
	Started string `json:"started"`
	Outcome
	Verdict string              `json:"verdict,omitempty"`
	Tokens  *observation.Totals `json:"tokens,omitempty"`
	Charges []ChargeFact        `json:"charges"`
}

// FactReader lets budget admission validate evidence inside its writer transaction.
type FactReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// A single SELECT holds one consistent snapshot. Filter on the first attempt,
// never on individual steps, so retries outside the window remain attributable.
func Facts(ctx context.Context, db FactReader, p, from, until string, emit func(Fact) error) error {
	rows, e := db.QueryContext(ctx, `
SELECT r.task,r.id,s.id,r.attempt,s.role,s.started,s.status,s.duration,s.exit_code,
coalesce(v.verdict,''),m.samples,coalesce(m.incomplete,0),m.input,m.cached,m.output,m.reasoning,
coalesce(m.input_seen,0),coalesce(m.cached_seen,0),coalesce(m.output_seen,0),coalesce(m.reasoning_seen,0),
(SELECT json_group_array(json_object('category',category,'currency',currency,'micros',micros,'quota',json_extract(snapshot,'$.units')) ORDER BY category)
 FROM charges c WHERE c.project=s.project AND c.run=s.run AND c.step=s.id)
FROM runs r JOIN runs first ON first.project=r.project AND first.task=r.task AND first.attempt=1
JOIN steps s ON s.project=r.project AND s.run=r.id
LEFT JOIN evaluations v ON v.project=s.project AND v.run=s.run AND v.step=s.id
LEFT JOIN measurements m ON m.project=s.project AND m.run=s.run AND m.step=s.id
WHERE r.project=? AND first.started>=? AND (?='' OR first.started<?)
ORDER BY first.seq,r.attempt,s.rowid`, p, from, until, until)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var f Fact
		f.Version = 1
		f.Project = p
		var t observation.Totals
		var samples *int64
		var charges []byte
		e = rows.Scan(&f.Task, &f.Run, &f.Step, &f.Attempt, &f.Role, &f.Started, &f.Status, &f.Duration, &f.Exit, &f.Verdict, &samples, &t.Incomplete, &t.Values[0], &t.Values[1], &t.Values[2], &t.Values[3], &t.Seen[0], &t.Seen[1], &t.Seen[2], &t.Seen[3], &charges)
		if e != nil {
			return e
		}
		if samples != nil {
			t.Samples = *samples
			f.Tokens = &t
		}
		if e = json.Unmarshal(charges, &f.Charges); e != nil {
			return e
		}
		if e = emit(f); e != nil {
			return e
		}
	}
	return rows.Err()
}
