package cli

import (
	"bytes"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
	"os"
	"testing"
)

func setup(t *testing.T) request {
	db, e := storage.Open(t.Context(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	p, e := projects.Register(t.Context(), db, t.TempDir(), "demo")
	if e != nil {
		t.Fatal(e)
	}
	return request{ctx: t.Context(), db: db, out: new(bytes.Buffer), diag: new(bytes.Buffer), flags: map[string]string{"project": p, "label": "build", "check-label": "check"}, argv: []string{"/bin/sh", "-c", "echo SECRET > result"}}
}
func TestPersistenceFailure(t *testing.T) {
	r := setup(t)
	root, _ := projects.Workspace(r.ctx, r.db, r.flags["project"])
	delete(r.flags, "label")
	if run(r) == nil {
		t.Fatal("missing label")
	}
	if _, e := os.Stat(root + "/result"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	r.flags["label"] = "ok"
	if _, e := r.db.Exec("CREATE TRIGGER fail BEFORE UPDATE ON steps BEGIN SELECT RAISE(ABORT,'fail'); END"); e != nil {
		t.Fatal(e)
	}
	if run(r) == nil || !bytes.Contains(r.out.(*bytes.Buffer).Bytes(), []byte("uncertain")) {
		t.Fatal(r.out)
	}
	if _, e := os.Stat(root + "/result"); e != nil {
		t.Fatal(e)
	}
}
