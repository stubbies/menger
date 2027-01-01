// Package plugins hosts trusted, explicitly enabled local executables.
package plugins

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"

	"github.com/stubbies/menger/internal/contracts"
)

const (
	version  = 1
	maxFrame = 64 << 10
)

var (
	ErrProtocol     = errors.New("invalid plugin exchange")
	ErrIncompatible = errors.New("incompatible plugin")
	ErrDenied       = errors.New("plugin action denied")
	ErrFailed       = errors.New("plugin failed")
)

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      string `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type response struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      string         `json:"id"`
	Result  jsontext.Value `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type handshake struct {
	Protocol   int                 `json:"protocol_version"`
	Component  contracts.Component `json:"component"`
	Observed   []string            `json:"observed"`
	Controlled []string            `json:"controlled"`
}

// Result travels back to the caller only. Nil measurements mean unknown.
type Result struct {
	Output   *string `json:"output"`
	Duration *int64  `json:"duration_ms,omitempty"`
	Tokens   *int64  `json:"tokens,omitempty"`
}

func frame(id, method string, params any) ([]byte, error) {
	b, e := json.Marshal(request{"2.0", id, method, params})
	if e != nil || len(b) > maxFrame {
		return nil, ErrProtocol
	}
	return append(b, '\n'), nil
}

func reply(r *bufio.Reader, id string, dst any) error {
	b, e := r.ReadSlice('\n')
	if e != nil || len(b) > maxFrame+1 {
		return ErrProtocol
	}
	// No nulls in this profile. In particular a null measurement is not zero.
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || tok.Kind() == 'n' || dec.StackDepth() > 5 {
			return ErrProtocol
		}
	}
	var v response
	strict := json.RejectUnknownMembers(true)
	if json.Unmarshal(b, &v, strict) != nil || v.JSONRPC != "2.0" || v.ID != id || (v.Error == nil) == (v.Result == nil) {
		return ErrProtocol
	}
	if v.Error != nil {
		if v.Error.Message == "" {
			return ErrProtocol
		}
		switch v.Error.Code {
		case -32001:
			return ErrIncompatible
		case -32002:
			return ErrDenied
		case -32003:
			return ErrFailed
		default:
			return ErrProtocol
		}
	}
	if json.Unmarshal(v.Result, dst, strict) != nil {
		return ErrProtocol
	}
	return nil
}

func initialize(w io.Writer, r *bufio.Reader, m contracts.PluginManifest) error {
	if !slices.Contains(m.Protocols, version) {
		return ErrIncompatible
	}
	b, _ := frame("1", "initialize", map[string][]int{"protocol_versions": {version}})
	if _, e := w.Write(b); e != nil {
		return ErrFailed
	}
	var h handshake
	if e := reply(r, "1", &h); e != nil {
		return e
	}
	if r.Buffered() != 0 {
		// The peer has already sent unsolicited data before invocation.
		return ErrProtocol
	}
	if h.Protocol != version || h.Component != m.Component || h.Observed == nil ||
		!slices.Equal(h.Observed, m.Observed) || !slices.Equal(h.Controlled, m.Controlled) {
		return ErrIncompatible
	}
	return nil
}

func readResult(r *bufio.Reader, m contracts.PluginManifest) (Result, error) {
	var v Result
	if e := reply(r, "2", &v); e != nil {
		return Result{}, e
	}
	if v.Output == nil || v.Duration != nil && (*v.Duration < 0 || !slices.Contains(m.Observed, "duration_ms")) ||
		v.Tokens != nil && (*v.Tokens < 0 || !slices.Contains(m.Observed, "tokens")) {
		return Result{}, ErrProtocol
	}
	return v, nil
}
