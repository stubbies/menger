package contracts

import "testing"

func TestTask(t *testing.T) {
	check[Task](t, "task", []string{`{"schema_version":1,"id":"a","project_id":"p","objective":"Build","success_condition":"Tests pass"}`,
		`{"schema_version":1,"id":"a","project_id":"p","objective":"Translate","success_condition":"Reviewer accepts"}`}, []string{`{"schema_version":2,"id":"a","project_id":"p","objective":"Build","success_condition":"Tests pass"}`,
		`{"schema_version":1,"id":" ","project_id":"p","objective":"Build","success_condition":"Tests pass"}`,
		`{"schema_version":1,"id":"a","project_id":"p","objective":"Build","success_condition":"Tests pass","unknown":true}`,
		`{"schema_version":1,"id":"a","objective":"Build","success_condition":"Tests pass"}`,
		`{"schema_version":1,"id":"a","project_id":"p","objective":"","success_condition":"Tests pass"}`,
		`{"schema_version":1,"id":"a","project_id":"p","objective":"Build","success_condition":" "}`})
}
