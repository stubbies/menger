package contracts

import "testing"

func TestEvent(t *testing.T) {
	check[Event](t, "event", []string{`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z"}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","step_id":"s","duration_ms":0}`}, []string{`{"schema_version":2,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z"}`,
		`{"schema_version":1,"id":" ","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z"}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","unknown":true}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","kind":"start","occurred_at":"2026-01-01T01:02:03Z"}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-02-31T12:00:00Z"}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","step_id":" "}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","duration_ms":-1}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","duration_ms":1.5}`,
		`{"schema_version":1,"id":"a","project_id":"p","task_id":"t","run_id":"r","kind":"start","occurred_at":"2026-01-01T01:02:03Z","duration_ms":null}`})
}
