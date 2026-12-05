//go:build linux

package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
	"github.com/ai-dev-control-plane/securityscan"
)

// VerifyOPAAllowEvidence consumes an existing signed tenant/lease-scoped scan
// receipt. The independently trusted expected policy must pin the strict OPA
// catalog and executable, the Rego file (ConfigSHA256), the exact two-file
// execution snapshot (InputSHA256), and the empty database digest. The caller
// supplies trusted release policy and time, not fields inferred from evidence.
// A verified allow is evidence only, not live lease ownership or authorization
// for any mutation. This function neither signs nor publishes evidence.
func VerifyOPAAllowEvidence(receipt repoprotocol.RemoteCIReceipt, manifest, report, rego, input []byte, expected repoprotocol.SecurityScanPolicy, now time.Time) error {
	if expected.Inputs.Scanner != "opa" || expected.CI.Purpose != repoprotocol.SecurityScanReceiptPurpose || expected.LeaseID == "" || expected.WorkerID == "" {
		return errors.New("OPA evidence requires tenant and lease scoped scan policy")
	}
	if len(rego) == 0 || len(rego) > 1<<20 || len(input) == 0 || len(input) > 1<<20 || len(report) == 0 || len(report) > 65536 {
		return errors.New("invalid OPA evidence bounds")
	}
	config := sha256.Sum256(rego)
	empty := sha256.Sum256(nil)
	if expected.Inputs.ConfigSHA256 != hex.EncodeToString(config[:]) || expected.Inputs.DatabaseSHA256 != hex.EncodeToString(empty[:]) {
		return errors.New("OPA evidence config or database mismatch")
	}
	snapshot, err := securityscan.SnapshotSHA256([]securityscan.SnapshotFile{{Path: "policy.rego", Data: rego}, {Path: "input.json", Data: input}})
	if err != nil {
		return err
	}
	if snapshot != expected.Inputs.InputSHA256 {
		return errors.New("OPA evidence snapshot mismatch")
	}
	if err = repoprotocol.VerifyTenantSecurityScanEvidence(receipt, manifest, report, expected, now); err != nil {
		return err
	}
	allow, err := securityscan.ParseOPAPolicyDecision(report)
	if err != nil {
		return err
	}
	if !allow {
		return errors.New("OPA evidence does not contain an allow decision")
	}
	return nil
}
