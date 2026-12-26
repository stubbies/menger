package benchmark

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func TestBudgetConcurrentAdmission(t *testing.T) {
	x, g, plan := prepared(t)
	ctx := t.Context()
	x.db.SetMaxOpenConns(4)
	x.new(t, "other")
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, id := range []string{"fresh", "other"} {
		s, e := OpenSession(ctx, x.db, g.Project, id)
		requireOK(t, e)
		v := g
		v.Study = id
		go func() {
			<-start
			results <- admit(ctx, s, v, plan)
		}()
	}
	close(start)
	var accepted, denied int
	for range 2 {
		switch e := <-results; {
		case e == nil:
			accepted++
		case errors.Is(e, ErrBudget):
			denied++
		default:
			t.Fatal(e)
		}
	}
	if accepted != 1 || denied != 1 {
		t.Fatal(accepted, denied)
	}
	var id string
	requireOK(t, x.db.QueryRow("SELECT study FROM experiment_reservations").Scan(&id))
	// Simulate process loss immediately after commit, before any intent.
	s, e := OpenSession(ctx, x.db, g.Project, id)
	requireOK(t, e)
	if x.w.Run(ctx, s) == nil || len(x.f.calls) > 0 {
		t.Fatal("unreserved restart")
	}
	requireOK(t, AbandonStudy(ctx, x.db, g.Project, id))
	if BeginStudy(ctx, x.db, g.Project, id, encoded(x.d)) == nil {
		t.Fatal("reused reservation")
	}
	x.new(t, "next")
	g.Study = "next"
	if !errors.Is(RunExperiment(ctx, x.db, x.w, g, plan), ErrBudget) {
		t.Fatal("lost reservation")
	}
}

func TestBudgetUnknownAndOverflow(t *testing.T) {
	x, g, _ := prepared(t)
	s, e := OpenSession(t.Context(), x.db, g.Project, g.Study)
	requireOK(t, e)
	a := g.Allocation
	for _, bad := range []*Charge{nil, {"actual", "EUR", 1}, {"estimated", "USD", 1}, {"actual", "USD", math.MaxInt64}} {
		j := s.j
		j.Policy.CheckPrice = bad
		if _, e = a.price(j); !errors.Is(e, ErrBudget) {
			t.Fatal(bad, e)
		}
		j = s.j
		j.Policy.ExecutionPrice = bad
		if _, e = a.price(j); !errors.Is(e, ErrBudget) {
			t.Fatal(bad, e)
		}
	}
}

type blockedProbe struct{ *fakeRunner }

func (*blockedProbe) ready(ctx context.Context, _ Study, _ Policy) bool {
	<-ctx.Done()
	return false
}

func TestBudgetDeadline(t *testing.T) {
	x, g, plan := prepared(t)
	x.w.Runner = &blockedProbe{x.f}
	g.Allocation.WallMS = 10
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := RunExperiment(ctx, x.db, x.w, g, plan); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || len(x.f.calls) != 0 {
		t.Fatal(err)
	}
}

func TestBudgetCrashAfterIntent(t *testing.T) {
	x, g, plan := prepared(t)
	ctx := t.Context()
	x.f.run = func(Pin) Process { panic("worker stopped") }
	func() {
		defer func() {
			if recover() != "worker stopped" {
				t.Fatal("expected interrupted launch")
			}
		}()
		_ = RunExperiment(ctx, x.db, x.w, g, plan)
	}()
	s, e := OpenSession(ctx, x.db, g.Project, g.Study)
	requireOK(t, e)
	requireOK(t, s.Recover(ctx))
	if x.w.Run(ctx, s) == nil || len(x.f.calls) != 1 {
		t.Fatal("resumed")
	}
	requireOK(t, s.Seal(ctx))
	r, e := Replay(ctx, x.db, g.Project, g.Study, ReplayRequest{})
	requireOK(t, e)
	if !s.sealed || r.Report.Decision != "incomplete" {
		t.Fatal("unsealed recovery")
	}
}
