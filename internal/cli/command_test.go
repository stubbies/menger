package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestGenericCLI(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	cfg := home + "/cfg"
	dir := filepath.Join(root, "work files")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	const name = "SECRET $(echo literal) *"
	for path, body := range map[string]string{cfg: "version: 1", filepath.Join(dir, name): "actual", filepath.Join(dir, "expected"): "different"} {
		if e := os.WriteFile(path, []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	db, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	p, e := projects.Register(t.Context(), db, root, "demo")
	if e != nil {
		t.Fatal(e)
	}
	cp, e := exec.LookPath("cp")
	if e != nil {
		t.Fatal(e)
	}
	cmp, e := exec.LookPath("cmp")
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", t.TempDir())
	call := func(want int, op string, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		code := Run(append([]string{op, "--config", cfg, "--project", p}, args...), &out, &diag, "dev", nil)
		if code != want || strings.Contains(out.String()+diag.String(), "SECRET") {
			t.Fatal(code, out.String(), diag.String())
		}
		return out.String()
	}
	if e = os.Symlink(home, dir+"/outside"); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"..", home, "missing", "work files/expected", "work files/outside",
		"missing/..", "work files/expected/..", root + "/missing/..", dir + "/expected/.."} {
		call(2, "run", "--label", "copy", "--check-label", "match", "--cwd", bad, "--", cp, name, "result")
	}
	s := call(0, "run", "--label", "copy", "--check-label", "match", "--cwd", "work files", "--artifact", "result", "--", cp, name, "result")
	var run struct {
		ledger.Ref
		ledger.Outcome
	}
	if e = json.Unmarshal([]byte(s), &run); e != nil || run.Status != "completed" || run.Exit == nil || *run.Exit != 0 || run.Duration == nil {
		t.Fatal(e, s)
	}
	if b, e := os.ReadFile(dir + "/result"); e != nil || string(b) != "actual" {
		t.Fatal(e, string(b))
	}
	call(2, "verify", "--run", run.Run, "--verifier", "cmp-v1", "--cwd", "missing/..", "--artifact", "result", "--", cmp, "-s", "result", "expected")
	check := func(code int, want string) {
		t.Helper()
		s := call(code, "verify", "--run", run.Run, "--verifier", "cmp-v1", "--cwd", dir, "--artifact", "result", "--", cmp, "-s", "result", "expected")
		var v struct {
			ledger.Ref
			Verdict string `json:"verdict"`
		}
		if e := json.Unmarshal([]byte(s), &v); e != nil || v.Verdict != want || v.Project != p || v.Task != run.Task || v.Run != run.Run || v.Step == run.Step {
			t.Fatal(e, s)
		}
	}
	check(1, "failed")
	h, e := ledger.History(t.Context(), db, p, 0, 10)
	if e != nil || len(h) != 1 || h[0].Status != "completed" || h[0].Verdict != "failed" {
		t.Fatal(e, h)
	}
	if e = os.WriteFile(dir+"/expected", []byte("actual"), 0600); e != nil {
		t.Fatal(e)
	}
	check(0, "verified")
	n := 0
	e = ledger.Facts(t.Context(), db, p, "", "", func(f ledger.Fact) error {
		n++
		if f.Run != run.Run || f.Tokens != nil || len(f.Charges) != 0 || f.Duration == nil {
			t.Fatal(f)
		}
		return nil
	})
	if e != nil || n != 3 {
		t.Fatal(e, n)
	}
}

func TestWorkingDirParentAfterSymlink(t *testing.T) {
	r := setup(t)
	root, e := projects.Workspace(r.ctx, r.db, r.flags["project"])
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/builds/latest", "/builds/out", "/out"} {
		if e := os.MkdirAll(root+path, 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink("builds/latest", root+"/current"); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{"current/../out", root + "/current/../out"} {
		got, e := projects.WorkingDir(r.ctx, r.db, r.flags["project"], dir)
		if e != nil || got != root+"/builds/out" {
			t.Errorf("wrong working directory for %q: %q, %v", dir, got, e)
		}
	}
	if e := os.Symlink(root, root+"/back"); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{"back/..", root + "/back/.."} {
		if _, e := projects.WorkingDir(r.ctx, r.db, r.flags["project"], dir); e == nil {
			t.Errorf("accepted parent outside workspace for %q", dir)
		}
	}
}

func TestReplacedArtifactDirectory(t *testing.T) {
	for _, phase := range []string{"run", "verify"} {
		for _, replacement := range []string{"symlink", "directory"} {
			t.Run(phase+"/"+replacement, func(t *testing.T) {
				r := setup(t)
				root, e := projects.Workspace(r.ctx, r.db, r.flags["project"])
				if e != nil {
					t.Fatal(e)
				}
				other := t.TempDir()
				if e = os.Mkdir(root+"/out", 0700); e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(other+"/result", []byte("same"), 0600); e != nil {
					t.Fatal(e)
				}
				r.flags["cwd"] = "out"
				r.flags["artifact"] = "result"
				// Both directories have identical bytes. A digest alone cannot
				// distinguish the original directory from its replacement.
				r.argv = []string{"/bin/sh", "-ec", "printf same > result"}
				if phase == "verify" {
					if e = run(r); e != nil {
						t.Fatal(e)
					}
					var ref ledger.Ref
					if e = json.Unmarshal(r.out.(*bytes.Buffer).Bytes(), &ref); e != nil {
						t.Fatal(e)
					}
					r.flags["run"] = ref.Run
					r.flags["verifier"] = "check"
					r.out = new(bytes.Buffer)
				}
				script := `printf same > result
cd ..
mv out previous
`
				if replacement == "symlink" {
					script += `ln -s "$1" out`
				} else {
					script += "mkdir out && printf same > out/result"
				}
				r.argv = []string{"/bin/sh", "-ec", script, "sh", other}
				if phase == "run" {
					if run(r) == nil || !strings.Contains(r.out.(*bytes.Buffer).String(), `"status":"incomplete"`) {
						t.Fatal(r.out)
					}
					var missing bool
					if e = r.db.QueryRow("SELECT digest IS NULL FROM steps WHERE role='execute'").Scan(&missing); e != nil || !missing {
						t.Fatal(e, missing)
					}
				} else if verify(r) == nil || !strings.Contains(r.out.(*bytes.Buffer).String(), `"verdict":"unbound"`) {
					t.Fatal(r.out)
				}
			})
		}
	}
}
