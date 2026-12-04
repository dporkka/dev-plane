package repoprotocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const SecurityScanManifestName = "security-scan-manifest.json"

// SecurityScanInputs must come from trusted release policy and host admission,
// not from an agent-supplied manifest. Use an explicit digest of an empty
// database/config when not applicable; absent digests never qualify.
type SecurityScanInputs struct {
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
	Inputs       SecurityScanInputs `json:"inputs"`
	ReportSHA256 string             `json:"report_sha256"`
}

type SecurityScanPolicy struct {
	CI     RemoteCIPolicy
	Inputs SecurityScanInputs
	MaxAge time.Duration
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
