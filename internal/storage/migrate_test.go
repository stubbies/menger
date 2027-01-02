package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func initialized(t testing.TB, home string) *sql.DB {
	db, e := Open(t.Context(), home)
	must(t, e)
	t.Cleanup(func() { db.Close() })
	n, e := Migrate(t.Context(), db)
	must(t, e)
	if n != Revision() {
		t.Fatal(n)
	}
	return db
}

func TestRepeatAndRollback(t *testing.T) {
	home := t.TempDir()
	db := initialized(t, home)
	var before, after string
	const stamp = "SELECT applied_at FROM schema_migrations WHERE revision=1"
	must(t, db.QueryRow(stamp).Scan(&before))
	_, e := db.Exec("CREATE TABLE sample(n); INSERT INTO sample VALUES(42)")
	must(t, e)
	_, e = migrate(t.Context(), db, append(scripts, "DROP TABLE sample; CREATE TABLE partial(n); INVALID SQL"))
	if e == nil {
		t.Fatal("failed DDL committed")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = Migrate(ctx, db); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	must(t, db.Close())
	db = initialized(t, home)
	must(t, db.QueryRow(stamp).Scan(&after))
	var n int
	must(t, db.QueryRow("SELECT n FROM sample").Scan(&n))
	if n != 42 || before != after {
		t.Fatal(n, before, after)
	}
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='partial'").Scan(&n))
	if n != 0 {
		t.Fatal(n)
	}
}

func TestHistory(t *testing.T) {
	for _, sql := range []string{"UPDATE schema_migrations SET checksum='wrong'", "UPDATE schema_migrations SET revision=revision+100", "INSERT INTO schema_migrations SELECT max(revision)+1,checksum,applied_at FROM schema_migrations", "DELETE FROM schema_migrations"} {
		db := initialized(t, t.TempDir())
		_, e := db.Exec(sql)
		must(t, e)
		if _, e = Migrate(t.Context(), db); !errors.Is(e, incompatible) {
			t.Fatal(sql, e)
		}
	}
}

func TestConcurrent(t *testing.T) {
	home := t.TempDir()
	errs := make(chan error, 4)
	for range cap(errs) {
		go func() {
			db, e := Open(t.Context(), home)
			if e == nil {
				defer db.Close()
				_, e = Migrate(t.Context(), db)
			}
			errs <- e
		}()
	}
	for range cap(errs) {
		must(t, <-errs)
	}
	db := initialized(t, home)
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&n))
	if n != Revision() {
		t.Fatal(n)
	}
	other, e := Open(t.Context(), home)
	must(t, e)
	defer other.Close()
	tx, e := db.Begin()
	must(t, e)
	defer tx.Rollback()
	_, e = other.Exec("PRAGMA busy_timeout=50")
	must(t, e)
	start := time.Now()
	if _, e = Migrate(t.Context(), other); e == nil || time.Since(start) > time.Second {
		t.Fatal("contention", e)
	}
}

func BenchmarkMigration(b *testing.B) {
	for _, fresh := range []bool{true, false} {
		b.Run(fmt.Sprintf("fresh=%v", fresh), func(b *testing.B) {
			home := b.TempDir()
			dir, _ := StateDir(home)
			if !fresh {
				must(b, initialized(b, home).Close())
			}
			for b.Loop() {
				db, e := Open(b.Context(), home)
				must(b, e)
				_, e = Migrate(b.Context(), db)
				must(b, e)
				must(b, db.Close())
				if fresh {
					b.StopTimer()
					must(b, os.Remove(filepath.Join(dir, filename)))
					b.StartTimer()
				}
			}
		})
	}
}

func TestBootstrapRollback(t *testing.T) {
	home := t.TempDir()
	db, err := Open(t.Context(), home)
	must(t, err)
	defer db.Close()
	if _, err = migrate(t.Context(), db, []string{bootstrap + "; INVALID SQL"}); err == nil {
		t.Fatal("invalid migration accepted")
	}
	must(t, db.Close())
	db = initialized(t, home)
	if n, err := migrate(t.Context(), db, append(scripts, "CREATE TABLE test_data(id INTEGER)")); err != nil || n != Revision()+1 {
		t.Fatal(n, err)
	}
	if _, err = Migrate(t.Context(), db); !errors.Is(err, incompatible) {
		t.Fatal("newer history accepted", err)
	}
}

func TestBenchmarkUpgrade(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	db, e := Open(ctx, home)
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:6])
	must(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('old','old','old')")
	must(t, e)
	broken := append(slices.Clone(scripts[:6]), benchmarkSQL+" INVALID SQL")
	if n, e := migrate(ctx, db, broken); e == nil || n != 6 {
		t.Fatal(n, e)
	}
	var count int
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name LIKE 'benchmark_%'").Scan(&count))
	if count != 0 {
		t.Fatal("partial upgrade")
	}
	for range 2 {
		n, e := Migrate(ctx, db)
		must(t, e)
		if n != Revision() {
			t.Fatal(n)
		}
	}
	must(t, db.Close())
	db = initialized(t, home)
	must(t, db.QueryRow("SELECT count(*) FROM projects WHERE id='old'").Scan(&count))
	if count != 1 {
		t.Fatal("lost project")
	}
}

func TestScheduleUpgrade(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	db, e := Open(ctx, home)
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:7])
	must(t, e)
	_, e = db.Exec(`INSERT INTO projects VALUES('p','project','workspace');
 INSERT INTO benchmark_definitions VALUES('p','d',x'00');
 INSERT INTO benchmark_studies VALUES('p','s','d',x'01')`)
	must(t, e)
	broken := append(slices.Clone(scripts[:7]), scheduleSQL+" INVALID SQL")
	if n, e := migrate(ctx, db, broken); e == nil || n != 7 {
		t.Fatal(n, e)
	}
	var count int
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name IN ('benchmark_schedules','benchmark_baselines')").Scan(&count))
	if count != 0 {
		t.Fatal("partial migration")
	}
	for range 2 {
		_, e = Migrate(ctx, db)
		must(t, e)
	}
	must(t, db.Close())
	db = initialized(t, home)
	must(t, db.QueryRow("SELECT count(*) FROM benchmark_studies WHERE project='p' AND evidence=x'01'").Scan(&count))
	if count != 1 {
		t.Fatal("lost published evidence")
	}
}

func TestReplayUpgrade(t *testing.T) {
	home := t.TempDir()
	ctx := t.Context()
	db, e := Open(ctx, home)
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:8])
	must(t, e)
	_, e = db.Exec(`INSERT INTO projects VALUES('p','project','workspace');
 INSERT INTO benchmark_definitions VALUES('p','d',x'00');
 INSERT INTO benchmark_studies VALUES('p','s','d',x'01');
 INSERT INTO benchmark_slots VALUES('p','s','slot','candidate','case',1,0);
 INSERT INTO benchmark_attempts VALUES('p','s','slot','a',1,'completed');
 INSERT INTO benchmark_artifacts VALUES('p','s','a',x'02')`)
	must(t, e)
	broken := append(slices.Clone(scripts[:8]), replaySQL+" INVALID SQL")
	if n, e := migrate(ctx, db, broken); e == nil || n != 8 {
		t.Fatal(n, e)
	}
	for range 2 {
		_, e = Migrate(ctx, db)
		must(t, e)
	}
	must(t, db.Close())
	db = initialized(t, home)
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM benchmark_artifacts WHERE expires_at IS NULL AND content=x'02'").Scan(&n))
	if n != 1 {
		t.Fatal("changed prior retention")
	}
}

func TestExperimentUpgrade(t *testing.T) {
	ctx := t.Context()
	db, e := Open(ctx, t.TempDir())
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:9])
	must(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('prior','prior','prior')")
	must(t, e)
	for range 2 {
		n, e := Migrate(ctx, db)
		must(t, e)
		if n != Revision() {
			t.Fatal(n)
		}
	}
	var count int
	must(t, db.QueryRow("SELECT count(*) FROM projects LEFT JOIN experiment_reservations ON id=project WHERE id='prior'").Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
}

func TestSelectionUpgradeAndRestore(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	db, e := Open(ctx, home)
	must(t, e)
	_, e = migrate(ctx, db, scripts[:10])
	must(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('prior','prior','prior')")
	must(t, e)
	must(t, db.Close())
	path, e := prepare(home)
	must(t, e)
	backup, e := os.ReadFile(path)
	must(t, e)
	for range 2 {
		db = initialized(t, home)
		var n int
		must(t, db.QueryRow("SELECT count(*) FROM projects LEFT JOIN selection_history ON id=project WHERE id='prior'").Scan(&n))
		if n != 1 {
			t.Fatal(n)
		}
		must(t, db.Close())
		must(t, os.WriteFile(path, backup, 0600))
		db, e = Open(ctx, home)
		must(t, e)
		revision, e := migrate(ctx, db, scripts[:10])
		must(t, e)
		if revision != 10 {
			t.Fatal(revision)
		}
		must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='selection_history'").Scan(&n))
		if n != 0 {
			t.Fatal("history survived backup restore")
		}
		must(t, db.Close())
	}
}

func TestPluginUpgrade(t *testing.T) {
	ctx := t.Context()
	db, e := Open(ctx, t.TempDir())
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:11])
	must(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('old','prior','root')")
	must(t, e)
	if _, e = migrate(ctx, db, append(slices.Clone(scripts[:11]), pluginsSQL+"; BROKEN")); e == nil {
		t.Fatal("failed upgrade committed")
	}
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='plugin_grants'").Scan(&n))
	if n != 0 {
		t.Fatal("partial grants table")
	}
	for range 2 {
		_, e = Migrate(ctx, db)
		must(t, e)
	}
	must(t, db.QueryRow("SELECT count(*) FROM projects WHERE id='old' AND NOT EXISTS(SELECT 1 FROM plugin_grants)").Scan(&n))
	if n != 1 {
		t.Fatal("changed prior project or granted access")
	}
}

func TestSkillUpgrade(t *testing.T) {
	ctx := t.Context()
	db, e := Open(ctx, t.TempDir())
	must(t, e)
	defer db.Close()
	_, e = migrate(ctx, db, scripts[:12])
	must(t, e)
	_, e = db.Exec("INSERT INTO projects VALUES('old','prior','root'); INSERT INTO plugin_grants VALUES('old','tool',hex(zeroblob(32)),'check')")
	must(t, e)
	if _, e = migrate(ctx, db, append(slices.Clone(scripts[:12]), skillsSQL+"; BROKEN")); e == nil {
		t.Fatal("failed upgrade committed")
	}
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='skills'").Scan(&n))
	if n != 0 {
		t.Fatal("partial registry")
	}
	for range 2 {
		_, e = Migrate(ctx, db)
		must(t, e)
	}
	must(t, db.QueryRow("SELECT count(*) FROM plugin_grants WHERE project='old' AND NOT EXISTS(SELECT 1 FROM skills)").Scan(&n))
	if n != 1 {
		t.Fatal("changed prior grant or populated registry")
	}
}

func TestInferenceUpgrade(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	db, e := Open(ctx, home)
	must(t, e)
	_, e = migrate(ctx, db, scripts[:13])
	must(t, e)
	_, e = db.Exec(`INSERT INTO projects VALUES('old','prior','root');
 INSERT INTO skills VALUES('old','skill','1.0.0','{}')`)
	must(t, e)
	if _, e = migrate(ctx, db, append(slices.Clone(scripts[:13]), inferenceSQL+"; BROKEN")); e == nil {
		t.Fatal("failed upgrade committed")
	}
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name IN ('inference_grants','inference_attempts')").Scan(&n))
	if n != 0 {
		t.Fatal("partial inference schema")
	}
	for range 2 {
		rev, e := Migrate(ctx, db)
		must(t, e)
		if rev != Revision() {
			t.Fatal(rev)
		}
	}
	must(t, db.Close())
	db, e = Existing(ctx, home, true)
	must(t, e)
	defer db.Close()
	must(t, db.QueryRow("SELECT count(*) FROM skills WHERE project='old' AND NOT EXISTS(SELECT 1 FROM inference_grants) AND NOT EXISTS(SELECT 1 FROM inference_attempts)").Scan(&n))
	if n != 1 {
		t.Fatal("altered existing project or enabled a provider")
	}
}
