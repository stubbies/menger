package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

var invalid = errors.New("invalid contract")

func present(values ...string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return false
		}
	}
	return true
}

// Read flat records token by token. A map decoder would silently overwrite duplicates.
func fields(data []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, e := d.Token(); e != nil || tok != json.Delim('{') {
		return nil, invalid
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		if e != nil || !ok || m[k] != nil {
			return nil, invalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, invalid
		}
		m[k] = v
	}
	if tok, e := d.Token(); e != nil || tok != json.Delim('}') {
		return nil, invalid
	}
	if _, e := d.Token(); e != io.EOF {
		return nil, invalid
	}
	return m, nil
}

func decode(data []byte, dest map[string]any) error {
	m, err := fields(data)
	if err != nil {
		return err
	}
	for k, v := range m {
		if dest[k] == nil || string(v) == "null" || json.Unmarshal(v, dest[k]) != nil {
			return invalid
		}
	}
	return nil
}
