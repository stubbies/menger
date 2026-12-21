package report

import (
	"testing"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestCohort(t *testing.T) {
	ctx := t.Context()
	db, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	_, e = storage.Migrate(ctx, db)
	must(e)
	p, e := projects.Register(ctx, db, t.TempDir(), "p")
	must(e)
	other, e := projects.Register(ctx, db, t.TempDir(), "q")
	must(e)
	_, e = ledger.Start(ctx, db, other, "", "foreign", "test", "execute")
	must(e)
	charge := func(step string, n int64, currency string) {
		v := accounting.Price{Version: 1, Source: "test", Category: "actual", Currency: currency, Unit: "step", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Micros: &n}
		if currency == "EUR" {
			v.Category = "estimated"
		}
		must(ledger.Charge(ctx, db, p, step, v))
		if ledger.Charge(ctx, db, p, step, v) == nil {
			t.Fatal("duplicate")
		}
	}
	r, e := ledger.Start(ctx, db, p, "", "one", "test", "execute")
	must(e)
	must(ledger.Finish(ctx, db, r, ledger.Outcome{Status: "failed"}))
	charge(r.Step, 2000000, "USD")
	v, e := Build(ctx, db, p, "", "")
	must(e)
	if v.Costs["USD/actual"].Ratio != nil {
		t.Fatal("finite")
	}
	cut := ledger.Now()
	for i, n := range []int64{4000000, 3000000} {
		if i == 0 {
			r, e = ledger.Start(ctx, db, p, r.Task, "", "", "execute")
		} else {
			r, e = ledger.Start(ctx, db, p, "", "two", "test", "execute")
		}
		must(e)
		must(ledger.Finish(ctx, db, r, ledger.Outcome{Status: "completed"}))
		charge(r.Step, n, "USD")
		charge(r.Step, 1, "EUR")
		check, _, e := ledger.BeginCheck(ctx, db, p, r.Run, "test")
		must(e)
		_, e = ledger.EndCheck(ctx, db, check, ledger.Outcome{Status: "completed"}, true)
		must(e)
		charge(check.Step, 0, "USD")
	}
	v, e = Build(ctx, db, p, "", "")
	must(e)
	if v.Verified != 2 || v.FirstPass != 1 || v.Tasks != 2 || *v.Costs["USD/actual"].Ratio != 4500000 || v.Costs["EUR/estimated"].Ratio != nil {
		t.Fatal(v)
	}
	v, e = Build(ctx, db, p, "", cut)
	must(e)
	if v.Attempts != 2 || v.Verified != 1 {
		t.Fatal(v)
	}
}
