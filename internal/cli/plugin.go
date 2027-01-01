package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/plugins"
)

var pluginCommands = map[string]command{
	"list":    {"project dir", false, false, pluginList},
	"enable":  {"project dir pin grant", true, false, pluginEnable},
	"disable": {"project pin", true, false, pluginDisable},
	"run":     {"project dir pin action input label check-label task artifact timeout", true, false, pluginRun},
}

func (r request) host() plugins.Host {
	return plugins.Host{DB: r.db, Project: r.flags["project"], Dir: r.flags["dir"]}
}

func pluginError(e error) error {
	switch {
	case e == nil:
		return nil
	case errors.Is(e, plugins.ErrDenied):
		return d.New(d.Permission, e)
	case errors.Is(e, plugins.ErrInvalid), errors.Is(e, plugins.ErrIncompatible):
		return d.New(d.Invalid, e)
	default:
		return d.New(d.Execution, e)
	}
}

func pluginList(r request) error {
	if r.flags["dir"] == "" {
		return usage
	}
	items, e := r.host().List(r.ctx)
	if e != nil {
		return pluginError(e)
	}
	return json.NewEncoder(r.out).Encode(items)
}

func pluginEnable(r request) error {
	f := r.flags
	if f["dir"] == "" || f["pin"] == "" || f["grant"] == "" {
		return usage
	}
	return pluginError(r.host().Enable(r.ctx, f["pin"], strings.Split(f["grant"], ",")))
}

func pluginDisable(r request) error {
	if r.flags["pin"] == "" {
		return usage
	}
	return pluginError(r.host().Disable(r.ctx, r.flags["pin"]))
}

func pluginRun(r request) error {
	f := r.flags
	if f["dir"] == "" || f["pin"] == "" || f["action"] == "" {
		return usage
	}
	child, e := r.child()
	if e != nil {
		return e
	}
	artifact, e := bindArtifact(child.Dir, f["artifact"])
	if e != nil {
		return e
	}
	defer artifact.close()
	var input []byte
	if f["input"] != "" {
		file, e := regularFile(f["input"])
		if e != nil {
			return e
		}
		defer file.Close()
		input, e = io.ReadAll(io.LimitReader(file, 65537))
		if e != nil || len(input) > 65536 {
			return usage
		}
	}
	ref, e := ledger.Start(r.ctx, r.db, f["project"], f["task"], f["label"], f["check-label"], "execute")
	if e != nil {
		return e
	}
	start := time.Now()
	ctx := r.ctx
	if child.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, child.Timeout)
		defer cancel()
	}
	result, e := r.host().Invoke(ctx, f["pin"], f["action"], string(input))
	ms := time.Since(start).Milliseconds()
	o := ledger.Outcome{Status: "completed", Duration: &ms}
	switch {
	case errors.Is(e, context.Canceled):
		o.Status = "cancelled"
	case errors.Is(e, context.DeadlineExceeded):
		o.Status = "timed_out"
	case e != nil:
		o.Status = "failed"
	case f["artifact"] != "":
		o.Digest = artifact.digest()
		if o.Digest == "" {
			o.Status = "incomplete"
		}
	}
	persist := ledger.Finish(context.WithoutCancel(r.ctx), r.db, ref, o)
	if persist != nil {
		return r.result(ref, o, persist)
	}
	var payload *plugins.Result
	if o.Status == "completed" {
		payload = &result
	}
	if err := json.NewEncoder(r.out).Encode(struct {
		ledger.Ref
		ledger.Outcome
		Result *plugins.Result `json:"result,omitempty"`
	}{ref, o, payload}); err != nil {
		return err
	}
	if o.Status == "incomplete" {
		return d.New(d.Execution, nil)
	}
	return pluginError(e)
}
