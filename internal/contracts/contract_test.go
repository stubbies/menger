package contracts

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"os"
	"reflect"
	"testing"

	js "github.com/santhosh-tekuri/jsonschema/v6"
)

func check[T any](t *testing.T, name string, valid, invalid []string) {
	c := js.NewCompiler()
	c.AssertFormat()
	const base = "https://menger.invalid/schemas/"
	resources := []string{name}
	if name == "plugin" || name == "skill" {
		resources = append(resources, "component")
	}
	for _, resource := range resources {
		raw, e := os.ReadFile("../../schemas/" + resource + ".json")
		if e != nil {
			t.Fatal(e)
		}
		doc, e := js.UnmarshalJSON(bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		if e = c.AddResource(base+resource+".json", doc); e != nil {
			t.Fatal(e)
		}
	}
	schema, e := c.Compile(base + name + ".json")
	if e != nil {
		t.Fatal(e)
	}
	for want, fixtures := range map[bool][]string{true: valid, false: invalid} {
		for _, s := range fixtures {
			var record T
			ok := json.Unmarshal([]byte(s), &record) == nil
			validJSON := jsontext.Value(s).IsValid()
			v, parse := js.UnmarshalJSON(bytes.NewBufferString(s))
			conforms := validJSON && parse == nil && schema.Validate(v) == nil
			if ok != want || conforms != want {
				t.Errorf("%s Go=%v schema=%v want=%v", s, ok, conforms, want)
			}
			if want {
				out, err := json.Marshal(record)
				round, pe := js.UnmarshalJSON(bytes.NewReader(out))
				if err != nil || pe != nil || !reflect.DeepEqual(round, v) {
					t.Errorf("round trip: %s -> %s", s, out)
				}
			}
		}
	}
}
