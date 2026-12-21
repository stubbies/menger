package projects

import (
	"os"
	"testing"

	"github.com/stubbies/menger/internal/storage"
)

func TestRegistration(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	root := t.TempDir()
	db, e := storage.Open(ctx, home)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	other, e := storage.Existing(ctx, home, false)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	ch := make(chan string)
	go func() { id, _ := Register(ctx, other, root, "demo"); ch <- id }()
	id, e := Register(ctx, db, root, "demo")
	if second := <-ch; e != nil || id == "" || id != second {
		t.Fatal(id, second, e)
	}
	if _, e := Register(ctx, db, root, "other"); e == nil {
		t.Fatal("rebound")
	}
	if j, e := Register(ctx, db, t.TempDir(), "demo"); e != nil || id == j {
		t.Fatal(j, e)
	}
	if a, _ := os.ReadDir(root); len(a) != 0 {
		t.Fatal(a)
	}
}

func TestDiscover(t *testing.T) {
	ctx := t.Context()
	db, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	base := t.TempDir()
	for _, path := range []string{"/a/b/c", "/ab"} {
		if e = os.MkdirAll(base+path, 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e = os.Symlink(base+"/ab", base+"/a/escape"); e != nil {
		t.Fatal(e)
	}
	a, _ := Register(ctx, db, base+"/a", "a")
	b, _ := Register(ctx, db, base+"/a/b", "b")
	if id, e := Discover(ctx, db, base+"/a/b/c", ""); e != nil || id != b {
		t.Fatal(id, e)
	}
	for _, p := range []string{"/a/b/c", "/ab", "/a/escape", "/missing"} {
		if _, e := Discover(ctx, db, base+p, a); e == nil {
			t.Fatal(p)
		}
	}
}
