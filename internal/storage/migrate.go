package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	d "github.com/stubbies/menger/internal/diagnostics"
)

//go:embed 001.sql
var bootstrap string

//go:embed 002.sql
var projectsSQL string

//go:embed 003.sql
var ledgerSQL string

//go:embed 004.sql
var evaluationSQL string

//go:embed 005.sql
var usageSQL string

//go:embed 006.sql
var chargesSQL string

//go:embed 007.sql
var benchmarkSQL string

//go:embed 008.sql
var scheduleSQL string

//go:embed 009.sql
var replaySQL string

//go:embed 010.sql
var experimentSQL string

//go:embed 011.sql
var selectionSQL string

//go:embed 012.sql
var pluginsSQL string

//go:embed 013.sql
var skillsSQL string

//go:embed 014.sql
var inferenceSQL string

var scripts = []string{bootstrap, projectsSQL, ledgerSQL, evaluationSQL, usageSQL, chargesSQL, benchmarkSQL, scheduleSQL, replaySQL, experimentSQL, selectionSQL, pluginsSQL, skillsSQL, inferenceSQL}

func Revision() int { return len(scripts) }

func Migrate(ctx context.Context, db *sql.DB) (int, error) {
	n, e := migrate(ctx, db, scripts)
	if e != nil {
		return n, d.New(d.Storage, e)
	}
	return n, nil
}

func migrate(ctx context.Context, db *sql.DB, scripts []string) (int, error) {
	hashes := checksums(scripts)
	return apply(ctx, db, scripts, hashes)
}

func checksums(scripts []string) []string {
	hashes := make([]string, len(scripts))
	for i, s := range scripts {
		hashes[i] = fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
	}
	return hashes
}

func apply(ctx context.Context, db *sql.DB, scripts, hashes []string) (int, error) {
	for {
		n, done, e := advance(ctx, db, scripts, hashes)
		if e != nil || done {
			return n, e
		}
	}
}

// Begin uses the driver's immediate transaction mode. Check history under
// the same writer lock as the next revision, then release between revisions.
func advance(ctx context.Context, db *sql.DB, scripts, hashes []string) (int, bool, error) {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return 0, false, e
	}
	defer tx.Rollback()
	owned, e := ownership(ctx, tx)
	if e != nil {
		return 0, false, e
	}
	n := 0
	if owned {
		n, e = history(ctx, tx, hashes)
		if e != nil {
			return 0, false, e
		}
		if n == len(scripts) {
			return n, true, tx.Commit()
		}
	} else {
		if _, e = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d", applicationID)); e != nil {
			return 0, false, e
		}
	}
	if _, e = tx.ExecContext(ctx, scripts[n]); e != nil {
		return n, false, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO schema_migrations(revision,checksum,applied_at) VALUES(?,?,?)", n+1, hashes[n], time.Now().UTC().Format(time.RFC3339Nano)); e != nil {
		return n, false, e
	}
	if e = tx.Commit(); e != nil {
		return n, false, e
	}
	return n + 1, n+1 == len(scripts), nil
}

func history(ctx context.Context, tx interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, hashes []string) (int, error) {
	rows, e := tx.QueryContext(ctx, "SELECT revision,checksum FROM schema_migrations ORDER BY revision")
	if e != nil {
		return 0, e
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var rev int
		var sum string
		if e = rows.Scan(&rev, &sum); e != nil {
			return 0, e
		}
		if n >= len(hashes) || rev != n+1 || sum != hashes[n] {
			return 0, incompatible
		}
		n++
	}
	if e = rows.Err(); e != nil {
		return 0, e
	}
	if n == 0 {
		return 0, incompatible
	}
	return n, nil
}
