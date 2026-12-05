package repoprotocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

const SecurityScanManifestName = "security-scan-manifest.json"

// SecurityScanInputs must come from trusted release policy and host admission,
// not from an agent-supplied manifest. Use an explicit digest of an empty
// database/config when not applicable; absent digests never qualify.
type SecurityScanInputs struct {
	TenantID         string `json:"tenant_id,omitempty"`
	Repository       string `json:"repository"`
	HeadSHA          string `json:"head_sha"`
	TreeSHA          string `json:"tree_sha"`
	Scanner          string `json:"scanner"`
	ExecutableSHA256 string `json:"executable_sha256"`
	DatabaseSHA256   string `json:"database_sha256"`
	PolicySHA256     string `json:"policy_sha256"`
	ConfigSHA256     string `json:"config_sha256"`
	InputSHA256      string `json:"input_sha256"`
}

type SecurityScanManifest struct {
	Version      int                `json:"version"`
	LeaseID      string             `json:"lease_id,omitempty"`
	Inputs       SecurityScanInputs `json:"inputs"`
	ReportSHA256 string             `json:"report_sha256"`
}

type SecurityScanPolicy struct {
	CI       RemoteCIPolicy
	Inputs   SecurityScanInputs
	MaxAge   time.Duration
	LeaseID  string
	WorkerID string
}

// VerifySecurityScanEvidence extends the existing exact-attempt Ed25519 CI
// receipt with a content-addressed scan manifest and report. A trusted host
// must actually enforce the scanner policy and supply the observed artifacts;
// this verifier alone cannot establish isolation or scanner integrity.
func VerifySecurityScanEvidence(receipt RemoteCIReceipt, manifestBytes, report []byte, policy SecurityScanPolicy, now time.Time) error {
	p := policy.Inputs
	if !validateCIName(p.Scanner) || p.Repository != policy.CI.Repository || (!validHexDigest(p.TreeSHA, 40) && !validHexDigest(p.TreeSHA, 64)) || len(p.HeadSHA) != len(p.TreeSHA) {
		return errors.New("invalid security scan identity")
	}
	for _, digest := range []string{p.ExecutableSHA256, p.DatabaseSHA256, p.PolicySHA256, p.ConfigSHA256, p.InputSHA256} {
		if !validHexDigest(digest, 64) {
			return errors.New("missing or invalid trusted security scan digest")
		}
	}
	if err := receipt.Verify(p.HeadSHA, policy.CI); err != nil {
		return err
	}
	if policy.MaxAge <= 0 || now.IsZero() || now.Before(receipt.Record.FinishedAt) || now.Sub(receipt.Record.FinishedAt) > policy.MaxAge {
		return errors.New("security scan evidence is stale or future-dated")
	}
	if len(manifestBytes) == 0 || len(manifestBytes) > 65536 || len(report) == 0 {
		return errors.New("missing or oversized security scan evidence")
	}
	manifestHash := sha256.Sum256(manifestBytes)
	matched := false
	for _, a := range receipt.Record.Artifacts {
		if a.Name == SecurityScanManifestName && a.SizeBytes == int64(len(manifestBytes)) && a.SHA256 == hex.EncodeToString(manifestHash[:]) {
			matched = true
		}
	}
	if !matched {
		return errors.New("security scan manifest is not bound to signed receipt")
	}
	var manifest SecurityScanManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil || manifest.Version != 1 || manifest.Inputs != p {
		return errors.New("security scan manifest does not match trusted inputs")
	}
	if policy.LeaseID != "" || policy.WorkerID != "" || manifest.LeaseID != "" {
		if receipt.Purpose != SecurityScanReceiptPurpose || policy.CI.Purpose != SecurityScanReceiptPurpose {
			return errors.New("lease-bound scan requires scan-purpose receipt")
		}
		if !validateCIName(policy.LeaseID) || !utf8.ValidString(policy.LeaseID) || !validateCIName(policy.WorkerID) || !utf8.ValidString(policy.WorkerID) || manifest.LeaseID != policy.LeaseID || receipt.Record.WorkerID != policy.WorkerID {
			return errors.New("security scan lease or worker mismatch")
		}
	}
	// Require canonical encoding to exclude duplicate fields, unknown fields,
	// alternate representations and conflicting interpretations by consumers.
	canonical, err := json.Marshal(manifest)
	if err != nil || string(canonical) != string(manifestBytes) {
		return errors.New("noncanonical security scan manifest")
	}
	reportHash := sha256.Sum256(report)
	if manifest.ReportSHA256 != hex.EncodeToString(reportHash[:]) {
		return errors.New("security scan report digest mismatch")
	}
	return nil
}

// SecurityScanCacheKey scopes content identity to a tenant and exact scan
// inputs. It is not authorization to reuse a result or a signed attempt.
func SecurityScanCacheKey(p SecurityScanInputs) (string, error) {
	if !utf8.ValidString(p.TenantID) || !utf8.ValidString(p.Repository) || !utf8.ValidString(p.Scanner) {
		return "", errors.New("noncanonical security scan cache identity")
	}
	if !validateCIName(p.TenantID) || !validateCIName(p.Repository) || !validateCIName(p.Scanner) || (!validHexDigest(p.HeadSHA, 40) && !validHexDigest(p.HeadSHA, 64)) || !validHexDigest(p.TreeSHA, len(p.HeadSHA)) {
		return "", errors.New("invalid cache scope or source identity")
	}
	for _, d := range []string{p.ExecutableSHA256, p.DatabaseSHA256, p.PolicySHA256, p.ConfigSHA256, p.InputSHA256} {
		if !validHexDigest(d, 64) {
			return "", errors.New("invalid cache input digest")
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(append([]byte("dev-plane/security-scan-cache/v1\x00"), raw...))
	return hex.EncodeToString(digest[:]), nil
}

// VerifyTenantSecurityScanEvidence additionally requires a trusted tenant
// scope. Never use a legacy unscoped receipt for cross-tenant cache reuse.
func VerifyTenantSecurityScanEvidence(receipt RemoteCIReceipt, manifestBytes, report []byte, policy SecurityScanPolicy, now time.Time) error {
	if _, err := SecurityScanCacheKey(policy.Inputs); err != nil {
		return err
	}
	return VerifySecurityScanEvidence(receipt, manifestBytes, report, policy, now)
}
