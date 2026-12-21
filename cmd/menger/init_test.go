package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stubbies/menger/internal/storage"
)

func TestInit(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(t.TempDir(), "SECRET")
	dir, e := storage.StateDir(home)
	if e != nil {
		t.Fatal(e)
	}
	db := filepath.Join(dir, "menger.db")
	args := []string{"init", "--config", p}
	write(t, p, "version: SECRET")
	invoke(t, home, 2, "", "invalid_config", args...)
	if entries, e := os.ReadDir(home); e != nil || len(entries) != 0 {
		t.Fatal(entries, e)
	}
	write(t, p, "version: 1")
	invoke(t, home, 0, fmt.Sprintf("schema revision %d", storage.Revision()), "", args...)
	before, e := os.ReadFile(db)
	if e != nil {
		t.Fatal(e)
	}
	invoke(t, home, 0, fmt.Sprintf("schema revision %d", storage.Revision()), "", args...)
	if after, e := os.ReadFile(db); e != nil || !bytes.Equal(before, after) {
		t.Fatal("history changed", e)
	}
	conn, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec("UPDATE schema_migrations SET checksum='SECRET'"); e != nil {
		t.Fatal(e)
	}
	if e = conn.Close(); e != nil {
		t.Fatal(e)
	}
	before, e = os.ReadFile(db)
	if e != nil {
		t.Fatal(e)
	}
	invoke(t, home, 1, "", "storage", args...)
	if after, e := os.ReadFile(db); e != nil || !bytes.Equal(before, after) {
		t.Fatal("reset database", e)
	}
	if e = os.Chmod(dir, 0755); e != nil {
		t.Fatal(e)
	}
	invoke(t, home, 1, "", "permission", args...)
}
