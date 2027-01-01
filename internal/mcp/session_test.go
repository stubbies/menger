package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

const initMsg = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"offline","version":"1"}}}`
const initialized = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
const listMsg = `{"jsonrpc":"2.0","id":"L","method":"tools/list"}`
const discoverMsg = `{"jsonrpc":"2.0","id":"D","method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`

func check(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type client struct {
	t         *testing.T
	send      *io.PipeWriter
	responses *bufio.Reader
}

func connect(t *testing.T, s *Server) *client {
	t.Helper()
	in, send := io.Pipe()
	receive, out := io.Pipe()
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	go func() {
		e := s.Serve(ctx, in, out)
		out.Close()
		done <- e
	}()
	t.Cleanup(func() {
		send.Close()
		receive.Close()
		defer cancel()
		select {
		case e := <-done:
			check(t, e)
		case <-time.After(5 * time.Second):
			t.Error("server did not stop")
		}
	})
	return &client{t, send, bufio.NewReader(receive)}
}

func (c *client) write(line string) {
	c.t.Helper()
	_, e := fmt.Fprintln(c.send, line)
	check(c.t, e)
}

func (c *client) read(want string) string {
	c.t.Helper()
	line, e := c.responses.ReadString('\n')
	check(c.t, e)
	if !json.Valid([]byte(line)) || len(line) > maxFrame+1 || strings.Contains(line, "SECRET") || !strings.Contains(line, want) {
		c.t.Fatalf("expected %q in %.500s", want, line)
	}
	return line
}
func (c *client) rpc(line, want string) string {
	c.t.Helper()
	c.write(line)
	return c.read(want)
}
func (c *client) handshake() {
	c.t.Helper()
	c.rpc(initMsg, `"protocolVersion":"2025-11-25"`)
	c.write(initialized)
}

func TestSession(t *testing.T) {
	c := connect(t, &Server{})
	c.rpc("{SECRET", "-32700")
	c.rpc(`{"jsonrpc":"2.0","id":1,"id":2,"method":"ping"}`, "-32700")
	c.rpc(`{"jsonrpc":"2.0","id":null,"method":"ping"}`, "-32600")
	c.rpc(`{"jsonrpc":"2.0","id":1.5,"method":"ping"}`, "-32600")
	c.rpc(listMsg, "-32002")
	c.rpc(strings.Replace(initMsg, protocol, "2099-01-01", 1), protocol)
	c.rpc(listMsg, "-32002")
	c.write(initialized)
	c.rpc(listMsg, `"tools":[]`)
	c.rpc(initMsg, "-32600")
	c.rpc(`{"jsonrpc":"2.0","id":"ok","method":"ping"}`, `"id":"ok"`)
	c.rpc(`{"jsonrpc":"2.0","id":4,"method":"SECRET"}`, "-32601")
	c.rpc(strings.Replace(listMsg, `"tools/list"`, `"tools/list","params":{"project":"SECRET"}`, 1), "-32602")
}

func TestStateless(t *testing.T) {
	c := connect(t, &Server{})
	c.rpc(discoverMsg, "supportedVersions")
	c.rpc(strings.Replace(discoverMsg, modern, "2099-01-01", 1), "-32022")
	c.rpc(strings.Replace(discoverMsg, "clientCapabilities", "other", 1), "-32602")
	c.rpc(strings.Replace(discoverMsg, "server/discover", "tools/list", 1), `"tools":[]`)
	c.rpc(listMsg, "-32002")
	c.rpc(strings.Replace(initMsg, protocol, "2025-06-18", 1), "2025-06-18")
}

func TestFraming(t *testing.T) {
	for _, line := range []string{strings.Repeat("x", maxFrame+1) + "\n", initMsg} {
		var out bytes.Buffer
		if e := new(Server).Serve(t.Context(), io.NopCloser(strings.NewReader(line)), &out); e != ErrSession || out.Len() != 0 {
			t.Fatal(e, out.String())
		}
	}
}

func BenchmarkHandshake(b *testing.B) {
	msgs := strings.Join([]string{initMsg, initialized, listMsg, ""}, "\n")
	for b.Loop() {
		check(b, new(Server).Serve(b.Context(), io.NopCloser(strings.NewReader(msgs)), io.Discard))
	}
}
