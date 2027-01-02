package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stubbies/menger/internal/inference"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestInferCLI(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FIXTURE_KEY", "SECRET-key")
	ctx := t.Context()
	db, e := storage.Open(ctx, home)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	project, e := projects.Register(ctx, db, workspace, "demo")
	if e != nil {
		t.Fatal(e)
	}
	write := func(path, text string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(home+"/cfg", "version: 1\nlog_level: debug")
	write(home+"/input", "SECRET prompt")
	write(workspace+"/expected", "SECRET output")
	var hits atomic.Int32
	digest := strings.Repeat("b", 64)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/v1/chat/completions":
			io.WriteString(w, `{"model":"demo-v1","choices":[{"message":{"role":"assistant","content":"SECRET output"},"finish_reason":"stop"}],"usage":{"prompt_tokens":0,"completion_tokens":2}}`)
		case "/api/tags":
			fmt.Fprintf(w, `{"models":[{"name":"demo:v1","digest":"%s"}]}`, digest)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"]}`)
		case "/api/chat":
			io.WriteString(w, `{"model":"demo:v1","message":{"role":"assistant","content":"SECRET output"},"done":true,"done_reason":"stop"}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer s.Close()
	call := func(want int, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		code := Run(append(args, "--config", home+"/cfg", "--project", project), &out, &diag, "dev", nil)
		if code != want || strings.Contains(out.String()+diag.String(), "SECRET") || strings.Contains(out.String()+diag.String(), s.URL) {
			t.Fatal(code, out.String(), diag.String())
		}
		return strings.TrimSpace(out.String())
	}
	var task string
	for _, backend := range []string{"openai", "ollama"} {
		file := home + "/" + backend
		model := `"credential_env":"FIXTURE_KEY","model":"demo-v1"`
		if backend == "ollama" {
			model = fmt.Sprintf(`"credential_env":"none","model":"demo:v1","digest":"%s"`, digest)
			t.Setenv("FIXTURE_KEY", "")
		}
		write(file, fmt.Sprintf(`{"schema_version":1,"project_id":"%s","provider":"%s","endpoint":"%s",%s,"timeout_ms":5000,"max_output_tokens":30,"max_calls":3}`, project, backend, s.URL, model))
		args := []string{"infer", "--prompt", home + "/input", "--grant", file, "--max-output-tokens", "10"}
		if task == "" {
			args = append(args, "--label", "demo", "--check-label", "exact")
		} else {
			args = append(args, "--task", task)
		}
		dest := "result-" + backend
		if !strings.Contains(call(1, append(args, "--artifact", dest)...), "inference_denied") {
			t.Fatal("missing denial")
		}
		pin := call(0, "provider", "enable", "--file", file)
		call(1, append(args, "--artifact", "expected")...)
		call(1, append(args, "--artifact", "missing/../output")...)
		call(2, append(args, "--artifact", "../other")...)
		raw := call(0, append(args, "--artifact", dest)...)
		var result inference.Result
		if e = json.Unmarshal([]byte(raw), &result); e != nil || result.Pin != pin || result.Provider != backend || result.Status != "completed" || result.Usage.Incomplete != (backend == "ollama") {
			t.Fatal(e, raw)
		}
		if task != "" && task != result.Task {
			t.Fatal("task changed")
		}
		task = result.Task
		info, e := os.Stat(workspace + "/" + dest)
		if e != nil || info.Mode().Perm() != 0600 {
			t.Fatal(e, info)
		}
		var out, diag bytes.Buffer
		code := Run([]string{"verify", "--config", home + "/cfg", "--project", project, "--run", result.Run, "--verifier", "cmp-v1", "--artifact", dest, "--", "cmp", "-s", dest, "expected"}, &out, &diag, "dev", nil)
		if code != 0 || !strings.Contains(out.String(), "verified") {
			t.Fatal(code, out.String(), diag.String())
		}
		if !strings.Contains(call(0, "inspect", "--run", result.Run), pin) {
			t.Fatal("missing identity")
		}
		call(0, "provider", "disable", "--pin", pin)
		call(1, "provider", "disable", "--pin", pin)
		call(1, append(args, "--artifact", "another")...)
	}
	if hits.Load() != 4 {
		t.Fatal("unexpected network activity", hits.Load())
	}
	h, e := ledger.History(ctx, db, project, 0, 10)
	if e != nil || len(h) != 2 || h[0].Verdict != "verified" || h[1].Verdict != "verified" || h[1].Attempt != 2 {
		t.Fatal(e, h)
	}
	call(0, "export", "--format", "jsonl")
	call(0, "usage", "--format", "json")
}
