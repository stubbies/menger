package skills

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/contracts"
	"go.yaml.in/yaml/v3"
)

func read(t *testing.T, name string) string {
	t.Helper()
	data, e := os.ReadFile(name)
	must(t, e)
	return string(data)
}

func TestGenerateGolden(t *testing.T) {
	r, _ := fixture(t)
	ctx := t.Context()
	dep := skill("base")
	dep.RequiredCapabilities = []string{"mcp:review"}
	doc := skill("review-patch", dep.Component)
	doc.Description = `Check: "draft" #1 \ Δ`
	doc.Instructions = "Review the patch.\nKeep `code` and **emphasis**."
	doc.RequiredCapabilities = []string{"mcp:review", "mcp:check"}
	must(t, r.Register(ctx, records(t, []contracts.Skill{dep, doc})))
	for _, target := range []string{"codex", "claude-code"} {
		t.Run(target, func(t *testing.T) {
			dest := t.TempDir()
			want := map[string]string{"review-patch/SKILL.md": read(t, "testdata/"+target+".golden")}
			if target == "codex" {
				want["review-patch/agents/openai.yaml"] = read(t, "testdata/openai.yaml.golden")
			}
			for range 2 {
				b, e := r.Generate(ctx, doc.Component, target, []string{"review", "check"})
				must(t, e)
				if !reflect.DeepEqual(b.Files(), want) {
					t.Fatalf("unexpected preview %q", b.Files())
				}
				var meta map[string]any
				must(t, yaml.Unmarshal([]byte(strings.Split(b.markdown, "---\n")[1]), &meta))
				if meta["description"] != doc.Description || meta["name"] != doc.Component.ID || (meta["disable-model-invocation"] == true) != (target == "claude-code") {
					t.Fatal(meta)
				}
				must(t, b.Install(dest))
				for name, body := range want {
					if read(t, dest+"/"+name) != body {
						t.Fatal(name)
					}
				}
			}
		})
	}
	if _, e := r.Generate(ctx, doc.Component, "codex", []string{"check"}); e != ErrTool {
		t.Fatal(e)
	}
	if _, e := r.Generate(ctx, doc.Component, "unsupported", nil); e != ErrTarget {
		t.Fatal(e)
	}
}

func TestUnsupportedFeatures(t *testing.T) {
	doc := skill("demo")
	for _, body := range []string{"run !`echo test`", "```!\necho test\n```", "$ARGUMENTS", "$0", "${CLAUDE_SKILL_DIR}"} {
		doc.Instructions = body
		if _, e := render([]contracts.Skill{doc}, "claude-code", nil); e != ErrFeature {
			t.Fatal(body, e)
		}
	}
	doc.Instructions = "Review work."
	doc.RequiredCapabilities = []string{"shell"}
	if _, e := render([]contracts.Skill{doc}, "codex", nil); e != ErrFeature {
		t.Fatal(e)
	}
}

func TestProtectDestination(t *testing.T) {
	dest := t.TempDir()
	doc := skill("demo")
	b, e := render([]contracts.Skill{doc}, "codex", nil)
	must(t, e)
	must(t, b.Install(dest))
	sentinel := dest + "/demo/unrelated"
	path := dest + "/demo/SKILL.md"
	must(t, os.WriteFile(sentinel, []byte("do not touch"), 0600))
	must(t, os.WriteFile(path, []byte("hand edited"), 0600))
	if e = b.Install(dest); e != ErrDestination || read(t, path) != "hand edited" || read(t, sentinel) != "do not touch" {
		t.Fatal(e)
	}
	outside := t.TempDir()
	must(t, os.Symlink(outside, dest+"/redirect"))
	must(t, os.Symlink(outside, dest+"/redirect-skill"))
	if e = b.Install(dest + "/redirect"); e != ErrDestination {
		t.Fatal(e)
	}
	b.name = "redirect-skill"
	if e = b.Install(dest); e != ErrDestination {
		t.Fatal(e)
	}
	if names, e := os.ReadDir(outside); e != nil || len(names) != 0 {
		t.Fatal(names, e)
	}
}
