package ledger

import (
	"database/sql"
	"testing"

	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func fixture(t testing.TB) (*sql.DB, string) {
	db, e := storage.Open(t.Context(), t.TempDir())
	must(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(t.Context(), db)
	must(t, e)
	p, e := projects.Register(t.Context(), db, t.TempDir(), "demo")
	must(t, e)
	return db, p
}

func TestTransitions(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	r, e := Start(ctx, db, p, "", "a", "b", "execute")
	must(t, e)
	tx, e := db.Begin()
	must(t, e)
	v := r.event("fact", Now(), nil)
	must(t, appendEvent(tx, v))
	must(t, appendEvent(tx, v))
	v.DurationMs = new(int64)
	if appendEvent(tx, v) == nil {
		t.Fatal("conflict")
	}
	must(t, tx.Rollback())
	bad := r
	bad.Task = "foreign"
	o := Outcome{Status: "completed", Duration: new(int64)}
	if Finish(ctx, db, bad, o) == nil {
		t.Fatal("cross link")
	}
	must(t, Finish(ctx, db, r, o))
	if Finish(ctx, db, r, o) == nil {
		t.Fatal("double finish")
	}
	ch := make(chan error, 2)
	for range 2 {
		go func() { _, e := Start(ctx, db, p, r.Task, "", "", "execute"); ch <- e }()
	}
	must(t, <-ch)
	must(t, <-ch)
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM events").Scan(&n))
	if n != 4 {
		t.Fatal(n)
	}
}

func BenchmarkAppend(b *testing.B) {
	db, p := fixture(b)
	for b.Loop() {
		_, e := Start(b.Context(), db, p, "", "task", "check", "execute")
		must(b, e)
	}
}
