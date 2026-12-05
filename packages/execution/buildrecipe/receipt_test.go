package buildrecipe

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/execution"
)

func TestAuthenticatedCheckpointBindsCurrentEpochAndArtifact(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("synthetic output")
	sum := sha256.Sum256(payload)
	d := strings.Repeat("a", 64)
	recipe := sample()
	rid, err := recipe.Digest()
	if err != nil {
		t.Fatal(err)
	}
	c := Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: d, OutputDigest: hex.EncodeToString(sum[:])}
	current := execution.Activation{RunID: "run", ID: "activation", Epoch: 3}
	intent, err := NewCheckpointIntent(recipe, c.Phase, c.Package, c.InputDigest, current, 7)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := execution.NewEffectReceipt(intent, "builder", "custody-object-1", payload)
	if err != nil {
		t.Fatal(err)
	}
	receipt := CheckpointReceipt{Checkpoint: c, Intent: intent, Effect: effect, ArtifactBytes: int64(len(payload))}
	message, err := receipt.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(priv, message)
	verify := func(r CheckpointReceipt, a execution.Activation, key ed25519.PublicKey, data []byte, sig []byte) error {
		return VerifyCheckpointReceipt(recipe, r, intent, a, key, sig, bytes.NewReader(data))
	}
	if err := verify(receipt, current, pub, payload, signature); err != nil {
		t.Fatal(err)
	}
	otherRecipe := recipe
	otherRecipe.Source = strings.Repeat("b", 64)
	if err := VerifyCheckpointReceipt(otherRecipe, receipt, intent, current, pub, signature, bytes.NewReader(payload)); err == nil {
		t.Fatal("unrelated recipe accepted")
	}
	advanced, _ := current.AdvanceEpoch()
	if err := verify(receipt, advanced, pub, payload, signature); !errors.Is(err, execution.ErrStaleEpoch) {
		t.Fatalf("stale epoch: %v", err)
	}
	if err := verify(receipt, current, pub, []byte("tampered"), signature); err == nil {
		t.Fatal("tampered artifact accepted")
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if err := verify(receipt, current, other, payload, signature); err == nil {
		t.Fatal("wrong key accepted")
	}
	changed := receipt
	changed.Effect.Reference = "other"
	if err := verify(changed, current, pub, payload, signature); err == nil {
		t.Fatal("changed custody accepted")
	}
	changed = receipt
	changed.Checkpoint.InputDigest = strings.Repeat("b", 64)
	if err := verify(changed, current, pub, payload, signature); err == nil {
		t.Fatal("changed inputs accepted")
	}
	changed = receipt
	changed.Intent.Epoch++
	if err := verify(changed, current, pub, payload, signature); err == nil {
		t.Fatal("modified intent accepted")
	}
}
