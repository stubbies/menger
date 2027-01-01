package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestMCPProcess(t *testing.T) {
	home := t.TempDir()
	cfg := home + "/cfg"
	write(t, cfg, "version: 1")
	db, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	p, e := projects.Register(t.Context(), db, t.TempDir(), "demo")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	args := []string{"mcp", "serve", "--config", cfg, "--project", p}
	invoke(t, home, 2, "", "usage", args[:4]...)
	invoke(t, home, 2, "", "usage", "mcp", "chatgpt", "--config", cfg, "--project", p)
	invoke(t, home, 2, "", "usage", append(args, "--access", "SECRET")...)
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"HOME=" + home, "MENGER_TEST_CLI=1"}
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","method":"initialize","params":{"clientInfo":{"name":"SECRET","version":"1"},"protocolVersion":"2025-11-25","capabilities":{}},"id":1}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","method":"tools/list","id":2}
`)
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	if e = cmd.Run(); e != nil || diag.Len() != 0 || strings.Contains(out.String(), "SECRET") {
		t.Fatal(e, out.String(), diag.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !json.Valid([]byte(lines[0])) || !json.Valid([]byte(lines[1])) || !strings.Contains(lines[0], "protocolVersion") || !strings.Contains(lines[1], `"tools":[]`) {
		t.Fatal(out.String())
	}
}
