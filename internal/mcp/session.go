// Package mcp serves one project-scoped MCP connection over stdio.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strconv"
	"time"
)

const (
	maxFrame = 64 << 10
	protocol = "2025-11-25"
	modern   = "2026-07-28"
)

var ErrSession = errors.New("MCP transport failed")

type object = map[string]any
type request struct {
	RPC    string         `json:"jsonrpc"`
	ID     jsontext.Value `json:"id"`
	Method string         `json:"method"`
	Params jsontext.Value `json:"params"`
}

func success(id jsontext.Value, v any) object { return object{"jsonrpc": "2.0", "id": id, "result": v} }
func failure(id jsontext.Value, code int, message string) object {
	return object{"jsonrpc": "2.0", "id": id, "error": object{"code": code, "message": message}}
}
func invalid(id jsontext.Value) object { return failure(id, -32602, "Invalid parameters") }

func decode(raw jsontext.Value, dst any) bool {
	return raw.Kind() == '{' && json.Unmarshal(raw, dst, json.RejectUnknownMembers(true)) == nil
}

// Keep string IDs distinct from integers and normalize escaped string IDs
// for cancellation. Never reflect an unbounded identifier.
func key(id jsontext.Value) string {
	if len(id) > 128 {
		return ""
	}
	switch id.Kind() {
	case '"':
		var s string
		if json.Unmarshal(id, &s) == nil {
			return "s" + s
		}
	case '0':
		var n int64
		if json.Unmarshal(id, &n) == nil {
			return "i" + strconv.FormatInt(n, 10)
		}
	}
	return ""
}

func parse(b []byte) (request, object) {
	var q request
	if !jsontext.Value(b).IsValid() {
		return q, failure(nil, -32700, "Parse error")
	}
	if !decode(b, &q) || q.RPC != "2.0" || q.Method == "" || q.ID != nil && key(q.ID) == "" {
		return q, failure(nil, -32600, "Invalid request")
	}
	if q.Params == nil {
		q.Params = jsontext.Value("{}")
	}
	return q, nil
}

var identity = object{"name": "menger", "version": "dev"}
var versions = []string{modern, protocol, "2025-06-18"}

// Modern requests carry their own version and capabilities. They never
// initialize the legacy session, and metadata grants no permissions.
func metadata(q request) (bool, object) {
	var p struct {
		Meta map[string]jsontext.Value `json:"_meta"`
	}
	if q.Params.Kind() != '{' || json.Unmarshal(q.Params, &p) != nil {
		return false, invalid(q.ID)
	}
	raw := p.Meta["io.modelcontextprotocol/protocolVersion"]
	caps := p.Meta["io.modelcontextprotocol/clientCapabilities"]
	if raw == nil && caps == nil {
		return false, nil
	}
	var version string
	if json.Unmarshal(raw, &version) != nil || len(version) != 10 || caps.Kind() != '{' {
		return false, invalid(q.ID)
	}
	if version != modern {
		if _, e := time.Parse(time.DateOnly, version); e != nil {
			return false, invalid(q.ID)
		}
		return false, object{"jsonrpc": "2.0", "id": q.ID, "error": object{"code": -32022, "message": "Unsupported protocol version", "data": object{"requested": version, "supported": versions}}}
	}
	return true, nil
}

type state int

const (
	fresh state = iota
	negotiated
	ready
)

func (s *state) initialize(q request) object {
	if *s != fresh {
		return failure(q.ID, -32600, "Already initialized")
	}
	var p struct {
		Version      string         `json:"protocolVersion"`
		Capabilities jsontext.Value `json:"capabilities"`
		Client       struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	// Clients may include optional metadata and capabilities we don't use.
	if q.Params.Kind() != '{' || json.Unmarshal(q.Params, &p) != nil || p.Client.Name == "" || p.Client.Version == "" ||
		p.Capabilities.Kind() != '{' || p.Version == "" {
		return invalid(q.ID)
	}
	v := protocol
	if p.Version == "2025-06-18" {
		v = p.Version
	}
	*s = negotiated
	return success(q.ID, object{"protocolVersion": v, "capabilities": object{"tools": object{}},
		"serverInfo": identity})
}

type activeCall struct {
	id        jsontext.Value
	cancel    context.CancelFunc
	cancelled bool
	done      chan object
}

type session struct {
	server *Server
	state  state
	active *activeCall
}

func (s *session) dispatch(ctx context.Context, q request) object {
	if q.ID == nil {
		switch q.Method {
		case "notifications/initialized":
			if s.state == negotiated && q.Params.Kind() == '{' {
				s.state = ready
			}
		case "notifications/cancelled":
			var p struct {
				ID jsontext.Value `json:"requestId"`
			}
			if s.active != nil && json.Unmarshal(q.Params, &p) == nil && key(p.ID) == key(s.active.id) {
				s.active.cancelled = true
				s.active.cancel()
			}
		}
		return nil
	}
	if s.active != nil && key(q.ID) == key(s.active.id) {
		return failure(nil, -32600, "Duplicate active ID")
	}
	stateless, errReply := metadata(q)
	if errReply != nil {
		return errReply
	}
	switch q.Method {
	case "server/discover":
		if !stateless {
			return invalid(q.ID)
		}
		return success(q.ID, object{"supportedVersions": versions, "capabilities": object{"tools": object{}},
			"_meta": object{"io.modelcontextprotocol/serverInfo": identity}})
	case "ping":
		return success(q.ID, object{})
	case "initialize":
		if stateless || s.active != nil {
			return invalid(q.ID)
		}
		// A supervising tunnel can start a new legacy handshake on the same child.
		if s.server.accessPath != "" {
			s.state = fresh
		}
		return s.state.initialize(q)
	}
	if !stateless && s.state != ready {
		return failure(q.ID, -32002, "Initialization required")
	}
	if !s.server.authorized() {
		return failure(q.ID, -32001, "Access denied")
	}
	switch q.Method {
	case "tools/list":
		var p struct {
			Meta jsontext.Value `json:"_meta"`
		}
		if !decode(q.Params, &p) {
			return invalid(q.ID)
		}
		tools, e := s.server.list(ctx)
		if !s.server.authorized() {
			return failure(q.ID, -32001, "Access denied")
		}
		if e != nil {
			return failure(q.ID, -32603, "Catalog unavailable")
		}
		return success(q.ID, object{"tools": tools})
	case "tools/call":
		if s.active != nil {
			return failure(q.ID, -32000, "Busy")
		}
		op, input, ok := s.server.resolve(q.Params)
		if !ok {
			return invalid(q.ID)
		}
		deadline := time.Now().Add(time.Duration(op.TimeoutMS) * time.Millisecond)
		if !s.server.expiry.IsZero() && s.server.expiry.Before(deadline) {
			deadline = s.server.expiry
		}
		callCtx, cancel := context.WithDeadline(ctx, deadline)
		a := &activeCall{id: q.ID, cancel: cancel, done: make(chan object, 1)}
		s.active = a
		if s.server.accessPath != "" {
			go s.server.monitor(callCtx, cancel)
		}
		go func() {
			defer cancel()
			a.done <- s.server.call(callCtx, q.ID, op, input)
		}()
		return nil
	default:
		return failure(q.ID, -32601, "Method not found")
	}
}

// readFrames enforces the limit before parsing and never queues additional
// work behind a slow consumer. A truncated final line is not a request.
func readFrames(ctx context.Context, in io.Reader, frames chan<- []byte) {
	defer close(frames)
	r := bufio.NewReaderSize(in, maxFrame+1)
	for {
		line, e := r.ReadSlice('\n')
		var b []byte
		if e == nil {
			b = bytes.Clone(line)
		} else if e == io.EOF && len(line) == 0 {
			return
		}
		select {
		case frames <- b:
		case <-ctx.Done():
			return
		}
		if e != nil {
			return
		}
	}
}

// Serve owns in. EOF, context cancellation and output failures all cancel
// and join the active operation before the caller can close the database.
func (server *Server) Serve(parent context.Context, in io.ReadCloser, out io.Writer) error {
	ctx, cancel := context.WithCancel(parent)
	frames := make(chan []byte)
	go readFrames(ctx, in, frames)
	s := session{server: server}
	defer func() {
		cancel()
		in.Close()
		if s.active != nil {
			s.active.cancel()
			<-s.active.done
		}
	}()
	for {
		var done <-chan object
		if s.active != nil {
			done = s.active.done
		}
		var reply object
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-frames:
			if !ok {
				return nil
			}
			if line == nil {
				return ErrSession
			}
			q, bad := parse(line)
			reply = bad
			if bad == nil {
				reply = s.dispatch(ctx, q)
			}
		case res := <-done:
			if !s.active.cancelled {
				reply = res
				if !server.authorized() {
					reply = failure(s.active.id, -32001, "Access denied")
				}
			}
			s.active = nil
		}
		if reply == nil {
			continue
		}
		buf, e := json.Marshal(reply)
		if e != nil || len(buf) > maxFrame {
			return ErrSession
		}
		if n, e := out.Write(append(buf, '\n')); e != nil || n != len(buf)+1 {
			return ErrSession
		}
	}
}
