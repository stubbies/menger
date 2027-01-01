package contracts

import (
	"encoding/json/v2"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Skill is a portable instruction record. Requirements describe dependencies,
// never permissions to run tools.
type Skill struct {
	SchemaVersion        int         `json:"schema_version"`
	Component            Component   `json:"component"`
	Description          string      `json:"description"`
	Instructions         string      `json:"instructions"`
	Dependencies         []Component `json:"dependencies"`
	RequiredCapabilities []string    `json:"required_capabilities"`
}

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
var capabilityName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,47}(:[a-z][a-z0-9_]{0,47})?$`)

// SkillRef validates a directory-safe name and an exact component version.
func SkillRef(id, version string) (Component, error) {
	if len(id) > 64 || !skillName.MatchString(id) || len(version) > 128 || !exactVersion.MatchString(version) {
		return Component{}, invalid
	}
	return Component{SchemaVersion: 1, ID: id, Version: version}, nil
}

func validSkillRef(c Component) bool {
	ref, e := SkillRef(c.ID, c.Version)
	return e == nil && ref == c
}

func (s *Skill) UnmarshalJSON(data []byte) error {
	type plain Skill
	var v plain
	if json.Unmarshal(data, &v, json.RejectUnknownMembers(true)) != nil || v.SchemaVersion != 1 ||
		!validSkillRef(v.Component) || !present(v.Description, v.Instructions) ||
		utf8.RuneCountInString(v.Description) > 1024 || strings.ContainsAny(v.Description, "\x00\r\n") ||
		utf8.RuneCountInString(v.Instructions) > 32768 || strings.ContainsRune(v.Instructions, 0) ||
		v.Dependencies == nil || len(v.Dependencies) > 32 || !unique(v.Dependencies, validSkillRef) ||
		v.RequiredCapabilities == nil || len(v.RequiredCapabilities) > 32 || !unique(v.RequiredCapabilities, capabilityName.MatchString) {
		return invalid
	}
	*s = Skill(v)
	return nil
}
