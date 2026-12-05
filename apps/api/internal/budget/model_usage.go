package budget

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ModelUsage summarizes the existing durable ledger by provider and model.
// RecordedCostUSD is the historical cost recorded by the caller, not a
// repricing at today's rates. Cached and reasoning tokens are not separately
// available in the legacy ledger.
type ModelUsage struct {
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	Calls           int64   `json:"calls"`
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	TotalTokens     int64   `json:"total_tokens"`
	RecordedCostUSD float64 `json:"recorded_cost_usd"`
}

// GetModelUsage returns organization-scoped usage over [from, until).
// Callers must supply an authenticated organization ID, not a request-body
// tenant selector. This does not create additional billable usage records.
func (e *Engine) GetModelUsage(ctx context.Context, orgID string, from, until time.Time) ([]ModelUsage, error) {
	if e.db == nil {
		return nil, fmt.Errorf("model usage ledger unavailable")
	}
	if strings.TrimSpace(orgID) == "" || from.IsZero() || until.IsZero() || !from.Before(until) {
		return nil, fmt.Errorf("model usage requires organization and nonempty time window")
	}
	rows, err := e.db.QueryContext(ctx, `
 SELECT mu.provider, mu.model, COUNT(*),
        SUM(CAST(mu.prompt_tokens AS BIGINT)), SUM(CAST(mu.completion_tokens AS BIGINT)),
        SUM(CASE WHEN mu.total_tokens = 0 THEN CAST(mu.prompt_tokens AS BIGINT) + CAST(mu.completion_tokens AS BIGINT) ELSE CAST(mu.total_tokens AS BIGINT) END),
        SUM(mu.cost)
 FROM model_usage mu
 JOIN tasks t ON t.id = mu.task_id
 JOIN projects p ON p.id = t.project_id
 WHERE p.organization_id = $1 AND mu.created_at >= $2 AND mu.created_at < $3
   AND (mu.agent_run_id IS NULL OR EXISTS (SELECT 1 FROM agent_runs ar WHERE ar.id=mu.agent_run_id AND ar.task_id=t.id))
 GROUP BY mu.provider, mu.model
 ORDER BY mu.provider, mu.model
 `, orgID, from.UTC(), until.UTC())
	if err != nil {
		return nil, fmt.Errorf("query model usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	result := make([]ModelUsage, 0)
	for rows.Next() {
		var m ModelUsage
		if err := rows.Scan(&m.Provider, &m.Model, &m.Calls, &m.InputTokens, &m.OutputTokens, &m.TotalTokens, &m.RecordedCostUSD); err != nil {
			return nil, fmt.Errorf("scan model usage: %w", err)
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read model usage: %w", err)
	}
	return result, nil
}
