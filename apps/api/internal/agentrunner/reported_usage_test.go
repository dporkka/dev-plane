package agentrunner

import (
	"context"
	"database/sql"
	"log/slog"
	"testing"

	"github.com/ai-dev-control-plane/api/internal/modelrouter"
	"github.com/ai-dev-control-plane/models"
)

func TestRecordedProviderDetailsPreserveUnknownAndActualIdentity(t *testing.T) {
	db := setupRunnerOrchestrationDB(t)
	defer db.Close()
	insertRunnerFixture(t, db, t.TempDir(), models.AgentRoleImplementer)
	r := NewRunner(db, nil, nil, nil, nil, slog.Default())
	run := &models.AgentRun{ID: "run-1"}
	task := &models.Task{ID: "task-1"}
	in, out, total, cache, reason := 100, 20, 120, 0, 15
	result := &modelrouter.CallResult{Model: "route", Provider: "bifrost", RequestedModel: "route", ReportedModel: "actual", ReportedProvider: "openai", ProviderRequestID: "req-1", UsageStatus: "reported", ReportedUsage: &modelrouter.ReportedUsage{InputTokens: &in, OutputTokens: &out, TotalTokens: &total, CachedInputTokens: &cache, ReasoningTokens: &reason}, PromptTokens: in, CompletionTokens: out, TotalTokens: total, Cost: .125}
	if err := r.recordModelUsage(context.Background(), run, task, result); err != nil {
		t.Fatal(err)
	}
	var model, provider, request, requested, status sql.NullString
	var input, output, sum, cached, reasoning sql.NullInt64
	if err := db.QueryRow("SELECT reported_model,reported_provider,provider_request_id,requested_model,usage_status,reported_input_tokens,reported_output_tokens,reported_total_tokens,cached_input_tokens,reasoning_tokens FROM model_usage").Scan(&model, &provider, &request, &requested, &status, &input, &output, &sum, &cached, &reasoning); err != nil {
		t.Fatal(err)
	}
	if model.String != "actual" || provider.String != "openai" || request.String != "req-1" || requested.String != "route" || status.String != "reported" || input.Int64 != 100 || output.Int64 != 20 || sum.Int64 != 120 || !cached.Valid || cached.Int64 != 0 || reasoning.Int64 != 15 {
		t.Fatalf("recorded details missing: %v %v %v %v %v %v %v %v %v %v", model, provider, request, requested, status, input, output, sum, cached, reasoning)
	}
	if err := r.recordModelUsage(context.Background(), run, task, &modelrouter.CallResult{Model: "old", Provider: "legacy"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT usage_status,cached_input_tokens FROM model_usage WHERE model='old'").Scan(&status, &cached); err != nil {
		t.Fatal(err)
	}
	if status.String != "legacy" || cached.Valid {
		t.Fatal("legacy unknown misrepresented as zero")
	}
}

func TestRecordedUsageAtomicWithRunProjection(t *testing.T) {
	db := setupRunnerOrchestrationDB(t)
	defer db.Close()
	insertRunnerFixture(t, db, t.TempDir(), models.AgentRoleImplementer)
	r := NewRunner(db, nil, nil, nil, nil, slog.Default())
	run := &models.AgentRun{ID: "run-1"}
	task := &models.Task{ID: "task-1"}
	res := &modelrouter.CallResult{Model: "route", Provider: "openai", PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, Cost: .125}
	if _, err := db.Exec(`CREATE TRIGGER reject_usage BEFORE INSERT ON model_usage BEGIN SELECT RAISE(ABORT,'synthetic insert failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.recordModelUsage(context.Background(), run, task, res); err == nil {
		t.Fatal("insert failure accepted")
	}
	var count, tokens int
	if err := db.QueryRow("SELECT COUNT(*) FROM model_usage").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COALESCE(prompt_tokens,0) FROM agent_runs WHERE id='run-1'").Scan(&tokens); err != nil {
		t.Fatal(err)
	}
	if count != 0 || tokens != 0 {
		t.Fatalf("partial write rows=%d tokens=%d", count, tokens)
	}
	if _, err := db.Exec("DROP TRIGGER reject_usage"); err != nil {
		t.Fatal(err)
	}
	if err := r.recordModelUsage(context.Background(), run, &models.Task{ID: "foreign-task"}, res); err == nil {
		t.Fatal("cross-task usage accepted")
	}
	if err := r.recordModelUsage(context.Background(), run, task, res); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM model_usage").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COALESCE(prompt_tokens,0) FROM agent_runs WHERE id='run-1'").Scan(&tokens); err != nil {
		t.Fatal(err)
	}
	if count != 1 || tokens != 10 {
		t.Fatalf("rows=%d tokens=%d", count, tokens)
	}
}
