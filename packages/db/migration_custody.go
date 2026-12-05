package db

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
)

// checkFactoryMigration027 detects the known historical collision between
// the factory draft and AgentVault outbox migrations. A version number alone
// cannot attest the SQL originally applied. This is a compatibility stop gate,
// not a migration-history signature or a repair of an ambiguous database.
func (db *DB) checkFactoryMigration027(migrationsDir string) error {
	if _, err := os.Stat(filepath.Join(migrationsDir, "027_create_factory_specification_drafts.sql")); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("inspect migration 027 custody: %w", err)
	}
	version, err := goose.GetDBVersion(db.DB)
	if err != nil {
		return fmt.Errorf("inspect migration 027 custody: %w", err)
	}
	if version < 27 {
		return nil
	}
	// Zero-row queries verify that both expected objects and required columns
	// resolve without reading tenant data. Unknown or inaccessible schema denies.
	for _, query := range []string{
		"SELECT id,organization_id,project_id,repository_id,created_by,specification_sha256,source_sha256,payload,task_count,created_at FROM factory_specification_drafts WHERE 1=0",
		"SELECT draft_id,task_id,ordinal,payload FROM factory_specification_tasks WHERE 1=0",
	} {
		rows, err := db.Query(query)
		if err != nil {
			return fmt.Errorf("migration 027 custody unresolved: expected factory draft schema unavailable; verify historical migration identity before upgrade: %w", err)
		}
		if err = rows.Close(); err != nil {
			return fmt.Errorf("migration 027 custody check: %w", err)
		}
	}
	return nil
}
