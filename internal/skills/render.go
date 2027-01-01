package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/stubbies/menger/internal/contracts"
)

var (
	ErrTarget      = errors.New("unsupported skill target")
	ErrFeature     = errors.New("unsupported skill feature")
	ErrTool        = errors.New("required tool unavailable")
	ErrDestination = errors.New("skill destination conflict")
)

// Claude Code preprocesses shell snippets and placeholders before the agent
// reads a skill. Refuse these constructs rather than changing their meaning.
var claudeDynamic = regexp.MustCompile("!\\s*`|```\\s*!|\\$(ARGUMENTS|[0-9]|\\{CLAUDE_)")

type Bundle struct {
	name     string
	markdown string
	policy   string
}

// Files returns an independent preview with paths relative to the selected
// skills directory. Install writes exactly these bytes.
func (b Bundle) Files() map[string]string {
	files := map[string]string{b.name + "/SKILL.md": b.markdown}
	if b.policy != "" {
		files[b.name+"/agents/openai.yaml"] = b.policy
	}
	return files
}

func (r Registry) Generate(ctx context.Context, ref contracts.Component, target string, tools []string) (Bundle, error) {
	if target != "codex" && target != "claude-code" {
		return Bundle{}, ErrTarget
	}
	docs, e := r.Resolve(ctx, ref)
	if e != nil {
		return Bundle{}, e
	}
	return render(docs, target, tools)
}

func render(docs []contracts.Skill, target string, tools []string) (Bundle, error) {
	root := docs[len(docs)-1]
	var required []string
	for _, doc := range docs {
		if target == "claude-code" && claudeDynamic.MatchString(doc.Instructions) {
			return Bundle{}, ErrFeature
		}
		for _, cap := range doc.RequiredCapabilities {
			name, ok := strings.CutPrefix(cap, "mcp:")
			if !ok {
				return Bundle{}, ErrFeature
			}
			if !slices.Contains(tools, name) {
				return Bundle{}, ErrTool
			}
			if !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
	}
	slices.Sort(required)
	// JSON double-quoted scalars also protect YAML frontmatter against
	// punctuation, quotes, YAML booleans and document separators.
	name, _ := json.Marshal(root.Component.ID)
	description, _ := json.Marshal(root.Description)
	b := Bundle{name: root.Component.ID}
	var md strings.Builder
	fmt.Fprintf(&md, "---\nname: %s\ndescription: %s\n", name, description)
	switch target {
	case "codex":
		b.policy = "policy:\n  allow_implicit_invocation: false\n"
	case "claude-code":
		md.WriteString("disable-model-invocation: true\n")
	}
	md.WriteString("---\n")
	if len(required) > 0 {
		md.WriteString("\n## Required tools\n\nUse the configured Menger MCP server. Stop if a required tool is unavailable or permission is denied.\n\n")
		for _, tool := range required {
			if target == "claude-code" {
				tool = "mcp__menger__" + tool
			}
			fmt.Fprintf(&md, "- `%s`\n", tool)
		}
		md.WriteString("\nSupply `schema_version` 1 and a string `input`. Check the status of each returned step.\n")
	}
	for _, doc := range docs {
		fmt.Fprintf(&md, "\n## %s@%s\n\n%s", doc.Component.ID, doc.Component.Version, doc.Instructions)
		if !strings.HasSuffix(doc.Instructions, "\n") {
			md.WriteByte('\n')
		}
	}
	b.markdown = md.String()
	return b, nil
}
