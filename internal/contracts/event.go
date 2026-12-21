package contracts

import (
	"regexp"
	"time"
)

var utc = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-5][0-9]([.][0-9]+)?Z$`)

type Event struct {
	SchemaVersion int     `json:"schema_version"`
	ID            string  `json:"id"`
	ProjectID     string  `json:"project_id"`
	TaskID        string  `json:"task_id"`
	RunID         string  `json:"run_id"`
	Kind          string  `json:"kind"`
	OccurredAt    string  `json:"occurred_at"`
	StepID        *string `json:"step_id,omitempty"`
	DurationMs    *int64  `json:"duration_ms,omitempty"`
}

func (r *Event) UnmarshalJSON(data []byte) error {
	var v Event
	if decode(data, map[string]any{
		"schema_version": &v.SchemaVersion,
		"id":             &v.ID,
		"project_id":     &v.ProjectID,
		"task_id":        &v.TaskID,
		"run_id":         &v.RunID,
		"kind":           &v.Kind,
		"occurred_at":    &v.OccurredAt,
		"step_id":        &v.StepID,
		"duration_ms":    &v.DurationMs,
	}) != nil || v.SchemaVersion != 1 || !present(v.ID, v.ProjectID, v.TaskID, v.RunID, v.Kind, v.OccurredAt) {
		return invalid
	}
	if _, e := time.Parse(time.RFC3339, v.OccurredAt); e != nil || !utc.MatchString(v.OccurredAt) || v.StepID != nil && !present(*v.StepID) || v.DurationMs != nil && *v.DurationMs < 0 {
		return invalid
	}
	*r = v
	return nil
}
