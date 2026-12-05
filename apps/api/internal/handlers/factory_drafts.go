package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ai-dev-control-plane/api/internal/authz"
	"github.com/ai-dev-control-plane/api/internal/respond"
	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type factoryDraftReceipt struct {
	ID                   string `json:"id"`
	SpecificationSHA256  string `json:"specification_sha256"`
	SourceSHA256         string `json:"source_sha256"`
	TaskCount            int    `json:"task_count"`
	Status               string `json:"status"`
	SpendingAuthorized   bool   `json:"spending_authorized"`
	ProductionAuthorized bool   `json:"production_authorized"`
	ExecutionAuthorized  bool   `json:"execution_authorized"`
	ReviewRequired       bool   `json:"review_required"`
}

var errFactoryDraftScope = errors.New("draft scope not found")

// CreateFactoryDraft imports immutable review-only drafts. The legacy brief
// endpoint is unchanged; these rows are never runnable tasks or work items.
func (h *Handler) CreateFactoryDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := authz.RequireUser(w, r)
	if !ok {
		return
	}
	project, repository := chi.URLParam(r, "projectID"), chi.URLParam(r, "repositoryID")
	if user.UserID == "" || user.OrgID == "" || project == "" || repository == "" {
		respond.Error(w, http.StatusNotFound, errFactoryDraftScope)
		return
	}
	pins := r.Header.Values("X-Specification-SHA256")
	if len(pins) != 1 {
		respond.Error(w, http.StatusBadRequest, errors.New("exactly one specification digest required"))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, factoryspec.MaxSpecBytes))
	if err != nil {
		respond.Error(w, http.StatusBadRequest, errors.New("invalid specification body"))
		return
	}
	p, err := factoryspec.PlanSpecification(bytes.NewReader(raw), pins[0])
	if err != nil {
		respond.Error(w, http.StatusBadRequest, errors.New("invalid pinned specification"))
		return
	}
	receipt, created, err := h.persistFactoryDraft(r.Context(), user.UserID, user.OrgID, project, repository, raw, p)
	if errors.Is(err, errFactoryDraftScope) {
		respond.Error(w, http.StatusNotFound, errFactoryDraftScope)
		return
	}
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, errors.New("draft admission failed; safe to retry"))
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respond.JSON(w, status, receipt)
}

func (h *Handler) persistFactoryDraft(ctx context.Context, user, org, project, repository string, raw []byte, p factoryspec.SpecPlan) (factoryDraftReceipt, bool, error) {
	var empty factoryDraftReceipt
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	id := uuid.NewString()
	// Authorization and the initial write share one statement and transaction.
	// The DB membership, not the claimed role or any producer field, is decisive.
	res, err := tx.ExecContext(ctx, `
 INSERT INTO factory_specification_drafts (id,organization_id,project_id,repository_id,created_by,specification_sha256,source_sha256,payload,task_count)
 SELECT $1,o.id,p.id,r.id,u.id,$2,$3,$4,$5
 FROM organizations o JOIN users u ON u.organization_id=o.id
 JOIN projects p ON p.organization_id=o.id JOIN repositories r ON r.project_id=p.id
 WHERE u.id=$6 AND o.id=$7 AND p.id=$8 AND r.id=$9
 AND o.deleted_at IS NULL AND u.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL
 ON CONFLICT (organization_id,project_id,repository_id,specification_sha256) DO NOTHING
 `, id, p.SpecificationSHA256, p.SourceSHA256, string(raw), len(p.Tasks), user, org, project, repository)
	if err != nil {
		return empty, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return empty, false, err
	}
	created := n == 1
	if created {
		for i, task := range p.Tasks {
			data, e := json.Marshal(task)
			if e != nil {
				return empty, false, e
			}
			if _, e = tx.ExecContext(ctx, `INSERT INTO factory_specification_tasks (draft_id,task_id,ordinal,payload) VALUES ($1,$2,$3,$4)`, id, task.ID, i, string(data)); e != nil {
				return empty, false, e
			}
		}
	} else {
		var stored, source string
		var count int
		// A replay must pass fresh database authorization and match immutable bytes.
		err = tx.QueryRowContext(ctx, `
 SELECT d.id,d.payload,d.source_sha256,d.task_count
 FROM factory_specification_drafts d
 JOIN organizations o ON o.id=d.organization_id
 JOIN users u ON u.organization_id=o.id
 JOIN projects p ON p.id=d.project_id AND p.organization_id=o.id
 JOIN repositories r ON r.id=d.repository_id AND r.project_id=p.id
 WHERE u.id=$1 AND o.id=$2 AND p.id=$3 AND r.id=$4 AND d.specification_sha256=$5
 AND o.deleted_at IS NULL AND u.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL
 `, user, org, project, repository, p.SpecificationSHA256).Scan(&id, &stored, &source, &count)
		if errors.Is(err, sql.ErrNoRows) {
			return empty, false, errFactoryDraftScope
		}
		if err != nil {
			return empty, false, err
		}
		if stored != string(raw) || source != p.SourceSHA256 || count != len(p.Tasks) {
			return empty, false, errors.New("immutable draft mismatch")
		}
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return factoryDraftReceipt{ID: id, SpecificationSHA256: p.SpecificationSHA256, SourceSHA256: p.SourceSHA256, TaskCount: len(p.Tasks), Status: "review-required", ReviewRequired: true}, created, nil
}
