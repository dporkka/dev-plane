package gateway

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

//go:embed nuggit_receipt_pilot.sql
var nuggitReceiptPilotSchema string

// NuggitReceiptScope must be supplied by trusted receiver configuration.
// The binding is independently checked in the database for each transaction.
type NuggitReceiptScope struct {
	Instance   string
	Repository string
	Tenant     string
}

// IngestNuggitBatch stores authenticated observations atomically. A receipt
// is the effect of this pilot: there is no task dispatch or merge authority.
// A return of zero with nil error means all observations were already present.
func IngestNuggitBatch(ctx context.Context, db *sql.DB, r *http.Request, secret string, scope NuggitReceiptScope) (int, error) {
	if db == nil || scope.Instance == "" || scope.Repository == "" || scope.Tenant == "" {
		return 0, errors.New("missing trusted Nuggit receipt scope")
	}
	events, err := ParseNuggitRefBatch(r, secret, scope.Repository)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var bound string
	if err = tx.QueryRowContext(ctx, `SELECT tenant FROM nuggit_pilot.bindings WHERE instance=$1 AND repository=$2`, scope.Instance, scope.Repository).Scan(&bound); err != nil {
		return 0, err
	}
	if bound != scope.Tenant {
		return 0, errors.New("Nuggit tenant binding mismatch")
	}
	inserted := 0
	for _, event := range events {
		payload, err := json.Marshal(event)
		if err != nil {
			return 0, err
		}
		seq := strconv.FormatUint(event.Sequence, 10)
		res, err := tx.ExecContext(ctx, `INSERT INTO nuggit_pilot.receipts(instance,repository,tenant,sequence,ref,payload)
   VALUES($1,$2,$3,$4,$5,$6::jsonb) ON CONFLICT(instance,repository,sequence,ref) DO NOTHING`, scope.Instance, scope.Repository, scope.Tenant, seq, event.Ref, string(payload))
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n == 1 {
			inserted++
			continue
		}
		var same bool
		if err = tx.QueryRowContext(ctx, `SELECT tenant=$3 AND payload=$6::jsonb FROM nuggit_pilot.receipts
    WHERE instance=$1 AND repository=$2 AND sequence=$4 AND ref=$5`, scope.Instance, scope.Repository, scope.Tenant, seq, event.Ref, string(payload)).Scan(&same); err != nil {
			return 0, err
		}
		if !same {
			return 0, errors.New("conflicting Nuggit receipt identity")
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}
