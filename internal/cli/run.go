package cli

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	localcmd "github.com/stubbies/menger/internal/adapters/command"
	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
)

// Commands and plugin invocations share workspace and timeout checks.
type childOptions struct {
	Dir     string
	Timeout time.Duration
}

func (r request) child() (childOptions, error) {
	dir, e := projects.WorkingDir(r.ctx, r.db, r.flags["project"], r.flags["cwd"])
	if e != nil {
		return childOptions{}, usage
	}
	c := childOptions{Dir: dir}
	if v := r.flags["timeout"]; v != "" {
		c.Timeout, e = time.ParseDuration(v)
		if e != nil || c.Timeout <= 0 {
			return c, usage
		}
	}
	return c, nil
}

func (r request) localCommand() (localcmd.Adapter, error) {
	options, e := r.child()
	if e != nil || len(r.argv) == 0 {
		return localcmd.Adapter{}, usage
	}
	c := localcmd.Adapter{Dir: options.Dir, Timeout: options.Timeout, Out: r.diag, Err: r.diag}
	if v := r.flags["pass-env"]; v != "" {
		c.PassEnv = strings.Split(v, ",")
	}
	return c, nil
}

func run(r request) error {
	c, e := r.localCommand()
	if e != nil {
		return e
	}
	f := r.flags
	if f["hooks"] != "" && f["hooks"] != "v1" {
		return usage
	}
	artifact, e := bindArtifact(c.Dir, f["artifact"])
	if e != nil {
		return e
	}
	defer artifact.close()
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
	o := c.Run(r.ctx, r.argv[0], r.argv[1:])
	if o.Status == "completed" && f["artifact"] != "" {
		o.Digest = artifact.digest()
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
	c, e := r.localCommand()
	if e != nil {
		return e
	}
	f := r.flags
	artifact, e := bindArtifact(c.Dir, f["artifact"])
	if e != nil {
		return e
	}
	defer artifact.close()
	ref, want, e := ledger.BeginCheck(r.ctx, r.db, f["project"], f["run"], f["verifier"])
	if e != nil {
		return usage
	}
	before := artifact.digest()
	o := c.Run(r.ctx, r.argv[0], r.argv[1:])
	bound := want != "" && want == before && want == artifact.digest()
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
