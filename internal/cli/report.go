package cli

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

func validateWindow(r request) error {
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
	return nil
}

func retryReport(r request) error {
	if err := validateWindow(r); err != nil {
		return err
	}
	f := r.flags
	if f["format"] != "" && f["format"] != "json" && f["format"] != "text" {
		return usage
	}
	v, e := report.Retries(r.ctx, r.db, f["project"], f["from"], f["until"])
	if e != nil {
		return e
	}
	if f["format"] == "json" {
		return json.NewEncoder(r.out).Encode(v)
	}
	return v.Print(r.out)
}

func usageReport(r request) error {
	if err := validateWindow(r); err != nil {
		return err
	}
	f := r.flags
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

func operationReport(r request) error {
	if err := validateWindow(r); err != nil {
		return err
	}
	f := r.flags
	limit, err := strconv.ParseInt(f["input-limit"], 10, 64)
	if err != nil || limit <= 0 || (f["format"] != "" && f["format"] != "json" && f["format"] != "text") {
		return usage
	}
	var in io.Reader
	switch f["fingerprints"] {
	case "-":
		in = os.Stdin
	case "":
	default:
		return usage
	}
	v, err := report.Operations(r.ctx, r.db, f["project"], f["from"], f["until"], limit, in)
	if err != nil {
		return err
	}
	if f["format"] == "json" {
		return json.NewEncoder(r.out).Encode(v)
	}
	return v.Print(r.out)
}

func proposals(r request) error {
	if err := validateWindow(r); err != nil {
		return err
	}
	f := r.flags
	var in io.Reader
	switch f["plan"] {
	case "-":
		in = os.Stdin
	case "":
	default:
		return usage
	}
	v, err := report.Proposals(r.ctx, r.db, f["project"], f["from"], f["until"], in)
	if err != nil {
		return err
	}
	return json.NewEncoder(r.out).Encode(v)
}
