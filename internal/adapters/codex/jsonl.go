// Package codex observes only explicitly supplied codex exec --json records.
// Format: https://developers.openai.com/codex/noninteractive/
package codex

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/observation"
)

type Adapter struct{}

func (Adapter) Describe() adapters.Descriptor {
	return adapters.Descriptor{Component: contracts.Component{SchemaVersion: 1, ID: "codex-jsonl", Version: "1.0.0"}, Observed: adapters.Set(adapters.Tokens)}
}

func Decode(b []byte) (observation.Fact, error) {
	return new(Stream).Decode(b)
}

// Stream retains at most one candidate for an explicit cooperative import.
type Stream struct {
	Call      *observation.ToolCall
	Ambiguous bool
	active    bool
}

func (s *Stream) Decode(b []byte) (observation.Fact, error) {
	var msg struct {
		Item  jsontext.Value `json:"item"`
		Type  string         `json:"type"`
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
	case "turn.started":
		s.active = true
		f.Kind = msg.Type
	case "turn.failed", "error":
		s.active = false
		f.Kind = msg.Type
	case "turn.completed":
		s.active = false
		f.Kind = msg.Type
		u := msg.Usage
		f.Counts = observation.Counts{u.Input, u.Cached, u.Output, u.Reasoning}
	case "item.started", "item.updated":
	case "item.completed":
		if msg.Item != nil {
			s.observeCall(msg.Item)
		}
	default:
		return f, observation.Invalid
	}
	return f, nil
}

func (s *Stream) observeCall(raw jsontext.Value) {
	var item struct {
		Type   string         `json:"type"`
		Server string         `json:"server"`
		Tool   string         `json:"tool"`
		Result jsontext.Value `json:"result"`
	}
	if json.Unmarshal(raw, &item) != nil || item.Type != "mcp_tool_call" || item.Server != "menger" {
		return
	}
	var v struct {
		Content struct {
			Version int `json:"schema_version"`
			Steps   []struct {
				Index int    `json:"index"`
				Task  string `json:"task_id"`
				Run   string `json:"run_id"`
				Step  string `json:"step_id"`
				Check string `json:"check_id"`
			} `json:"steps"`
		} `json:"structured_content"`
	}
	if !s.active || json.Unmarshal(item.Result, &v) != nil || v.Content.Version != 1 || len(v.Content.Steps) != 1 || v.Content.Steps[0].Index != 1 {
		s.Ambiguous = true
		return
	}
	ref := v.Content.Steps[0]
	c := observation.ToolCall{Name: item.Tool, Task: ref.Task, Run: ref.Run, Step: ref.Step, Check: ref.Check}
	if s.Call != nil && *s.Call != c {
		s.Ambiguous = true
	}
	s.Call = &c
}
