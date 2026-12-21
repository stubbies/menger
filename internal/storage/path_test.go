package storage

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e, errors.Unwrap(e))
	}
}

func TestPaths(t *testing.T) {
	for _, bad := range []string{"", "relative", "/"} {
		if _, e := StateDir(bad); e == nil {
			t.Fatal(bad)
		}
	}
	home := t.TempDir()
	dir, e := StateDir(home)
	must(t, e)
	if _, e = os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal(e, errors.Unwrap(e))
	}
	p, e := prepare(home)
	must(t, e)
	again, e := prepare(home)
	must(t, e)
	if p != again {
		t.Fatal(again)
	}
	must(t, os.Chmod(dir, 0755))
	if _, e = prepare(home); e == nil {
		t.Fatal("unsafe mode")
	}
}

func TestRedirect(t *testing.T) {
	outside := t.TempDir()
	target := filepath.Join(outside, filename)
	must(t, os.WriteFile(target, []byte("sentinel"), 0600))
	for _, link := range []bool{false, true} {
		home := t.TempDir()
		dir, _ := StateDir(home)
		must(t, os.MkdirAll(filepath.Dir(dir), 0700))
		if link {
			must(t, os.Symlink(outside, dir))
		} else {
			must(t, os.WriteFile(dir, nil, 0600))
		}
		if _, e := prepare(home); e == nil {
			t.Fatal("accepted collision")
		}
	}
	if b, e := os.ReadFile(target); e != nil || string(b) != "sentinel" {
		t.Fatal(e, errors.Unwrap(e))
	}
}

func TestOwnerCheck(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	must(t, err)
	if !owned(info) {
		t.Fatal("owner rejected")
	}
	info.Sys().(*syscall.Stat_t).Uid++
	if owned(info) {
		t.Fatal("foreign owner accepted")
	}
}
