package benchmark

import "io"

type Pin struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type Schedule struct {
	Split       string `json:"split"`
	Seed        int64  `json:"seed"`
	Repetitions int64  `json:"repetitions"`
	Warmups     int64  `json:"warmups"`
}

type Limits struct {
	MaxTrials   int64 `json:"max_trials"`
	TimeoutMS   int64 `json:"timeout_ms"`
	OutputBytes int64 `json:"output_bytes"`
}

type Margins struct {
	ReliabilityBPS int64 `json:"reliability_bps"`
	CostMicros     int64 `json:"cost_micros"`
	LatencyNS      int64 `json:"latency_ns"`
}

type Definition struct {
	SchemaVersion   int      `json:"schema_version"`
	Project         string   `json:"project_id"`
	ID              string   `json:"id"`
	Version         string   `json:"version"`
	Reference       Pin      `json:"reference"`
	Candidate       Pin      `json:"candidate"`
	Dataset         Pin      `json:"dataset"`
	Evaluators      []Pin    `json:"evaluators"`
	Schedule        Schedule `json:"schedule"`
	Limits          Limits   `json:"limits"`
	RequiredMetrics []string `json:"required_metrics"`
	Margins         Margins  `json:"margins"`
}

var definitionSchema = compile("benchmark")

func ReadDefinition(r io.Reader) (Definition, error) {
	b, e := bounded(r, maxDocument)
	if e != nil {
		return Definition{}, e
	}
	var d Definition
	if e = decode(b, definitionSchema, &d); e != nil {
		return Definition{}, e
	}
	ids := map[string]bool{}
	for _, v := range d.Evaluators {
		if ids[v.ID] {
			return Definition{}, ErrInvalid
		}
		ids[v.ID] = true
	}
	return d, nil
}

type Plan struct {
	Cases    int64 `json:"cases"`
	Measured int64 `json:"measured_trials"`
	Warmups  int64 `json:"warmup_trials"`
	Total    int64 `json:"total_trials"`
}

// Plan counts both arms. Bound every factor before multiplication, even
// when called with a manually constructed definition.
func (d Definition) Plan(cases int64) (Plan, error) {
	max := d.Limits.MaxTrials
	reps, warm := d.Schedule.Repetitions, d.Schedule.Warmups
	if cases <= 0 || max < 1 || max > 1_000_000 || reps < 1 || warm < 0 || reps > max || warm > max-reps || cases > max/2/(reps+warm) {
		return Plan{}, ErrInvalid
	}
	return Plan{Cases: cases, Measured: 2 * cases * reps, Warmups: 2 * cases * warm, Total: 2 * cases * (reps + warm)}, nil
}
