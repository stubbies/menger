package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestFlags(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, c := range []struct {
		arg, want string
		status    int
	}{{"--help", "menger", 0}, {"--version", "dev", 0}, {"--SECRET", "", 2}} {
		var out, diag bytes.Buffer
		if Run([]string{c.arg}, &out, &diag, "dev", nil) != c.status || !strings.Contains(out.String(), c.want) || strings.Contains(diag.String(), "SECRET") || (diag.Len() > 0) != (c.status != 0) {
			t.Fatal(c, out.String(), diag.String())
		}
	}
	if entries, e := os.ReadDir(home); e != nil || len(entries) > 0 {
		t.Fatal(entries, e)
	}
}
