package handlers

import (
	"errors"
	"net/http"
	"time"

	agentvaultclient "github.com/ai-dev-control-plane/api/internal/agentvault"
	"github.com/ai-dev-control-plane/api/internal/authz"
	"github.com/ai-dev-control-plane/api/internal/capability"
	"github.com/ai-dev-control-plane/api/internal/respond"
	"github.com/ai-dev-control-plane/models"
	"github.com/ai-dev-control-plane/policies"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// RecoverAgentVaultReceipt requeues only the existing dead letter. It never
// accepts a replacement payload, destination, project or actor from the body.
func (h *Handler) RecoverAgentVaultReceipt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := authz.RequireUser(w, r)
	if !ok {
		return
	}
	if !h.requireAdmin(w, user) {
		return
	}
	taskID := chi.URLParam(r, "id")
	parsed, err := uuid.Parse(taskID)
	if err != nil || parsed.String() != taskID {
		respond.Error(w, http.StatusBadRequest, errors.New("invalid task identity"))
		return
	}
	if err = authz.AuthorizeTask(ctx, h.db, user, taskID); err != nil {
		respond.Error(w, http.StatusNotFound, errors.New("task not found"))
		return
	}
	if h.agentVaultOutbox == nil {
		respond.Error(w, http.StatusServiceUnavailable, errors.New("agentvault outbox unavailable"))
		return
	}
	decision, err := h.kernel().Evaluate(ctx, capability.Request{
		ActorType: "human", User: &models.User{ID: user.UserID, OrganizationID: user.OrgID, Role: user.Role},
		Operation: capability.OpRecoverAgentVaultReceipt, Resource: taskID,
		Details: map[string]any{"organization_id": user.OrgID, "task_id": taskID},
	})
	if err != nil || decision == nil {
		respond.Error(w, http.StatusInternalServerError, errors.New("recovery policy evaluation failed"))
		return
	}
	if decision.Effect == policies.EffectDeny {
		respond.Error(w, http.StatusForbidden, errors.New("recovery denied"))
		return
	}
	if decision.Effect != policies.EffectAllow || decision.RequiredApproval {
		respond.Error(w, http.StatusLocked, errors.New("explicit recovery policy allowance required"))
		return
	}
	// Recheck live membership, task/repo/project/destination and state inside
	// the atomic requeue/audit transaction. The JWT role alone is insufficient.
	err = h.agentVaultOutbox.RecoverDeadLetter(ctx, taskID, user.UserID, user.OrgID, time.Now().UTC())
	if errors.Is(err, agentvaultclient.ErrRecoveryNotAdmitted) {
		respond.Error(w, http.StatusNotFound, errors.New("recoverable receipt not found"))
		return
	}
	if err != nil {
		h.logger.Error("agentvault recovery transaction failed")
		respond.Error(w, http.StatusInternalServerError, errors.New("recovery failed"))
		return
	}
	respond.JSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
}
