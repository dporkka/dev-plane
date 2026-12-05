package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ai-dev-control-plane/api/internal/authz"
	"github.com/ai-dev-control-plane/api/internal/budget"
	"github.com/ai-dev-control-plane/api/internal/respond"
)

// ModelUsageReport exposes historical ledger data, not confirmed provider invoices.
type ModelUsageReport struct {
	From   time.Time           `json:"from"`
	Until  time.Time           `json:"until"`
	Source string              `json:"source"`
	Rows   []budget.ModelUsage `json:"rows"`
}

// GetModelUsage returns organization-admin-only model usage over a bounded interval.
func (h *Handler) GetModelUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := authz.RequireUser(w, r)
	if !ok {
		return
	}
	orgID := chi.URLParam(r, "orgID")
	if orgID == "" {
		respond.Error(w, http.StatusBadRequest, errors.New("organization id is required"))
		return
	}
	if h.db == nil {
		respond.Error(w, http.StatusServiceUnavailable, errors.New("model usage unavailable"))
		return
	}
	if err := authz.AuthorizeOrganization(ctx, h.db, user, orgID); err != nil {
		respond.Error(w, http.StatusNotFound, errors.New("organization not found"))
		return
	}
	if !h.requireAdmin(w, user) {
		return
	}
	query := r.URL.Query()
	fromRaw, untilRaw := query.Get("from"), query.Get("until")
	until := time.Now().UTC()
	from := until.Add(-30 * 24 * time.Hour)
	if query.Has("from") || query.Has("until") {
		var err error
		if len(query["from"]) != 1 || len(query["until"]) != 1 {
			respond.Error(w, http.StatusBadRequest, errors.New("from and until must each be provided once"))
			return
		}
		from, err = time.Parse(time.RFC3339Nano, fromRaw)
		if err != nil {
			respond.Error(w, http.StatusBadRequest, errors.New("invalid from timestamp"))
			return
		}
		until, err = time.Parse(time.RFC3339Nano, untilRaw)
		if err != nil {
			respond.Error(w, http.StatusBadRequest, errors.New("invalid until timestamp"))
			return
		}
	}
	if !from.Before(until) || until.Sub(from) > 366*24*time.Hour {
		respond.Error(w, http.StatusBadRequest, errors.New("usage window must be positive and at most 366 days"))
		return
	}
	rows, err := budget.NewEngine(h.db).GetModelUsage(ctx, orgID, from, until)
	if err != nil {
		respond.Error(w, http.StatusServiceUnavailable, errors.New("model usage unavailable"))
		return
	}
	respond.JSON(w, http.StatusOK, ModelUsageReport{From: from.UTC(), Until: until.UTC(), Source: "recorded_legacy", Rows: rows})
}
