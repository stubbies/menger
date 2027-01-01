package ledger

import (
	"fmt"
	"testing"
)

func TestHookDelivery(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	r, e := Start(ctx, db, p, "", "agent", "test", "execute")
	must(t, e)
	send := func(id, kind string) { t.Helper(); must(t, Hook(ctx, db, p, r.Run, "claude-code", id, kind)) }
	if Hook(ctx, db, "foreign", r.Run, "codex", "first", "started") == nil {
		t.Fatal("cross-project delivery")
	}
	for i, end := range []string{"completed", "failed", "cancelled"} {
		id := fmt.Sprint(i)
		for range 2 {
			send(id, "started")
			send(id, end)
		}
	}
	must(t, Finish(ctx, db, r, Outcome{Status: "completed"}))
	send("0", "completed")
	items, e := Inspect(ctx, db, p, r.Run)
	must(t, e)
	if len(items) != 8 {
		t.Fatal(items)
	}
	send("late", "started")
	send("1", "cancelled")
	items, e = Inspect(ctx, db, p, r.Run)
	must(t, e)
	if len(items) != 9 || items[8].Kind != "hook.gap" {
		t.Fatal(items)
	}
	history, e := History(ctx, db, p, 0, 10)
	must(t, e)
	if len(history) != 1 || history[0].Status != "completed" || history[0].Verdict != "pending" {
		t.Fatal(history)
	}
}

func BenchmarkHookPair(b *testing.B) {
	db, p := fixture(b)
	ctx := b.Context()
	for _, enable := range []bool{false, true} {
		b.Run(fmt.Sprintf("hooks=%t", enable), func(b *testing.B) {
			for b.Loop() {
				r, e := Start(ctx, db, p, "", "agent", "test", "execute")
				must(b, e)
				if enable {
					must(b, Hook(ctx, db, p, r.Run, "codex", "call", "started"))
					must(b, Hook(ctx, db, p, r.Run, "codex", "call", "completed"))
				}
				must(b, Finish(ctx, db, r, Outcome{Status: "completed"}))
			}
		})
	}
}
