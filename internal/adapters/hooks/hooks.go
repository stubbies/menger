// Package hooks reduces native tool callbacks to a single lifecycle fact.
package hooks

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"regexp"

	"github.com/stubbies/menger/internal/observation"
)

const MaxBytes = 64 << 10

var callID = regexp.MustCompile("^[a-zA-Z0-9._:-]{1,256}$")

type Event struct {
	Call string
	Kind string
}

// Read owns one input per short-lived hook process. A blocked stdin may
// ignore Close, so the caller can return even while ReadAll is blocked.
func Read(ctx context.Context, in io.Reader, source string) (Event, error) {
	data := make(chan []byte, 1)
	go func() {
		b, e := io.ReadAll(io.LimitReader(in, MaxBytes+1))
		if e != nil {
			b = nil
		}
		data <- b
	}()
	select {
	case <-ctx.Done():
		return Event{}, ctx.Err()
	case b := <-data:
		return Decode(source, b)
	}
}

func Decode(source string, b []byte) (Event, error) {
	var v struct {
		Name        string         `json:"hook_event_name"`
		ID          string         `json:"tool_use_id"`
		Interrupted bool           `json:"is_interrupt"`
		Action      jsontext.Value `json:"action"`
	}
	if len(b) > MaxBytes || (source != "claude-code" && source != "codex") || json.Unmarshal(b, &v) != nil || !callID.MatchString(v.ID) || v.Action != nil {
		return Event{}, observation.Invalid
	}
	switch v.Name {
	case "PreToolUse":
		return Event{v.ID, "started"}, nil
	case "PostToolUse":
		return Event{v.ID, "completed"}, nil
	case "PostToolUseFailure":
		if source == "claude-code" {
			if v.Interrupted {
				return Event{v.ID, "cancelled"}, nil
			}
			return Event{v.ID, "failed"}, nil
		}
	}
	return Event{}, observation.Invalid
}
