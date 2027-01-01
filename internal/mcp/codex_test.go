package mcp

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stubbies/menger/internal/adapters/codex"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
)

func TestCodexToolAttribution(t *testing.T) {
	f := setup(t)
	c := f.client(t, false)
	c.rpc(call("forbidden"), "-32001")
	line := c.rpc(call("demo"), `"structuredContent"`)
	var response struct {
		Result struct{ StructuredContent json.RawMessage }
	}
	check(t, json.Unmarshal([]byte(line), &response))
	var stream codex.Stream
	_, e := stream.Decode([]byte(`{"type":"turn.started"}`))
	check(t, e)
	item := fmt.Sprintf(`{"type":"item.completed","item":{"type":"mcp_tool_call","server":"menger","tool":"demo","result":{"structured_content":%s}}}`, response.Result.StructuredContent)
	_, e = stream.Decode([]byte(item))
	check(t, e)
	fact, e := stream.Decode([]byte(`{"type":"turn.completed","usage":{"input_tokens":11}}`))
	check(t, e)
	var counter observation.Counter
	check(t, counter.Add(1, fact.Counts, false))
	ctx := t.Context()
	p := f.host.Project
	db := f.host.DB
	ref, e := ledger.RecordObservation(ctx, db, ledger.Ref{Project: p}, ledger.Outcome{Status: "completed"}, "codex", counter.Totals, stream.Call)
	check(t, e)
	history, e := ledger.History(ctx, db, p, 0, 10)
	check(t, e)
	if len(history) != 1 || history[0].Task != ref.Task || history[0].Verdict != "verified" {
		t.Fatal(history)
	}
	events, e := ledger.Inspect(ctx, db, p, ref.Run)
	check(t, e)
	if len(events) != 7 || events[1].Kind != "tool.invoked" || *events[4].StepID != stream.Call.Check || events[4].Verdict != "verified" || events[5].Kind != "client.completed" {
		t.Fatal(events)
	}
}
