package contracts

type Task struct {
	SchemaVersion    int    `json:"schema_version"`
	ID               string `json:"id"`
	ProjectID        string `json:"project_id"`
	Objective        string `json:"objective"`
	SuccessCondition string `json:"success_condition"`
}

func (r *Task) UnmarshalJSON(data []byte) error {
	var v Task
	if decode(data, map[string]any{
		"schema_version":    &v.SchemaVersion,
		"id":                &v.ID,
		"project_id":        &v.ProjectID,
		"objective":         &v.Objective,
		"success_condition": &v.SuccessCondition,
	}) != nil || v.SchemaVersion != 1 || !present(v.ID, v.ProjectID, v.Objective, v.SuccessCondition) {
		return invalid
	}
	*r = v
	return nil
}
