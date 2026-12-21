package ledger

import (
	"os/exec"
	"testing"
)

func TestHistory(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	r, e := Start(ctx, db, p, "", "a", "b", "execute")
	must(t, e)
	_, e = Start(ctx, db, p, r.Task, "", "", "execute")
	must(t, e)
	_, e = db.Exec("UPDATE runs SET started='same'")
	must(t, e)
	a, e := History(ctx, db, p, 0, 1)
	must(t, e)
	b, e := History(ctx, db, p, a[0].Cursor, 1)
	must(t, e)
	if b[0].Run == a[0].Run || Reconcile(ctx, db, p, r.Run) == nil {
		t.Fatal("cursor or live writer")
	}
	cmd := exec.Command("/bin/sh", "-c", "exit 1")
	if cmd.Run() == nil {
		t.Fatal("helper")
	}
	_, e = db.Exec("UPDATE steps SET owner=? WHERE run=?", cmd.Process.Pid, r.Run)
	must(t, e)
	must(t, Reconcile(ctx, db, p, r.Run))
	v, e := Inspect(ctx, db, p, r.Run)
	must(t, e)
	if len(v) != 2 || v[1].Kind != "execute.interrupted" {
		t.Fatal(v)
	}
	if _, e = Inspect(ctx, db, "foreign", r.Run); e == nil {
		t.Fatal("foreign")
	}
}

func BenchmarkPage(b *testing.B) {
	db, p := fixture(b)
	for range 100 {
		_, e := Start(b.Context(), db, p, "", "task", "check", "execute")
		must(b, e)
	}
	for b.Loop() {
		_, e := History(b.Context(), db, p, 0, 50)
		must(b, e)
	}
}
