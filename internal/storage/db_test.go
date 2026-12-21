package storage

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"testing"
)

func TestOpen(t *testing.T) {
	home := t.TempDir()
	p, e := prepare(home)
	must(t, e)
	db, e := Open(t.Context(), home)
	must(t, e)
	defer db.Close()
	var n int
	for query, want := range map[string]int{"PRAGMA foreign_keys": 1, "PRAGMA busy_timeout": 2000, "SELECT count(*) FROM sqlite_schema": 0} {
		must(t, db.QueryRow(query).Scan(&n))
		if n != want {
			t.Fatal(query, n)
		}
	}
	tx, e := db.Begin()
	must(t, e)
	_, e = tx.Exec(fmt.Sprintf("PRAGMA application_id=%d; CREATE TABLE example(n); INSERT INTO example VALUES (5)", applicationID))
	must(t, e)
	must(t, checkFile(p))
	must(t, checkFile(p+"-journal"))
	must(t, tx.Commit())
	must(t, db.Close())
	again, e := Open(t.Context(), home)
	must(t, e)
	defer again.Close()
	must(t, again.QueryRow("SELECT n FROM example").Scan(&n))
	if n != 5 {
		t.Fatal(n)
	}
}

func TestForeignFiles(t *testing.T) {
	for _, kind := range []string{"corrupt", "foreign", "mode", "link", "journal"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			p, e := prepare(home)
			must(t, e)
			switch kind {
			case "foreign":
				db, e := sql.Open("sqlite", p)
				must(t, e)
				_, e = db.Exec("CREATE TABLE unrelated(n)")
				must(t, e)
				must(t, db.Close())
				must(t, os.Chmod(p, 0600))
			case "mode":
				must(t, os.WriteFile(p, nil, 0644))
				must(t, os.Chmod(p, 0644))
			case "link", "journal":
				target := t.TempDir() + "/outside"
				must(t, os.WriteFile(target, []byte("sentinel"), 0600))
				if kind == "journal" {
					must(t, os.Symlink(target, p+"-journal"))
				} else {
					must(t, os.Symlink(target, p))
				}
				p = target
			default:
				must(t, os.WriteFile(p, []byte("bad file"), 0600))
			}
			before, e := os.ReadFile(p)
			must(t, e)
			if db, e := Open(t.Context(), home); e == nil {
				db.Close()
				t.Fatal("unsafe open")
			}
			after, e := os.ReadFile(p)
			must(t, e)
			if !bytes.Equal(before, after) {
				t.Fatal("changed file")
			}
		})
	}
}
