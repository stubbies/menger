package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("MENGER_TEST_CLI") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func invoke(t *testing.T, home string, status int, result, code string, args ...string) {
	t.Helper()
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "MENGER_TEST_CLI=1"}
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != status || !strings.Contains(out.String(), result) || status != 0 && out.Len() != 0 || !strings.Contains(diag.String(), code) || code == "" && diag.Len() != 0 || strings.Contains(diag.String(), "SECRET") {
		t.Fatalf("status %v, stdout=%q stderr=%q", err, out.String(), diag.String())
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if e := os.WriteFile(path, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestValidate(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(t.TempDir(), "SECRET")
	invoke(t, home, 0, "config validate", "", "--help")
	invoke(t, home, 0, "dev", "", "--version")
	invoke(t, home, 2, "", "usage", "--SECRET")
	invoke(t, home, 2, "", "usage", "config", "validate")
	invoke(t, home, 2, "", "usage", "config", "validate", "--config", p, "SECRET")
	args := []string{"config", "validate", "--config", p}
	invoke(t, home, 1, "", "permission", args...)
	invoke(t, home, 1, "", "permission", "config", "validate", "--config", home)
	write(t, p, "version: SECRET")
	invoke(t, home, 2, "", "invalid_config", args...)
	write(t, p, "version: 1")
	invoke(t, home, 0, "configuration valid", "", args...)
	write(t, p, "version: 1\nlog_level: debug")
	invoke(t, home, 0, "configuration valid", "DEBUG", args...)
	if entries, e := os.ReadDir(home); e != nil || len(entries) > 0 {
		t.Fatal(entries, e)
	}
}
