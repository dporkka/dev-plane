package server

import (
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	av "github.com/ai-dev-control-plane/api/internal/agentvault"
	"github.com/ai-dev-control-plane/api/internal/auth"
	"github.com/ai-dev-control-plane/api/internal/config"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// Requires an isolated, fully migrated PostgreSQL cluster. No existing
// application data or externally reachable database is admitted.
func TestRecoveryPolicyPostgresHTTP(t *testing.T) {
	dsn := os.Getenv("AGENTVAULT_TEST_RECOVERY_DSN")
	if dsn == "" {
		t.Skip("requires disposable migrated PostgreSQL")
	}
	if !strings.Contains(dsn, "host=/") || !strings.Contains(dsn, "dbname=agentvault_recovery_fixture") {
		t.Fatal("fixture Unix socket required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "agentvault_recovery_fixture" {
		t.Fatalf("not fixture database: %v", err)
	}
	org, actor, project, repo, task := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	foreign := uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO organizations(id,name,slug) VALUES($1,'Fixture',$1::uuid::text),($2,'Foreign',$2::uuid::text)", org, foreign)
	exec("INSERT INTO users(id,organization_id,email,role) VALUES($1,$2,'fixture@example.invalid','owner')", actor, org)
	exec("INSERT INTO projects(id,organization_id,name,slug) VALUES($1,$2,'Fixture',$1::uuid::text)", project, org)
	exec("INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES($1,$2,'fixture','repo','fixture/repo','https://example.invalid/fixture/repo')", repo, project)
	exec("INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES($1,$2,$3,$4,'Fixture')", task, project, repo, actor)
	cfg := config.Config{JWTSecret: "fixture-secret-at-least-32-characters", AgentVaultURL: "http://127.0.0.1:1", AgentVaultToken: "fixture-token", AgentVaultAllowedProjectID: project, AgentVaultProject: "factory", AgentVaultReceiptMode: "sha256-v1"}
	box := av.NewOutbox(db, av.NewIntegrityScopedClient(cfg.AgentVaultURL, cfg.AgentVaultToken, project, "factory"))
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = box.Enqueue(t.Context(), tx, av.TaskCreatedReceipt{TaskID: task, ProjectID: project, RepositoryID: repo, Source: "web", CreatedAt: time.Now()}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE agentvault_outbox SET state='dead',attempts=5 WHERE task_id=$1", task)
	request := func(c config.Config, tokenOrg, role string, want int) {
		t.Helper()
		token, err := auth.GenerateToken(actor, tokenOrg, "fixture@example.invalid", role, c.JWTSecret, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task+"/agentvault/recover", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		New(&c, db, slog.Default()).Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("response=%d want=%d body=%s", w.Code, want, w.Body.String())
		}
	}
	state := func(want string, attempts, wantAudit int) {
		t.Helper()
		var s string
		var a, n int
		if err := db.QueryRow("SELECT state,attempts FROM agentvault_outbox WHERE task_id=$1", task).Scan(&s, &a); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT count(*) FROM audit_logs WHERE resource_id=$1 AND action='agentvault.outbox.recover'", task).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if s != want || a != attempts || n != wantAudit {
			t.Fatalf("state=%s attempts=%d audit=%d", s, a, n)
		}
	}
	request(cfg, org, "owner", 423)
	state("dead", 5, 0)
	cfg.AgentVaultRecoveryOrgID = foreign
	request(cfg, org, "owner", 423)
	state("dead", 5, 0)
	cfg.AgentVaultRecoveryOrgID = org
	request(cfg, foreign, "owner", 404)
	state("dead", 5, 0)
	request(cfg, org, "member", 403)
	state("dead", 5, 0)
	exec("UPDATE users SET role='member' WHERE id=$1", actor)
	request(cfg, org, "owner", 404)
	state("dead", 5, 0)
	exec("UPDATE users SET role='owner' WHERE id=$1", actor)
	// Repointed endpoint cannot recover the original destination.
	other := cfg
	other.AgentVaultURL = "http://127.0.0.1:2"
	request(other, org, "owner", 404)
	state("dead", 5, 0)
	request(cfg, org, "owner", 202)
	state("pending", 0, 1)
	request(cfg, org, "owner", 404)
	state("pending", 0, 1)
}
