package inference

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/ledger"
)

func discard(string) error { return nil }

func TestAdmission(t *testing.T) {
	db, p := fixture(t)
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, aiResponse) })
	ctx := t.Context()
	g := policy(p, s.URL, "openai")
	check := func(plan Plan, q Request, want Failure) {
		t.Helper()
		result, e := plan.Run(ctx, db, attempt, q, discard)
		if e != want || result.Run != "" {
			t.Fatal(want, e, result)
		}
	}
	check(plan(t, g), request, Denied)
	provider := approve(t, db, g)
	edited := g
	edited.MaxCalls++
	check(plan(t, edited), request, Denied)
	bad := request
	bad.Format = "tools"
	check(provider, bad, Unsupported)
	bad = request
	bad.MaxOutput = g.MaxOutput + 1
	check(provider, bad, Unsupported)
	bad = request
	bad.Prompt = strings.Repeat("x", MaxPrompt+1)
	check(provider, bad, Invalid)
	t.Setenv(g.Credential, "")
	check(provider, request, Credential)
	t.Setenv(g.Credential, key)
	if e := Disable(ctx, db, "other", provider.pin); e != Denied {
		t.Fatal("foreign revocation", e)
	}
	if e := Disable(ctx, db, p, plan(t, edited).pin); e != Denied {
		t.Fatal("unknown pin", e)
	}
	must(t, Disable(ctx, db, p, provider.pin))
	check(provider, request, Denied)
	cap, price := int64(10), int64(11)
	g.Budget = &cap
	check(approve(t, db, g), request, Budget)
	g.Price = &price
	check(approve(t, db, g), request, Budget)
	h, e := ledger.History(ctx, db, p, 0, 10)
	must(t, e)
	if len(h) != 0 || calls.Load() != 0 {
		t.Fatal(h, calls.Load())
	}
}

func TestApprovalFailure(t *testing.T) {
	db, p := fixture(t)
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/tags" {
			t.Error("dispatched after lookup failed")
		}
		if _, e := db.Exec("DROP TABLE inference_grants"); e != nil {
			t.Error(e)
		}
		io.WriteString(w, tags)
	})
	provider := approve(t, db, policy(p, s.URL, "ollama"))

	// Hold the only connection so the deadline expires inside the lookup.
	conn, e := db.Conn(t.Context())
	must(t, e)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	result, e := provider.Run(ctx, db, attempt, request, discard)
	must(t, conn.Close())
	if e != Timeout || result.Run != "" || calls.Load() != 0 {
		t.Errorf("blocked lookup: %v %v", result, e)
	}

	result, e = provider.Run(t.Context(), db, attempt, request, discard)
	if e != Storage || result.Failure != Storage || result.Status != "failed" || calls.Load() != 1 {
		t.Errorf("discovery lookup: %v %v", result, e)
	}
	result, e = provider.Run(t.Context(), db, attempt, request, discard)
	if e != Storage || result.Run != "" || calls.Load() != 1 {
		t.Errorf("initial lookup: %v %v", result, e)
	}
}

func TestConcurrentReservations(t *testing.T) {
	db, p := fixture(t)
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(429) })
	for _, limit := range []string{"money", "calls"} {
		g := policy(p, s.URL, "openai")
		if limit == "money" {
			cap, price := int64(9), int64(5)
			g.Budget, g.Price = &cap, &price
		} else {
			g.MaxCalls = 1
		}
		provider := approve(t, db, g)
		ctx := t.Context()
		before := calls.Load()
		done := make(chan error, 2)
		for range 2 {
			go func() { _, e := provider.Run(ctx, db, attempt, request, discard); done <- e }()
		}
		a, b := <-done, <-done
		if !(a == Budget && b == RateLimit || b == Budget && a == RateLimit) {
			t.Fatal(a, b)
		}
		must(t, Disable(ctx, db, p, provider.pin))
		provider = approve(t, db, g)
		if _, e := provider.Run(ctx, db, attempt, request, discard); e != Budget || calls.Load() != before+1 {
			t.Fatal(e, calls.Load())
		}
	}
}

func TestRevokedDuringDiscovery(t *testing.T) {
	db, p := fixture(t)
	var pin atomic.Value
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if e := Disable(r.Context(), db, p, pin.Load().(string)); e != nil {
			t.Error(e)
		}
		io.WriteString(w, tags)
	})
	provider := approve(t, db, policy(p, s.URL, "ollama"))
	pin.Store(provider.pin)
	if _, e := provider.Run(t.Context(), db, attempt, request, discard); e != Denied || calls.Load() != 1 {
		t.Fatal(e, calls.Load())
	}
}

func TestHostedResponses(t *testing.T) {
	db, p := fixture(t)
	filtered := strings.Replace(aiResponse, "stop", "content_filter", 1)
	for _, tc := range []struct {
		name, body string
		status     int
		want       Failure
	}{
		{"rate", "SECRET", 429, RateLimit},
		{"auth", "SECRET", 401, Credential},
		{"broken", "SECRET", 200, Malformed},
		{"negative", strings.Replace(aiResponse, `"prompt_tokens":8`, `"prompt_tokens":-1`, 1), 200, Malformed},
		{"filtered-invalid", strings.Replace(filtered, `"cached_tokens":0`, `"cached_tokens":9`, 1), 200, Malformed},
		{"filtered-limit", strings.Replace(filtered, `"completion_tokens":3`, `"completion_tokens":33`, 1), 200, Malformed},
		{"substitution", strings.Replace(aiResponse, "demo-v1", "other", 1), 200, Mismatch},
		{"truncated", strings.Replace(aiResponse, "stop", "length", 1), 200, Truncated},
		{"oversize", strings.Repeat("a", 2<<20+1), 200, Malformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := server(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) })
			provider := approve(t, db, policy(p, s.URL, "openai"))
			result, e := provider.Run(t.Context(), db, attempt, request, func(string) error { t.Fatal("saved bad result"); return nil })
			data, _ := json.Marshal(result)
			if e != tc.want || result.Failure != tc.want || strings.Contains(string(data), "SECRET") {
				t.Fatal(e, result)
			}
			if tc.want != Truncated && (result.Usage.Samples != 0 || !result.Usage.Incomplete) {
				t.Fatal("unexpected usage", result.Usage)
			}
		})
	}
}

func TestRejectedUsage(t *testing.T) {
	db, p := fixture(t)
	for _, reason := range []string{"content_filter", "tool_calls", "function_call"} {
		t.Run(reason, func(t *testing.T) {
			s := server(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, strings.Replace(aiResponse, "stop", reason, 1))
			})
			provider := approve(t, db, policy(p, s.URL, "openai"))
			result, e := provider.Run(t.Context(), db, attempt, request, func(string) error {
				t.Fatal("published rejected completion")
				return nil
			})
			if e != Rejected || result.Failure != Rejected || result.Status != "failed" || result.Digest != "" ||
				result.Usage.Samples != 1 || result.Usage.Incomplete {
				t.Fatal(result, e)
			}
			for i, want := range []int64{8, 0, 3, 1} {
				if got := result.Usage.Values[i]; got == nil || *got != want {
					t.Fatal(result.Usage)
				}
			}
			rate := int64(1_000_000)
			price := accounting.Price{Version: 1, Source: "fixture", Currency: "USD", Category: "estimated",
				Unit: "per_million_tokens", Micros: &rate, From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z"}
			must(t, ledger.Charge(t.Context(), db, p, result.Step, price))
			var amount int64
			must(t, db.QueryRow("SELECT micros FROM charges WHERE project=? AND step=?", p, result.Step).Scan(&amount))
			if amount != 11 {
				t.Fatal("wrong charge", amount)
			}
		})
	}
}

func TestLocalConnectionFailure(t *testing.T) {
	db, p := fixture(t)
	s := server(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected dispatch") })
	s.Close()
	provider := approve(t, db, policy(p, s.URL, "ollama"))
	result, e := provider.Run(context.Background(), db, attempt, request, discard)
	if e != Unavailable || result.Status != "failed" {
		t.Fatal(e, result)
	}
}

func TestGrantBeforeDispatch(t *testing.T) {
	db, p := fixture(t)
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, aiResponse) })
	g := policy(p, s.URL, "openai")
	zero := int64(0)
	g.Price, g.Budget = &zero, &zero
	provider := approve(t, db, g)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := provider.Run(ctx, db, attempt, request, discard); e != Cancelled {
		t.Fatal(e)
	}
	if _, e := db.Exec("CREATE TRIGGER broken BEFORE INSERT ON inference_attempts BEGIN SELECT RAISE(ABORT,'stop'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := provider.Run(t.Context(), db, attempt, request, discard); e == nil || calls.Load() != 0 {
		t.Fatal(e, calls.Load())
	}
	_, e := db.Exec("DROP TRIGGER broken")
	must(t, e)
	result, e := provider.Run(t.Context(), db, attempt, request, func(string) error { return io.ErrShortWrite })
	if e != Artifact || result.Status != "incomplete" || result.Usage.Samples != 1 || calls.Load() != 1 {
		t.Fatal(result, e)
	}
	h, e := ledger.History(t.Context(), db, p, 0, 10)
	must(t, e)
	if len(h) != 1 {
		t.Fatal("failed admission was not rolled back", h)
	}
}

func BenchmarkInference(b *testing.B) {
	for _, backend := range []string{"openai", "ollama"} {
		b.Run(backend, func(b *testing.B) {
			db, p := fixture(b)
			s := server(b, func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				switch r.URL.Path {
				case "/api/tags":
					io.WriteString(w, tags)
				case "/api/show":
					io.WriteString(w, capabilities)
				case "/api/chat":
					io.WriteString(w, localResponse)
				case "/v1/chat/completions":
					io.WriteString(w, aiResponse)
				default:
					b.Error("unexpected operation")
				}
			})
			g := policy(p, s.URL, backend)
			g.MaxCalls = 1000000
			provider := approve(b, db, g)
			for b.Loop() {
				_, e := provider.Run(b.Context(), db, attempt, request, discard)
				must(b, e)
			}
		})
	}
}
