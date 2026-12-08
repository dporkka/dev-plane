package db

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestFactoryOutboxUpgradeSQLite(t *testing.T) {
	database, err := New("file:" + filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	checkFactoryOutboxUpgrade(t, database)
}

func TestFactoryOutboxUpgradePostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_OUTBOX_UPGRADE_TEST_URL")
	if raw == "" {
		t.Skip("requires explicitly provisioned disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_outbox_upgrade" {
		t.Fatal("refusing non-disposable PostgreSQL URL")
	}
	database, err := New(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	checkFactoryOutboxUpgrade(t, database)
}

func checkFactoryOutboxUpgrade(t *testing.T, database *DB) {
	t.Helper()
	if err := goose.SetDialect(gooseDialect(database.Driver)); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(database.DB, "migrations", 29); err != nil {
		t.Fatal(err)
	}
	// All data is synthetic; this verifies the earlier factory tables survive
	// the additive outbox upgrade and a single-step rollback.
	for _, q := range []string{
		"INSERT INTO organizations(id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000001','A','a')",
		"INSERT INTO users(id,organization_id,email) VALUES ('a0000000-0000-4000-8000-000000000002','a0000000-0000-4000-8000-000000000001','fixture@example.invalid')",
		"INSERT INTO projects(id,organization_id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000001','A','a')",
		"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000003','example','a','example/a','https://example.invalid/a')",
		"INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES ('a0000000-0000-4000-8000-000000000005','a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000002','Fixture')",
		"INSERT INTO agent_runs(id,task_id,status) VALUES ('a0000000-0000-4000-8000-000000000006','a0000000-0000-4000-8000-000000000005','running')",
		"INSERT INTO factory_specification_drafts(id,organization_id,project_id,repository_id,created_by,specification_sha256,source_sha256,payload,task_count) VALUES ('a0000000-0000-4000-8000-000000000007','a0000000-0000-4000-8000-000000000001','a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000002','spec','source','fixture',1)",
		"INSERT INTO factory_specification_tasks(draft_id,task_id,ordinal,payload) VALUES ('a0000000-0000-4000-8000-000000000007','T-001',0,'fixture')",
		"INSERT INTO factory_specification_reviews(id,draft_id,actor_id,specification_sha256,decision,created_at) VALUES ('a0000000-0000-4000-8000-000000000008','a0000000-0000-4000-8000-000000000007','a0000000-0000-4000-8000-000000000002','spec','approve','fixture')",
		"INSERT INTO model_attempt_authorities(run_id,organization_id,policy_sha256,max_spend_microusd,max_attempts) VALUES ('a0000000-0000-4000-8000-000000000006','a0000000-0000-4000-8000-000000000001','policy',0,0)",
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	assertEarlier := func() {
		t.Helper()
		for _, table := range []string{"factory_specification_drafts", "factory_specification_tasks", "factory_specification_reviews", "model_attempt_authorities"} {
			var n int
			if err := database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != 1 {
				t.Fatalf("%s: %d %v", table, n, err)
			}
		}
	}
	if err := goose.UpTo(database.DB, "migrations", 30); err != nil {
		t.Fatal(err)
	}
	assertEarlier()
	if _, err := database.Exec("INSERT INTO agentvault_outbox(task_id,project_id,repository_id,source,created_ns,destination_id) VALUES ('fixture-task','fixture-project','fixture-repo','web',1,'fixture-destination')"); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(database.DB, "migrations", 29); err != nil {
		t.Fatal(err)
	}
	assertEarlier()
	var n int
	if err := database.QueryRow("SELECT COUNT(*) FROM agentvault_outbox").Scan(&n); err == nil {
		t.Fatal("outbox still exists after rollback")
	}
	if err := goose.UpTo(database.DB, "migrations", 30); err != nil {
		t.Fatal(err)
	}
	assertEarlier()
	if err := database.QueryRow("SELECT COUNT(*) FROM agentvault_outbox").Scan(&n); err != nil || n != 0 {
		t.Fatalf("outbox not recreated empty: %d %v", n, err)
	}
}
