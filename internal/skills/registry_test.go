package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixture(t testing.TB) (Registry, string) {
	t.Helper()
	home := t.TempDir()
	db, e := storage.Open(t.Context(), home)
	must(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(t.Context(), db)
	must(t, e)
	project, e := projects.Register(t.Context(), db, t.TempDir(), "example")
	must(t, e)
	return Registry{db, project}, home
}

func skill(id string, deps ...contracts.Component) contracts.Skill {
	return contracts.Skill{
		SchemaVersion:        1,
		Component:            contracts.Component{SchemaVersion: 1, ID: id, Version: "1.0.0"},
		Description:          "Review " + id,
		Instructions:         "Read " + id + ".",
		Dependencies:         append([]contracts.Component{}, deps...),
		RequiredCapabilities: []string{},
	}
}

func records(t testing.TB, v any) *bytes.Reader {
	t.Helper()
	b, e := json.Marshal(v)
	must(t, e)
	return bytes.NewReader(b)
}

func TestRegistry(t *testing.T) {
	r, home := fixture(t)
	ctx := t.Context()
	other, e := projects.Register(ctx, r.DB, t.TempDir(), "other")
	must(t, e)
	shared := skill("shared")
	left := skill("left", shared.Component)
	right := skill("right", shared.Component)
	root := skill("root", left.Component, right.Component)
	root.RequiredCapabilities = []string{"mcp:greeting"}
	must(t, r.Register(ctx, records(t, []contracts.Skill{root, right, left, shared})))
	must(t, r.Register(ctx, records(t, root)))
	if e = r.Remove(ctx, shared.Component); e != ErrInUse {
		t.Fatal(e)
	}
	newer := root
	newer.Component.Version = "2.0.0"
	newer.Instructions = "Different."
	must(t, r.Register(ctx, records(t, newer)))
	must(t, r.DB.Close())
	db, e := storage.Existing(ctx, home, false)
	must(t, e)
	defer db.Close()
	r.DB = db
	got, e := r.Resolve(ctx, root.Component)
	must(t, e)
	if !reflect.DeepEqual(got, []contracts.Skill{shared, left, right, root}) {
		t.Fatal(got)
	}
	list, e := r.List(ctx)
	must(t, e)
	if !reflect.DeepEqual(list, []contracts.Component{left.Component, right.Component, root.Component, newer.Component, shared.Component}) {
		t.Fatal(list)
	}
	q := Registry{db, other}
	if _, e = q.Resolve(ctx, root.Component); e != ErrNotFound {
		t.Fatal(e)
	}
	if e = q.Register(ctx, records(t, root)); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
	if e = q.Remove(ctx, root.Component); e != ErrNotFound {
		t.Fatal(e)
	}
	standalone := skill("root")
	standalone.Instructions = "Other project."
	must(t, q.Register(ctx, records(t, standalone)))
	must(t, r.Remove(ctx, root.Component))
	if _, e = r.Resolve(ctx, root.Component); e != ErrNotFound {
		t.Fatal(e)
	}
	if e = r.Remove(ctx, left.Component); e != ErrInUse {
		t.Fatal(e)
	}
	counts, e := ledger.Purge(ctx, db, r.Project, r.Project)
	must(t, e)
	if counts["skills"] != 4 {
		t.Fatal(counts)
	}
	if list, e := r.List(ctx); e != nil || len(list) != 0 {
		t.Fatal(e, list)
	}
	if got, e := q.Resolve(ctx, root.Component); e != nil || !reflect.DeepEqual(got, []contracts.Skill{standalone}) {
		t.Fatal(e, got)
	}
	must(t, q.Remove(ctx, root.Component))
}

func TestAtomicRegister(t *testing.T) {
	r, _ := fixture(t)
	ctx := t.Context()
	a := skill("one")
	b := skill("two", a.Component)
	a.Dependencies = []contracts.Component{b.Component}
	base := skill("existing")
	must(t, r.Register(ctx, records(t, base)))
	conflict := base
	conflict.Instructions = "mutated"
	self := skill("self")
	self.Dependencies = []contracts.Component{self.Component}
	for _, tc := range []struct {
		docs []contracts.Skill
		err  error
	}{
		{[]contracts.Skill{a, b}, ErrCycle},
		{[]contracts.Skill{self}, ErrCycle},
		{[]contracts.Skill{skill("new"), b}, ErrMissing},
		{[]contracts.Skill{skill("new"), conflict}, ErrConflict},
	} {
		if e := r.Register(ctx, records(t, tc.docs)); !errors.Is(e, tc.err) {
			t.Fatalf("want %v, got %v", tc.err, e)
		}
		list, e := r.List(ctx)
		must(t, e)
		if !reflect.DeepEqual(list, []contracts.Component{base.Component}) {
			t.Fatal(list)
		}
		old, e := r.Resolve(ctx, base.Component)
		must(t, e)
		if !reflect.DeepEqual(old, []contracts.Skill{base}) {
			t.Fatal(old)
		}
	}
	raw, _ := json.Marshal(base)
	for _, s := range []string{"[]", "null", "{}", string(raw) + "," + string(raw), strings.Repeat(" ", 65537) + string(raw)} {
		if e := r.Register(ctx, strings.NewReader(s)); e != ErrInvalid {
			t.Fatal(e)
		}
	}
}

func BenchmarkResolve(b *testing.B) {
	r, _ := fixture(b)
	docs := []contracts.Skill{skill("first")}
	for i := 1; i < 16; i++ {
		docs = append(docs, skill(fmt.Sprintf("skill-%d", i), docs[i-1].Component))
	}
	must(b, r.Register(b.Context(), records(b, docs)))
	for b.Loop() {
		got, e := r.Resolve(b.Context(), docs[15].Component)
		if e != nil || len(got) != 16 {
			b.Fatal(e)
		}
	}
}
