package handlers

import (
	"context"

	agentvaultclient "github.com/ai-dev-control-plane/api/internal/agentvault"
)

func (h *Handler) logAgentVaultTaskCreated(ctx context.Context, task Task, source string) {
	if h.agentVault == nil {
		return
	}
	// Do not export free-form task text, specs, or metadata. The scoped
	// adapter independently verifies the configured project before delivery.
	if err := h.agentVault.LogTaskCreated(ctx, agentvaultclient.TaskCreatedReceipt{
		TaskID: task.ID, ProjectID: task.ProjectID, RepositoryID: task.RepositoryID,
		Source: source, CreatedAt: task.CreatedAt,
	}); err != nil {
		h.logger.Warn("failed to log scoped task receipt to agentvault", "error", err)
	}
}
