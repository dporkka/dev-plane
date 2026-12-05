package handlers

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

const maxFactoryCheckpointArtifact = 4 << 20
const maxFactoryCheckpointReceipt = 64 << 10

type factoryCheckpointScope struct {
	OrganizationID, PreparationID, EffectID string
	Activation                              execution.Activation
}

type factoryCheckpointEvidenceTrust struct {
	Recipe  buildrecipe.Recipe
	Intent  execution.EffectIntent
	Policy  buildrecipe.ReceiptIssuerPolicy
	Custody buildrecipe.CheckpointCustody
}

// Only server-owned, transaction-scoped trust may resolve the exact admitted
// intent, current non-revoked issuer and immutable custody bytes. The resolver
// must not perform network I/O, dispatch work or derive authority from a receipt.
// Nil deliberately disables this evidence path. Planning claims authorize no
// external effects and this resolver is not a production execution authority.
type factoryCheckpointTrustResolver func(context.Context, *sql.Tx, factoryCheckpointScope) (factoryCheckpointEvidenceTrust, error)

// recordFactoryCheckpointEvidence records verified, already-held evidence
// within the existing planning lease fence. It does not authorize execution,
// advance work, dispatch providers or replace the independent landing gate.
func (h *Handler) recordFactoryCheckpointEvidence(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time, r buildrecipe.CheckpointReceipt, signature []byte) (bool, error) {
	if h == nil || h.factoryCheckpointTrust == nil || req.MaxSpendMicrousd != 0 || len(signature) != ed25519.SignatureSize || r.ArtifactBytes < 0 || r.ArtifactBytes > maxFactoryCheckpointArtifact {
		return false, errFactoryAdmission
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return false, err
	}
	if len(raw) > maxFactoryCheckpointReceipt {
		return false, errFactoryAdmission
	}
	tx, a, err := h.factoryActivationTx(ctx, req, prep, c, now)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = r.Intent.AuthorizeAgainst(a); err != nil {
		return false, err
	}
	trust, err := h.factoryCheckpointTrust(ctx, tx, factoryCheckpointScope{OrganizationID: req.OrganizationID, PreparationID: prep, EffectID: string(r.Intent.ID), Activation: a})
	if err != nil {
		return false, err
	}
	if trust.Policy.MaxArtifactBytes > maxFactoryCheckpointArtifact {
		trust.Policy.MaxArtifactBytes = maxFactoryCheckpointArtifact
	}
	if err = buildrecipe.VerifyCheckpointFromCustody(ctx, trust.Recipe, r, trust.Intent, a, trust.Policy, signature, trust.Custody); err != nil {
		return false, err
	}
	keyHash := sha256.Sum256(trust.Policy.Key)
	keyID := hex.EncodeToString(keyHash[:])
	sigHex := hex.EncodeToString(signature)
	var oldPrep, oldWork, oldRaw, oldSig, oldKey string
	var generation int64
	err = tx.QueryRowContext(ctx, "SELECT preparation_id,work_item_id,claim_generation,receipt_payload,signature_hex,issuer_key_sha256 FROM factory_checkpoint_evidence WHERE effect_id=$1", string(r.Intent.ID)).Scan(&oldPrep, &oldWork, &generation, &oldRaw, &oldSig, &oldKey)
	if err == nil {
		if oldPrep != prep || oldWork != c.WorkItemID || generation != c.Generation || oldRaw != string(raw) || oldSig != sigHex || oldKey != keyID {
			return false, errFactoryAdmission
		}
		if err = tx.Commit(); err != nil {
			return false, err
		}
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO factory_checkpoint_evidence(effect_id,preparation_id,work_item_id,claim_generation,receipt_payload,signature_hex,issuer_key_sha256,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", string(r.Intent.ID), prep, c.WorkItemID, c.Generation, string(raw), sigHex, keyID, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	return false, tx.Commit()
}
