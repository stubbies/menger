package observation

import (
	"bufio"
	"context"
	"errors"
	"io"
)

const MaxLine = 1 << 20

var Invalid = errors.New("invalid observation")

type Field uint8

const (
	Input Field = iota
	Cached
	Output
	Reasoning
)

type Counts [4]*int64
type Fact struct {
	Kind   string
	Counts Counts
}

type Decoder func([]byte) (Fact, error)
type Sink func(Fact) error
type Coverage struct {
	Accepted, Skipped int
	Incomplete        bool
}

// Synchronous delivery applies backpressure. Close the owned input to
// interrupt a blocked read on cancellation.
func Read(ctx context.Context, in io.ReadCloser, decode Decoder, sink Sink) (c Coverage, err error) {
	stop := context.AfterFunc(ctx, func() { in.Close() })
	defer stop()
	r := bufio.NewReaderSize(in, MaxLine+1)
	for {
		if ctx.Err() != nil {
			c.Incomplete = true
			return c, ctx.Err()
		}
		b, e := r.ReadSlice('\n')
		if e == io.EOF && len(b) == 0 {
			return c, nil
		}
		if e != nil {
			c.Incomplete = true
			c.Skipped++
			if e == io.EOF {
				return c, nil
			}
			return c, e
		}
		v, e := decode(b)
		if e != nil {
			c.Skipped++
			c.Incomplete = true
			continue
		}
		if v.Kind == "" {
			continue
		}
		if e = sink(v); e != nil {
			c.Incomplete = true
			return c, e
		}
		c.Accepted++
	}
}

// ToolCall carries only a local operation and the host's opaque references.
// A client claim must be checked against the selected project's ledger.
type ToolCall struct {
	Name, Task, Run, Step, Check string
}
