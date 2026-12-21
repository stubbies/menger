package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/storage"
)

func TestLocalWorkflow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	cfg := root + "/settings"
	if e := os.WriteFile(cfg, []byte("version: 1"), 0600); e != nil {
		t.Fatal(e)
	}
	db, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	db.Close()
	call := func(status int, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if n := Run(args, &out, &diag, "dev", nil); n != status {
			t.Fatal(args, n, out.String(), diag.String())
		}
		return strings.TrimSpace(out.String())
	}
	p := call(0, "project", "register", "--config", cfg, "--root", root, "--name", "test")
	if p == "" || p != call(0, "discover", "--config", cfg, "--root", root) {
		t.Fatal(p)
	}
	act := func(n int, op string, args ...string) string {
		t.Helper()
		return call(n, append([]string{op, "--config", cfg, "--project", p}, args...)...)
	}
	act(2, "run", "--label", "a", "--check-label", "--", "/bin/sh", "-c", "touch bad")
	if _, e := os.Stat(root + "/bad"); !os.IsNotExist(e) {
		t.Fatal("missing delimiter")
	}
	var ref ledger.Ref
	decode := func(s string) {
		t.Helper()
		if e := json.Unmarshal([]byte(s), &ref); e != nil {
			t.Fatal(e)
		}
	}
	decode(act(1, "run", "--label", "test", "--check-label", "match", "--", "/bin/sh", "-c", "exit 1"))
	decode(act(0, "run", "--task", ref.Task, "--artifact", "file", "--", "/bin/sh", "-c", "echo sample > file"))
	act(0, "verify", "--run", ref.Run, "--artifact", "file", "--verifier", "check", "--", "/bin/sh", "-c", "test -s file")
	if !strings.Contains(act(0, "inspect", "--run", ref.Run), "verified") {
		t.Fatal("verdict")
	}
	if !strings.Contains(act(0, "usage", "--format", "json"), `"verified_tasks":1`) {
		t.Fatal("count")
	}
	if n := len(strings.Split(act(0, "export", "--format", "jsonl"), "\n")); n != 3 {
		t.Fatal(n)
	}
	act(0, "purge")
	act(0, "purge", "--confirm", p)
	if _, e = os.Stat(root + "/file"); e != nil {
		t.Fatal(e)
	}
}
