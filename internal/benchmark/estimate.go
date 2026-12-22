package benchmark

import (
	"context"
	"math"
	"slices"
)

// v1 resamples whole paired cases within strata in order of first appearance.
// Indices 249 and 9749 are nearest ranks for 2.5% and 97.5% of 10,000.
const (
	draws     = 10000
	minCases  = 4
	estimator = "paired-strata-v1"
)

type Rule struct {
	Metric, Direction string
	Margin            int64
	Version           int
}

func guardrails(metrics []string, m Margins) ([]Rule, error) {
	if !slices.Contains(metrics, "correctness") || m.LatencyNS < 0 || m.CostMicros < 0 || m.ReliabilityBPS < 0 || m.ReliabilityBPS > 10000 {
		return nil, ErrInvalid
	}
	var rules []Rule
	seen := map[string]bool{}
	for _, metric := range metrics {
		if seen[metric] {
			return nil, ErrInvalid
		}
		seen[metric] = true
		r := Rule{Metric: metric, Version: 1}
		switch metric {
		case "correctness":
			r.Direction = "no_new_failure"
		case "latency":
			r.Direction = "lower"
			r.Margin = m.LatencyNS
		case "cost":
			r.Direction = "lower"
			r.Margin = m.CostMicros
		case "reliability":
			r.Direction = "higher"
			r.Margin = m.ReliabilityBPS
		default:
			return nil, ErrInvalid
		}
		rules = append(rules, r)
	}
	return rules, nil
}

func validRules(j journal) bool {
	rules, e := guardrails(j.Metrics, j.Margins)
	return e == nil && slices.Equal(rules, j.Rules)
}

type Interval struct {
	Estimate, Low, High *float64
	Support             int
	Limitation, Finding string
}

type cluster struct {
	stratum     string
	repetitions int
	success     [2]int
	spend       [2]float64
	delays      []float64
}

func median(x []float64) float64 {
	slices.Sort(x)
	return (x[(len(x)-1)/2] + x[len(x)/2]) / 2
}

// Reduce every case once before drawing. Cost ratios need fresh denominators
// on every draw, including draws in which an arm has no successes.
func reduce(cases []cluster, metric string, buf []float64) (float64, bool) {
	var spend [2]float64
	var successes [2]int
	var reliability float64
	for _, c := range cases {
		switch metric {
		case "latency":
			if len(c.delays) > 0 {
				buf = append(buf, c.delays[0])
			}
		case "reliability":
			reliability += 10000 * float64(c.success[1]-c.success[0]) / float64(c.repetitions)
		case "cost":
			for arm := range 2 {
				successes[arm] += c.success[arm]
				spend[arm] += c.spend[arm]
			}
		}
	}
	switch metric {
	case "latency":
		if len(buf) > 0 {
			return median(buf), true
		}
	case "reliability":
		return reliability / float64(len(cases)), true
	case "cost":
		if successes[0] > 0 && successes[1] > 0 {
			return spend[1]/float64(successes[1]) - spend[0]/float64(successes[0]), true
		}
	}
	return 0, false
}

func classify(r Rule, low, high float64) string {
	if r.Direction == "higher" {
		low, high = -high, -low
	}
	if low > float64(r.Margin) {
		return "regressed"
	}
	if high < -float64(r.Margin) {
		return "improved"
	}
	return "inconclusive"
}

func estimate(ctx context.Context, cases []cluster, r Rule) (Interval, error) {
	ci := Interval{Finding: "inconclusive"}
	var groups [][]int
	index := map[string]int{}
	for i, c := range cases {
		if r.Metric == "latency" && len(c.delays) == 0 {
			continue
		}
		ci.Support++
		k, ok := index[c.stratum]
		if !ok {
			k = len(groups)
			index[c.stratum] = k
			groups = append(groups, nil)
		}
		groups[k] = append(groups[k], i)
	}
	buf := make([]float64, 0, len(cases))
	v, ok := reduce(cases, r.Metric, buf)
	if !ok {
		ci.Limitation = "undefined"
		return ci, nil
	}
	ci.Estimate = &v
	if ci.Support != len(cases) {
		ci.Limitation = "unpaired"
		return ci, nil
	}
	if ci.Support < minCases {
		ci.Limitation = "few_cases"
		return ci, nil
	}
	for _, g := range groups {
		if len(g) < 2 {
			ci.Limitation = "singleton_stratum"
			return ci, nil
		}
	}
	// Park-Miller 48271 with fixed seed 1 and rejection to avoid modulo bias.
	var state int64 = 1
	const mod = 2147483647
	sample := make([]cluster, len(cases))
	values := make([]float64, draws)
	for i := range values {
		if i%64 == 0 && ctx.Err() != nil {
			return Interval{}, ctx.Err()
		}
		for _, g := range groups {
			n := int64(len(g))
			for _, dst := range g {
				for {
					state = state * 48271 % mod
					if state-1 < (mod-1)/n*n {
						break
					}
				}
				sample[dst] = cases[g[(state-1)%n]]
			}
		}
		value, ok := reduce(sample, r.Metric, buf)
		if !ok || math.IsNaN(value) {
			ci.Limitation = "undefined_draw"
			return ci, nil
		}
		values[i] = value
	}
	slices.Sort(values)
	ci.Low, ci.High = &values[249], &values[9749]
	if values[0] == values[draws-1] {
		ci.Limitation = "degenerate"
		return ci, nil
	}
	ci.Finding = classify(r, *ci.Low, *ci.High)
	return ci, nil
}

func clusters(j journal, c Comparison) []cluster {
	index := map[string]int{}
	var cases []cluster
	for _, p := range c.Measured.Pairs {
		i, ok := index[p.Case]
		if !ok {
			i = len(cases)
			index[p.Case] = i
			cases = append(cases, cluster{stratum: j.Strata[p.Case]})
		}
		row := &cases[i]
		row.repetitions++
		if p.ReferenceVerified {
			row.success[0]++
		}
		if p.CandidateVerified {
			row.success[1]++
		}
		if p.DeltaNS != nil {
			row.delays = append(row.delays, float64(*p.DeltaNS))
		}
	}
	for _, t := range j.Study.Trials {
		if t.Warmup {
			continue
		}
		arm := 0
		if t.Arm == "candidate" {
			arm = 1
		}
		for _, a := range t.Attempts {
			for _, charge := range a.Measurements.Charges {
				cases[index[t.Case]].spend[arm] += float64(charge.Micros)
			}
		}
	}
	for i, c := range cases {
		if len(c.delays) > 0 {
			cases[i].delays = []float64{median(c.delays)}
		}
	}
	return cases
}
