// Package benchmark validates inputs, runs isolated trials and compares frozen evidence.
package benchmark

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"io/fs"
	"strconv"
	"sync"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stubbies/menger/schemas"
)

const maxDocument = 2 << 20

var ErrInvalid = errors.New("invalid benchmark document")

// No user schemas or external resources can participate in validation.
type offline struct{}

func (offline) Load(string) (any, error) { return nil, ErrInvalid }

const base = "https://menger.invalid/schemas/"

func compile(name string) func() (*js.Schema, error) {
	return sync.OnceValues(func() (*js.Schema, error) {
		c := js.NewCompiler()
		c.UseLoader(offline{})
		c.AssertFormat()
		for _, file := range []string{"component.json", "benchmark-common.json", name + ".json"} {
			data, err := fs.ReadFile(schemas.BenchmarkFiles(), file)
			if err != nil {
				return nil, err
			}
			doc, err := js.UnmarshalJSON(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			if err = c.AddResource(base+file, doc); err != nil {
				return nil, err
			}
		}
		return c.Compile(base + name + ".json")
	})
}

// Check names before building maps. Limit depth and integer syntax before
// passing input to the schema engine, including numbers in unknown fields.
func strict(data []byte) bool {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		token, err := d.ReadToken()
		if err == io.EOF {
			return true
		}
		if err != nil || d.StackDepth() > 24 {
			return false
		}
		if token.Kind() == '0' {
			if _, err = strconv.ParseInt(token.String(), 10, 64); err != nil {
				return false
			}
		}
	}
}

func decode(data []byte, schema func() (*js.Schema, error), dst any) error {
	if len(data) > maxDocument || !strict(data) {
		return ErrInvalid
	}
	doc, e := js.UnmarshalJSON(bytes.NewReader(data))
	if e != nil {
		return ErrInvalid
	}
	s, e := schema()
	if e != nil {
		return e
	}
	if s.Validate(doc) != nil || json.Unmarshal(data, dst) != nil {
		return ErrInvalid
	}
	return nil
}

func bounded(r io.Reader, limit int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, ErrInvalid
	}
	return b, nil
}
