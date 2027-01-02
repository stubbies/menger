package inference

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

const prompt = "SECRET question"
const key = "SECRET-key"
const answer = "SECRET answer"
const aiResponse = `{"model":"demo-v1","choices":[{"message":{"role":"assistant","content":"SECRET answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":0},"completion_tokens_details":{"reasoning_tokens":1}}}`
const localResponse = `{"model":"demo:v1","message":{"role":"assistant","content":"SECRET answer"},"done":true,"done_reason":"stop","prompt_eval_count":0}`
const capabilities = `{"capabilities":["completion"]}`

var digest = strings.Repeat("a", 64)
var tags = `{"models":[{"name":"demo:v1","digest":"` + digest + `"}]}`
var attempt = Attempt{Label: "demo", Check: "independent"}
var request = Request{Prompt: prompt, MaxOutput: 32, Format: "text"}

func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixture(t testing.TB) (*sql.DB, string) {
	t.Helper()
	t.Setenv("TEST_INFERENCE_KEY", key)
	db, e := storage.Open(t.Context(), t.TempDir())
	must(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(t.Context(), db)
	must(t, e)
	p, e := projects.Register(t.Context(), db, t.TempDir(), "demo")
	must(t, e)
	return db, p
}

func policy(p, url, backend string) grant {
	g := grant{Version: 1, Project: p, Provider: backend, Endpoint: url, Model: "demo-v1", Credential: "TEST_INFERENCE_KEY", MaxOutput: 64, MaxCalls: 10, TimeoutMS: 3000}
	if backend == "ollama" {
		g.Model = "demo:v1"
		g.Digest = digest
		g.Credential = "none"
	}
	return g
}

func plan(t testing.TB, g grant) Plan {
	t.Helper()
	b, e := json.Marshal(g)
	must(t, e)
	p, e := Parse(g.Project, b)
	must(t, e)
	return p
}

func approve(t testing.TB, db *sql.DB, g grant) Plan {
	t.Helper()
	p := plan(t, g)
	_, e := p.Enable(t.Context(), db)
	must(t, e)
	return p
}

func server(t testing.TB, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func checkBody(t testing.TB, r *http.Request, model string) {
	t.Helper()
	var body struct {
		Model    string
		Stream   *bool
		Messages []struct{ Role, Content string }
		Max      int `json:"max_completion_tokens"`
		Options  struct {
			Max int `json:"num_predict"`
		}
	}
	if e := json.NewDecoder(r.Body).Decode(&body); e != nil || r.Method != "POST" || body.Model != model || body.Stream == nil || *body.Stream || len(body.Messages) != 1 || body.Messages[0].Role != "user" || body.Messages[0].Content != prompt {
		t.Error("wrong request")
	}
	if model == "demo-v1" {
		if body.Max != 32 || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("hosted options")
		}
	} else if body.Options.Max != 32 || r.Header.Get("Authorization") != "" {
		t.Error("local options")
	}
}

func TestProviders(t *testing.T) {
	db, p := fixture(t)
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" && r.Header.Get("Authorization") != "" {
			t.Error("leaked credential")
		}
		switch r.URL.Path {
		case "/api/tags":
			if r.Method != "GET" {
				t.Error("method")
			}
			io.WriteString(w, tags)
		case "/api/show":
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"model":"demo:v1"}` {
				t.Error("unexpected discovery body")
			}
			io.WriteString(w, capabilities)
		case "/api/chat":
			checkBody(t, r, "demo:v1")
			io.WriteString(w, localResponse)
		case "/v1/chat/completions":
			checkBody(t, r, "demo-v1")
			io.WriteString(w, aiResponse)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	})
	a := attempt
	for _, backend := range []string{"openai", "ollama"} {
		g := policy(p, s.URL, backend)
		provider := approve(t, db, g)
		var got string
		result, e := provider.Run(t.Context(), db, a, request, func(v string) error { got = v; return nil })
		must(t, e)
		if got != answer || result.Status != "completed" || !result.Capabilities.Text || result.Usage.Samples != 1 || result.Model.Name != g.Model {
			t.Fatal(result)
		}
		if backend == "openai" {
			if result.Usage.Incomplete || *result.Usage.Values[0] != 8 || *result.Usage.Values[1] != 0 || *result.Usage.Values[2] != 3 || *result.Usage.Values[3] != 1 {
				t.Fatal(result)
			}
		} else if !result.Capabilities.Local || !result.Usage.Incomplete || *result.Usage.Values[0] != 0 || result.Usage.Values[2] != nil || result.Task != a.Task {
			t.Fatal(result)
		}
		events, e := ledger.Inspect(t.Context(), db, p, result.Run)
		must(t, e)
		if events[0].Model == nil || *events[0].Model != result.Model {
			t.Fatal(events)
		}
		data, _ := json.Marshal([]any{result, events})
		if strings.Contains(string(data), "SECRET") || strings.Contains(string(data), s.URL) {
			t.Fatal("sensitive content in metadata")
		}
		a = Attempt{Task: result.Task}
	}
	h, e := ledger.History(t.Context(), db, p, 0, 10)
	must(t, e)
	if calls.Load() != 4 || len(h) != 2 || h[1].Attempt != 2 || h[0].Verdict != "pending" {
		t.Fatal(calls.Load(), h)
	}
	counts, e := ledger.Purge(t.Context(), db, p, p)
	must(t, e)
	if counts["inference_grants"] != 2 || counts["inference_attempts"] != 2 {
		t.Fatal(counts)
	}
}

func TestLocalRefusals(t *testing.T) {
	db, p := fixture(t)
	var external atomic.Int32
	trap := server(t, func(w http.ResponseWriter, r *http.Request) { external.Add(1) })
	t.Setenv("HTTP_PROXY", trap.URL)
	t.Setenv("HTTPS_PROXY", trap.URL)
	for _, tc := range []struct {
		name, path, body string
		status           int
		want             Failure
		calls            int32
	}{
		{"missing", "/api/tags", `{"models":[]}`, 200, MissingModel, 1},
		{"digest", "/api/tags", strings.Replace(tags, digest, strings.Repeat("b", 64), 1), 200, Mismatch, 1},
		{"cloud-tag", "/api/tags", strings.Replace(tags, `"digest"`, `"remote_host":"SECRET","digest"`, 1), 200, Denied, 1},
		{"cloud-info", "/api/show", `{"capabilities":["completion"],"remote_model":"SECRET"}`, 200, Denied, 2},
		{"unsupported", "/api/show", `{"capabilities":["embedding"]}`, 200, Unsupported, 2},
		{"redirect", "/api/chat", "SECRET", 307, Rejected, 3},
		{"unavailable", "/api/tags", "SECRET", 503, Unavailable, 1},
		{"rate", "/api/chat", "SECRET", 429, RateLimit, 3},
		{"wire", "/api/chat", "SECRET", 200, Malformed, 3},
		{"mismatch", "/api/chat", strings.Replace(localResponse, "demo:v1", "other", 1), 200, Mismatch, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s := server(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path == tc.path {
					w.Header().Set("Location", trap.URL)
					w.WriteHeader(tc.status)
					io.WriteString(w, tc.body)
				} else if r.URL.Path == "/api/tags" {
					io.WriteString(w, tags)
				} else if r.URL.Path == "/api/show" {
					io.WriteString(w, capabilities)
				} else {
					t.Error("unexpected call")
				}
			})
			provider := approve(t, db, policy(p, s.URL, "ollama"))
			result, e := provider.Run(t.Context(), db, attempt, request, func(string) error { t.Fatal("saved failed output"); return nil })
			if e != tc.want || result.Failure != tc.want || calls.Load() != tc.calls || external.Load() != 0 {
				t.Fatal(result, e, calls.Load(), external.Load())
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	db, p := fixture(t)
	for _, backend := range []string{"openai", "ollama"} {
		for _, want := range []Failure{Cancelled, Timeout} {
			ctx, cancel := context.WithCancel(t.Context())
			s := server(t, func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				switch r.URL.Path {
				case "/api/tags":
					io.WriteString(w, tags)
				case "/api/show":
					io.WriteString(w, capabilities)
				default:
					if want == Cancelled {
						cancel()
					}
					select {
					case <-r.Context().Done():
					case <-time.After(5 * time.Second):
						t.Error("request not cancelled")
					}
				}
			})
			g := policy(p, s.URL, backend)
			if want == Timeout {
				g.TimeoutMS = 100
			}
			provider := approve(t, db, g)
			result, e := provider.Run(ctx, db, attempt, request, func(string) error { t.Fatal("wrote cancelled output"); return nil })
			cancel()
			if e != want || result.Failure != want {
				t.Fatal(backend, result, e)
			}
			var status string
			must(t, db.QueryRow("SELECT status FROM steps WHERE run=?", result.Run).Scan(&status))
			if status != result.Status || status == "running" {
				t.Fatal(status)
			}
		}
	}
}

func TestMalformedGrant(t *testing.T) {
	g := policy("demo", "http://127.0.0.1:11434", "ollama")
	for _, address := range []string{"http://localhost:11434", "https://example.org", "http://127.0.0.1/redirect", "http://127.0.0.1@outside", "http://host@127.0.0.1", "http://127.0.0.1?key=SECRET", "http://127.0.0.1#abc", "http://192.0.2.1"} {
		bad := g
		bad.Endpoint = address
		b, _ := json.Marshal(bad)
		if _, e := Parse("demo", b); e == nil {
			t.Fatal(address)
		}
	}
	b, _ := json.Marshal(g)
	for _, suffix := range []string{`"secret":"SECRET"`, `"model":"duplicate"`, `"budget_micros":null`, `"budget_micros":-1`} {
		if _, e := Parse("demo", []byte(fmt.Sprintf("%s,%s}", b[:len(b)-1], suffix))); e == nil {
			t.Fatal("accepted invalid grant")
		}
	}
	if _, e := Parse("foreign", b); e == nil {
		t.Fatal("foreign grant")
	}
}
