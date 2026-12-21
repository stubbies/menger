package ledger

import (
	"github.com/stubbies/menger/internal/accounting"
	"testing"
)

func TestQuota(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	amount, units, den := int64(30_000_000), int64(25), int64(300)
	price := accounting.Price{Version: 1, Source: "plan", Currency: "USD", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Category: "allocated", Unit: "quota", Micros: &amount, Units: &units, Denominator: &den}
	step := func() string {
		r, e := Start(ctx, db, p, "", "a", "b", "execute")
		must(t, e)
		must(t, Finish(ctx, db, r, Outcome{Status: "completed"}))
		return r.Step
	}
	must(t, Charge(ctx, db, p, step(), price))
	units = 276
	if Charge(ctx, db, p, step(), price) == nil {
		t.Fatal("overallocated")
	}
	units = 275
	must(t, Charge(ctx, db, p, step(), price))
	var total int64
	must(t, db.QueryRow("SELECT sum(micros) FROM charges").Scan(&total))
	if total != amount {
		t.Fatal(total)
	}
}
