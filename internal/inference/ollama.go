package inference

import (
	"context"
	"slices"

	"github.com/stubbies/menger/internal/observation"
)

type ollama struct{}

type remote struct {
	Host  string `json:"remote_host"`
	Model string `json:"remote_model"`
}

// Ollama can also advertise cloud models. Only a locally installed tag
// with the approved content digest may receive a prompt.
func (ollama) capabilities(ctx context.Context, c *client) (Capabilities, Failure) {
	caps := Capabilities{Local: true, MaxOutput: c.g.MaxOutput}
	var tags struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
			remote
		} `json:"models"`
	}
	if f := c.call(ctx, "/api/tags", nil, &tags); f != "" {
		return caps, f
	}
	found := false
	for _, m := range tags.Models {
		if m.Name != c.g.Model {
			continue
		}
		if m.remote != (remote{}) {
			return caps, Denied
		}
		if m.Digest != c.g.Digest || found {
			return caps, Mismatch
		}
		found = true
	}
	if !found {
		return caps, MissingModel
	}
	var info struct {
		Capabilities []string `json:"capabilities"`
		remote
	}
	if f := c.call(ctx, "/api/show", map[string]string{"model": c.g.Model}, &info); f != "" {
		return caps, f
	}
	if info.remote != (remote{}) {
		return caps, Denied
	}
	caps.Text = slices.Contains(info.Capabilities, "completion")
	return caps, ""
}

func (ollama) complete(ctx context.Context, c *client, q Request) (completion, Failure) {
	body := map[string]any{"model": c.g.Model, "messages": messages(q), "stream": false, "options": map[string]int{"num_predict": q.MaxOutput}}
	var response struct {
		Model   string  `json:"model"`
		Message message `json:"message"`
		Done    bool    `json:"done"`
		Reason  string  `json:"done_reason"`
		Input   *int64  `json:"prompt_eval_count"`
		Output  *int64  `json:"eval_count"`
		remote
	}
	if f := c.call(ctx, "/api/chat", body, &response); f != "" {
		return completion{}, f
	}
	if response.remote != (remote{}) {
		return completion{}, Denied
	}
	if response.Model != c.g.Model {
		return completion{}, Mismatch
	}
	if !response.Done {
		return completion{}, Malformed
	}
	return finish(response.Message, response.Reason, completion{counts: observation.Counts{observation.Input: response.Input, observation.Output: response.Output}})
}
