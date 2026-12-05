package handlers

import (
	"context"
	"database/sql"
	"time"

	"github.com/ai-dev-control-plane/execution"
)

// factoryActivationTx binds the persisted lease generation to the existing
// execution identity and epoch primitives. It returns an open transaction
// for an internal caller to atomically persist an admitted operation. The
// activation is an identity, not an execution grant or runnable agent run.
func (h *Handler) factoryActivationTx(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time) (*sql.Tx, execution.Activation, error) {
	var empty execution.Activation
	if now.IsZero() || c.ExecutionAuthorized || c.Generation <= 0 {
		return nil, empty, errFactoryAdmission
	}
	tx, expected, err := h.factoryWorkTx(ctx, req, prep)
	if err != nil {
		return nil, empty, err
	}
	fail := func(e error) (*sql.Tx, execution.Activation, error) { _ = tx.Rollback(); return nil, empty, e }
	rows, err := h.loadFactoryClaimRows(ctx, tx, req, prep, expected)
	if err != nil {
		return fail(err)
	}
	for _, row := range rows {
		if row.item.ID == c.WorkItemID && row.generation == c.Generation && row.item.ClaimedBy == c.Holder && row.item.LeaseUntil != nil && row.item.LeaseUntil.Equal(c.LeaseUntil) && row.item.HasActiveLease(now) {
			// A stable logical activation across takeovers: do not put the holder,
			// expiry, or epoch into the identity. Work IDs are preparation-scoped.
			a := execution.Activation{RunID: row.item.ID, ID: "factory-planning-" + prep, Epoch: execution.Epoch(row.generation)}
			if err = a.Validate(); err != nil {
				return fail(err)
			}
			return tx, a, nil
		}
	}
	return fail(errFactoryAdmission)
}

// This exposes only a checked planning identity. No authority manifest or
// operation grant is minted. External effects must not use this as a
// check-then-dispatch API; they must consume the fence atomically.
func (h *Handler) factoryPlanningActivation(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time) (execution.Activation, error) {
	tx, a, err := h.factoryActivationTx(ctx, req, prep, c, now)
	if err != nil {
		return execution.Activation{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = tx.Commit(); err != nil {
		return execution.Activation{}, err
	}
	return a, nil
}
