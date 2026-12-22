package benchmark

import (
	"strings"
	"testing"
)

func snapshot(s string) Artifact { return Artifact{"result", digest([]byte(s)), int64(len(s))} }

const shape = `{"$schema":"https://json-schema.org/draft/2020-12/schema","$defs":{"word":{"type":"string"}},"type":"object","required":["word"],"properties":{"word":{"$ref":"#/$defs/word"}}}`

func evaluate(mode Assertion, got, want string) Verdict {
	return Evaluate(mode, snapshot(got), []byte(got), []byte(want), digest([]byte(want)), 4096)
}

func TestAssertions(t *testing.T) {
	for _, tc := range []struct {
		mode              Assertion
		got, want, status string
	}{
		{Bytes, "", "", "pass"}, {Bytes, "a\n", "a", "fail"}, {Bytes, "é", "e\u0301", "fail"},
		{JSON, `{"x":"\u00e9","n":1}`, `{ "n":1, "x":"é"}`, "pass"},
		{JSON, "null", "null", "pass"}, {JSON, `[1,2]`, `[2,1]`, "fail"},
		{JSON, "1", "1.0", "error"}, {JSON, "1.0", "1", "fail"}, {JSON, `"1"`, "1", "fail"},
		{JSON, "{}", `{"x":null}`, "fail"}, {JSON, "{}", `{"x":1,"x":2}`, "error"},
		{JSON, "", "{}", "fail"}, {JSON, "{}", "", "error"},
		{Schema, `{"word":"ok"}`, shape, "pass"}, {Schema, `{"word":2}`, shape, "fail"},
		{Schema, `"bad"`, `{"$schema":"` + dialect + `","format":"uuid"}`, "fail"},
		{Schema, "{}", shape, "fail"}, {Schema, "{}", strings.Replace(shape, "string", "bad", 1), "error"},
		{Schema, "{}", strings.Replace(shape, "#/$defs/word", "https://example.invalid/s", 1), "error"},
		{Schema, "{}", strings.Replace(shape, "#/$defs/word", "#/$defs/missing", 1), "error"},
		{Schema, "{}", strings.Replace(shape, dialect, "other", 1), "error"},
		{Schema, "{}", strings.Replace(shape, `"type":"string"`, `"$ref":"#/$defs/word"`, 1), "error"},
	} {
		if v := evaluate(tc.mode, tc.got, tc.want); v.Status != tc.status {
			t.Errorf("%+v => %v", tc, v)
		}
	}
	for _, mode := range []Assertion{JSON, Schema} {
		for _, s := range []string{`{"word":1,"word":2}`, strings.Repeat("[", 25) + strings.Repeat("]", 25), "{} {}"} {
			if v := evaluate(mode, s, shape); v.Reason != "invalid_json" {
				t.Fatal(v)
			}
		}
		if v := evaluate(mode, strings.Repeat("x", 4097), shape); v.Reason != "output_limit" {
			t.Fatal(v)
		}
	}
	if v := evaluate(Bytes, "fast", "SECRET"); v != (Verdict{"fail", "mismatch"}) {
		t.Fatal(v)
	}
	if v := Evaluate(Schema, snapshot("{}"), []byte("{}"), []byte(shape), "wrong", 100); v.Status != "error" {
		t.Fatal(v)
	}
}

func BenchmarkSchema(b *testing.B) {
	for b.Loop() {
		for _, s := range []string{`{"word":"ok"}`, `{"word":2}`, "{}"} {
			evaluate(Schema, s, shape)
		}
	}
}
