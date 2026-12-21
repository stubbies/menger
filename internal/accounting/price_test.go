package accounting

import (
	"github.com/stubbies/menger/internal/observation"
	"math"
	"strings"
	"testing"
)

func num(v int64) *int64 { return &v }

const price = `{"version":1,"source":"fixture","currency":"USD","category":"estimated","unit":"per_million_tokens","micros":500000,"from":"2026-01-01T00:00:00Z","until":"2027-01-01T00:00:00Z"}`

func TestPrice(t *testing.T) {
	p, e := Parse(strings.NewReader(price))
	if e != nil {
		t.Fatal(e)
	}
	var c observation.Counter
	if n, e := p.Amount(p.From, c.Totals); n != nil || e != nil {
		t.Fatal(n, e)
	}
	if e = c.Add(1, observation.Counts{num(1), num(1), num(2), num(1)}, false); e != nil {
		t.Fatal(e)
	}
	if n, e := p.Amount(p.From, c.Totals); e != nil || *n != 2 {
		t.Fatal(n, e)
	}
	if _, e = p.Amount(p.Until, c.Totals); e == nil {
		t.Fatal("expired")
	}
	if _, e = scale(math.MaxInt64, 2, 1); e == nil {
		t.Fatal("overflow")
	}
	p.Micros = num(0)
	if n, e := p.Amount(p.From, c.Totals); e != nil || *n != 0 {
		t.Fatal(n, e)
	}
}
