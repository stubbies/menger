package inference

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

func TestGrantSchema(t *testing.T) {
	raw, e := os.ReadFile("../../schemas/inference-grant.json")
	must(t, e)
	doc, e := js.UnmarshalJSON(bytes.NewReader(raw))
	must(t, e)
	c := js.NewCompiler()
	must(t, c.AddResource("urn:menger:inference-grant", doc))
	schema, e := c.Compile("urn:menger:inference-grant")
	must(t, e)
	check := func(g grant, want bool) {
		t.Helper()
		b, e := json.Marshal(g)
		must(t, e)
		v, e := js.UnmarshalJSON(bytes.NewReader(b))
		must(t, e)
		_, e = Parse(g.Project, b)
		if (e == nil) != want || (schema.Validate(v) == nil) != want {
			t.Fatal(g.Provider, g.Model, e)
		}
	}
	local := policy("demo", "http://[::1]:11434", "ollama")
	zero := int64(0)
	local.Price, local.Budget = &zero, &zero
	check(local, true)
	for _, change := range []func(*grant){
		func(g *grant) { g.Model = "demo:cloud" },
		func(g *grant) { g.Model = "demo" },
		func(g *grant) { g.Credential = "KEY" },
		func(g *grant) { g.Digest = "" },
		func(g *grant) { g.TimeoutMS = 0 },
		func(g *grant) { g.MaxOutput = 65537 },
		func(g *grant) { g.MaxCalls = 0 },
	} {
		bad := local
		change(&bad)
		check(bad, false)
	}
	hosted := policy("demo", "https://api.example.invalid", "openai")
	check(hosted, true)
	for _, change := range []func(*grant){
		func(g *grant) { g.Model = "demo-latest" },
		func(g *grant) { g.Digest = digest },
		func(g *grant) { g.Credential = "none" },
		func(g *grant) { g.Credential = "" },
		func(g *grant) { g.Endpoint = "https://host/path" },
		func(g *grant) { g.Model = strings.Repeat("x", 201) },
	} {
		bad := hosted
		change(&bad)
		check(bad, false)
	}
}
