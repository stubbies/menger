package contracts

import "regexp"

var exactVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)(-(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)([.](0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*))*)?([+][0-9A-Za-z-]+([.][0-9A-Za-z-]+)*)?$`)

type Component struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Version       string `json:"version"`
}

func (r *Component) UnmarshalJSON(data []byte) error {
	var v Component
	if decode(data, map[string]any{
		"schema_version": &v.SchemaVersion,
		"id":             &v.ID,
		"version":        &v.Version,
	}) != nil || v.SchemaVersion != 1 || !present(v.ID, v.Version) {
		return invalid
	}
	if !exactVersion.MatchString(v.Version) {
		return invalid
	}
	*r = v
	return nil
}
