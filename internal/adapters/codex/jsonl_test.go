package codex

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/adapters"
)

func TestDecode(t *testing.T) {
	if !(Adapter{}).Describe().Observed.Supports(adapters.Tokens) {
		t.Fatal("tokens")
	}
	f, e := Decode([]byte(`{"type":"turn.completed","usage":{"input_tokens":0,"output_tokens":5},"text":"SECRET"}`))
	b, _ := json.Marshal(f)
	if e != nil || *f.Counts[0] != 0 || f.Counts[1] != nil || strings.Contains(string(b), "SECRET") {
		t.Fatal(e, f)
	}
	if _, e = Decode([]byte(`{"type":"new"}`)); e == nil {
		t.Fatal("unknown")
	}
}
