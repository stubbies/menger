package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

const turn = `{"type":"turn.started"}
{"type":"item.completed","content":"SECRET"}
{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":3,"output_tokens":0}}
`

func TestObserve(t *testing.T) {
	for _, s := range []string{turn + turn, turn + "{", turn + "{\"type\":\"turn.failed\"}\n", turn + "{}\n"} {
		r := setup(t)
		r.flags["source"] = "codex"
		e := capture(r, io.NopCloser(strings.NewReader(s)))
		if (e == nil) != (s == turn+turn) || bytes.Contains(r.out.(*bytes.Buffer).Bytes(), []byte("SECRET")) {
			t.Fatal(e, r.out)
		}
		var n int
		var reasoning *int
		if err := r.db.QueryRow("SELECT input,reasoning FROM measurements").Scan(&n, &reasoning); err != nil || reasoning != nil || e == nil && n != 20 {
			t.Fatal(err, n)
		}
	}
}

func TestRepeatedCompletion(t *testing.T) {
	r := setup(t)
	r.flags["source"] = "codex"
	if e := capture(r, io.NopCloser(strings.NewReader(turn+"{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":10}}\n"))); e == nil {
		t.Fatal("unpaired turn accepted")
	}
	var n int
	if e := r.db.QueryRow("SELECT input FROM measurements").Scan(&n); e != nil || n != 10 {
		t.Fatal(n, e)
	}
}
