package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	repoprotocol "github.com/ai-dev-control-plane/repoprotocol"
	"github.com/ai-dev-control-plane/scheduler"
)

type factoryClaimReceipt struct {
	WorkItemID, Holder  string
	Generation          int64
	LeaseUntil          time.Time
	ExecutionAuthorized bool
}

type factoryClaimRow struct {
	item       repoprotocol.WorkItem
	generation int64
}

// Factory promotion and claims share the existing work_items table and
// scheduler. The repository row serializes this internal factory path;
// there is no worker dispatch or external-effect authorization.
func (h *Handler) factoryWorkTx(ctx context.Context, req factoryAdmissionRequest, prep string) (*sql.Tx, []repoprotocol.WorkItem, error) {
	if h == nil || h.db == nil {
		return nil, nil, errFactoryAdmission
	}
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, nil, err
	}
	fail := func(e error) (*sql.Tx, []repoprotocol.WorkItem, error) { _ = tx.Rollback(); return nil, nil, e }
	// A write lock precedes all reads; no separate check-then-claim.
	r, err := tx.ExecContext(ctx, "UPDATE repositories SET updated_at=updated_at WHERE id=$1 AND deleted_at IS NULL", req.RepositoryID)
	if err != nil {
		return fail(err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return fail(err)
	}
	if n != 1 {
		return fail(errFactoryAdmission)
	}
	payload, err := validateFactoryAdmission(ctx, tx, req)
	if err != nil {
		return fail(err)
	}
	receipt, err := loadFactoryAdmission(ctx, tx, req, payload)
	if err != nil {
		return fail(err)
	}
	if receipt.ID != prep {
		return fail(errFactoryAdmission)
	}
	var preview scheduler.FactoryPreview
	if err = json.Unmarshal([]byte(payload), &preview); err != nil {
		return fail(err)
	}
	items := preview.WorkItems
	// Namespace the advisory IDs by the tenant-bound preparation receipt.
	ids := make(map[string]string, len(items))
	for _, item := range items {
		ids[item.ID] = repoprotocol.FactoryExecutionWorkPrefix + prep + "-" + item.ID
	}
	for i := range items {
		items[i].ID = ids[items[i].ID]
		for j, d := range items[i].DependsOn {
			items[i].DependsOn[j] = ids[d]
		}
		items[i].State = repoprotocol.WorkReady
	}
	return tx, items, nil
}

func (h *Handler) loadFactoryClaimRows(ctx context.Context, tx *sql.Tx, req factoryAdmissionRequest, prep string, expected []repoprotocol.WorkItem) ([]factoryClaimRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,repository,state,claimed_by,CASE WHEN lease_until IS NULL THEN 0 ELSE 1 END,payload,claim_generation FROM work_items WHERE factory_preparation_id=$1 ORDER BY id", prep)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	byID := make(map[string]repoprotocol.WorkItem, len(expected))
	for _, item := range expected {
		byID[item.ID] = item
	}
	found := make(map[string]factoryClaimRow, len(expected))
	for rows.Next() {
		var id, repo, state, raw string
		var holder sql.NullString
		var hasLease int
		var row factoryClaimRow
		if err = rows.Scan(&id, &repo, &state, &holder, &hasLease, &raw, &row.generation); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &row.item); err != nil {
			return nil, err
		}
		want, ok := byID[id]
		if !ok || row.item.ID != id || row.item.Repository != repo || string(row.item.State) != state || row.item.ClaimedBy != holder.String || (row.item.LeaseUntil != nil) != (hasLease == 1) {
			return nil, errFactoryAdmission
		}
		// A landed flag is insufficient; authenticate the durable receipt after closing the rows.
		switch row.item.State {
		case repoprotocol.WorkReady:
			if row.generation != 0 || holder.Valid || hasLease != 0 {
				return nil, errFactoryAdmission
			}
		case repoprotocol.WorkLanded:
			if row.generation <= 0 || holder.Valid || hasLease != 0 {
				return nil, errFactoryAdmission
			}
		case repoprotocol.WorkClaimed:
			if row.generation <= 0 || row.item.Validate() != nil {
				return nil, errFactoryAdmission
			}
		default:
			return nil, errFactoryAdmission
		}
		static := row.item
		static.State = repoprotocol.WorkReady
		static.ClaimedBy = ""
		static.LeaseUntil = nil
		if !reflect.DeepEqual(static, want) {
			return nil, errFactoryAdmission
		}
		found[id] = row
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	result := make([]factoryClaimRow, 0, len(found))
	for _, item := range expected {
		if row, ok := found[item.ID]; ok {
			if row.item.LeaseUntil != nil {
				var matched int
				if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM work_items WHERE id=$1 AND lease_until=$2", row.item.ID, *row.item.LeaseUntil).Scan(&matched); err != nil {
					return nil, err
				}
				if matched != 1 {
					return nil, errFactoryAdmission
				}
			}
			if row.item.State == repoprotocol.WorkLanded {
				if err = h.verifyStoredFactoryLanding(ctx, tx, req, prep, row); err != nil {
					return nil, err
				}
			}
			result = append(result, row)
		}
	}
	if len(result) != 0 && len(result) != len(expected) {
		return nil, errFactoryAdmission
	}
	return result, nil
}

func (h *Handler) promoteFactoryWork(ctx context.Context, req factoryAdmissionRequest, prep string) ([]string, error) {
	tx, items, err := h.factoryWorkTx(ctx, req, prep)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := h.loadFactoryClaimRows(ctx, tx, req, prep, items)
	if err != nil {
		return nil, err
	}
	// No concurrent factory preparation in the same repository. Existing
	// legacy scheduling is not unified with this prototype; no external run.
	var other int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM work_items WHERE repository=$1 AND factory_preparation_id IS NOT NULL AND factory_preparation_id<>$2", req.Preview.Repository, prep).Scan(&other); err != nil {
		return nil, err
	}
	if other != 0 {
		return nil, errFactoryAdmission
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		if len(rows) != 0 {
			continue
		}
		raw, e := json.Marshal(item)
		if e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO work_items(id,repository,state,payload,factory_preparation_id) VALUES($1,$2,$3,$4,$5)", item.ID, item.Repository, string(item.State), string(raw), prep); e != nil {
			return nil, e
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

func (h *Handler) claimFactoryWork(ctx context.Context, req factoryAdmissionRequest, prep, id, holder string, now time.Time, ttl time.Duration) (factoryClaimReceipt, error) {
	var empty factoryClaimReceipt
	if now.IsZero() || ttl <= 0 || ttl > 10*time.Minute || len(holder) > 200 || strings.TrimSpace(holder) != holder || holder == "" {
		return empty, errFactoryAdmission
	}
	tx, expected, err := h.factoryWorkTx(ctx, req, prep)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := h.loadFactoryClaimRows(ctx, tx, req, prep, expected)
	if err != nil {
		return empty, err
	}
	items := make([]repoprotocol.WorkItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.item)
	}
	cfg, err := repoprotocol.ParseConfigYAML(req.Preview.Config)
	if err != nil {
		return empty, err
	}
	decision, err := scheduler.NextWork(items, scheduler.WorkScheduleOptions{MaxParallelCost: cfg.Work.MaxParallelCost, Now: now})
	if err != nil {
		return empty, err
	}
	if !slices.Contains(decision.Ready, id) {
		return empty, errors.New("factory work not scheduler-ready")
	}
	for _, row := range rows {
		if row.item.ID != id {
			continue
		}
		if row.generation == math.MaxInt64 {
			return empty, errFactoryAdmission
		}
		if err = row.item.Claim(holder, now.UTC().Truncate(time.Microsecond), ttl.Truncate(time.Microsecond)); err != nil {
			return empty, err
		}
		raw, e := json.Marshal(row.item)
		if e != nil {
			return empty, e
		}
		result, e := tx.ExecContext(ctx, `UPDATE work_items SET state=$1,claimed_by=$2,lease_until=$3,payload=$4,claim_generation=claim_generation+1,updated_at=CURRENT_TIMESTAMP WHERE id=$5 AND factory_preparation_id=$6 AND claim_generation=$7`, string(row.item.State), holder, *row.item.LeaseUntil, string(raw), id, prep, row.generation)
		if e != nil {
			return empty, e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return empty, e
		}
		if n != 1 {
			return empty, errFactoryAdmission
		}
		if e = tx.Commit(); e != nil {
			return empty, e
		}
		return factoryClaimReceipt{WorkItemID: id, Holder: holder, Generation: row.generation + 1, LeaseUntil: *row.item.LeaseUntil}, nil
	}
	return empty, errFactoryAdmission
}

// This read/revalidation is not an external-effect grant. The eventual
// runner must consume the fence in the same transaction as effect admission.
func (h *Handler) checkFactoryClaim(ctx context.Context, req factoryAdmissionRequest, prep string, c factoryClaimReceipt, now time.Time) error {
	if now.IsZero() || c.ExecutionAuthorized {
		return errFactoryAdmission
	}
	tx, expected, err := h.factoryWorkTx(ctx, req, prep)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := h.loadFactoryClaimRows(ctx, tx, req, prep, expected)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.item.ID == c.WorkItemID && row.generation == c.Generation && row.item.ClaimedBy == c.Holder && row.item.LeaseUntil != nil && row.item.LeaseUntil.Equal(c.LeaseUntil) && row.item.HasActiveLease(now) {
			return tx.Commit()
		}
	}
	return errFactoryAdmission
}
