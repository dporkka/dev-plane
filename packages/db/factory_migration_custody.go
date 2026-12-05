package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrFactoryMigrationCustody means the historical 027 ledger cannot safely
// be reconciled automatically. Preserve the database and seek reviewed
// migration custody evidence; never rewrite the Goose ledger to bypass it.
var ErrFactoryMigrationCustody = errors.New("factory migration 027 custody conflict")

// CheckFactoryMigrationCustody is a read-only, narrowly scoped preflight for
// the current migration directory. It detects missing factory draft tables
// when the ledger claims 027 was applied (the old 027 created the outbox).
// Table existence is not proof of complete schema or historical provenance.
// As with Goose, callers must provide exclusive migration admission.
func CheckFactoryMigrationCustody(ctx context.Context, db *sql.DB, driver, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "027_create_factory_specification_drafts.sql")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	exists := func(name string) (bool, error) {
		var present bool
		var q string
		switch driver {
		case "sqlite", "sqlite3":
			q = "SELECT EXISTS(SELECT 1 FROM main.sqlite_master WHERE type='table' AND name=$1)"
		case "postgres":
			q = "SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid=pg_catalog.to_regclass($1) AND relkind IN ('r','p'))"
		default:
			return false, fmt.Errorf("unsupported migration driver %q", driver)
		}
		err := db.QueryRowContext(ctx, q, name).Scan(&present)
		return present, err
	}
	ledger, err := exists("goose_db_version")
	if err != nil || !ledger {
		return err
	}
	var applied bool
	err = db.QueryRowContext(ctx, "SELECT is_applied FROM goose_db_version WHERE version_id=27 ORDER BY id DESC LIMIT 1").Scan(&applied)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !applied {
		return err
	}
	for _, table := range []string{"factory_specification_drafts", "factory_specification_tasks"} {
		present, err := exists(table)
		if err != nil {
			return err
		}
		if !present {
			return fmt.Errorf("%w: applied version 27 lacks %s; preserve database and reconcile migration provenance before upgrading", ErrFactoryMigrationCustody, table)
		}
	}
	// Existence alone cannot distinguish incomplete or misidentified schemas.
	for _, q := range []string{
		"SELECT id,organization_id,project_id,repository_id,created_by,specification_sha256,source_sha256,payload,task_count,created_at FROM factory_specification_drafts WHERE 1=0",
		"SELECT draft_id,task_id,ordinal,payload FROM factory_specification_tasks WHERE 1=0",
	} {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return fmt.Errorf("%w: migration 027 custody unresolved: expected schema unavailable: %v", ErrFactoryMigrationCustody, err)
		}
		if err = rows.Close(); err != nil {
			return err
		}
	}
	return nil
}
