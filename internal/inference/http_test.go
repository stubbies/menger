package inference

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSingleDispatch(t *testing.T) {
	var bodies atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, e := io.ReadAll(r.Body)
		if e != nil || string(body) != prompt {
			t.Error("incomplete request")
		}
		bodies.Add(1)
		if r.ProtoMajor != 1 {
			t.Errorf("negotiated %s with automatic stream retries", r.Proto)
		}
		// Lose the response after the server has received the entire body.
		panic(http.ErrAbortHandler)
	}))
	s.EnableHTTP2 = true
	s.TLS = &tls.Config{NextProtos: []string{"h2", "http/1.1"}}
	s.StartTLS()
	defer s.Close()

	tr := newTransport()
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: roots}
	// A custom trust store alone would suppress Go's default HTTP/2 offer.
	tr.ForceAttemptHTTP2 = true
	req, e := http.NewRequestWithContext(t.Context(), "POST", s.URL, strings.NewReader(prompt))
	must(t, e)
	if resp, e := tr.RoundTrip(req); e == nil {
		resp.Body.Close()
		t.Fatal("expected a lost response")
	}
	if bodies.Load() != 1 {
		t.Fatal("received bodies", bodies.Load())
	}
}
