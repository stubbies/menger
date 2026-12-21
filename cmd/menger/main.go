package main

import (
	"context"
	"os"

	"github.com/stubbies/menger/internal/cli"
	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/storage"
)

var version = "dev"

func main() { os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version, initialize)) }

func initialize() (int, error) {
	ctx := context.Background()
	db, e := storage.Open(ctx, os.Getenv("HOME"))
	if e != nil {
		return 0, e
	}
	revision, e := storage.Migrate(ctx, db)
	if closeErr := db.Close(); e == nil && closeErr != nil {
		return 0, d.New(d.Storage, closeErr)
	}
	return revision, e
}
