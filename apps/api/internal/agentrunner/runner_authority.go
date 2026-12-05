package agentrunner

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/execution"
)

type approvalAuthorityMetadata struct {
	AuthorityGrant *struct {
		Operation string `json:"operation"`
		Resource  string `json:"resource"`
		Revision  string `json:"revision"`
	} `json:"authority_grant"`
	AuthorityDigest     string `json:"authority_digest"`
	AuthorityConsumedAt string `json:"authority_consumed_at,omitempty"`
}

const privateSourceReadOperation = "private-source-read"

// consumeApprovedAuthority atomically consumes one exact approved capability
// grant for a run. Approval is single-use: once the metadata compare-and-swap
// succeeds, subsequent attempts must obtain a new approval.
//
// Legacy capability approvals without an authority grant/digest are deliberately
// ignored. They are evidence that a human approved something, but not evidence
// of the exact operation/resource/revision that may execute.
func (r *Runner) consumeApprovedAuthority(ctx context.Context, runID string, requested execution.Grant) (bool, error) {
	// A source grant must never be redeemed by searching for another approval.
	if requested.Operation == privateSourceReadOperation {
		return false, nil
	}
	return r.consumeAuthority(ctx, runID, "", requested)
}

// consumeExactApprovedAuthority is an internal storage primitive for a future
// trusted source broker. The broker must verify a signed run/approval binding,
// policy, canonical grant identity, issuer, revocation and its deadline before
// calling it. This method alone does not authenticate a caller or signature.
func (r *Runner) consumeExactApprovedAuthority(ctx context.Context, runID, approvalID string, requested execution.Grant) (bool, error) {
	if requested.Operation != privateSourceReadOperation || strings.TrimSpace(approvalID) == "" || strings.TrimSpace(approvalID) != approvalID {
		return false, nil
	}
	return r.consumeAuthority(ctx, runID, approvalID, requested)
}

func (r *Runner) consumeAuthority(ctx context.Context, runID, exactID string, requested execution.Grant) (bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(runID) == "" {
		return false, nil
	}
	if err := requested.Validate(); err != nil {
		return false, fmt.Errorf("validate requested authority: %w", err)
	}

	now := time.Now().UTC()
	query := `
		SELECT id, metadata, expires_at
		FROM approvals
		WHERE agent_run_id = $1
		  AND approval_type = $2
		  AND response = 'approved'
		  AND (expires_at IS NULL OR expires_at > $3)`
	args := []any{runID, "capability:" + requested.Operation, now}
	if exactID != "" {
		query += " AND id = $4 AND expires_at IS NOT NULL"
		args = append(args, exactID)
	}
	query += " ORDER BY responded_at DESC, created_at DESC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("load approved authority: %w", err)
	}

	type candidate struct {
		id     string
		raw    []byte
		expiry sql.NullTime
	}
	var candidates []candidate
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.raw, &item.expiry); err != nil {
			_ = rows.Close()
			return false, fmt.Errorf("scan approved authority: %w", err)
		}
		item.raw = append([]byte(nil), item.raw...)
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, fmt.Errorf("iterate approved authority: %w", err)
	}
	if err := rows.Close(); err != nil {
		return false, fmt.Errorf("close approved authority rows: %w", err)
	}

	for _, candidate := range candidates {
		approvalID := candidate.id
		if exactID != "" && (approvalID != exactID || !candidate.expiry.Valid) {
			return false, nil
		}
		raw := candidate.raw

		var parsed approvalAuthorityMetadata
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return false, fmt.Errorf("decode authority approval %s: %w", approvalID, err)
		}
		if parsed.AuthorityGrant == nil || strings.TrimSpace(parsed.AuthorityDigest) == "" {
			// Pre-authority approvals are intentionally not treated as grants.
			continue
		}
		if parsed.AuthorityConsumedAt != "" {
			continue
		}

		approved := execution.Grant{
			Operation: parsed.AuthorityGrant.Operation,
			Resource:  parsed.AuthorityGrant.Resource,
			Revision:  parsed.AuthorityGrant.Revision,
		}
		manifest, err := execution.NewManifest(approved)
		if err != nil {
			return false, fmt.Errorf("validate authority approval %s: %w", approvalID, err)
		}
		digest, err := manifest.Digest()
		if err != nil {
			return false, fmt.Errorf("digest authority approval %s: %w", approvalID, err)
		}
		if digest != parsed.AuthorityDigest {
			return false, fmt.Errorf("authority approval %s digest mismatch", approvalID)
		}
		if approved != requested {
			continue
		}

		var metadata map[string]json.RawMessage
		if err := json.Unmarshal(raw, &metadata); err != nil {
			return false, fmt.Errorf("decode authority approval %s for consumption: %w", approvalID, err)
		}
		attemptedAt := time.Now().UTC()
		if candidate.expiry.Valid && !attemptedAt.Before(candidate.expiry.Time) {
			continue
		}
		consumedAt, err := json.Marshal(attemptedAt.Format(time.RFC3339Nano))
		if err != nil {
			return false, fmt.Errorf("encode authority consumption timestamp: %w", err)
		}
		metadata["authority_consumed_at"] = consumedAt
		updated, err := json.Marshal(metadata)
		if err != nil {
			return false, fmt.Errorf("encode consumed authority approval %s: %w", approvalID, err)
		}

		result, err := r.db.ExecContext(ctx, `
			UPDATE approvals
			SET metadata = $1, updated_at = $2
			WHERE id = $3
			  AND metadata = $4
			  AND response = 'approved'
			  AND agent_run_id = $5
			  AND approval_type = $6
			  AND (expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP)
			  AND expires_at IS NOT DISTINCT FROM $7
		`, string(updated), attemptedAt, approvalID, string(raw), runID, "capability:"+requested.Operation, candidate.expiry)
		if err != nil {
			return false, fmt.Errorf("consume authority approval %s: %w", approvalID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return false, fmt.Errorf("check authority approval %s consumption: %w", approvalID, err)
		}
		if affected == 1 {
			// PostgreSQL's CURRENT_TIMESTAMP is fixed at transaction start.
			// A blocked CAS can commit after expiry. Burn that approval but
			// never authorize the effect after the recorded deadline.
			if candidate.expiry.Valid && !time.Now().Before(candidate.expiry.Time) {
				return false, nil
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			return true, nil
		}
	}

	return false, nil
}
