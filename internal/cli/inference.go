package cli

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/inference"
	"github.com/stubbies/menger/internal/projects"
)

var providerCommands = map[string]command{
	"enable":  {"project file", true, false, enableProvider},
	"disable": {"project pin", true, false, disableProvider},
}

func readInferenceFile(path string, limit int64) ([]byte, error) {
	if path == "" {
		return nil, usage
	}
	file, e := regularFile(path)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	raw, e := io.ReadAll(io.LimitReader(file, limit+1))
	if e != nil || len(raw) > int(limit) {
		return nil, usage
	}
	return raw, nil
}

func (r request) plan(path string) (inference.Plan, error) {
	b, e := readInferenceFile(path, inference.MaxGrant)
	if e != nil {
		return inference.Plan{}, e
	}
	p, e := inference.Parse(r.flags["project"], b)
	if e != nil {
		return p, d.New(d.Invalid, e)
	}
	return p, nil
}

func enableProvider(r request) error {
	p, e := r.plan(r.flags["file"])
	if e != nil {
		return e
	}
	pin, e := p.Enable(r.ctx, r.db)
	if e != nil {
		return d.New(d.Storage, e)
	}
	_, e = fmt.Fprintln(r.out, pin)
	return e
}

func disableProvider(r request) error {
	e := inference.Disable(r.ctx, r.db, r.flags["project"], r.flags["pin"])
	if e == inference.Invalid {
		return usage
	}
	if e == inference.Denied {
		return d.New(d.Permission, e)
	}
	if e != nil {
		return d.New(d.Storage, e)
	}
	return nil
}

func infer(r request) error {
	f := r.flags
	maxOut, e := strconv.Atoi(f["max-output-tokens"])
	if e != nil || maxOut <= 0 || f["artifact"] == "" {
		return usage
	}
	p, e := r.plan(f["grant"])
	if e != nil {
		return e
	}
	root, e := projects.Workspace(r.ctx, r.db, f["project"])
	if e != nil {
		return e
	}
	output, e := bindArtifact(root, f["artifact"])
	if e != nil {
		return e
	}
	defer output.close()
	if !output.available() {
		return d.New(d.Permission, nil)
	}
	prompt, e := readInferenceFile(f["prompt"], inference.MaxPrompt)
	if e != nil {
		return e
	}
	format := f["format"]
	if format == "" {
		format = "text"
	}
	result, e := p.Run(r.ctx, r.db, inference.Attempt{Task: f["task"], Label: f["label"], Check: f["check-label"]},
		inference.Request{Prompt: string(prompt), MaxOutput: maxOut, Format: format}, output.save)
	if result.Run == "" {
		var failure inference.Failure
		if !errors.As(e, &failure) {
			return e
		}
		if err := json.NewEncoder(r.out).Encode(struct {
			Version int               `json:"schema_version"`
			Failure inference.Failure `json:"failure"`
		}{1, failure}); err != nil {
			return err
		}
		switch failure {
		case inference.Invalid, inference.Unsupported:
			return usage
		case inference.Storage:
			return d.New(d.Storage, e)
		case inference.Timeout, inference.Cancelled:
			return d.New(d.Execution, e)
		default:
			return d.New(d.Permission, e)
		}
	}
	if err := json.NewEncoder(r.out).Encode(result); err != nil {
		return err
	}
	if result.Status == "uncertain" {
		return d.New(d.Uncertain, e)
	}
	if result.Failure == inference.Storage {
		return d.New(d.Storage, e)
	}
	if e != nil {
		return d.New(d.Execution, e)
	}
	return nil
}

// Check before spending a reservation, then use exclusive creation for the
// actual write. A concurrent writer never loses its file.
func (a artifactBinding) available() bool {
	if _, e := a.dir.Lstat(a.name); !errors.Is(e, os.ErrNotExist) {
		return false
	}
	// Preserve parent components so a missing directory followed by ".."
	// cannot pass the preflight check and consume a reservation.
	parent, leaf := filepath.Split(a.name)
	if leaf == "" || leaf == "." || leaf == ".." {
		return false
	}
	if parent == "" {
		parent = "."
	}
	info, e := a.dir.Stat(parent)
	return e == nil && info.IsDir() && a.current()
}

func (a artifactBinding) save(text string) error {
	if !a.current() {
		return inference.Artifact
	}
	f, e := a.dir.OpenFile(a.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return inference.Artifact
	}
	_, e = f.WriteString(text)
	if closeErr := f.Close(); e != nil || closeErr != nil || a.digest() != fmt.Sprintf("%x", sha256.Sum256([]byte(text))) {
		return inference.Artifact
	}
	return nil
}
