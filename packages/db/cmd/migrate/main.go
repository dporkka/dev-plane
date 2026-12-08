// Command migrate routes repository-owned migration mutations through the
// shared database custody guard. It does not reconcile historical ledgers.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	dbpkg "github.com/ai-dev-control-plane/db"
)

func run(args []string, databaseURL string, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "packages/db/migrations", "canonical migration directory")
	if err = fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || (fs.Arg(0) != "up" && fs.Arg(0) != "down") {
		return fmt.Errorf("usage: migrate [-dir path] up|down")
	}
	// A missing canonical migration must not silently bypass custody checks.
	if _, err = os.Stat(filepath.Join(*dir, "027_create_factory_specification_drafts.sql")); err != nil {
		return fmt.Errorf("canonical migration directory required: %w", err)
	}
	database, err := dbpkg.New(databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, database.Close()) }()
	if fs.Arg(0) == "up" {
		return database.RunMigrations(*dir)
	}
	return database.RunMigrationsDown(*dir)
}

func main() {
	if err := run(os.Args[1:], os.Getenv("DATABASE_URL"), os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
