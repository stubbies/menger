package contracts

import "testing"

func TestComponent(t *testing.T) {
	check[Component](t, "component", []string{`{"schema_version":1,"id":"a","version":"1.2.3-rc.1+build.03"}`,
		`{"schema_version":1,"id":"a","version":"0.0.0"}`}, []string{`{"schema_version":2,"id":"a","version":"1.2.3-rc.1+build.03"}`,
		`{"schema_version":1,"id":" ","version":"1.2.3-rc.1+build.03"}`,
		`{"schema_version":1,"id":"a","version":"1.2.3-rc.1+build.03","unknown":true}`,
		`{"schema_version":1,"id":"a","version":"01.0.0"}`,
		`{"schema_version":1,"id":"a","version":"1.2.3-01"}`,
		`{"schema_version":1,"id":"a","version":"^1.0.0"}`,
		`{"schema_version":1,"id":"a","version":"1.2"}`,
		`{"id":"a","id":"b","version":"1.0.0","schema_version":1}`})
}
