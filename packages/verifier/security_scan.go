package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ai-dev-control-plane/repoprotocol"
)

// SecurityScanObservation must be obtained from a trusted host measurement
// service, not from the scanner process or an agent-provided report. The host
// must derive the inputs from the actual executable, policy, snapshot and
// database bytes and independently evaluate the scanner-specific verdict.
type SecurityScanObservation struct {
	Query                 RemoteCIQuery
	LeaseID, WorkerID     string
	Inputs                repoprotocol.SecurityScanInputs
	StartedAt, FinishedAt time.Time
	Report                []byte
	PolicyPassed          bool
}

type AuthoritativeSecurityScanReader interface {
	FetchSecurityScan(context.Context, RemoteCIQuery) (SecurityScanObservation, error)
}

// SecurityScanAttestationPolicy is a trusted scheduler snapshot of the exact
// current attempt and lease. The caller must revalidate authoritative ownership
// before publication; this API does not acquire a lease or provide an atomic DB
// commit fence. The signer is outside the scanner execution identity.
type SecurityScanAttestationPolicy struct {
	Scan                    repoprotocol.SecurityScanPolicy
	LeaseID, WorkerID       string
	LeaseStart, LeaseExpiry time.Time
}

// AttestSecurityScan returns a signed receipt only after matching independent
// CI facts, host observations and the scheduler-pinned execution identity.
// The CI artifact must already bind the canonical measured manifest. Never
// overwrite a provider artifact digest to make untrusted evidence qualify.
func (a RemoteCIAttestor) AttestSecurityScan(ctx context.Context, q RemoteCIQuery, host AuthoritativeSecurityScanReader, p SecurityScanAttestationPolicy, _ time.Time) (repoprotocol.RemoteCIReceipt, []byte, error) {
	// Retain the former time argument for source compatibility only.
	// A caller-supplied wall clock must never authorize signing.
	return a.attestSecurityScan(ctx, q, host, p, time.Now)
}

// Only tests may inject a clock; the public entry point uses the host clock.
func (a RemoteCIAttestor) attestSecurityScan(ctx context.Context, q RemoteCIQuery, host AuthoritativeSecurityScanReader, p SecurityScanAttestationPolicy, clock func() time.Time) (repoprotocol.RemoteCIReceipt, []byte, error) {
	now := clock().Round(0)
	fail := func(msg string) (repoprotocol.RemoteCIReceipt, []byte, error) {
		return repoprotocol.RemoteCIReceipt{}, nil, errors.New(msg)
	}
	if err := ctx.Err(); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if a.Policy.Purpose != repoprotocol.SecurityScanReceiptPurpose || host == nil || !reflect.DeepEqual(a.Policy, p.Scan.CI) || p.Scan.Inputs.HeadSHA != q.HeadSHA || p.Scan.Inputs.Repository != a.Policy.Repository || p.Scan.LeaseID != p.LeaseID || p.Scan.WorkerID != p.WorkerID {
		return fail("trusted security scan policy mismatch")
	}
	if _, err := repoprotocol.SecurityScanCacheKey(p.Scan.Inputs); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	for _, id := range []string{p.LeaseID, p.WorkerID} {
		if id == "" || !utf8.ValidString(id) || id != strings.TrimSpace(id) || strings.ContainsAny(id, "\x00\r\n") {
			return fail("invalid scheduler identity")
		}
	}
	if p.LeaseStart.IsZero() || !p.LeaseExpiry.After(p.LeaseStart) || now.IsZero() || !now.Before(p.LeaseExpiry) || p.Scan.MaxAge <= 0 {
		return fail("invalid lease or freshness policy")
	}
	record, err := a.fetchAuthoritativeRecord(ctx, q)
	if err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if err = record.ValidateReleaseSuccess(q.HeadSHA); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if record.WorkerID != p.WorkerID || record.AssignedAt.Before(p.LeaseStart) || !record.FinishedAt.Before(p.LeaseExpiry) || now.Before(record.FinishedAt) || now.Sub(record.FinishedAt) > p.Scan.MaxAge {
		return fail("CI execution outside trusted lease or freshness window")
	}
	observed, err := host.FetchSecurityScan(ctx, q)
	if err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if observed.Query != q || observed.LeaseID != p.LeaseID || observed.WorkerID != p.WorkerID || observed.Inputs != p.Scan.Inputs || !observed.PolicyPassed || !observed.StartedAt.Equal(record.StartedAt) || !observed.FinishedAt.Equal(record.FinishedAt) || len(observed.Report) == 0 || len(observed.Report) > 32<<20 {
		return fail("host scanner measurement mismatch or failed verdict")
	}
	// Copy the host observation before hashing; callers must not mutate it
	// concurrently. Artifact publication is handled by the trusted host.
	report := append([]byte(nil), observed.Report...)
	reportHash := sha256.Sum256(report)
	manifest := repoprotocol.SecurityScanManifest{Version: 1, LeaseID: p.LeaseID, Inputs: observed.Inputs, ReportSHA256: hex.EncodeToString(reportHash[:])}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if len(raw) > 65536 {
		return fail("oversized manifest")
	}
	sum := sha256.Sum256(raw)
	matched := false
	for _, artifact := range record.Artifacts {
		if artifact.Name == repoprotocol.SecurityScanManifestName && artifact.SizeBytes == int64(len(raw)) && artifact.SHA256 == hex.EncodeToString(sum[:]) {
			matched = true
		}
	}
	if !matched {
		return fail("CI artifact does not bind observed scan manifest")
	}
	if err := ctx.Err(); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	// Fetching provider and host evidence can consume the entire lease.
	// Never sign against the stale entry timestamp.
	signingTime := clock().Round(0)
	if signingTime.Before(now) || !signingTime.Before(p.LeaseExpiry) || signingTime.Before(record.FinishedAt) || signingTime.Sub(record.FinishedAt) > p.Scan.MaxAge {
		return fail("lease or evidence expired during attestation")
	}
	if err := ctx.Err(); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	receipt, err := repoprotocol.SignSecurityScanCIReceipt(record, a.Policy.SignerKeyID, a.PrivateKey)
	if err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if err = repoprotocol.VerifyTenantSecurityScanEvidence(receipt, raw, report, p.Scan, signingTime); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	if err := ctx.Err(); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	finishedTime := clock().Round(0)
	if finishedTime.Before(signingTime) || finishedTime.Before(record.FinishedAt) || !finishedTime.Before(p.LeaseExpiry) || finishedTime.Sub(record.FinishedAt) > p.Scan.MaxAge {
		return fail("lease or evidence expired before receipt return")
	}
	if err := ctx.Err(); err != nil {
		return repoprotocol.RemoteCIReceipt{}, nil, err
	}
	return receipt, raw, nil
}
