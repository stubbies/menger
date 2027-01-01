package diagnostics

import "errors"

type Code string

const (
	Usage            Code = "usage"
	Invalid          Code = "invalid_config"
	Permission       Code = "permission"
	Storage          Code = "storage"
	Internal         Code = "internal"
	Execution        Code = "execution"
	Uncertain        Code = "uncertain"
	SkillConflict    Code = "skill_version_conflict"
	SkillNotFound    Code = "skill_not_found"
	SkillMissing     Code = "skill_dependency_missing"
	SkillCycle       Code = "skill_dependency_cycle"
	SkillInUse       Code = "skill_in_use"
	SkillFeature     Code = "skill_unsupported_feature"
	SkillTarget      Code = "skill_unsupported_target"
	SkillTool        Code = "skill_tool_unavailable"
	SkillDestination Code = "skill_destination_conflict"
)

type failure struct {
	code  Code
	cause error
}

func (e *failure) Error() string { return string(e.code) }

func (e *failure) Unwrap() error { return e.cause }

func New(code Code, cause error) error {
	switch code {
	case Usage, Invalid, Permission, Storage, Execution, Uncertain,
		SkillConflict, SkillNotFound, SkillMissing, SkillCycle, SkillInUse, SkillFeature, SkillTarget, SkillTool, SkillDestination:
	default:
		code = Internal
	}
	return &failure{code, cause}
}

func Classify(err error) (Code, int) {
	if err == nil {
		return "", 0
	}
	var f *failure
	if !errors.As(err, &f) {
		return Internal, 1
	}
	if f.code == Usage || f.code == Invalid {
		return f.code, 2
	}
	return f.code, 1
}
