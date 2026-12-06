package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

type factoryLandingPolicy struct {
	HeadSHA    string
	Landing    rp.RemoteCIPolicy
	Gates      map[string]rp.RemoteCIPolicy
	Regression *rp.RegressionGateInput
}

// Only server wiring may supply this resolver. Resolve independently verified
// landing/ancestry, current signed CI attempt and reviewer authorization from
// trusted transaction-scoped policy; never from the supplied receipt. It
// must fail closed on expiry, revocation or missing custody. No network I/O
// or external mutation under the repository lock. No live resolver is wired.
type factoryLandingTrustResolver func(context.Context, *sql.Tx, rp.FactoryLandingScope) (factoryLandingPolicy, error)

func (h *Handler) verifyFactoryLanding(ctx context.Context, tx *sql.Tx, req factoryAdmissionRequest, prep string, row factoryClaimRow, raw []byte, receipt rp.RemoteCIReceipt) (string, error) {
	if h.factoryLandingTrust == nil {
		return "", errFactoryAdmission
	}
	scope := rp.FactoryLandingScope{OrganizationID: req.OrganizationID, PreparationID: prep, WorkItemID: row.item.ID, Repository: row.item.Repository, PreviewSHA256: req.PreviewSHA256, BaseSHA: row.item.BaseSHA, Generation: row.generation}
	policy, err := h.factoryLandingTrust(ctx, tx, scope)
	if err != nil {
		return "", err
	}
	scope.HeadSHA = policy.HeadSHA
	// The existing transaction-scoped authority supplies custody, not the
	// agent's landing statement. Always evaluate freshness using server time.
	// Without trusted custody the legacy verifier rejects the reserved gate.
	if policy.Regression != nil {
		regression := *policy.Regression
		regression.Now = time.Now().UTC()
		err = rp.VerifyFactoryLandingWithRegression(raw, receipt, scope, row.item.RequiredGates, policy.Landing, policy.Gates, regression)
	} else {
		err = rp.VerifyFactoryLanding(raw, receipt, scope, row.item.RequiredGates, policy.Landing, policy.Gates)
	}
	if err != nil {
		return "", err
	}
	return scope.HeadSHA, nil
}

func (h *Handler) verifyStoredFactoryLanding(ctx context.Context, tx *sql.Tx, req factoryAdmissionRequest, prep string, row factoryClaimRow) error {
	var storedPrep, head, raw, receiptRaw string
	var generation int64
	err := tx.QueryRowContext(ctx, `SELECT preparation_id,claim_generation,head_sha,statement_payload,receipt_payload FROM factory_work_landings WHERE work_item_id=$1`, row.item.ID).Scan(&storedPrep, &generation, &head, &raw, &receiptRaw)
	if err != nil {
		return err
	}
	if storedPrep != prep || generation != row.generation || len(raw) > 1<<20 || len(receiptRaw) > 1<<20 {
		return errFactoryAdmission
	}
	var receipt rp.RemoteCIReceipt
	if err = json.Unmarshal([]byte(receiptRaw), &receipt); err != nil {
		return err
	}
	verified, err := h.verifyFactoryLanding(ctx, tx, req, prep, row, []byte(raw), receipt)
	if err != nil {
		return err
	}
	if verified != head {
		return errFactoryAdmission
	}
	return nil
}

// Internal completion is a record of an independently attested landing, not
// an operation that merges code. All mutation and revalidation occur in the
// same serializable transaction as the lease fence. No HTTP route is wired.
func (h *Handler) completeFactoryPlanningWork(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time, raw []byte, receipt rp.RemoteCIReceipt) error {
	if len(raw) == 0 || len(raw) > 1<<20 || receipt.Record.FinishedAt.After(now) {
		return errFactoryAdmission
	}
	tx, _, err := h.factoryActivationTx(ctx, req, prep, c, now)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var itemRaw string
	if err = tx.QueryRowContext(ctx, "SELECT payload FROM work_items WHERE id=$1 AND factory_preparation_id=$2", c.WorkItemID, prep).Scan(&itemRaw); err != nil {
		return err
	}
	var row factoryClaimRow
	if err = json.Unmarshal([]byte(itemRaw), &row.item); err != nil {
		return err
	}
	row.generation = c.Generation
	head, err := h.verifyFactoryLanding(ctx, tx, req, prep, row, raw, receipt)
	if err != nil {
		return err
	}
	receiptRaw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if len(receiptRaw) > 1<<20 {
		return errFactoryAdmission
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO factory_work_landings(work_item_id,preparation_id,claim_generation,head_sha,statement_payload,receipt_payload,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.WorkItemID, prep, c.Generation, head, string(raw), string(receiptRaw), now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	row.item.State = rp.WorkLanded
	row.item.ClaimedBy = ""
	row.item.LeaseUntil = nil
	landedRaw, err := json.Marshal(row.item)
	if err != nil {
		return err
	}
	r, err := tx.ExecContext(ctx, `UPDATE work_items SET state=$1,claimed_by=NULL,lease_until=NULL,payload=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$3 AND factory_preparation_id=$4 AND claim_generation=$5 AND state=$6 AND claimed_by=$7`, string(rp.WorkLanded), string(landedRaw), c.WorkItemID, prep, c.Generation, string(rp.WorkClaimed), c.Holder)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errFactoryAdmission
	}
	return tx.Commit()
}
