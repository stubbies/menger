package observation

import (
	"context"
	"io"
	"strings"
	"testing"
)

func fake(b []byte) (Fact, error) {
	if string(b) != "ok\n" {
		return Fact{}, Invalid
	}
	return Fact{Kind: "ok"}, nil
}

func accept(Fact) error { return nil }

func TestFrames(t *testing.T) {
	c, e := Read(t.Context(), io.NopCloser(strings.NewReader("ok\nbad\nok")), fake, accept)
	if e != nil || c.Accepted != 1 || c.Skipped != 2 || !c.Incomplete {
		t.Fatal(c, e)
	}
	if _, e = Read(t.Context(), io.NopCloser(strings.NewReader(strings.Repeat("x", MaxLine+1))), fake, accept); e == nil {
		t.Fatal("oversize")
	}
	ctx, cancel := context.WithCancel(t.Context())
	c, e = Read(ctx, io.NopCloser(strings.NewReader("ok\nok\n")), fake, func(Fact) error { cancel(); return nil })
	if c.Accepted != 1 || e == nil {
		t.Fatal(c, e)
	}
}

func FuzzStream(f *testing.F) {
	f.Add("ok\n")
	f.Fuzz(func(t *testing.T, s string) { Read(t.Context(), io.NopCloser(strings.NewReader(s)), fake, accept) })
}

func BenchmarkFrames(b *testing.B) {
	s := strings.Repeat("ok\n", 1000)
	for b.Loop() {
		Read(b.Context(), io.NopCloser(strings.NewReader(s)), fake, accept)
	}
}
