package buildrecipe

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"

	"github.com/ai-dev-control-plane/execution"
)

// ReceiptIssuerPolicy is supplied by the trusted admission authority, never
// decoded from a receipt or a request. Revocation/expiry must be resolved by
// that authority before this verification and again at the durable commit.
type ReceiptIssuerPolicy struct {
	Provider         string
	Key              ed25519.PublicKey
	MaxArtifactBytes int64
}

// CheckpointCustody resolves an opaque reference in the admitted run/provider
// namespace. Implementations must enforce tenancy, immutable objects, bounded
// I/O and context cancellation; never interpret references as host paths/URLs.
type CheckpointCustody interface {
	OpenCheckpointArtifact(ctx context.Context, runID, provider, reference string) (io.ReadCloser, error)
}

// VerifyCheckpointFromCustody authenticates metadata before touching custody.
// This is an internal verification boundary, not a transaction or permission
// to publish. Production authority must recheck policy and epoch atomically.
func VerifyCheckpointFromCustody(ctx context.Context, recipe Recipe, r CheckpointReceipt, expected execution.EffectIntent, current execution.Activation, policy ReceiptIssuerPolicy, signature []byte, store CheckpointCustody) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if policy.Provider == "" || r.Effect.Provider != policy.Provider || policy.MaxArtifactBytes <= 0 || r.ArtifactBytes < 0 || r.ArtifactBytes > policy.MaxArtifactBytes || store == nil {
		return fmt.Errorf("checkpoint custody policy mismatch")
	}
	if err := verifyCheckpointSignature(recipe, r, expected, current, policy.Key, signature); err != nil {
		return err
	}
	artifact, err := store.OpenCheckpointArtifact(ctx, current.RunID, r.Effect.Provider, r.Effect.Reference)
	if err != nil {
		return err
	}
	if artifact == nil {
		return fmt.Errorf("custody returned no artifact")
	}
	return errors.Join(verifyCheckpointArtifact(r, artifact), artifact.Close(), ctx.Err())
}
