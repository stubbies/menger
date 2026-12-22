package benchmark

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/storage"
)

func TestStudyLifecycle(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	home := t.TempDir()
	db, e := storage.Open(ctx, home)
	check(e)
	defer db.Close()
	_, e = storage.Migrate(ctx, db)
	check(e)
	other := t.TempDir()
	marker := filepath.Join(other, "marker")
	check(os.WriteFile(marker, []byte("keep"), 0600))
	_, e = db.Exec("INSERT INTO projects VALUES('example','a',?),('other','b',?)", t.TempDir(), other)
	check(e)
	def, ev := fixture(t, "benchmark"), fixture(t, "evidence")
	keep := map[string][]byte{"attempt-1": []byte("HELLO\n")}
	check(BeginStudy(ctx, db, "example", "sample", def))
	if _, e = ledger.Purge(ctx, db, "example", "example"); e == nil {
		t.Fatal("active purge")
	}
	if _, e = db.Exec("INSERT INTO benchmark_studies(project,study,definition) VALUES('other','sample',?)", digest(def)); e == nil {
		t.Fatal("cross-project link")
	}
	if e = PublishStudy(ctx, db, "example", "sample", ev, map[string][]byte{"attempt-1": []byte("WRONG\n")}); e == nil {
		t.Fatal("changed artifact")
	}
	_, e = db.Exec("CREATE TRIGGER stop BEFORE UPDATE ON benchmark_studies BEGIN SELECT RAISE(ABORT,'interrupt'); END")
	check(e)
	if e = PublishStudy(ctx, db, "example", "sample", ev, keep); e == nil {
		t.Fatal("unexpected success")
	}
	preview, e := ledger.Purge(ctx, db, "example", "")
	check(e)
	if preview["benchmark_artifacts"] != 0 || preview["benchmark_slots"] != 0 {
		t.Fatal(preview)
	}
	_, e = db.Exec("DROP TRIGGER stop")
	check(e)
	check(PublishStudy(ctx, db, "example", "sample", ev, keep))
	if PublishStudy(ctx, db, "example", "sample", ev, nil) == nil || AbandonStudy(ctx, db, "example", "sample") == nil {
		t.Fatal("rewrote history")
	}
	if _, e = db.Exec("UPDATE benchmark_measurements SET document=x'00'"); e == nil {
		t.Fatal("unfrozen")
	}
	if _, e = LoadStudy(ctx, db, "other", "sample"); e == nil {
		t.Fatal("foreign read")
	}
	otherDef := bytes.ReplaceAll(def, []byte("example"), []byte("other"))
	otherEv := bytes.ReplaceAll(bytes.ReplaceAll(ev, []byte("example"), []byte("other")), []byte(digest(def)), []byte(digest(otherDef)))
	check(BeginStudy(ctx, db, "other", "sample", otherDef))
	check(PublishStudy(ctx, db, "other", "sample", otherEv, nil))
	check(db.Close())

	dir, e := storage.StateDir(home)
	check(e)
	copyBytes, e := os.ReadFile(filepath.Join(dir, "menger.db"))
	check(e)
	restore := t.TempDir()
	dest, e := storage.StateDir(restore)
	check(e)
	check(os.MkdirAll(dest, 0700))
	check(os.WriteFile(filepath.Join(dest, "menger.db"), copyBytes, 0600))
	db, e = storage.Existing(ctx, restore, false)
	check(e)
	defer db.Close()
	s, e := LoadStudy(ctx, db, "example", "sample")
	check(e)
	if s.Trials[0].Attempts[0].Measurements.InputTokens == nil {
		t.Fatal("lost zero")
	}
	check(ledger.Facts(ctx, db, "example", "", "", func(ledger.Fact) error { t.Fatal("regular usage"); return nil }))
	for _, confirm := range []string{"", "example"} {
		counts, e := ledger.Purge(ctx, db, "example", confirm)
		check(e)
		for _, key := range []string{"definitions", "studies", "attempts", "slots", "checks", "measurements", "artifacts"} {
			if counts["benchmark_"+key] != 1 {
				t.Fatal(counts)
			}
		}
		if counts["benchmark_pins"] != 8 {
			t.Fatal(counts)
		}
	}
	var n int
	check(db.QueryRow("SELECT count(*) FROM benchmark_artifacts").Scan(&n))
	if n != 0 {
		t.Fatal("orphan or default retention")
	}
	_, e = LoadStudy(ctx, db, "other", "sample")
	check(e)
	b, e := os.ReadFile(marker)
	check(e)
	if string(b) != "keep" {
		t.Fatal("foreign file")
	}
}
