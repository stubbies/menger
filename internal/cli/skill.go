package cli

import (
	"encoding/json"
	"errors"

	"github.com/stubbies/menger/internal/contracts"
	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/mcp"
	"github.com/stubbies/menger/internal/skills"
)

var skillCommands = map[string]command{
	"register": {"project file", true, false, registerSkill},
	"list":     {"project", false, false, listSkills},
	"resolve":  {"project id version", false, false, resolveSkill},
	"remove":   {"project id version", true, false, removeSkill},
	"generate": {"project id version target dir operations dest", false, false, generateSkill},
}

func (r request) registry() skills.Registry {
	return skills.Registry{DB: r.db, Project: r.flags["project"]}
}

func (r request) skillError(e error) error {
	if e == nil {
		return nil
	}
	var missing *skills.MissingDependency
	if errors.As(e, &missing) {
		if err := json.NewEncoder(r.out).Encode(map[string]contracts.Component{"missing_dependency": missing.Ref}); err != nil {
			return err
		}
		return d.New(d.SkillMissing, e)
	}
	codes := map[error]d.Code{
		skills.ErrInvalid:     d.Invalid,
		skills.ErrConflict:    d.SkillConflict,
		skills.ErrNotFound:    d.SkillNotFound,
		skills.ErrCycle:       d.SkillCycle,
		skills.ErrInUse:       d.SkillInUse,
		skills.ErrFeature:     d.SkillFeature,
		skills.ErrTarget:      d.SkillTarget,
		skills.ErrTool:        d.SkillTool,
		skills.ErrDestination: d.SkillDestination,
	}
	if code, ok := codes[e]; ok {
		return d.New(code, e)
	}
	return d.New(d.Storage, e)
}

func registerSkill(r request) error {
	if r.flags["file"] == "" {
		return usage
	}
	f, e := regularFile(r.flags["file"])
	if e != nil {
		return e
	}
	defer f.Close()
	return r.skillError(r.registry().Register(r.ctx, f))
}

func listSkills(r request) error {
	refs, e := r.registry().List(r.ctx)
	if e != nil {
		return r.skillError(e)
	}
	return json.NewEncoder(r.out).Encode(refs)
}

func resolveSkill(r request) error {
	ref, e := contracts.SkillRef(r.flags["id"], r.flags["version"])
	if e != nil {
		return usage
	}
	docs, e := r.registry().Resolve(r.ctx, ref)
	if e != nil {
		return r.skillError(e)
	}
	return json.NewEncoder(r.out).Encode(docs)
}

func removeSkill(r request) error {
	ref, e := contracts.SkillRef(r.flags["id"], r.flags["version"])
	if e != nil {
		return usage
	}
	return r.skillError(r.registry().Remove(r.ctx, ref))
}

func generateSkill(r request) error {
	f := r.flags
	ref, e := contracts.SkillRef(f["id"], f["version"])
	if e != nil || f["target"] == "" || (f["dir"] == "") != (f["operations"] == "") {
		return usage
	}
	var tools []string
	if f["operations"] != "" {
		server, e := mcp.New(r.host(), f["operations"], "")
		if e != nil {
			return d.New(d.Invalid, e)
		}
		tools, e = server.AvailableTools(r.ctx)
		if e != nil {
			return pluginError(e)
		}
	}
	b, e := r.registry().Generate(r.ctx, ref, f["target"], tools)
	if e != nil {
		return r.skillError(e)
	}
	if f["dest"] != "" {
		return r.skillError(b.Install(f["dest"]))
	}
	return json.NewEncoder(r.out).Encode(b.Files())
}
