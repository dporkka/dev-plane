package agentrunner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ai-dev-control-plane/api/internal/budget"
	"github.com/ai-dev-control-plane/api/internal/modelrouter"
	"github.com/ai-dev-control-plane/models"
)

// CheckRunStart evaluates budget policy before a queued run enters the running set.
func (r *Runner) CheckRunStart(ctx context.Context, runID string) (*budget.CheckResult, error) {
	if r.budget == nil {
		return &budget.CheckResult{Allowed: true}, nil
	}
	run, err := r.loadAgentRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	taskBudget, err := r.loadTaskBudget(ctx, run.TaskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &budget.CheckResult{Allowed: true}, nil
		}
		return nil, err
	}
	if taskBudget == nil {
		return &budget.CheckResult{Allowed: true}, nil
	}
	return r.budget.CheckRunStart(ctx, taskBudget, &budget.RunState{})
}

func (r *Runner) checkBudget(ctx context.Context, taskID string, state *RunState) (*budget.CheckResult, error) {
	if r.budget == nil {
		return &budget.CheckResult{Allowed: true}, nil
	}

	// Load task budget if available
	taskBudget, _ := r.loadTaskBudget(ctx, taskID)
	if taskBudget == nil {
		return &budget.CheckResult{Allowed: true}, nil
	}

	rs := &budget.RunState{
		CostSoFar:       state.CostSoFar,
		DurationMinutes: state.DurationMinutes,
		ModelCalls:      state.ModelCalls,
		ToolCalls:       state.ToolCalls,
		ShellCommands:   state.ShellCommands,
		FilesChanged:    state.FilesChanged,
	}

	return r.budget.CheckRun(ctx, taskBudget, rs)
}

func (r *Runner) loadTaskBudget(ctx context.Context, taskID string) (*models.Budget, error) {
	if r.db == nil {
		return nil, nil
	}

	var b models.Budget
	var projectID, taskIDField sql.NullString
	var maxCost, maxDailySpend sql.NullFloat64
	var maxRuntime, maxModelCalls, maxToolCalls, maxShellCommands, maxConcurrent sql.NullInt32
	var notifications sql.NullString

	err := r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, project_id, task_id, type, period,
		       max_cost, max_runtime_minutes, max_model_calls, max_tool_calls,
		       max_shell_commands, max_concurrent_agents, max_daily_spend,
		       notifications, created_at, updated_at
		FROM budgets WHERE task_id = $1
		ORDER BY created_at DESC LIMIT 1
	`, taskID).Scan(
		&b.ID, &b.OrganizationID, &projectID, &taskIDField, &b.Type, &b.Period,
		&maxCost, &maxRuntime, &maxModelCalls, &maxToolCalls,
		&maxShellCommands, &maxConcurrent, &maxDailySpend,
		&notifications, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		// Also try project-level budget
		return r.loadProjectBudgetForTask(ctx, taskID)
	}

	if projectID.Valid {
		b.ProjectID = &projectID.String
	}
	if taskIDField.Valid {
		b.TaskID = &taskIDField.String
	}
	if maxCost.Valid {
		b.MaxCost = &maxCost.Float64
	}
	if maxRuntime.Valid {
		b.MaxRuntimeMinutes = int(maxRuntime.Int32)
	}
	if maxModelCalls.Valid {
		b.MaxModelCalls = int(maxModelCalls.Int32)
	}
	if maxToolCalls.Valid {
		b.MaxToolCalls = int(maxToolCalls.Int32)
	}
	if maxShellCommands.Valid {
		b.MaxShellCommands = int(maxShellCommands.Int32)
	}
	if maxConcurrent.Valid {
		b.MaxConcurrentAgents = int(maxConcurrent.Int32)
	}
	if maxDailySpend.Valid {
		b.MaxDailySpend = &maxDailySpend.Float64
	}
	if notifications.Valid {
		b.Notifications = json.RawMessage(notifications.String)
	}

	return &b, nil
}

func (r *Runner) loadProjectBudgetForTask(ctx context.Context, taskID string) (*models.Budget, error) {
	// Get project ID from task
	var projectID string
	err := r.db.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id = $1`, taskID).Scan(&projectID)
	if err != nil {
		return nil, err
	}

	var b models.Budget
	var pid, tid sql.NullString
	var maxCost, maxDailySpend sql.NullFloat64
	var maxRuntime, maxModelCalls, maxToolCalls, maxShellCommands, maxConcurrent sql.NullInt32
	var notifications sql.NullString

	err = r.db.QueryRowContext(ctx, `
		SELECT id, organization_id, project_id, task_id, type, period,
		       max_cost, max_runtime_minutes, max_model_calls, max_tool_calls,
		       max_shell_commands, max_concurrent_agents, max_daily_spend,
		       notifications, created_at, updated_at
		FROM budgets WHERE project_id = $1
		ORDER BY created_at DESC LIMIT 1
	`, projectID).Scan(
		&b.ID, &b.OrganizationID, &pid, &tid, &b.Type, &b.Period,
		&maxCost, &maxRuntime, &maxModelCalls, &maxToolCalls,
		&maxShellCommands, &maxConcurrent, &maxDailySpend,
		&notifications, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	if pid.Valid {
		b.ProjectID = &pid.String
	}
	if tid.Valid {
		b.TaskID = &tid.String
	}
	if maxCost.Valid {
		b.MaxCost = &maxCost.Float64
	}
	if maxRuntime.Valid {
		b.MaxRuntimeMinutes = int(maxRuntime.Int32)
	}
	if maxModelCalls.Valid {
		b.MaxModelCalls = int(maxModelCalls.Int32)
	}
	if maxToolCalls.Valid {
		b.MaxToolCalls = int(maxToolCalls.Int32)
	}
	if maxShellCommands.Valid {
		b.MaxShellCommands = int(maxShellCommands.Int32)
	}
	if maxConcurrent.Valid {
		b.MaxConcurrentAgents = int(maxConcurrent.Int32)
	}
	if maxDailySpend.Valid {
		b.MaxDailySpend = &maxDailySpend.Float64
	}
	if notifications.Valid {
		b.Notifications = json.RawMessage(notifications.String)
	}

	return &b, nil
}

func (r *Runner) recordModelUsage(ctx context.Context, run *models.AgentRun, task *models.Task, result *modelrouter.CallResult) error {
	if r.db == nil || run == nil || task == nil || result == nil {
		return nil
	}
	model := result.Model
	if model == "" && run.Model != nil {
		model = *run.Model
	}
	provider := result.Provider
	if provider == "" && run.Provider != nil {
		provider = *run.Provider
	}
	if model == "" {
		model = "unknown"
	}
	if provider == "" {
		provider = "unknown"
	}
	// Keep the legacy routing and cost fields unchanged. Reported identity is
	// distinct from the requested model, and null token details are not zero.
	var input, output, total, cached, reasoning *int
	if u := result.ReportedUsage; u != nil {
		input, output, total, cached, reasoning = u.InputTokens, u.OutputTokens, u.TotalTokens, u.CachedInputTokens, u.ReasoningTokens
	}
	status := result.UsageStatus
	switch status {
	case "reported", "partial", "missing", "invalid":
	default:
		status = "legacy"
	}
	now := time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Bind the usage to the actual run/task pair, and roll back the row if
	// its run projection cannot be updated. No additional accounting event.
	updated, err := tx.ExecContext(ctx, `
  UPDATE agent_runs
  SET model = $1, provider = $2,
      prompt_tokens = COALESCE(prompt_tokens, 0) + $3,
      completion_tokens = COALESCE(completion_tokens, 0) + $4,
      total_cost = COALESCE(total_cost, 0) + $5, updated_at = $6
  WHERE id = $7 AND task_id = $8
 `, model, provider, result.PromptTokens, result.CompletionTokens, result.Cost, now, run.ID, task.ID)
	if err != nil {
		return err
	}
	n, err := updated.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("model usage run/task mismatch")
	}
	_, err = tx.ExecContext(ctx, `
 INSERT INTO model_usage (
   id, agent_run_id, task_id, model, provider, prompt_tokens,
   completion_tokens, total_tokens, cost, latency_ms, success, created_at,
   requested_model, reported_model, reported_provider, provider_request_id, usage_status,
   reported_input_tokens, reported_output_tokens, reported_total_tokens, cached_input_tokens, reasoning_tokens
 ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,
   NULLIF($13,''),NULLIF($14,''),NULLIF($15,''),NULLIF($16,''),$17,$18,$19,$20,$21,$22)
 `, uuid.NewString(), run.ID, task.ID, model, provider, result.PromptTokens,
		result.CompletionTokens, result.TotalTokens, result.Cost, result.LatencyMs, true, now,
		result.RequestedModel, result.ReportedModel, result.ReportedProvider, result.ProviderRequestID, status,
		input, output, total, cached, reasoning)
	if err != nil {
		return err
	}
	return tx.Commit()
}
