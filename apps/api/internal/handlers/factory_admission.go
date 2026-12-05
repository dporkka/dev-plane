package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
	"github.com/ai-dev-control-plane/scheduler"
	"github.com/google/uuid"
)

// This is a server-internal preparation boundary. It deliberately has no HTTP
// route, execution grant, claim token or dispatch side effect. The trusted
// caller must independently establish repository/config provenance.
type factoryAdmissionRequest struct {
	ActorID, OrganizationID, ProjectID, RepositoryID, DraftID, ApprovalID string
	Preview                                                               scheduler.FactoryPreviewRequest
	PreviewSHA256                                                         string
	MaxSpendMicrousd                                                      int64
}
type factoryAdmissionReceipt struct {
	ID, DraftID, ApprovalID, ActorID, PreviewSHA256, CreatedAt string
	MaxSpendMicrousd                                           int64
	ExecutionAuthorized                                        bool
}

var errFactoryAdmission = errors.New("factory preparation authority or integrity mismatch")

func factoryAdmissionDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Re-read all authority and integrity inputs inside the transaction, including
// the original reviewer's current membership and any terminal revocation.
func validateFactoryAdmission(ctx context.Context, tx *sql.Tx, req factoryAdmissionRequest) (string, error) {
	if req.MaxSpendMicrousd != 0 || !factoryReviewPin.MatchString(req.PreviewSHA256) {
		return "", errFactoryAdmission
	}
	for _, id := range []string{req.ActorID, req.OrganizationID, req.ProjectID, req.RepositoryID, req.DraftID, req.ApprovalID} {
		if _, err := uuid.Parse(id); err != nil {
			return "", errFactoryAdmission
		}
	}
	var storedPin, source, payload, repoName string
	var count int
	err := tx.QueryRowContext(ctx, `
 SELECT d.specification_sha256,d.source_sha256,d.payload,d.task_count,r.full_name
 FROM factory_specification_drafts d
 JOIN organizations o ON o.id=d.organization_id
 JOIN projects p ON p.id=d.project_id AND p.organization_id=o.id
 JOIN repositories r ON r.id=d.repository_id AND r.project_id=p.id
 JOIN users actor ON actor.organization_id=o.id
 JOIN factory_specification_reviews a ON a.draft_id=d.id
 JOIN users reviewer ON reviewer.id=a.actor_id AND reviewer.organization_id=o.id
 WHERE d.id=$1 AND actor.id=$2 AND o.id=$3 AND p.id=$4 AND r.id=$5 AND a.id=$6
 AND actor.role IN ('owner','admin') AND reviewer.role IN ('owner','admin')
 AND actor.id<>d.created_by AND reviewer.id<>d.created_by
 AND actor.deleted_at IS NULL AND reviewer.deleted_at IS NULL
 AND o.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL
 AND a.decision='approve' AND a.specification_sha256=d.specification_sha256
 AND a.approval_id IS NULL AND a.max_spend_microusd=0
 AND NOT EXISTS (SELECT 1 FROM factory_specification_reviews rev WHERE rev.draft_id=d.id AND rev.decision='revoke')
 `, req.DraftID, req.ActorID, req.OrganizationID, req.ProjectID, req.RepositoryID, req.ApprovalID).Scan(&storedPin, &source, &payload, &count, &repoName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errFactoryAdmission
	}
	if err != nil {
		return "", err
	}
	if storedPin != req.Preview.SpecificationSHA256 || payload != string(req.Preview.Specification) || repoName != req.Preview.Repository {
		return "", errFactoryAdmission
	}
	plan, err := factoryspec.PlanSpecification(bytes.NewReader([]byte(payload)), storedPin)
	if err != nil || plan.SourceSHA256 != source || len(plan.Tasks) != count {
		return "", errFactoryAdmission
	}
	rows, err := tx.QueryContext(ctx, "SELECT task_id,ordinal,payload FROM factory_specification_tasks WHERE draft_id=$1 ORDER BY ordinal", req.DraftID)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	i := 0
	for rows.Next() {
		var id, raw string
		var ordinal int
		if err = rows.Scan(&id, &ordinal, &raw); err != nil {
			return "", err
		}
		if i >= len(plan.Tasks) || ordinal != i || id != plan.Tasks[i].ID {
			return "", errFactoryAdmission
		}
		expected, e := json.Marshal(plan.Tasks[i])
		if e != nil {
			return "", e
		}
		if string(expected) != raw {
			return "", errFactoryAdmission
		}
		i++
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if err = rows.Close(); err != nil {
		return "", err
	}
	if i != len(plan.Tasks) {
		return "", errFactoryAdmission
	}
	preview, err := scheduler.PreviewFactoryDraft(req.Preview)
	if err != nil {
		return "", errFactoryAdmission
	}
	raw, err := json.Marshal(preview)
	if err != nil {
		return "", err
	}
	if factoryAdmissionDigest(raw) != req.PreviewSHA256 {
		return "", errFactoryAdmission
	}
	return string(raw), nil
}

func loadFactoryAdmission(ctx context.Context, tx *sql.Tx, req factoryAdmissionRequest, payload string) (factoryAdmissionReceipt, error) {
	var r factoryAdmissionReceipt
	var raw string
	err := tx.QueryRowContext(ctx, `
 SELECT id,draft_id,approval_id,actor_id,preview_sha256,preview_payload,max_spend_microusd,created_at
 FROM factory_execution_preparations p WHERE draft_id=$1 AND NOT EXISTS (SELECT 1 FROM factory_preparation_retirements r WHERE r.preparation_id=p.id)
 `, req.DraftID).Scan(&r.ID, &r.DraftID, &r.ApprovalID, &r.ActorID, &r.PreviewSHA256, &raw, &r.MaxSpendMicrousd, &r.CreatedAt)
	if err != nil {
		return r, err
	}
	if r.ApprovalID != req.ApprovalID || r.ActorID != req.ActorID || r.PreviewSHA256 != req.PreviewSHA256 || r.MaxSpendMicrousd != 0 || raw != payload {
		return r, errFactoryAdmission
	}
	return r, nil
}

func (h *Handler) prepareFactoryAdmission(ctx context.Context, req factoryAdmissionRequest) (factoryAdmissionReceipt, bool, error) {
	var empty factoryAdmissionReceipt
	if h == nil || h.db == nil {
		return empty, false, errFactoryAdmission
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = lockFactoryRepository(ctx, tx, req.OrganizationID, req.ProjectID, req.RepositoryID, req.ActorID); err != nil {
		return empty, false, err
	}
	payload, err := validateFactoryAdmission(ctx, tx, req)
	if err != nil {
		return empty, false, err
	}
	r := factoryAdmissionReceipt{ID: uuid.NewString(), DraftID: req.DraftID, ApprovalID: req.ApprovalID, ActorID: req.ActorID, PreviewSHA256: req.PreviewSHA256, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	result, err := tx.ExecContext(ctx, `
 INSERT INTO factory_execution_preparations(id,draft_id,approval_id,actor_id,preview_sha256,preview_payload,max_spend_microusd,created_at)
 VALUES($1,$2,$3,$4,$5,$6,0,$7) ON CONFLICT(draft_id) DO NOTHING
 `, r.ID, r.DraftID, r.ApprovalID, r.ActorID, r.PreviewSHA256, payload, r.CreatedAt)
	if err != nil {
		return empty, false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return empty, false, err
	}
	if n == 0 {
		r, err = loadFactoryAdmission(ctx, tx, req, payload)
		if err != nil {
			return empty, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return r, n == 1, nil
}

// Checks the live preparation before a future claim transaction. This is not
// itself a claim or a transferable capability; integrating it into a fenced
// scheduler claim must use the same transaction, not check-then-dispatch.
func (h *Handler) checkFactoryAdmission(ctx context.Context, req factoryAdmissionRequest, id string) error {
	if h == nil || h.db == nil {
		return errFactoryAdmission
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	payload, err := validateFactoryAdmission(ctx, tx, req)
	if err != nil {
		return err
	}
	receipt, err := loadFactoryAdmission(ctx, tx, req, payload)
	if err != nil {
		return err
	}
	if receipt.ID != id {
		return errFactoryAdmission
	}
	return tx.Commit()
}
