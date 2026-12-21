package cli

import (
	"bytes"
	"os"
	"testing"

	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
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

func TestIndependentCheck(t *testing.T) {
	r := setup(t)
	r.flags["artifact"] = "result"
	if e := run(r); e != nil {
		t.Fatal(e)
	}
	var id string
	if e := r.db.QueryRow("SELECT id FROM runs").Scan(&id); e != nil {
		t.Fatal(e)
	}
	r.flags["run"] = id
	r.flags["verifier"] = "test-v1"
	for _, tc := range []struct{ script, want string }{{"exit 1", "failed"}, {"test -s result", "verified"}, {"echo changed > result", "unbound"}} {
		r.argv = []string{"/bin/sh", "-c", tc.script}
		r.out = new(bytes.Buffer)
		e := verify(r)
		if (e == nil) != (tc.want == "verified") || !bytes.Contains(r.out.(*bytes.Buffer).Bytes(), []byte(tc.want)) {
			t.Fatal(e, r.out)
		}
	}
	var n int
	if e := r.db.QueryRow("SELECT count(*) FROM evaluations").Scan(&n); e != nil || n != 3 {
		t.Fatal(n, e)
	}
	r.flags["project"] = "foreign"
	if verify(r) == nil {
		t.Fatal("cross-project check")
	}
}
