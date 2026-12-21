package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/storage"
)

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestExport(t *testing.T) {
	r := setup(t)
	r.flags["label"] = "SECRET"
	r.flags["source"] = "codex"
	r.flags["format"] = "jsonl"
	if e := capture(r, io.NopCloser(strings.NewReader(turn+turn))); e != nil {
		t.Fatal(e)
	}
	dump := func() string {
		var out bytes.Buffer
		r.out = &out
		if e := export(r); e != nil {
			t.Fatal(e)
		}
		return out.String()
	}
	s := dump()
	if strings.Contains(s, "SECRET") || s != dump() {
		t.Fatal("unstable or unsafe")
	}
	raw, e := os.ReadFile("../../schemas/export.json")
	if e != nil {
		t.Fatal(e)
	}
	doc, e := js.UnmarshalJSON(bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	c := js.NewCompiler()
	c.AssertFormat()
	if e = c.AddResource("urn:export", doc); e != nil {
		t.Fatal(e)
	}
	schema, e := c.Compile("urn:export")
	if e != nil {
		t.Fatal(e)
	}
	v, e := js.UnmarshalJSON(strings.NewReader(s))
	if e != nil {
		t.Fatal(e)
	}
	if e = schema.Validate(v); e != nil {
		t.Fatal(e)
	}
	var f ledger.Fact
	if e = json.Unmarshal([]byte(s), &f); e != nil || *f.Tokens.Values[0] != 20 {
		t.Fatal(e)
	}
	r.out = broken{}
	if export(r) == nil {
		t.Fatal("broken pipe")
	}
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	r.ctx = ctx
	if export(r) == nil {
		t.Fatal("cancel")
	}
}

func TestSnapshot(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	db, e := storage.Open(ctx, home)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO projects VALUES('p','name','root')"); e != nil {
		t.Fatal(e)
	}
	other, e := storage.Existing(ctx, home, false)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if _, e = ledger.Start(ctx, db, "p", "", "a", "b", "execute"); e != nil {
		t.Fatal(e)
	}
	ch := make(chan error, 1)
	n := 0
	e = ledger.Facts(ctx, db, "p", "", "", func(f ledger.Fact) error {
		n++
		go func() { _, e := ledger.Start(ctx, other, "p", "", "c", "d", "execute"); ch <- e }()
		return nil
	})
	if err := <-ch; err != nil || e != nil || n != 1 {
		t.Fatal(err, e, n)
	}
}
