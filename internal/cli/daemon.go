package cli

import (
	"os"

	"github.com/stubbies/menger/internal/daemon"
	"github.com/stubbies/menger/internal/storage"
)

func serve(r request) error {
	dir, e := storage.StateDir(os.Getenv("HOME"))
	if e != nil {
		return e
	}
	return daemon.Serve(r.ctx, r.db, dir, nil)
}
