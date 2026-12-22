package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join("..", "benchmark", "testdata")
	path := func(name string) string { return filepath.Join(root, name) }
	args := []string{"benchmark", "validate", "--config", path("config.yaml"), "--project", "example", "--manifest", path("benchmark.json"), "--dataset", path("dataset.json"), "--inputs", path("inputs"), "--answers", path("answers")}
	run := func(argv []string, want int) {
		t.Helper()
		var out, diag bytes.Buffer
		code := Run(argv, &out, &diag, "dev", func() (int, error) { t.Fatal("initialized storage"); return 0, nil })
		if code != want || strings.Contains(diag.String(), "SECRET") {
			t.Fatal(code, diag.String())
		}
		if want == 0 {
			if out.String() != `{"cases":2,"measured_trials":12,"warmup_trials":4,"total_trials":16}`+"\n" || diag.Len() != 0 {
				t.Fatal(out.String(), diag.String())
			}
		} else if out.Len() != 0 || diag.Len() == 0 {
			t.Fatal(out.String(), diag.String())
		}
	}
	run(args, 0)
	run(args[:len(args)-2], 2)
	run(append(args, "--project", "SECRET"), 2)
	run(append(args, "--", "SECRET"), 2)
	invalid := append([]string(nil), args...)
	invalid[5] = "SECRET"
	run(invalid, 2)
	invalid = append([]string(nil), args...)
	invalid[7] = path("SECRET")
	run(invalid, 1)
	if a, e := os.ReadDir(home); e != nil || len(a) != 0 {
		t.Fatal(a, e)
	}
}

func TestReportRequiresProjectAndStudy(t *testing.T) {
	for _, args := range [][]string{
		{"benchmark", "report", "--config", "missing", "--study", "study"},
		{"benchmark", "report", "--project", "project", "--study", "study"},
		{"benchmark", "report", "--project", "project", "--study", "study", "--config", "missing", "--rerun"},
	} {
		var out, diag bytes.Buffer
		if code := Run(args, &out, &diag, "dev", nil); code != 2 || out.Len() != 0 {
			t.Fatal(code, out.String())
		}
	}
}
