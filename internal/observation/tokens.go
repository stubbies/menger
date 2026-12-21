package observation

import (
	"math"
	"reflect"
)

type Totals struct {
	Values     Counts   `json:"values"`
	Seen       [4]int64 `json:"seen"`
	Samples    int64    `json:"samples"`
	Incomplete bool     `json:"incomplete"`
}

type Counter struct {
	Totals
	last       Counts
	seq        uint64
	previous   Counts
	cumulative bool
}

// Sequence numbers are source-local. Accept immediate redelivery only.
// A reset requires a new counter and a separate source interval.
func (c *Counter) Add(seq uint64, v Counts, cumulative bool) error {
	if seq == c.seq && seq > 0 && reflect.DeepEqual(c.previous, v) && c.cumulative == cumulative {
		return nil
	}
	if seq != c.seq+1 || c.seq > 0 && cumulative != c.cumulative {
		return Invalid
	}
	if v[Input] != nil && v[Cached] != nil && *v[Cached] > *v[Input] || v[Reasoning] != nil && v[Output] != nil && *v[Reasoning] > *v[Output] {
		return Invalid
	}
	next := *c
	for i, n := range v {
		if n == nil {
			continue
		}
		delta := *n
		if delta < 0 {
			return Invalid
		}
		if cumulative && c.last[i] != nil {
			delta -= *c.last[i]
		}
		if delta < 0 {
			return Invalid
		}
		if c.Values[i] != nil {
			if *c.Values[i] > math.MaxInt64-delta {
				return Invalid
			}
			delta += *c.Values[i]
		}
		next.Values[i] = &delta
		next.last[i] = n
		next.Seen[i]++
	}
	next.Samples++
	next.seq = seq
	next.previous = v
	next.cumulative = cumulative
	*c = next
	return nil
}
