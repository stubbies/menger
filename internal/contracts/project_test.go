package contracts

import "testing"

func TestProject(t *testing.T) {
	check[Project](t, "project", []string{`{"schema_version":1,"id":"a","name":"Αθήνα"}`}, []string{`{"schema_version":2,"id":"a","name":"Αθήνα"}`,
		`{"schema_version":1,"id":" ","name":"Αθήνα"}`,
		`{"schema_version":1,"id":"a","name":"Αθήνα","unknown":true}`,
		`{"schema_version":1,"id":"a"}`})
}
