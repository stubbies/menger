package contracts

import (
	"strings"
	"testing"
)

func TestSkill(t *testing.T) {
	const dep = `{"schema_version":1,"id":"base","version":"1.0.0"}`
	const good = `{"schema_version":1,"component":{"schema_version":1,"id":"review-changes","version":"2.0.0-rc.1+build.2"},"description":"Review work","instructions":"Read the diff.\nCheck it.","dependencies":[` + dep + `],"required_capabilities":["mcp:review"]}`
	bad := []string{}
	for _, pair := range [][2]string{
		{"review-changes", "../work"}, {"review-changes", "review--diff"}, {"review-changes", strings.Repeat("a", 65)},
		{"1.0.0", "latest"}, {"2.0.0-rc.1+build.2", "^2.0.0"}, {"Review work", " "}, {"Review work", `review\nother: value`},
		{`Read the diff.\nCheck it.`, ""}, {`Read the diff.`, `\u0000`},
		{dep, dep + "," + dep}, {dep, `null`}, {`[` + dep + `]`, "null"}, {`"mcp:review"`, `"a","a"`}, {"mcp:review", "invalid tool"},
		{`"instructions"`, `"other"`}, {`"component"`, `"schema_version":1,"component"`},
		{`"id":"base"`, `"id":"base","id":"base"`}, {`"schema_version":1`, `"schema_version":2`},
	} {
		bad = append(bad, strings.Replace(good, pair[0], pair[1], 1))
	}
	check[Skill](t, "skill", []string{good, strings.NewReplacer(dep, "", `"mcp:review"`, "").Replace(good)}, bad)
}
