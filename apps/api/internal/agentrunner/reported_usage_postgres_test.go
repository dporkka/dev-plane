package agentrunner

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"

	"github.com/ai-dev-control-plane/api/internal/modelrouter"
	"github.com/ai-dev-control-plane/models"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

func TestReportedUsagePostgres(t *testing.T) {
	dsn := os.Getenv("DEV_PLANE_USAGE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable migrated PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	org, user, project, repo, task, run := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		s    string
		args []any
	}{
		{"INSERT INTO organizations(id,name,slug) VALUES($1,'Usage test',$1::uuid::text)", []any{org}},
		{"INSERT INTO users(id,organization_id,email,role) VALUES($1,$2,'usage@example.invalid','owner')", []any{user, org}},
		{"INSERT INTO projects(id,organization_id,name,slug) VALUES($1,$2,'Usage test',$1::uuid::text)", []any{project, org}},
		{"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES($1,$2,'test','usage','test/usage','https://example.invalid/test/usage')", []any{repo, project}},
		{"INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES($1,$2,$3,$4,'Usage test')", []any{task, project, repo, user}},
		{"INSERT INTO agent_runs(id,task_id) VALUES($1,$2)", []any{run, task}},
	} {
		if _, err := db.Exec(q.s, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	r := NewRunner(db, nil, nil, nil, nil, slog.Default())
	in, out, total, cache, reason := 100, 20, 120, 0, 15
	result := &modelrouter.CallResult{Model: "route", Provider: "bifrost", RequestedModel: "route", ReportedModel: "actual", ReportedProvider: "openai", ProviderRequestID: "req-1", UsageStatus: "reported", ReportedUsage: &modelrouter.ReportedUsage{InputTokens: &in, OutputTokens: &out, TotalTokens: &total, CachedInputTokens: &cache, ReasoningTokens: &reason}, PromptTokens: in, CompletionTokens: out, TotalTokens: total, Cost: .125}
	if err := r.recordModelUsage(context.Background(), &models.AgentRun{ID: run}, &models.Task{ID: task}, result); err != nil {
		t.Fatal(err)
	}
	var model, status string
	var cached, reasoning sql.NullInt64
	var count int
	if err := db.QueryRow("SELECT reported_model,usage_status,cached_input_tokens,reasoning_tokens FROM model_usage WHERE agent_run_id=$1", run).Scan(&model, &status, &cached, &reasoning); err != nil {
		t.Fatal(err)
	}
	if model != "actual" || status != "reported" || !cached.Valid || cached.Int64 != 0 || reasoning.Int64 != 15 {
		t.Fatalf("bad persisted details: %s %s %v %v", model, status, cached, reasoning)
	}
	if err := r.recordModelUsage(context.Background(), &models.AgentRun{ID: run}, &models.Task{ID: uuid.NewString()}, result); err == nil {
		t.Fatal("foreign task accepted")
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM model_usage WHERE agent_run_id=$1", run).Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}
