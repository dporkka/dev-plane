package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/execution"
)

// recordFactorySyntheticEffect is a bounded, local zero-spend fixture for
// proving durable operation identity and lease fencing. There is deliberately
// no provider, network, subprocess, tool callback, or arbitrary operation
// grant. The deterministic output and receipt commit in the same transaction.
func (h *Handler) recordFactorySyntheticEffect(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time, ordinal uint32, input []byte) (execution.EffectReceipt, bool, error) {
	var empty execution.EffectReceipt
	if ordinal == 0 || ordinal > 256 || len(input) > 4096 || req.MaxSpendMicrousd != 0 {
		return empty, false, errFactoryAdmission
	}
	tx, a, err := h.factoryActivationTx(ctx, req, prep, c, now)
	if err != nil {
		return empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	grant := execution.Grant{Operation: "factory.synthetic.digest", Resource: c.WorkItemID, Revision: req.PreviewSHA256}
	intent, err := execution.NewEffectIntent(a, ordinal, grant, input)
	if err != nil {
		return empty, false, err
	}
	if err = intent.AuthorizeAgainst(a); err != nil {
		return empty, false, err
	}
	result, err := execution.NewEffectReceipt(intent, "factory-synthetic-local", string(intent.ID), []byte(factoryAdmissionDigest(input)))
	if err != nil {
		return empty, false, err
	}
	var oldIntentRaw, oldReceiptRaw, work, storedPrep string
	var epoch, capMicros int64
	err = tx.QueryRowContext(ctx, `SELECT work_item_id,preparation_id,claim_generation,intent_payload,receipt_payload,max_spend_microusd FROM factory_synthetic_effects WHERE effect_id=$1`, string(intent.ID)).Scan(&work, &storedPrep, &epoch, &oldIntentRaw, &oldReceiptRaw, &capMicros)
	if err == nil {
		var oldIntent execution.EffectIntent
		var oldReceipt execution.EffectReceipt
		if work != c.WorkItemID || storedPrep != prep || capMicros != 0 || epoch <= 0 || epoch > c.Generation {
			return empty, false, errFactoryAdmission
		}
		if err = json.Unmarshal([]byte(oldIntentRaw), &oldIntent); err != nil {
			return empty, false, err
		}
		if err = json.Unmarshal([]byte(oldReceiptRaw), &oldReceipt); err != nil {
			return empty, false, err
		}
		expected := intent
		expected.Epoch = execution.Epoch(epoch)
		if _, err = execution.MergeIntent(oldIntent, expected); err != nil {
			return empty, false, err
		}
		if _, err = execution.MergeReceipt(oldReceipt, result); err != nil {
			return empty, false, err
		}
		action, e := execution.RecoverEffect(intent, &oldReceipt)
		if e != nil || action != execution.EffectReplayRecordedResult {
			return empty, false, errFactoryAdmission
		}
		if err = tx.Commit(); err != nil {
			return empty, false, err
		}
		return oldReceipt, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, false, err
	}
	intentRaw, err := json.Marshal(intent)
	if err != nil {
		return empty, false, err
	}
	receiptRaw, err := json.Marshal(result)
	if err != nil {
		return empty, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO factory_synthetic_effects(effect_id,work_item_id,preparation_id,claim_generation,intent_payload,receipt_payload,max_spend_microusd,created_at) VALUES($1,$2,$3,$4,$5,$6,0,$7)`, string(intent.ID), c.WorkItemID, prep, c.Generation, string(intentRaw), string(receiptRaw), now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return empty, false, err
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return result, false, nil
}
