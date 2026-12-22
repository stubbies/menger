package benchmark

import (
	"bytes"
	"reflect"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

// Verdict carries only public, fixed vocabulary. An error is never a negative check.
type Verdict struct{ Status, Reason string }

type Assertion string

const (
	Bytes  Assertion = "bytes"
	JSON   Assertion = "json"
	Schema Assertion = "schema"
)

// Evaluate consumes a controller-owned snapshot and a separately trusted identity.
// For Schema, expected is the exact approved schema document.
func Evaluate(mode Assertion, a Artifact, result, expected []byte, expectedSHA string, limit int64) Verdict {
	if limit < 1 || limit > 16<<20 {
		return Verdict{"error", "invalid_limit"}
	}
	if int64(len(result)) > limit {
		return Verdict{"fail", "output_limit"}
	}
	if a.ID == "" || a.Size != int64(len(result)) || a.SHA256 != digest(result) {
		return Verdict{"error", "result_changed"}
	}
	if len(expected) > maxRecord || digest(expected) != expectedSHA {
		return Verdict{"error", "invalid_expected"}
	}
	switch mode {
	case Bytes:
		return match(bytes.Equal(result, expected))
	case JSON, Schema:
		want, ok := value(expected)
		if !ok {
			return Verdict{"error", "invalid_expected"}
		}
		var schema *js.Schema
		if mode == Schema {
			var err error
			schema, err = approvedSchema(want)
			if err != nil {
				return Verdict{"error", "invalid_schema"}
			}
		}
		got, ok := value(result)
		if !ok {
			return Verdict{"fail", "invalid_json"}
		}
		if schema != nil {
			return match(schema.Validate(got) == nil)
		}
		return match(reflect.DeepEqual(got, want))
	default:
		return Verdict{"error", "unknown_assertion"}
	}
}

func match(ok bool) Verdict {
	if ok {
		return Verdict{"pass", "matched"}
	}
	return Verdict{"fail", "mismatch"}
}

func value(data []byte) (any, bool) {
	if !strict(data) {
		return nil, false
	}
	v, e := js.UnmarshalJSON(bytes.NewReader(data))
	return v, e == nil
}

const dialect = "https://json-schema.org/draft/2020-12/schema"

func approvedSchema(v any) (*js.Schema, error) {
	root, ok := v.(map[string]any)
	if !ok || root["$schema"] != dialect || !localKeywords(root, true, true) {
		return nil, ErrInvalid
	}
	c := js.NewCompiler()
	c.DefaultDraft(js.Draft2020)
	c.UseLoader(offline{})
	c.AssertFormat()
	const url = base + "assertion.json"
	if err := c.AddResource(url, root); err != nil {
		return nil, ErrInvalid
	}
	return c.Compile(url)
}

// Conservative v1 profile. A reference can only point into a flat, reference-free
// set in the same pinned document. Reject resource and dialect overrides even
// in unused definitions before handing any document to the compiler.
func localKeywords(v any, root, refs bool) bool {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if !localKeywords(item, false, refs) {
				return false
			}
		}
	case map[string]any:
		for k, item := range x {
			switch k {
			case "$schema":
				if !root {
					return false
				}
			case "$defs":
				defs, ok := item.(map[string]any)
				if !root || !ok || len(defs) > 32 {
					return false
				}
			case "$ref":
				ref, ok := item.(string)
				name, found := strings.CutPrefix(ref, "#/$defs/")
				if !refs || !ok || !found || name == "" || strings.ContainsAny(name, "/~%?#") {
					return false
				}
			case "format":
				if item != "date-time" && item != "uuid" {
					return false
				}
			default:
				if strings.HasPrefix(k, "$") {
					return false
				}
			}
			// Property names are data, even when they match a keyword.
			if k == "properties" || k == "patternProperties" || k == "dependentSchemas" || k == "$defs" {
				children, ok := item.(map[string]any)
				if !ok {
					return false
				}
				for _, child := range children {
					if !localKeywords(child, false, refs && k != "$defs") {
						return false
					}
				}
				continue
			}
			if !localKeywords(item, false, refs) {
				return false
			}
		}
	}
	return true
}
