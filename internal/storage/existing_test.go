package storage

import (
	"bytes"
	"os"
	"testing"
)

func TestExisting(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	if _, e := Existing(ctx, home, true); e == nil {
		t.Fatal("absent state accepted")
	}
	if a, _ := os.ReadDir(home); len(a) > 0 {
		t.Fatal(a)
	}
	db, e := Open(ctx, home)
	must(t, e)
	_, e = migrate(ctx, db, []string{bootstrap})
	must(t, e)
	must(t, db.Close())
	path, e := prepare(home)
	must(t, e)
	backup, e := os.ReadFile(path)
	must(t, e)
	if Revision() > 1 {
		if _, e := Existing(ctx, home, true); e == nil {
			t.Fatal("old state")
		}
	}
	must(t, initialized(t, home).Close())
	db, e = Existing(ctx, home, true)
	must(t, e)
	if _, e = db.Exec("DELETE FROM schema_migrations"); e == nil {
		t.Fatal("read-only write")
	}
	must(t, db.Close())
	for _, raw := range [][]byte{[]byte("corrupt"), backup} {
		must(t, os.WriteFile(path, raw, 0600))
		db, e = Existing(ctx, home, true)
		if e == nil {
			db.Close()
			if !bytes.Equal(raw, backup) || Revision() != 1 {
				t.Fatal("unsafe open")
			}
		}
		after, e := os.ReadFile(path)
		must(t, e)
		if !bytes.Equal(raw, after) {
			t.Fatal("changed state")
		}
	}
	must(t, initialized(t, home).Close())
}
