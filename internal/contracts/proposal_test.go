package contracts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProposalValidation(t *testing.T) {
	digest := strings.Repeat("a", 64)
	alt := `{"hypothesis":"reduce_input","variant_sha256":"` + digest + `","low_cost_micros":0,"high_cost_micros":2,"experiment_micros":1}`
	valid := `{"schema_version":1,"baseline_sha256":"` + digest + `","cost_basis":"USD/actual","alternatives":[` + alt + `]}`
	var p ProposalPlan
	if err := json.Unmarshal([]byte(valid), &p); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{`"schema_version":1`, `"schema_version":2`},
		{alt, ""}, {alt, alt + "," + alt}, {digest, "bad"}, {"reduce_input", "SECRET"}, {"USD/actual", "usd/actual"},
		{`,"experiment_micros":1`, ""}, {`"low_cost_micros":0`, `"low_cost_micros":3`},
		{`"experiment_micros":1`, `"experiment_micros":9223372036854775807`},
		{`"experiment_micros":1`, `"experiment_micros":null`},
		{`"experiment_micros":1`, `"experiment_micros":0,"experiment_micros":1`},
		{`"experiment_micros":1`, `"experiment_micros":0,"unknown":1`},
	} {
		if json.Unmarshal([]byte(strings.Replace(valid, pair[0], pair[1], 1)), &p) == nil {
			t.Fatal(pair)
		}
	}
}
