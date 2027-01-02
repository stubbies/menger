package inference

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
)

type client struct {
	g        grant
	key      string
	approved func(context.Context) (bool, error)
}

func (c *client) checkApproval(ctx context.Context) Failure {
	ok, err := c.approved(ctx)
	switch {
	case ctx.Err() != nil:
		return contextFailure(ctx)
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	case errors.Is(err, context.Canceled):
		return Cancelled
	case err != nil:
		return Storage
	case !ok:
		return Denied
	default:
		return ""
	}
}

func contextFailure(ctx context.Context) Failure {
	if ctx.Err() == context.DeadlineExceeded {
		return Timeout
	}
	if ctx.Err() != nil {
		return Cancelled
	}
	return Unavailable
}

func newTransport() *http.Transport {
	// HTTP/2 can retry refused streams within RoundTrip. A fresh HTTP/1
	// connection per request also rules out retries on stale connections.
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	return &http.Transport{Protocols: &protocols, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32768}
}

// One direct round trip, including for model discovery. No environment proxy,
// redirect handling, credential forwarding or fallback provider.
func (c *client) call(ctx context.Context, path string, payload, output any) Failure {
	method := "GET"
	var body io.Reader
	if payload != nil {
		data, e := json.Marshal(payload)
		if e != nil {
			return Invalid
		}
		method = "POST"
		body = bytes.NewReader(data)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.g.Endpoint+path, body)
	if e != nil {
		return Invalid
	}
	if body != nil {
		req.GetBody = nil // NewRequest makes bytes.Reader replayable.
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	tr := newTransport()
	if f := c.checkApproval(ctx); f != "" {
		return f
	}
	resp, e := tr.RoundTrip(req)
	if e != nil {
		return contextFailure(ctx)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return Credential
	case 404:
		return MissingModel
	case 408, 504:
		return Timeout
	case 429:
		return RateLimit
	default:
		if resp.StatusCode >= 500 {
			return Unavailable
		}
		return Rejected
	}
	const limit = 2 << 20
	data, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil {
		return contextFailure(ctx)
	}
	if len(data) > limit || json.Unmarshal(data, output) != nil {
		return Malformed
	}
	return ""
}

type message struct {
	Role    string  `json:"role"`
	Content *string `json:"content"`
}

func messages(q Request) []message { return []message{{Role: "user", Content: &q.Prompt}} }

func finish(m message, reason string, a completion) (completion, Failure) {
	switch reason {
	case "length":
		return a, Truncated
	case "stop":
		if m.Role != "assistant" || m.Content == nil || *m.Content == "" {
			return completion{}, Malformed
		}
		a.text = *m.Content
		return a, ""
	case "content_filter", "tool_calls", "function_call":
		return a, Rejected
	default:
		return completion{}, Malformed
	}
}
