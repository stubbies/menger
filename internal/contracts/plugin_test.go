package contracts

import (
	"strings"
	"testing"
)

func TestPluginManifest(t *testing.T) {
	const good = `{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"2.3.4"},"entry_point":"demo.sh","protocol_versions":[1,2],"observed":[],"controlled":["format","cancel"]}`
	bad := []string{}
	for _, pair := range [][2]string{
		{`"id":"demo"`, `"id":"first","id":"demo"`},
		{"demo.sh", "../tool"}, {"demo.sh", "/bin/tool"}, {"demo.sh", "."}, {"2.3.4", "^2.0.0"},
		{"[1,2]", "[0]"}, {"[1,2]", "[1,1]"}, {"[1,2]", "[]"}, {"[1,2]", "[65536]"},
		{"[]", "null"}, {"[]", `["duration_ms","duration_ms"]`}, {"[]", `["cancel"]`},
		{`"format"`, `"cancel"`}, {"format", "do things"}, {`"observed":[],`, ""},
		{`"controlled"`, `"extra":0,"controlled"`}, {`"controlled"`, `"controlled":[],"controlled"`},
	} {
		bad = append(bad, strings.Replace(good, pair[0], pair[1], 1))
	}
	check[PluginManifest](t, "plugin", []string{good, strings.Replace(good, "[]", `["duration_ms","tokens"]`, 1)}, bad)
}
