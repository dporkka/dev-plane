package db

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestLegacy027CustodySQLite(t *testing.T) {
	database, err := New("file:" + filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	checkLegacy027Custody(t, database)
}

func TestLegacy027CustodyPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_CUSTODY_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_custody_test" {
		t.Fatal("refusing non-fixture database")
	}
	database, err := New(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	checkLegacy027Custody(t, database)
}

func checkLegacy027Custody(t *testing.T, database *DB) {
	t.Helper()
	// Reconstruct the historical migration directory from the preserved identical
	// outbox SQL, not by editing the applied version ledger.
	dir := t.TempDir()
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || len(name) < 4 || name[:3] > "026" {
			continue
		}
		b, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile("migrations/030_agentvault_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "027_agentvault_outbox.sql"), old, 0600); err != nil {
		t.Fatal(err)
	}
	if err = goose.SetDialect(gooseDialect(database.Driver)); err != nil {
		t.Fatal(err)
	}
	if err = goose.Up(database.DB, dir); err != nil {
		t.Fatal(err)
	}
	if _, err = database.Exec("INSERT INTO agentvault_outbox(task_id,project_id,repository_id,source,created_ns,destination_id) VALUES ('legacy','p','r','web',1,'d')"); err != nil {
		t.Fatal(err)
	}
	err = database.RunMigrations("migrations")
	if !errors.Is(err, ErrFactoryMigrationCustody) {
		t.Fatalf("legacy version collision not blocked explicitly: %v", err)
	}
	if err = database.RunMigrationsDown("migrations"); !errors.Is(err, ErrFactoryMigrationCustody) {
		t.Fatalf("legacy rollback not blocked: %v", err)
	}
	var n int
	if err = database.QueryRow("SELECT COUNT(*) FROM agentvault_outbox WHERE task_id='legacy'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("outbox custody lost: %d %v", n, err)
	}
	if err = database.QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE version_id>27").Scan(&n); err != nil || n != 0 {
		t.Fatalf("migration mutated ledger: %d %v", n, err)
	}
}
