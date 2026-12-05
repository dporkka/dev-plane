package buildrecipe

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"

	"github.com/ai-dev-control-plane/execution"
)

// CheckpointReceipt is signed by an independently trusted receipt issuer.
// The caller must resolve the custody reference in its trusted artifact store.
type CheckpointReceipt struct {
	Checkpoint    Checkpoint              `json:"checkpoint"`
	Intent        execution.EffectIntent  `json:"intent"`
	Effect        execution.EffectReceipt `json:"effect"`
	ArtifactBytes int64                   `json:"artifact_bytes"`
}

func (r CheckpointReceipt) SigningBytes() ([]byte, error) {
	if r.ArtifactBytes < 0 || r.ArtifactBytes == math.MaxInt64 {
		return nil, fmt.Errorf("invalid artifact size")
	}
	if err := r.Intent.Validate(); err != nil {
		return nil, err
	}
	if err := r.Effect.Validate(); err != nil {
		return nil, err
	}
	if r.Effect.Reference == "" || r.Effect.EffectID != r.Intent.ID {
		return nil, fmt.Errorf("invalid receipt reference or effect identity")
	}
	if _, err := r.Checkpoint.Digest(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return append([]byte("dev-plane/checkpoint-receipt/v1\x00"), raw...), nil
}

// VerifyCheckpointReceipt checks signature, exact previously admitted intent,
// current epoch and artifact bytes from the trusted custody resolver. It is a
// pure verification step: callers must atomically fence the durable commit
// against the authoritative epoch and resolve the signed custody reference.
// It neither issues credentials nor authorizes publication or execution.
func VerifyCheckpointReceipt(recipe Recipe, r CheckpointReceipt, expected execution.EffectIntent, current execution.Activation, key ed25519.PublicKey, signature []byte, artifact io.Reader) error {
	if err := verifyCheckpointSignature(recipe, r, expected, current, key, signature); err != nil {
		return err
	}
	return verifyCheckpointArtifact(r, artifact)
}

func verifyCheckpointSignature(recipe Recipe, r CheckpointReceipt, expected execution.EffectIntent, current execution.Activation, key ed25519.PublicKey, signature []byte) error {
	if err := expected.AuthorizeAgainst(current); err != nil {
		return err
	}
	if r.Intent != expected {
		return fmt.Errorf("receipt differs from admitted intent")
	}
	rid, err := recipe.Digest()
	if err != nil || rid != r.Checkpoint.RecipeDigest {
		return fmt.Errorf("recipe digest mismatch")
	}
	derived, err := NewCheckpointIntent(recipe, r.Checkpoint.Phase, r.Checkpoint.Package, r.Checkpoint.InputDigest, current, expected.Ordinal)
	if err != nil || derived != expected {
		return fmt.Errorf("checkpoint intent mismatch")
	}
	msg, err := r.SigningBytes()
	if err != nil {
		return err
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, msg, signature) {
		return fmt.Errorf("invalid checkpoint signature")
	}
	return nil
}

func verifyCheckpointArtifact(r CheckpointReceipt, artifact io.Reader) error {
	if artifact == nil {
		return fmt.Errorf("artifact reader required")
	}
	raw := sha256.New()
	effect := sha256.New()
	effect.Write([]byte("dev-plane/effect-output/v1\x00"))
	n, err := io.Copy(io.MultiWriter(raw, effect), io.LimitReader(artifact, r.ArtifactBytes+1))
	if err != nil {
		return err
	}
	if n != r.ArtifactBytes || hex.EncodeToString(raw.Sum(nil)) != r.Checkpoint.OutputDigest || hex.EncodeToString(effect.Sum(nil)) != r.Effect.OutputDigest {
		return fmt.Errorf("artifact custody digest or size mismatch")
	}
	return nil
}
