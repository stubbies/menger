package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"

	d "github.com/stubbies/menger/internal/diagnostics"
	_ "modernc.org/sqlite"
)

const applicationID = 0x4d4e4752 // MNGR
var incompatible = errors.New("incompatible database")

func Open(ctx context.Context, home string) (*sql.DB, error) {
	return connect(ctx, home, true, false)
}

// Existing validates all revisions without creating state or applying upgrades.
func Existing(ctx context.Context, home string, readOnly bool) (*sql.DB, error) {
	db, e := connect(ctx, home, false, readOnly)
	if e != nil {
		return nil, e
	}
	hashes := checksums(scripts)
	n, e := history(ctx, db, hashes)
	if e != nil || n != len(hashes) {
		db.Close()
		return nil, d.New(d.Storage, incompatible)
	}
	return db, nil
}

func connect(ctx context.Context, home string, create, readOnly bool) (*sql.DB, error) {
	path, e := resolve(home, create)
	if e != nil {
		return nil, d.New(d.Permission, e)
	}
	if e = secureFiles(path, create); e != nil {
		return nil, d.New(d.Permission, e)
	}
	mode := "rw"
	lock := "immediate"
	if readOnly {
		mode = "ro"
		lock = "deferred"
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&_pragma=busy_timeout(2000)&_pragma=foreign_keys(1)&_txlock=" + lock}
	db, e := sql.Open("sqlite", uri.String())
	if e != nil {
		return nil, d.New(d.Storage, e)
	}
	db.SetMaxOpenConns(1)
	if _, e = ownership(ctx, db); e != nil {
		db.Close()
		return nil, d.New(d.Storage, e)
	}
	return db, nil
}

func secureFiles(path string, create bool) error {
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if e := checkFile(path + suffix); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	if !create {
		return checkFile(path)
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e == nil {
		if err := f.Close(); err != nil {
			return err
		}
	} else if !os.IsExist(e) {
		return e
	}
	return checkFile(path)
}

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ownership(ctx context.Context, q reader) (bool, error) {
	// Read both pragmas in one snapshot so a concurrent bootstrap is atomic.
	var id, pages int
	if e := q.QueryRowContext(ctx, "SELECT application_id, page_count FROM pragma_application_id, pragma_page_count").Scan(&id, &pages); e != nil {
		return false, e
	}
	if id == applicationID {
		return true, nil
	}
	// BEGIN IMMEDIATE can reserve page one even on a zero-byte database.
	if _, locked := q.(*sql.Tx); locked && id == 0 && pages == 1 {
		var entries int
		if e := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&entries); e != nil {
			return false, e
		}
		if entries == 0 {
			return false, nil
		}
	}
	if id != 0 || pages != 0 {
		return false, incompatible
	}
	return false, nil
}
