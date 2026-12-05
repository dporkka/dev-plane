package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/ai-dev-control-plane/api/internal/authz"
	"github.com/ai-dev-control-plane/api/internal/respond"
	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var (
	errFactoryReviewConflict = errors.New("draft review state or integrity conflict")
	factoryReviewPin         = regexp.MustCompile("^[a-f0-9]{64}$")
)

type factoryReviewReceipt struct {
	ID                   string  `json:"id"`
	DraftID              string  `json:"draft_id"`
	ActorID              string  `json:"actor_id"`
	SpecificationSHA256  string  `json:"specification_sha256"`
	Decision             string  `json:"decision"`
	ApprovalID           *string `json:"approval_id,omitempty"`
	CreatedAt            string  `json:"created_at"`
	MaxSpendMicrousd     int64   `json:"max_spend_microusd"`
	SpendingAuthorized   bool    `json:"spending_authorized"`
	ProductionAuthorized bool    `json:"production_authorized"`
	ExecutionAuthorized  bool    `json:"execution_authorized"`
}

func (h *Handler) ApproveFactoryDraft(w http.ResponseWriter, r *http.Request) {
	h.reviewFactoryDraft(w, r, "approve")
}

func (h *Handler) RevokeFactoryDraft(w http.ResponseWriter, r *http.Request) {
	h.reviewFactoryDraft(w, r, "revoke")
}

// Review is deliberately not task approval: there are no scheduler events,
// provider calls, or writable budget grants on this path.
func (h *Handler) reviewFactoryDraft(w http.ResponseWriter, r *http.Request, decision string) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := authz.RequireUser(w, r)
	if !ok {
		return
	}
	pins := r.Header.Values("X-Specification-SHA256")
	if len(pins) != 1 || !factoryReviewPin.MatchString(pins[0]) {
		respond.Error(w, http.StatusBadRequest, errors.New("exactly one valid specification pin required"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(raw) != 0 {
		respond.Error(w, http.StatusBadRequest, errors.New("review request body must be empty"))
		return
	}
	receipt, created, err := h.persistFactoryReview(r.Context(), user.UserID, user.OrgID,
		chi.URLParam(r, "projectID"), chi.URLParam(r, "repositoryID"), chi.URLParam(r, "draftID"), pins[0], decision)
	switch {
	case errors.Is(err, errFactoryDraftScope):
		respond.Error(w, http.StatusNotFound, errFactoryDraftScope)
	case errors.Is(err, errFactoryReviewConflict):
		respond.Error(w, http.StatusConflict, errFactoryReviewConflict)
	case err != nil:
		respond.Error(w, http.StatusInternalServerError, errors.New("draft review failed; safe to retry"))
	default:
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		respond.JSON(w, status, receipt)
	}
}

func loadFactoryReview(ctx context.Context, tx *sql.Tx, draft, decision string) (factoryReviewReceipt, error) {
	receipt := factoryReviewReceipt{DraftID: draft, Decision: decision}
	var approval sql.NullString
	err := tx.QueryRowContext(ctx, `
 SELECT id,actor_id,specification_sha256,approval_id,max_spend_microusd,created_at
 FROM factory_specification_reviews WHERE draft_id=$1 AND decision=$2
 `, draft, decision).Scan(&receipt.ID, &receipt.ActorID, &receipt.SpecificationSHA256, &approval, &receipt.MaxSpendMicrousd, &receipt.CreatedAt)
	if approval.Valid {
		receipt.ApprovalID = &approval.String
	}
	return receipt, err
}

func (h *Handler) persistFactoryReview(ctx context.Context, user, org, project, repo, draft, pin, decision string) (factoryReviewReceipt, bool, error) {
	var empty factoryReviewReceipt
	if decision != "approve" && decision != "revoke" {
		return empty, false, errFactoryReviewConflict
	}
	for _, id := range []string{user, org, project, repo, draft} {
		if _, err := uuid.Parse(id); err != nil {
			return empty, false, errFactoryDraftScope
		}
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize review and revocation against planning claims, completion,
	// checkpoint/effect admission and retirement on the same repository row.
	if err = lockFactoryRepository(ctx, tx, org, project, repo, user); err != nil {
		return empty, false, err
	}
	var creator, storedPin, sourcePin, payload string
	var count int
	err = tx.QueryRowContext(ctx, `
 SELECT d.created_by,d.specification_sha256,d.source_sha256,d.payload,d.task_count
 FROM factory_specification_drafts d
 JOIN organizations o ON o.id=d.organization_id
 JOIN projects p ON p.id=d.project_id AND p.organization_id=o.id
 JOIN repositories r ON r.id=d.repository_id AND r.project_id=p.id
 JOIN users u ON u.organization_id=o.id
 WHERE d.id=$1 AND u.id=$2 AND o.id=$3 AND p.id=$4 AND r.id=$5
 AND u.role IN ('owner','admin')
 AND o.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND u.deleted_at IS NULL
 `, draft, user, org, project, repo).Scan(&creator, &storedPin, &sourcePin, &payload, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, false, errFactoryDraftScope
	}
	if err != nil {
		return empty, false, err
	}
	if storedPin != pin {
		return empty, false, errFactoryReviewConflict
	}
	if decision == "approve" {
		if creator == user {
			return empty, false, errFactoryReviewConflict
		}
		// Recompute the exact content pin and compare the separately persisted DAG.
		plan, e := factoryspec.PlanSpecification(bytes.NewReader([]byte(payload)), pin)
		if e != nil || plan.SourceSHA256 != sourcePin || len(plan.Tasks) != count {
			return empty, false, errFactoryReviewConflict
		}
		rows, e := tx.QueryContext(ctx, `SELECT task_id,ordinal,payload FROM factory_specification_tasks WHERE draft_id=$1 ORDER BY ordinal`, draft)
		if e != nil {
			return empty, false, e
		}
		defer func() { _ = rows.Close() }()
		i := 0
		for rows.Next() {
			var id, raw string
			var ordinal int
			if e = rows.Scan(&id, &ordinal, &raw); e != nil {
				return empty, false, e
			}
			if i >= len(plan.Tasks) || ordinal != i || id != plan.Tasks[i].ID {
				return empty, false, errFactoryReviewConflict
			}
			expected, e := json.Marshal(plan.Tasks[i])
			if e != nil {
				return empty, false, e
			}
			if string(expected) != raw {
				return empty, false, errFactoryReviewConflict
			}
			i++
		}
		if e = rows.Err(); e != nil {
			return empty, false, e
		}
		if e = rows.Close(); e != nil {
			return empty, false, e
		}
		if i != len(plan.Tasks) {
			return empty, false, errFactoryReviewConflict
		}
	}
	approval, ae := loadFactoryReview(ctx, tx, draft, "approve")
	revoked, re := loadFactoryReview(ctx, tx, draft, "revoke")
	if ae != nil && !errors.Is(ae, sql.ErrNoRows) {
		return empty, false, ae
	}
	if re != nil && !errors.Is(re, sql.ErrNoRows) {
		return empty, false, re
	}
	if ae == nil && (approval.SpecificationSHA256 != pin || approval.MaxSpendMicrousd != 0) {
		return empty, false, errFactoryReviewConflict
	}
	if re == nil && (ae != nil || revoked.SpecificationSHA256 != pin || revoked.ApprovalID == nil || *revoked.ApprovalID != approval.ID || revoked.MaxSpendMicrousd != 0) {
		return empty, false, errFactoryReviewConflict
	}
	if decision == "approve" && re == nil {
		return empty, false, errFactoryReviewConflict
	}
	if decision == "revoke" && ae != nil {
		return empty, false, errFactoryReviewConflict
	}
	existing, existingErr := approval, ae
	if decision == "revoke" {
		existing, existingErr = revoked, re
	}
	if existingErr == nil {
		if existing.ActorID != user {
			return empty, false, errFactoryReviewConflict
		}
		if err = tx.Commit(); err != nil {
			return empty, false, err
		}
		return existing, false, nil
	}
	receipt := factoryReviewReceipt{ID: uuid.NewString(), DraftID: draft, ActorID: user, SpecificationSHA256: pin, Decision: decision, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if decision == "revoke" {
		receipt.ApprovalID = &approval.ID
	}
	_, err = tx.ExecContext(ctx, `
 INSERT INTO factory_specification_reviews(id,draft_id,actor_id,specification_sha256,decision,approval_id,max_spend_microusd,created_at)
 VALUES($1,$2,$3,$4,$5,$6,0,$7)
 `, receipt.ID, draft, user, pin, decision, receipt.ApprovalID, receipt.CreatedAt)
	if err != nil {
		return empty, false, err
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return receipt, true, nil
}
