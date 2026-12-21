// Package codex observes only explicitly supplied codex exec --json records.
// Format: https://developers.openai.com/codex/noninteractive/
package codex

import (
	"encoding/json"
	"strings"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/observation"
)

type Adapter struct{}

func (Adapter) Describe() adapters.Descriptor {
	return adapters.Descriptor{Component: contracts.Component{SchemaVersion: 1, ID: "codex-jsonl", Version: "1.0.0"}, Observed: adapters.Set(adapters.Tokens)}
}

func Decode(b []byte) (observation.Fact, error) {
	var msg struct {
		Type  string `json:"type"`
		Usage struct {
			Input     *int64 `json:"input_tokens"`
			Cached    *int64 `json:"cached_input_tokens"`
			Output    *int64 `json:"output_tokens"`
			Reasoning *int64 `json:"reasoning_output_tokens"`
		} `json:"usage"`
	}
	var f observation.Fact
	if json.Unmarshal(b, &msg) != nil {
		return f, observation.Invalid
	}
	switch msg.Type {
	case "thread.started":
		return f, nil
	case "turn.started", "turn.failed", "error":
		f.Kind = msg.Type
	case "turn.completed":
		f.Kind = msg.Type
		u := msg.Usage
		f.Counts = observation.Counts{u.Input, u.Cached, u.Output, u.Reasoning}
	default:
		if !strings.HasPrefix(msg.Type, "item.") {
			return f, observation.Invalid
		}
	}
	return f, nil
}
