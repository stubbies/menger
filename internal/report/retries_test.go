package report

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func retryDB(t testing.TB) (*sql.DB, string) {
	t.Helper()
	ctx := t.Context()
	db, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	p, e := projects.Register(ctx, db, t.TempDir(), "example")
	if e != nil {
		t.Fatal(e)
	}
	return db, p
}

func retryStep(t testing.TB, db *sql.DB, p, task, role, status string, duration *int64) ledger.Ref {
	t.Helper()
	label := ""
	if task == "" {
		label = "SECRET"
	}
	r, e := ledger.Start(t.Context(), db, p, task, label, label, role)
	if e != nil {
		t.Fatal(e)
	}
	if status != "running" {
		if e = ledger.Finish(t.Context(), db, r, ledger.Outcome{Status: status, Duration: duration}); e != nil {
			t.Fatal(e)
		}
	}
	return r
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRetries(t *testing.T) {
	db, p := retryDB(t)
	ctx := t.Context()
	other, e := projects.Register(ctx, db, t.TempDir(), "other")
	if e != nil {
		t.Fatal(e)
	}
	retryStep(t, db, other, "", "execute", "cancelled", nil)
	empty, e := Retries(ctx, db, p, "", "")
	if e != nil || empty.Tasks != 0 || empty.RetryMS != nil || empty.Failures == nil {
		t.Fatal(empty, e)
	}
	zero, seven := int64(0), int64(7)
	first := retryStep(t, db, p, "", "execute", "failed", &seven)
	const start = "2024-01-01T00:00:00.000000000Z"
	if _, e = db.Exec("UPDATE runs SET started=? WHERE id=?", start, first.Run); e != nil {
		t.Fatal(e)
	}
	second := retryStep(t, db, p, "", "execute", "failed", nil)
	retryStep(t, db, p, first.Task, "execute", "failed", &zero)
	retryStep(t, db, p, first.Task, "execute", "failed", nil)
	retryStep(t, db, p, second.Task, "observe", "timed_out", &seven)
	retryStep(t, db, p, second.Task, "observe", "running", nil)
	const end = "2024-01-02T00:00:00.000000000Z"
	if _, e = db.Exec("UPDATE runs SET started=? WHERE id=? OR attempt>1", end, second.Run); e != nil {
		t.Fatal(e)
	}
	window, e := Retries(ctx, db, p, start, end)
	if e != nil || window.Tasks != 1 || window.AdditionalAttempts != 2 || window.TimedRetries != 1 || window.RetryMS == nil || *window.RetryMS != 0 {
		t.Fatal(window, e)
	}
	r, e := Retries(ctx, db, p, "", "")
	if e != nil || r.Tasks != 2 || r.RetriedTasks != 2 || r.AdditionalAttempts != 4 || r.TimedRetries != 2 || r.ActiveRetries != 1 || *r.RetryMS != 7 {
		t.Fatal(r, e)
	}
	if !reflect.DeepEqual(r.Failures, []FailurePattern{{"execute", "failed", 4, 2, 1}, {"observe", "timed_out", 1, 1, 0}}) {
		t.Fatal(r.Failures)
	}
	var b bytes.Buffer
	if e = r.Print(&b); e != nil {
		t.Fatal(e)
	}
	if e = json.NewEncoder(&b).Encode(r); e != nil {
		t.Fatal(e)
	}
	for _, marker := range []string{"SECRET", first.Task, first.Run, p} {
		if strings.Contains(b.String(), marker) {
			t.Fatal("private marker")
		}
	}
	if e = r.Print(closedWriter{}); !errors.Is(e, io.ErrClosedPipe) {
		t.Fatal(e)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = Retries(cancelled, db, p, "", ""); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestCancelledRetriesReadOnly(t *testing.T) {
	db, p := retryDB(t)
	a := retryStep(t, db, p, "", "observe", "failed", nil)
	retryStep(t, db, p, a.Task, "execute", "cancelled", nil)
	retryStep(t, db, p, a.Task, "execute", "cancelled", nil)
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	r, err := Retries(t.Context(), db, p, "", "")
	if err != nil || r.AdditionalAttempts != 2 || r.ActiveRetries != 0 || r.TimedRetries != 0 || r.RetryMS != nil {
		t.Fatal(r, err)
	}
	want := []FailurePattern{{"execute", "cancelled", 2, 1, 1}, {"observe", "failed", 1, 1, 0}}
	if !reflect.DeepEqual(r.Failures, want) {
		t.Fatal(r.Failures)
	}
	var out bytes.Buffer
	if err := r.Print(&out); err != nil || !strings.Contains(out.String(), "unavailable (0/2 retries timed)") {
		t.Fatal(out.String(), err)
	}
}

func TestRetryOverflow(t *testing.T) {
	db, p := retryDB(t)
	a := retryStep(t, db, p, "", "execute", "failed", nil)
	big, one := int64(math.MaxInt64), int64(1)
	retryStep(t, db, p, a.Task, "execute", "failed", &big)
	retryStep(t, db, p, a.Task, "execute", "completed", &one)
	if _, e := Retries(t.Context(), db, p, "", ""); !errors.Is(e, accounting.Invalid) {
		t.Fatal(e)
	}
}

func BenchmarkRetries(b *testing.B) {
	db, p := retryDB(b)
	for range 100 {
		a := retryStep(b, db, p, "", "execute", "failed", nil)
		retryStep(b, db, p, a.Task, "execute", "completed", nil)
	}
	b.ReportAllocs()
	for b.Loop() {
		r, e := Retries(b.Context(), db, p, "", "")
		if e != nil || r.AdditionalAttempts != 100 {
			b.Fatal(e)
		}
	}
}
