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
