// Package claude observes Claude Code's noninteractive stream-json output.
package claude

import (
	"encoding/json/v2"
	"math"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/observation"
)

type Adapter struct{}

func (Adapter) Describe() adapters.Descriptor {
	return adapters.Descriptor{Component: contracts.Component{SchemaVersion: 1, ID: "claude-code-stream", Version: "1.0.0"}, Observed: adapters.Set(adapters.Tokens)}
}

func Decode(b []byte) (observation.Fact, error) {
	var v struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		Failed  *bool  `json:"is_error"`
		Usage   struct {
			Input  *int64 `json:"input_tokens"`
			Read   *int64 `json:"cache_read_input_tokens"`
			Write  *int64 `json:"cache_creation_input_tokens"`
			Output *int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	var f observation.Fact
	if json.Unmarshal(b, &v) != nil {
		return f, observation.Invalid
	}
	switch v.Type {
	case "system":
		if v.Subtype == "init" {
			f.Kind = "turn.started"
		}
	case "assistant", "user", "stream_event", "rate_limit_event", "tool_progress", "tool_use_summary":
	case "result":
		switch v.Subtype {
		case "success":
			if v.Failed == nil {
				return f, observation.Invalid
			}
			f.Kind = "turn.completed"
			if *v.Failed {
				f.Kind = "turn.failed"
			}
		case "error_during_execution", "error_max_turns", "error_max_budget_usd", "error_max_structured_output_retries":
			f.Kind = "turn.failed"
		default:
			return f, observation.Invalid
		}
		// Claude reports uncached input separately from cache reads and writes.
		// Never synthesize a total when one constituent is unknown.
		u := v.Usage
		total := int64(0)
		complete := true
		for _, n := range []*int64{u.Input, u.Read, u.Write} {
			if n == nil {
				complete = false
				continue
			}
			if *n < 0 || *n > math.MaxInt64-total {
				return f, observation.Invalid
			}
			total += *n
		}
		if complete {
			f.Counts[observation.Input] = &total
		}
		f.Counts[observation.Cached] = u.Read
		f.Counts[observation.Output] = u.Output
	default:
		return f, observation.Invalid
	}
	return f, nil
}
