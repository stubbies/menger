package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/execution"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
)

func (r request) child() (execution.Request, error) {
	root, e := projects.Workspace(r.ctx, r.db, r.flags["project"])
	if e != nil {
		return execution.Request{}, usage
	}
	c := execution.Request{Args: r.argv, Dir: root, Out: r.diag, Err: r.diag}
	if v := r.flags["timeout"]; v != "" {
		c.Timeout, e = time.ParseDuration(v)
		if e != nil || c.Timeout <= 0 {
			return c, usage
		}
	}
	if v := r.flags["pass-env"]; v != "" {
		c.Pass = strings.Split(v, ",")
	}
	if a := r.flags["artifact"]; a != "" && !filepath.IsLocal(a) {
		return c, usage
	}
	return c, nil
}

func digest(root, name string) string {
	if !filepath.IsLocal(name) {
		return ""
	}
	dir, e := os.OpenRoot(root)
	if e != nil {
		return ""
	}
	defer dir.Close()
	f, e := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		return ""
	}
	defer f.Close()
	if info, e := f.Stat(); e != nil || !info.Mode().IsRegular() {
		return ""
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func run(r request) error {
	c, e := r.child()
	if e != nil {
		return e
	}
	f := r.flags
	if f["hooks"] != "" && f["hooks"] != "v1" {
		return usage
	}
	hooks := f["hooks"] == "v1"
	ref, e := ledger.StartCommand(r.ctx, r.db, f["project"], f["task"], f["label"], f["check-label"], hooks)
	if e != nil {
		if e == ledger.Conflict {
			return usage
		}
		return d.New(d.Storage, e)
	}
	if hooks {
		c.HookRun = ref.Run
	}
	o := execution.Run(r.ctx, c)
	if o.Status == "completed" && f["artifact"] != "" {
		o.Digest = digest(c.Dir, f["artifact"])
		if o.Digest == "" {
			o.Status = "incomplete"
		}
	}
	return r.result(ref, o, ledger.Finish(context.WithoutCancel(r.ctx), r.db, ref, o))
}

func (r request) result(ref ledger.Ref, o ledger.Outcome, persist error) error {
	if persist != nil {
		o.Status = "uncertain"
	}
	e := json.NewEncoder(r.out).Encode(struct {
		ledger.Ref
		ledger.Outcome
	}{ref, o})
	if persist != nil {
		return d.New(d.Uncertain, persist)
	}
	if o.Status != "completed" {
		return d.New(d.Execution, nil)
	}
	return e
}

func verify(r request) error {
	c, e := r.child()
	if e != nil {
		return e
	}
	f := r.flags
	ref, want, e := ledger.BeginCheck(r.ctx, r.db, f["project"], f["run"], f["verifier"])
	if e != nil {
		return usage
	}
	before := digest(c.Dir, f["artifact"])
	o := execution.Run(r.ctx, c)
	bound := want != "" && want == before && want == digest(c.Dir, f["artifact"])
	verdict, e := ledger.EndCheck(context.WithoutCancel(r.ctx), r.db, ref, o, bound)
	if e != nil {
		return r.result(ref, o, e)
	}
	if err := json.NewEncoder(r.out).Encode(struct {
		ledger.Ref
		Verdict string `json:"verdict"`
	}{ref, verdict}); err != nil {
		return err
	}
	if verdict != "verified" {
		return d.New(d.Execution, nil)
	}
	return nil
}
