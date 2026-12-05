package buildrecipe

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/execution"
)

type testCustody struct {
	data   []byte
	calls  int
	ref    string
	closed bool
}
type closeProbe struct {
	io.Reader
	closed *bool
}

func (p closeProbe) Close() error { *p.closed = true; return nil }
func (s *testCustody) OpenCheckpointArtifact(_ context.Context, runID, provider, ref string) (io.ReadCloser, error) {
	s.calls++
	if runID != "run" || provider != "builder" || ref != s.ref {
		return nil, fmt.Errorf("unknown custody object")
	}
	return closeProbe{bytes.NewReader(s.data), &s.closed}, nil
}

func TestTrustedCheckpointCustody(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture")
	h := sha256.Sum256(data)
	recipe := sample()
	rid, _ := recipe.Digest()
	a := execution.Activation{RunID: "run", ID: "act", Epoch: 2}
	c := Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: strings.Repeat("a", 64), OutputDigest: hex.EncodeToString(h[:])}
	intent, err := NewCheckpointIntent(recipe, c.Phase, c.Package, c.InputDigest, a, 1)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := execution.NewEffectReceipt(intent, "builder", "object-1", data)
	if err != nil {
		t.Fatal(err)
	}
	r := CheckpointReceipt{Checkpoint: c, Intent: intent, Effect: effect, ArtifactBytes: int64(len(data))}
	msg, err := r.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	store := &testCustody{data: data, ref: "object-1"}
	policy := ReceiptIssuerPolicy{Provider: "builder", Key: pub, MaxArtifactBytes: 1024}
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, a, policy, sig, store); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 || !store.closed {
		t.Fatal("custody not resolved and closed")
	}
	store.calls = 0
	bad := policy
	bad.Provider = "other"
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, a, bad, sig, store); err == nil || store.calls != 0 {
		t.Fatal("wrong provider resolved")
	}
	bad = policy
	bad.MaxArtifactBytes = 1
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, a, bad, sig, store); err == nil || store.calls != 0 {
		t.Fatal("size cap not enforced")
	}
	bad = policy
	bad.Key = make([]byte, ed25519.PublicKeySize)
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, a, bad, sig, store); err == nil || store.calls != 0 {
		t.Fatal("invalid key touched custody")
	}
	stale, _ := a.AdvanceEpoch()
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, stale, policy, sig, store); err == nil || store.calls != 0 {
		t.Fatal("stale epoch touched custody")
	}
	store.data = []byte("changed")
	if err := VerifyCheckpointFromCustody(context.Background(), recipe, r, intent, a, policy, sig, store); err == nil {
		t.Fatal("tampered custody accepted")
	}
}
