package ledger

import (
	"os"
	"reflect"
	"testing"

	"github.com/stubbies/menger/internal/projects"
)

func TestPurge(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	root, e := projects.Workspace(ctx, db, p)
	must(t, e)
	q, e := projects.Register(ctx, db, t.TempDir(), "other")
	must(t, e)
	r, e := Start(ctx, db, p, "", "task", "test", "execute")
	must(t, e)
	for _, confirm := range []string{q, p} {
		if _, e = Purge(ctx, db, p, confirm); e == nil {
			t.Fatal(confirm)
		}
	}
	must(t, Finish(ctx, db, r, Outcome{Status: "completed"}))
	a, e := Purge(ctx, db, p, "")
	must(t, e)
	_, e = db.Exec("CREATE TRIGGER blocked BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT,'rollback'); END")
	must(t, e)
	if _, e = Purge(ctx, db, p, p); e == nil {
		t.Fatal("purged")
	}
	b, e := Purge(ctx, db, p, "")
	must(t, e)
	if !reflect.DeepEqual(a, b) {
		t.Fatal(a, b)
	}
	_, e = db.Exec("DROP TRIGGER blocked")
	must(t, e)
	_, e = Purge(ctx, db, p, p)
	must(t, e)
	if _, e = projects.Workspace(ctx, db, p); e == nil {
		t.Fatal("retained")
	}
	_, e = projects.Workspace(ctx, db, q)
	must(t, e)
	_, e = os.Stat(root)
	must(t, e)
	n := 0
	must(t, Facts(ctx, db, p, "", "", func(Fact) error { n++; return nil }))
	if n != 0 {
		t.Fatal(n)
	}
}
