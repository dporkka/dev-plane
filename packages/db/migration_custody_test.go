package db

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestHistoricalMigration027SQLite(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "canonical"
		if legacy {
			name = "legacy-outbox"
		}
		t.Run(name, func(t *testing.T) {
			database, err := New("file:" + filepath.Join(t.TempDir(), "historical.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close() }()
			checkHistoricalMigration027(t, database, legacy)
		})
	}
}

func TestHistoricalMigration027Postgres(t *testing.T) {
	for _, tc := range []struct {
		env, name string
		legacy    bool
	}{
		{"FACTORY_MIGRATION_CANONICAL_URL", "factory_migration_canonical", false},
		{"FACTORY_MIGRATION_LEGACY_URL", "factory_migration_legacy", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := os.Getenv(tc.env)
			if raw == "" {
				t.Skip("requires explicitly provisioned disposable PostgreSQL")
			}
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/"+tc.name {
				t.Fatal("refusing non-disposable database")
			}
			database, err := New(raw)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close() }()
			checkHistoricalMigration027(t, database, tc.legacy)
		})
	}
}

func checkHistoricalMigration027(t *testing.T, database *DB, legacy bool) {
	t.Helper()
	if err := goose.SetDialect(gooseDialect(database.Driver)); err != nil {
		t.Fatal(err)
	}
	// Construct the historical directory from the unchanged canonical 001-026
	// and exact outbox SQL (old 027 is byte-identical to current 030).
	dir := t.TempDir()
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name[:3] > "026" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	file := "027_create_factory_specification_drafts.sql"
	if legacy {
		file = "030_agentvault_outbox.sql"
	}
	raw, err := os.ReadFile(filepath.Join("migrations", file))
	if err != nil {
		t.Fatal(err)
	}
	if legacy {
		file = "027_agentvault_outbox.sql"
	}
	if err = os.WriteFile(filepath.Join(dir, file), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = goose.UpTo(database.DB, dir, 27); err != nil {
		t.Fatal(err)
	}
	if legacy {
		if _, err = database.Exec("INSERT INTO agentvault_outbox(task_id,project_id,repository_id,source,created_ns,destination_id) VALUES ('fixture-task','fixture-project','fixture-repo','web',1,'fixture-destination')"); err != nil {
			t.Fatal(err)
		}
	}
	err = database.RunMigrations("migrations")
	if !legacy {
		if err != nil {
			t.Fatal(err)
		}
		v, err := goose.GetDBVersion(database.DB)
		if err != nil || v != 37 {
			t.Fatalf("canonical upgrade: %d %v", v, err)
		}
		rows, err := database.Query("SELECT effect_id, preparation_id, work_item_id, claim_generation, receipt_payload, signature_hex, issuer_key_sha256, created_at FROM factory_checkpoint_evidence WHERE 1=0")
		if err != nil {
			t.Fatal("checkpoint evidence schema unavailable", err)
		}
		if err = rows.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), "migration 027 custody") {
		t.Fatalf("legacy migration 027 not denied explicitly: %v", err)
	}
	v, err := goose.GetDBVersion(database.DB)
	if err != nil || v != 27 {
		t.Fatalf("legacy migration advanced: %d %v", v, err)
	}
	var n int
	if err = database.QueryRow("SELECT COUNT(*) FROM agentvault_outbox WHERE task_id='fixture-task'").Scan(&n); err != nil || n != 1 {
		t.Fatal("legacy outbox custody lost", n, err)
	}
}
