// Package gemini observes Gemini CLI's noninteractive stream-json output.
package gemini

import (
	"encoding/json/v2"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/observation"
)

type Adapter struct{}

func (Adapter) Describe() adapters.Descriptor {
	return adapters.Descriptor{Component: contracts.Component{SchemaVersion: 1, ID: "gemini-cli-stream", Version: "1.0.0"}, Observed: adapters.Set(adapters.Tokens)}
}

func Decode(b []byte) (observation.Fact, error) {
	var v struct {
		Type     string `json:"type"`
		Status   string `json:"status"`
		Severity string `json:"severity"`
		Stats    struct {
			Input  *int64 `json:"input_tokens"`
			Cached *int64 `json:"cached"`
			Output *int64 `json:"output_tokens"`
		} `json:"stats"`
	}
	var f observation.Fact
	if json.Unmarshal(b, &v) != nil {
		return f, observation.Invalid
	}
	switch v.Type {
	case "init":
		f.Kind = "turn.started"
	case "message", "tool_use", "tool_result":
	case "error":
		switch v.Severity {
		case "error":
			f.Kind = "error"
		case "warning":
		default:
			return f, observation.Invalid
		}
	case "result":
		switch v.Status {
		case "success":
			f.Kind = "turn.completed"
		case "error":
			f.Kind = "turn.failed"
		default:
			return f, observation.Invalid
		}
		f.Counts = observation.Counts{v.Stats.Input, v.Stats.Cached, v.Stats.Output, nil}
	default:
		return f, observation.Invalid
	}
	return f, nil
}
