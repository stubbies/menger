package contracts

import (
	"encoding/json/v2"
	"regexp"
)

type PluginManifest struct {
	SchemaVersion int       `json:"schema_version"`
	Component     Component `json:"component"`
	EntryPoint    string    `json:"entry_point"`
	Protocols     []int     `json:"protocol_versions"`
	Observed      []string  `json:"observed"`
	Controlled    []string  `json:"controlled"`
}

var entryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var actionName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

func unique[T comparable](values []T, valid func(T) bool) bool {
	seen := make(map[T]bool)
	for _, v := range values {
		if seen[v] || !valid(v) {
			return false
		}
		seen[v] = true
	}
	return true
}

func (m *PluginManifest) UnmarshalJSON(data []byte) error {
	type plain PluginManifest
	var v plain
	if json.Unmarshal(data, &v, json.RejectUnknownMembers(true)) != nil ||
		v.SchemaVersion != 1 || v.Component.SchemaVersion != 1 || !entryName.MatchString(v.EntryPoint) ||
		len(v.Protocols) == 0 || len(v.Protocols) > 16 || !unique(v.Protocols, func(n int) bool { return n > 0 && n <= 65535 }) ||
		v.Observed == nil || !unique(v.Observed, func(s string) bool { return s == "duration_ms" || s == "tokens" }) ||
		len(v.Controlled) == 0 || len(v.Controlled) > 64 || !unique(v.Controlled, actionName.MatchString) {
		return invalid
	}
	*m = PluginManifest(v)
	return nil
}
