package plugins

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/contracts"
)

const manifest = `{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"2.0.0"},"entry_point":"demo","protocol_versions":[1],"observed":["tokens"],"controlled":["echo","extra","cancel"]}`
const hello = `{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"2.0.0"},"observed":["tokens"],"controlled":["echo","extra","cancel"]}}`
const success = `{"jsonrpc":"2.0","id":"2","result":{"output":"ok","tokens":0}}`

func reader(s string) *bufio.Reader {
	return bufio.NewReaderSize(strings.NewReader(s+"\n"), maxFrame+1)
}

func TestProtocol(t *testing.T) {
	var m contracts.PluginManifest
	if e := json.Unmarshal([]byte(manifest), &m); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{
		hello + "\n" + success, "malformed", strings.Repeat(" ", maxFrame) + hello,
		strings.Replace(hello, `"id":"1"`, `"id":"2"`, 1),
	} {
		var buf bytes.Buffer
		if e := initialize(&buf, reader(s), m); e != ErrProtocol || strings.Contains(buf.String(), "invoke") {
			t.Fatal(e)
		}
	}
	for _, s := range []string{
		strings.Replace(hello, "2.0.0", "2.1.0", 1),
		strings.Replace(hello, `"protocol_version":1`, `"protocol_version":2`, 1),
		strings.Replace(hello, "cancel", "other", 1),
		strings.Replace(hello, `"tokens"`, `"duration_ms"`, 1),
	} {
		var buf bytes.Buffer
		if e := initialize(&buf, reader(s), m); e != ErrIncompatible || strings.Contains(buf.String(), "invoke") {
			t.Fatal(e, buf.String())
		}
	}
	for _, s := range []string{
		"not json", success + success, strings.Repeat(" ", maxFrame) + success,
		strings.Replace(success, `"2"`, `"1"`, 1),
		strings.Replace(success, `"result"`, `"error":null,"result"`, 1),
		strings.Replace(success, `"result"`, `"error":{"code":-32003,"message":"SECRET"},"result"`, 1),
		strings.Replace(success, `"tokens":0`, `"tokens":0,"tokens":1`, 1),
		strings.Replace(success, `"tokens":0`, `"tokens":-1`, 1),
		strings.Replace(success, `"tokens":0`, `"tokens":null`, 1),
		strings.Replace(success, "tokens", "duration_ms", 1),
		strings.Replace(success, "tokens", "Tokens", 1),
		strings.Replace(success, `"output":"ok",`, "", 1),
	} {
		if _, e := readResult(reader(s), m); e != ErrProtocol {
			t.Errorf("%v for %.80s", e, s)
		}
	}
	for code, want := range map[string]error{"-32001": ErrIncompatible, "-32002": ErrDenied, "-32003": ErrFailed} {
		_, e := readResult(reader(`{"jsonrpc":"2.0","id":"2","error":{"code":`+code+`,"message":"SECRET"}}`), m)
		if e != want {
			t.Fatal(e)
		}
	}
	if _, e := frame("2", "invoke", strings.Repeat("x", maxFrame)); e != ErrProtocol {
		t.Fatal(e)
	}
}
