package observation

import (
	"math"
	"testing"
)

func value(n int64) *int64 { return &n }

func TestCounter(t *testing.T) {
	var c Counter
	for _, x := range []Counts{{value(10), value(4)}, {value(13), value(5), value(0)}} {
		n := c.seq + 1
		if c.Add(n, x, true) != nil || c.Add(n, x, true) != nil {
			t.Fatal(n)
		}
	}
	if c.Samples != 2 || *c.Values[Input] != 13 || c.Seen[Output] != 1 || c.Values[Reasoning] != nil {
		t.Fatal(c)
	}
	for _, n := range []uint64{2, 3} {
		if c.Add(n, Counts{value(4)}, true) == nil {
			t.Fatal("reset/conflict")
		}
	}
	var a Counter
	if a.Add(1, Counts{value(math.MaxInt64)}, false) != nil || a.Add(2, Counts{value(1)}, false) == nil || a.Add(2, Counts{value(1), value(2)}, false) == nil {
		t.Fatal("overflow or subset")
	}
}
