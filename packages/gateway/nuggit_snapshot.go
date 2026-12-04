package gateway

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed nuggit_snapshot_pilot.sql
var nuggitSnapshotPilotSchema string

type NuggitSnapshotRef struct {
	Name string
	OID  string
}

// NuggitSnapshotCandidate represents a proposed direct-ref baseline at one
// manifest revision, not evidence of the missing historical transitions.
// A trusted source adapter must independently prove manifest identity,
// complete visibility and snapshot consistency before calling the recorder.
type NuggitSnapshotCandidate struct {
	Scope                               NuggitReceiptScope
	PriorCursor, RetainedFrom, Sequence uint64
	ManifestSHA256                      string
	Refs                                []NuggitSnapshotRef
}

func snapshotScopeValid(s NuggitReceiptScope) bool {
	for _, v := range []string{s.Instance, s.Repository, s.Tenant} {
		if v == "" || len(v) > 1024 || !utf8.ValidString(v) || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\x00\r\n\t") {
			return false
		}
	}
	return true
}

func snapshotHashValid(s string) bool {
	return len(s) == 64 && validNuggitOID(s)
}

// canonical includes all identity fields and the explicit skipped interval
// (PriorCursor, Sequence]. Decimal strings preserve uint64 for JSON consumers.
func (c NuggitSnapshotCandidate) canonical() ([]byte, string, error) {
	if !snapshotScopeValid(c.Scope) || !snapshotHashValid(c.ManifestSHA256) || c.RetainedFrom < 2 || c.PriorCursor >= c.RetainedFrom-1 || c.Sequence < c.RetainedFrom-1 || len(c.Refs) > 100000 {
		return nil, "", errors.New("invalid Nuggit snapshot candidate")
	}
	refs := append([]NuggitSnapshotRef{}, c.Refs...)
	sort.Slice(refs, func(i, j int) bool { return refs[i].Name < refs[j].Name })
	width := 0
	bytes := 0
	for i, ref := range refs {
		if len(ref.Name) > 4096 || !utf8.ValidString(ref.Name) || !validNuggitRef(ref.Name) || !validNuggitOID(ref.OID) || strings.Trim(ref.OID, "0") == "" || (width != 0 && width != len(ref.OID)) || (i > 0 && refs[i-1].Name == ref.Name) {
			return nil, "", errors.New("invalid or ambiguous Nuggit snapshot reference")
		}
		width = len(ref.OID)
		bytes += len(ref.Name) + len(ref.OID)
		if bytes > 8*1024*1024 {
			return nil, "", errors.New("Nuggit snapshot byte budget exceeded")
		}
	}
	payload, err := json.Marshal(struct {
		Version                                             string
		Scope                                               NuggitReceiptScope
		PriorCursor, RetainedFrom, Sequence, ManifestSHA256 string
		Refs                                                []NuggitSnapshotRef
	}{"nuggit-baseline-v1", c.Scope, strconv.FormatUint(c.PriorCursor, 10), strconv.FormatUint(c.RetainedFrom, 10), strconv.FormatUint(c.Sequence, 10), c.ManifestSHA256, refs})
	if err != nil {
		return nil, "", err
	}
	if len(payload) > 16*1024*1024 {
		return nil, "", errors.New("Nuggit snapshot encoded budget exceeded")
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func (c NuggitSnapshotCandidate) Digest() (string, error) {
	_, digest, err := c.canonical()
	return digest, err
}

// RecordNuggitSnapshot records only a candidate under the trusted configured
// scope. It neither verifies a remote manifest nor authorizes cursor changes.
func RecordNuggitSnapshot(ctx context.Context, db *sql.DB, scope NuggitReceiptScope, c NuggitSnapshotCandidate) (string, error) {
	if db == nil || scope != c.Scope {
		return "", errors.New("Nuggit snapshot scope mismatch")
	}
	payload, digest, err := c.canonical()
	if err != nil {
		return "", err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var bound string
	if err = tx.QueryRowContext(ctx, "SELECT tenant FROM nuggit_pilot.bindings WHERE instance=$1 AND repository=$2", scope.Instance, scope.Repository).Scan(&bound); err != nil {
		return "", err
	}
	if bound != scope.Tenant {
		return "", errors.New("Nuggit snapshot tenant mismatch")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO nuggit_pilot.snapshot_candidates(instance,repository,tenant,prior_cursor,retained_from,sequence,digest,payload)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb) ON CONFLICT(instance,repository,tenant,digest) DO NOTHING`, scope.Instance, scope.Repository, scope.Tenant, strconv.FormatUint(c.PriorCursor, 10), strconv.FormatUint(c.RetainedFrom, 10), strconv.FormatUint(c.Sequence, 10), digest, string(payload))
	if err != nil {
		return "", err
	}
	var same bool
	if err = tx.QueryRowContext(ctx, `SELECT payload=$5::jsonb AND prior_cursor=$6::numeric AND retained_from=$7::numeric AND sequence=$8::numeric FROM nuggit_pilot.snapshot_candidates WHERE instance=$1 AND repository=$2 AND tenant=$3 AND digest=$4`, scope.Instance, scope.Repository, scope.Tenant, digest, string(payload), strconv.FormatUint(c.PriorCursor, 10), strconv.FormatUint(c.RetainedFrom, 10), strconv.FormatUint(c.Sequence, 10)).Scan(&same); err != nil {
		return "", err
	}
	if !same {
		return "", errors.New("conflicting snapshot candidate")
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return digest, nil
}

// ApproveNuggitSnapshot records explicit acknowledgement of the proposed
// historical gap. Use a separate trusted operator database role, with only
// column-scoped INSERT on approvals. No cursor, refs or dispatch are modified.
func ApproveNuggitSnapshot(ctx context.Context, db *sql.DB, scope NuggitReceiptScope, digest, reason string) error {
	if db == nil || !snapshotScopeValid(scope) || !snapshotHashValid(digest) || !utf8.ValidString(reason) || strings.TrimSpace(reason) == "" || len(reason) > 2048 || strings.ContainsRune(reason, 0) {
		return errors.New("invalid Nuggit baseline approval")
	}
	_, err := db.ExecContext(ctx, `INSERT INTO nuggit_pilot.baseline_approvals(instance,repository,tenant,digest,reason) VALUES($1,$2,$3,$4,$5)`, scope.Instance, scope.Repository, scope.Tenant, digest, reason)
	return err
}
