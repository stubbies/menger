package cli

import (
	"encoding/json"
	"strconv"

	"github.com/stubbies/menger/internal/ledger"
)

func history(r request) error {
	var after int64
	limit := 50
	var e error
	if s := r.flags["after"]; s != "" {
		after, e = strconv.ParseInt(s, 10, 64)
		if e != nil {
			return usage
		}
	}
	if s := r.flags["limit"]; s != "" {
		limit, e = strconv.Atoi(s)
		if e != nil {
			return usage
		}
	}
	page, e := ledger.History(r.ctx, r.db, r.flags["project"], after, limit)
	if e != nil {
		return e
	}
	return json.NewEncoder(r.out).Encode(page)
}

func inspect(r request) error {
	events, e := ledger.Inspect(r.ctx, r.db, r.flags["project"], r.flags["run"])
	if e != nil {
		return e
	}
	return json.NewEncoder(r.out).Encode(events)
}

func reconcile(r request) error {
	return ledger.Reconcile(r.ctx, r.db, r.flags["project"], r.flags["run"])
}

func purge(r request) error {
	counts, e := ledger.Purge(r.ctx, r.db, r.flags["project"], r.flags["confirm"])
	if e != nil {
		return e
	}
	return json.NewEncoder(r.out).Encode(counts)
}
