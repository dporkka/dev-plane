// Rust resource verification reuses the existing signed CI receipt protocol.
package verifier

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"

	rp "github.com/ai-dev-control-plane/repoprotocol"
	v "github.com/ai-dev-control-plane/verification"
)

const RustResourceArtifactName = "rust-resource-evidence.json"
const maxBundleBytes = 1 << 20

type RustResourceBundle struct {
	Artifact v.Artifact            `json:"artifact"`
	Receipt  v.RustResourceReceipt `json:"receipt"`
}

// Verify requires trusted controller-supplied head, tree, environment and
// current-attempt policy. The controller must establish the head/tree mapping
// independently and sign only independently collected artifacts.
func VerifyRustResourceReceipt(head, tree string, contract v.Contract, env v.RustBuildEnvironment, raw []byte, signed rp.RemoteCIReceipt, policy rp.RemoteCIPolicy) error {
	if err := signed.Verify(head, policy); err != nil {
		return fmt.Errorf("CI receipt: %w", err)
	}
	if len(raw) == 0 || len(raw) > maxBundleBytes {
		return fmt.Errorf("invalid resource bundle size")
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	found := false
	for _, a := range signed.Record.Artifacts {
		if a.Name != RustResourceArtifactName {
			continue
		}
		if a.SizeBytes != int64(len(raw)) || a.SHA256 != digest {
			return fmt.Errorf("signed artifact mismatch")
		}
		found = true
	}
	if !found {
		return fmt.Errorf("signed resource artifact missing")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var b RustResourceBundle
	if err := dec.Decode(&b); err != nil {
		return fmt.Errorf("resource bundle: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("resource bundle trailing data")
	}
	expected, err := contract.Digest()
	if err != nil {
		return fmt.Errorf("trusted verification contract: %w", err)
	}
	if b.Artifact.Evidence.ContractHash != expected {
		return fmt.Errorf("resource artifact does not match trusted verification contract")
	}
	e := b.Artifact.Evidence
	if e.RunnerIdentity != signed.Record.WorkerID || e.StartedAt.Before(signed.Record.StartedAt) || e.CompletedAt.After(signed.Record.FinishedAt) {
		return fmt.Errorf("resource artifact worker or execution interval mismatch")
	}
	ok, reason, err := b.Artifact.FreshForRust(tree, env, b.Receipt)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("resource artifact rejected: %s", reason)
	}
	return nil
}
