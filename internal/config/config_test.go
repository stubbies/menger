package config

import (
	"log/slog"
	"strings"
	"testing"
)

const fixture = "version: 1\nlog_level: debug\n"

func TestDecode(t *testing.T) {
	for level, want := range map[string]slog.Level{"debug": -4, "info": 0, "warn": 4, "error": 8} {
		if c, e := Decode(strings.NewReader("version: 1\nlog_level: " + level)); e != nil || c.Level != want {
			t.Fatal(level, c, e)
		}
	}
	limit := "version: 1" + strings.Repeat(" ", MaxSize-10)
	if c, e := Decode(strings.NewReader(limit)); e != nil || c.Level != slog.LevelInfo {
		t.Fatal(c, e)
	}
	for _, s := range []string{"", "[]", "version: 2", "version: '1'", "version: true", fixture + "---\n", fixture + "SECRET: foo", fixture + "version: 1", "version: &v 1\nlog_level: *v", "version: 1\n<<: {}", "version: 1\nlog_level: 1", "version: 1\nlog_level: SECRET", limit + " "} {
		if _, e := Decode(strings.NewReader(s)); e == nil || e.Error() != "invalid_config" {
			t.Fatalf("invalid input accepted or exposed: %v", e)
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{fixture, "[", "*x", "!!map"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { Decode(strings.NewReader(s)) })
}

func BenchmarkDecode(b *testing.B) {
	for b.Loop() {
		if _, e := Decode(strings.NewReader(fixture)); e != nil {
			b.Fatal(e)
		}
	}
}
