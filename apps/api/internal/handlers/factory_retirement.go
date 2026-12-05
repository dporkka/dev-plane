package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
	"github.com/google/uuid"
)

// Acquire the same serialization boundary before authority reads. Scope the
// write to an active tenant repository and privileged actor; a foreign
// tenant's repository must not be locked by an untrusted actor.
func lockFactoryRepository(ctx context.Context, tx *sql.Tx, org, project, repo, actor string) error {
	r, err := tx.ExecContext(ctx, `UPDATE repositories SET updated_at=updated_at
 WHERE id=$1 AND project_id=$2 AND deleted_at IS NULL
 AND EXISTS (SELECT 1 FROM projects p JOIN organizations o ON o.id=p.organization_id
 JOIN users u ON u.organization_id=o.id
 WHERE p.id=$2 AND o.id=$3 AND u.id=$4 AND u.role IN ('owner','admin')
 AND p.deleted_at IS NULL AND o.deleted_at IS NULL AND u.deleted_at IS NULL)`, repo, project, org, actor)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errFactoryDraftScope
	}
	return nil
}

type factoryRetirementReceipt struct {
	ID, PreparationID, RevocationID, ActorID, PreviewSHA256, CreatedAt string
}

// Retire only already-revoked, zero-spend planning preparations. Preserve
// leases, work, evidence and all review history; do not recycle capacity or
// imply termination of any external run. There is no public route.
func (h *Handler) retireRevokedFactoryPreparation(ctx context.Context, req factoryAdmissionRequest, prep, actor string) (factoryRetirementReceipt, bool, error) {
	var empty factoryRetirementReceipt
	if h == nil || h.db == nil || req.MaxSpendMicrousd != 0 || !factoryReviewPin.MatchString(req.PreviewSHA256) {
		return empty, false, errFactoryAdmission
	}
	for _, id := range []string{req.OrganizationID, req.ProjectID, req.RepositoryID, req.DraftID, req.ApprovalID, prep, actor} {
		if _, err := uuid.Parse(id); err != nil {
			return empty, false, errFactoryAdmission
		}
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = lockFactoryRepository(ctx, tx, req.OrganizationID, req.ProjectID, req.RepositoryID, actor); err != nil {
		return empty, false, err
	}
	var rev, preview, payload string
	err = tx.QueryRowContext(ctx, `
 SELECT v.id,p.preview_sha256,p.preview_payload
 FROM factory_execution_preparations p
 JOIN factory_specification_drafts d ON d.id=p.draft_id
 JOIN factory_specification_reviews a ON a.id=p.approval_id AND a.draft_id=d.id
 JOIN factory_specification_reviews v ON v.draft_id=d.id AND v.approval_id=a.id
 WHERE p.id=$1 AND d.id=$2 AND d.organization_id=$3 AND d.project_id=$4 AND d.repository_id=$5
 AND a.id=$6 AND a.decision='approve' AND v.decision='revoke'
 AND a.specification_sha256=d.specification_sha256 AND v.specification_sha256=d.specification_sha256
 AND d.specification_sha256=$7 AND p.max_spend_microusd=0 AND a.max_spend_microusd=0 AND v.max_spend_microusd=0
 `, prep, req.DraftID, req.OrganizationID, req.ProjectID, req.RepositoryID, req.ApprovalID, req.Preview.SpecificationSHA256).Scan(&rev, &preview, &payload)
	if err != nil {
		return empty, false, err
	}
	// Revoked reviews cannot pass live admission, but the supplied revision
	// must still recompute to the exact persisted preview.
	recomputed, err := scheduler.PreviewFactoryDraft(req.Preview)
	if err != nil {
		return empty, false, errFactoryAdmission
	}
	canonical, err := json.Marshal(recomputed)
	if err != nil {
		return empty, false, err
	}
	if preview != req.PreviewSHA256 || string(canonical) != payload || factoryAdmissionDigest(canonical) != preview {
		return empty, false, errFactoryAdmission
	}
	receipt := factoryRetirementReceipt{ID: uuid.NewString(), PreparationID: prep, RevocationID: rev, ActorID: actor, PreviewSHA256: preview, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	result, err := tx.ExecContext(ctx, `INSERT INTO factory_preparation_retirements(id,preparation_id,revocation_id,actor_id,preview_sha256,created_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(preparation_id) DO NOTHING`, receipt.ID, prep, rev, actor, preview, receipt.CreatedAt)
	if err != nil {
		return empty, false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return empty, false, err
	}
	if n == 0 {
		var stored factoryRetirementReceipt
		err = tx.QueryRowContext(ctx, `SELECT id,preparation_id,revocation_id,actor_id,preview_sha256,created_at FROM factory_preparation_retirements WHERE preparation_id=$1`, prep).Scan(&stored.ID, &stored.PreparationID, &stored.RevocationID, &stored.ActorID, &stored.PreviewSHA256, &stored.CreatedAt)
		if err != nil {
			return empty, false, err
		}
		if stored.RevocationID != rev || stored.ActorID != actor || stored.PreviewSHA256 != preview {
			return empty, false, errFactoryAdmission
		}
		receipt = stored
	} else if n != 1 {
		return empty, false, errors.New("unexpected retirement row count")
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return receipt, n == 1, nil
}
