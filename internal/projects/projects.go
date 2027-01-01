package projects

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var Invalid = errors.New("invalid project")

func canonical(root string) (string, error) {
	if root == "" {
		return "", Invalid
	}
	p, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	return resolveDir(p)
}

func resolveDir(p string) (string, error) {
	real, e := filepath.EvalSymlinks(p)
	if e != nil {
		return "", e
	}
	info, e := os.Stat(real)
	if e != nil || !info.IsDir() || real == "/" {
		return "", Invalid
	}
	return real, nil
}

func Register(ctx context.Context, db *sql.DB, root, name string) (string, error) {
	real, e := canonical(root)
	if e != nil || !Label(name) {
		return "", Invalid
	}
	var id string
	e = db.QueryRowContext(ctx, `INSERT INTO projects VALUES(?,?,?) ON CONFLICT(root) DO UPDATE SET name=excluded.name WHERE name=excluded.name RETURNING id`, rand.Text(), name, real).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", Invalid
	}
	return id, e
}

func Label(s string) bool {
	return len(s) <= 128 && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\x00\r\n")
}

// Discover never traverses descendants or reads workspace files.
func Discover(ctx context.Context, db *sql.DB, root, expected string) (string, error) {
	p, e := canonical(root)
	if e != nil {
		return "", Invalid
	}
	for p != "/" {
		var id string
		e = db.QueryRowContext(ctx, "SELECT id FROM projects WHERE root=?", p).Scan(&id)
		if e == nil {
			if expected != "" && id != expected {
				return "", Invalid
			}
			return id, nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return "", e
		}
		p = filepath.Dir(p)
	}
	return "", Invalid
}

func Workspace(ctx context.Context, db *sql.DB, id string) (string, error) {
	var root string
	if e := db.QueryRowContext(ctx, "SELECT root FROM projects WHERE id=?", id).Scan(&root); e != nil {
		return "", e
	}
	if p, e := canonical(root); e != nil || p != root {
		return "", Invalid
	}
	return root, nil
}

// WorkingDir resolves a command directory relative to the registered workspace.
// Check the resolved path as well, since a local name may be a symlink.
func WorkingDir(ctx context.Context, db *sql.DB, id, dir string) (string, error) {
	root, e := Workspace(ctx, db, id)
	if e != nil || dir == "" {
		return root, e
	}
	if !filepath.IsAbs(dir) {
		if !filepath.IsLocal(dir) {
			return "", Invalid
		}
		// Join and Abs would collapse ".." before checking whether the
		// preceding component exists, is a directory or is a symlink.
		dir = root + string(filepath.Separator) + dir
	}
	real, e := resolveDir(dir)
	if e != nil {
		return "", Invalid
	}
	rel, e := filepath.Rel(root, real)
	if e != nil || !filepath.IsLocal(rel) {
		return "", Invalid
	}
	return real, nil
}

// CheckID also works for offline workspaces, including retention requests.
func CheckID(ctx context.Context, db *sql.DB, id string) error {
	var one int
	return db.QueryRowContext(ctx, "SELECT 1 FROM projects WHERE id=?", id).Scan(&one)
}
