package buildrecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/ai-dev-control-plane/execution"
)

// NewCheckpointIntent binds the recipe, package, phase and input digest to
// the existing execution operation ID. The returned grant is a request, not
// authority: callers must separately admit it through PhaseAuthority.
func NewCheckpointIntent(r Recipe, phase, pkg, inputDigest string, a execution.Activation, ordinal uint32) (execution.EffectIntent, error) {
	rid, err := r.Digest()
	if err != nil {
		return execution.EffectIntent{}, err
	}
	switch phase {
	case "fetch", "prepare", "build", "test", "package", "verify":
	default:
		return execution.EffectIntent{}, fmt.Errorf("unsupported checkpoint phase")
	}
	if !digest.MatchString(inputDigest) {
		return execution.EffectIntent{}, fmt.Errorf("invalid input digest")
	}
	found := false
	for _, p := range r.Packages {
		if p.Name == pkg {
			found = true
			break
		}
	}
	if !found {
		return execution.EffectIntent{}, fmt.Errorf("unknown recipe package")
	}
	// Fixed struct field ordering; no ambiguous concatenated identities.
	payload, err := json.Marshal(struct {
		Recipe  string `json:"recipe_sha256"`
		Phase   string `json:"phase"`
		Package string `json:"package"`
		Input   string `json:"input_sha256"`
	}{rid, phase, pkg, inputDigest})
	if err != nil {
		return execution.EffectIntent{}, err
	}
	grant := execution.Grant{Operation: phase, Resource: "build-recipe:" + rid + ":" + pkg, Revision: r.Source}
	return execution.NewEffectIntent(a, ordinal, grant, payload)
}

// VerifyCheckpointEvidence checks content binding and the supplied current
// activation. The caller must already have authenticated the receipt, loaded
// the committed intent/current epoch from the existing authority, verified
// dependency inputs and bounded artifact bytes. This function does not perform
// atomic storage fencing, authorize execution, or verify provider identity.
// A receipt intentionally survives ownership changes; a stale intent cannot
// authorize a new write. Never use this as a standalone publication gate.
func VerifyCheckpointEvidence(r Recipe, c Checkpoint, current execution.Activation, intent execution.EffectIntent, receipt execution.EffectReceipt, artifact []byte) error {
	if _, err := c.Digest(); err != nil {
		return err
	}
	rid, err := r.Digest()
	if err != nil {
		return err
	}
	if rid != c.RecipeDigest {
		return fmt.Errorf("recipe digest mismatch")
	}
	if err := intent.AuthorizeAgainst(current); err != nil {
		return err
	}
	expected, err := NewCheckpointIntent(r, c.Phase, c.Package, c.InputDigest, current, intent.Ordinal)
	if err != nil {
		return err
	}
	if _, err := execution.MergeIntent(expected, intent); err != nil {
		return err
	}
	sum := sha256.Sum256(artifact)
	if hex.EncodeToString(sum[:]) != c.OutputDigest {
		return fmt.Errorf("artifact digest mismatch")
	}
	expectedReceipt, err := execution.NewEffectReceipt(intent, receipt.Provider, receipt.Reference, artifact)
	if err != nil {
		return err
	}
	if _, err := execution.MergeReceipt(expectedReceipt, receipt); err != nil {
		return err
	}
	return nil
}
