package db

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestMigrationCustodyDeniesIncompleteDraftSchema(t *testing.T) {
	d, err := New("file:" + filepath.Join(t.TempDir(), "incomplete.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	for _, q := range []string{
		"CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY, version_id BIGINT, is_applied BOOLEAN)",
		"INSERT INTO goose_db_version VALUES (1,27,TRUE)",
		"CREATE TABLE factory_specification_drafts (id TEXT)",
		"CREATE TABLE factory_specification_tasks (draft_id TEXT)",
	} {
		if _, err = d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err = d.RunMigrationsDown("migrations"); !errors.Is(err, ErrFactoryMigrationCustody) {
		t.Fatalf("incomplete schema rollback not blocked: %v", err)
	}
}
