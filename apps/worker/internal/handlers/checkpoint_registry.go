package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

// resolvePostgresWorkerCheckpoint resolves only pre-provisioned trust rows.
// The independent admission authority must own all writes to these rows;
// neither the worker nor the receipt issuer may provision admission.
// The row locks serialize changes to issuer/admission/object until commit.
func resolvePostgresWorkerCheckpoint(ctx context.Context, tx *sql.Tx, s workerCheckpointScope) (workerCheckpointTrust, error) {
	var trust workerCheckpointTrust
	var recipeJSON, intentJSON, keyID, keyHex, provider string
	var limit int64
	var expiry time.Time
	err := tx.QueryRowContext(ctx, `SELECT a.recipe_payload,a.intent_payload,a.key_sha256,i.key_hex,i.provider,i.max_artifact_bytes,i.valid_until
 FROM worker_checkpoint_admissions a JOIN worker_checkpoint_issuers i ON i.run_id=a.run_id AND i.key_sha256=a.key_sha256
 WHERE a.effect_id=$1 AND a.run_id=$2 AND a.lease_sha256=$3 AND i.revoked_at IS NULL AND i.valid_until>clock_timestamp()
 FOR SHARE OF a,i`, s.EffectID, s.RunID, s.LeaseSHA256).Scan(&recipeJSON, &intentJSON, &keyID, &keyHex, &provider, &limit, &expiry)
	if err != nil {
		return trust, err
	}
	key, err := hex.DecodeString(keyHex)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return trust, ErrRunLeaseUnavailable
	}
	sum := sha256.Sum256(key)
	if hex.EncodeToString(sum[:]) != keyID || limit <= 0 || limit > workerCheckpointMaxArtifact {
		return trust, ErrRunLeaseUnavailable
	}
	recipe, err := buildrecipe.Decode(strings.NewReader(recipeJSON))
	if err != nil {
		return trust, err
	}
	var intent execution.EffectIntent
	if err = json.Unmarshal([]byte(intentJSON), &intent); err != nil {
		return trust, err
	}
	canonical, err := json.Marshal(intent)
	if err != nil || string(canonical) != intentJSON || intent.Validate() != nil || intent.RunID != s.RunID || string(intent.ID) != s.EffectID {
		return trust, ErrRunLeaseUnavailable
	}
	// Check again after the lock wait, not merely at the initial SQL predicate.
	var valid bool
	if err = tx.QueryRowContext(ctx, "SELECT $1::timestamptz > clock_timestamp()", expiry).Scan(&valid); err != nil {
		return trust, err
	}
	if !valid {
		return trust, ErrRunLeaseUnavailable
	}
	trust = workerCheckpointTrust{Recipe: recipe, Activation: execution.Activation{RunID: intent.RunID, ID: intent.ActivationID, Epoch: intent.Epoch}, Intent: intent, Policy: buildrecipe.ReceiptIssuerPolicy{Provider: provider, Key: key, MaxArtifactBytes: limit}, Custody: postgresCheckpointCustody{tx: tx, scope: s, provider: provider, limit: limit}}
	trust.checkCurrent = func(ctx context.Context) error {
		var ok bool
		if err := tx.QueryRowContext(ctx, "SELECT $1::timestamptz > clock_timestamp()", expiry).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrRunLeaseUnavailable
		}
		return nil
	}
	return trust, nil
}

type postgresCheckpointCustody struct {
	tx       *sql.Tx
	scope    workerCheckpointScope
	provider string
	limit    int64
}

func (c postgresCheckpointCustody) OpenCheckpointArtifact(ctx context.Context, run, provider, ref string) (io.ReadCloser, error) {
	if run != c.scope.RunID || provider != c.provider || ref == "" || len(ref) > 1024 {
		return nil, ErrRunLeaseUnavailable
	}
	var payload string
	// The exact opaque reference cannot address a path or URL. Lock custody
	// bytes against replacement until the checkpoint transaction commits.
	if err := c.tx.QueryRowContext(ctx, "SELECT payload_hex FROM worker_checkpoint_objects WHERE effect_id=$1 AND reference=$2 AND length(payload_hex)<=$3 FOR SHARE", c.scope.EffectID, ref, c.limit*2).Scan(&payload); err != nil {
		return nil, err
	}
	data, err := hex.DecodeString(payload)
	if err != nil {
		return nil, err
	}
	if hex.EncodeToString(data) != payload {
		return nil, ErrRunLeaseUnavailable
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}
