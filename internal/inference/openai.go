package inference

import (
	"context"

	"github.com/stubbies/menger/internal/observation"
)

// OpenAI-compatible Chat Completions, one non-streaming text choice.
type openAI struct{}

func (openAI) capabilities(_ context.Context, c *client) (Capabilities, Failure) {
	return Capabilities{Text: true, MaxOutput: c.g.MaxOutput}, ""
}

func (openAI) complete(ctx context.Context, c *client, q Request) (completion, Failure) {
	body := map[string]any{"model": c.g.Model, "messages": messages(q), "max_completion_tokens": q.MaxOutput, "stream": false}
	var response struct {
		Model   string `json:"model"`
		Choices []struct {
			Message message `json:"message"`
			Finish  string  `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			Input  *int64 `json:"prompt_tokens"`
			Output *int64 `json:"completion_tokens"`
			Prompt struct {
				Cached *int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			Completion struct {
				Reasoning *int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if f := c.call(ctx, "/v1/chat/completions", body, &response); f != "" {
		return completion{}, f
	}
	if response.Model != c.g.Model {
		return completion{}, Mismatch
	}
	if len(response.Choices) != 1 {
		return completion{}, Malformed
	}
	choice, u := response.Choices[0], response.Usage
	return finish(choice.Message, choice.Finish, completion{counts: observation.Counts{u.Input, u.Prompt.Cached, u.Output, u.Completion.Reasoning}})
}
