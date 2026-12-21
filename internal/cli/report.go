package cli

import (
	"encoding/json"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

func usageReport(r request) error {
	f := r.flags
	for _, key := range []string{"from", "until"} {
		if f[key] != "" {
			t, e := time.Parse(time.RFC3339, f[key])
			if e != nil {
				return usage
			}
			f[key] = t.UTC().Format("2006-01-02T15:04:05.000000000Z")
		}
	}
	if f["project"] == "" || f["until"] != "" && f["from"] >= f["until"] {
		return usage
	}
	v, e := report.Build(r.ctx, r.db, f["project"], f["from"], f["until"])
	if e != nil {
		return e
	}
	switch f["format"] {
	case "json":
		return json.NewEncoder(r.out).Encode(v)
	case "", "text":
		return v.Print(r.out)
	}
	return usage
}

func export(r request) error {
	if r.flags["project"] == "" || r.flags["format"] != "jsonl" {
		return usage
	}
	enc := json.NewEncoder(r.out)
	return ledger.Facts(r.ctx, r.db, r.flags["project"], "", "", func(f ledger.Fact) error { return enc.Encode(f) })
}
