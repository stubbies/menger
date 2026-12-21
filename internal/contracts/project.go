package contracts

type Project struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Name          string `json:"name"`
}

func (r *Project) UnmarshalJSON(data []byte) error {
	var v Project
	if decode(data, map[string]any{
		"schema_version": &v.SchemaVersion,
		"id":             &v.ID,
		"name":           &v.Name,
	}) != nil || v.SchemaVersion != 1 || !present(v.ID, v.Name) {
		return invalid
	}
	*r = v
	return nil
}
