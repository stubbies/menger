package projects

import (
	"github.com/stubbies/menger/internal/storage"
	"os"
	"testing"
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
