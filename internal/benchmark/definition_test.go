package benchmark

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/" + name + ".json")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func definition(t testing.TB) Definition {
	t.Helper()
	d, e := ReadDefinition(bytes.NewReader(fixture(t, "benchmark")))
	if e != nil {
		t.Fatal(e)
	}
	return d
}

func change(t testing.TB, b []byte, old, new string) []byte {
	t.Helper()
	if !bytes.Contains(b, []byte(old)) {
		t.Fatal("missing fixture field", old)
	}
	return bytes.Replace(b, []byte(old), []byte(new), 1)
}

func roundTrip(t testing.TB, b []byte, v any) {
	t.Helper()
	got, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	var a, c any
	if json.Unmarshal(b, &a) != nil || json.Unmarshal(got, &c) != nil || !reflect.DeepEqual(a, c) {
		t.Fatal("wire representation changed")
	}
}

func TestDefinition(t *testing.T) {
	b := fixture(t, "benchmark")
	d := definition(t)
	roundTrip(t, b, d)
	if p, e := d.Plan(2); e != nil || p != (Plan{Cases: 2, Measured: 12, Warmups: 4, Total: 16}) {
		t.Fatal(p, e)
	}
	for _, n := range []int64{0, -1, 3, math.MaxInt64} {
		if _, e := d.Plan(n); e == nil {
			t.Fatal("accepted case count", n)
		}
	}
	d.Schedule.Warmups = math.MaxInt64
	if _, e := d.Plan(2); e == nil {
		t.Fatal("overflow")
	}
	for _, tc := range [][2]string{
		{`"schema_version": 1`, `"schema_version": 2`},
		{`"project_id":`, `"PROJECT_ID":`},
		{`"id": "candidate"`, `"id":"candidate","command":"untrusted"`},
		{`"seed": 42`, `"seed":1,"s\u0065ed":42`},
		{`"seed": 42`, `"seed":1e999999999`},
		{`"repetitions": 3`, `"repetitions":0`},
		{`"warmups": 1`, `"warmups":9223372036854775808`},
		{`"version": "1.0.0"`, `"version":"latest"`},
		{`"timeout_ms": 1000`, `"timeout_ms":-1`},
		{`"reliability_bps": 0`, `"reliability_bps":10001`},
		{`"correctness"`, `"latency"`},
		{`"margins":`, `"extra":`},
	} {
		if _, e := ReadDefinition(bytes.NewReader(change(t, b, tc[0], tc[1]))); e == nil {
			t.Errorf("accepted %s", tc[1])
		}
	}
	for _, s := range []string{string(b) + "{}", strings.Repeat(" ", maxDocument) + string(b), strings.Repeat("[", 30) + "0" + strings.Repeat("]", 30)} {
		if _, e := ReadDefinition(strings.NewReader(s)); e == nil {
			t.Fatal("unbounded input")
		}
	}
}

func FuzzDefinition(f *testing.F) {
	f.Add(fixture(f, "benchmark"))
	f.Add([]byte(`{"a":1,"a":2}`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = ReadDefinition(bytes.NewReader(b)) })
}
