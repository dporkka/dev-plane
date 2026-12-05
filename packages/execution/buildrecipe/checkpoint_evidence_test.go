package buildrecipe

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/execution"
)

func TestCheckpointEvidenceRejectsDrift(t *testing.T) {
	r := sample()
	rid, _ := r.Digest()
	input := []byte("resolved dependencies")
	output := []byte("built artifact")
	c := Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: fmt.Sprintf("%x", sha256.Sum256(input)), OutputDigest: fmt.Sprintf("%x", sha256.Sum256(output))}
	a := execution.Activation{RunID: "run-1", ID: "act-1", Epoch: 1}
	i, err := NewCheckpointIntent(r, c.Phase, c.Package, c.InputDigest, a, 7)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := execution.NewEffectReceipt(i, "local", "artifact-1", output)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCheckpointEvidence(r, c, a, i, receipt, output); err != nil {
		t.Fatal(err)
	}
	next, _ := a.AdvanceEpoch()
	cases := []struct {
		name     string
		recipe   Recipe
		cp       Checkpoint
		current  execution.Activation
		intent   execution.EffectIntent
		receipt  execution.EffectReceipt
		artifact []byte
	}{
		{"stale writer", r, c, next, i, receipt, output},
		{"changed artifact", r, c, a, i, receipt, []byte("tampered")},
	}
	bad := c
	bad.InputDigest = strings.Repeat("e", 64)
	cases = append(cases, struct {
		name     string
		recipe   Recipe
		cp       Checkpoint
		current  execution.Activation
		intent   execution.EffectIntent
		receipt  execution.EffectReceipt
		artifact []byte
	}{"changed input", r, bad, a, i, receipt, output})
	bad = c
	bad.Package = "unknown"
	cases = append(cases, struct {
		name     string
		recipe   Recipe
		cp       Checkpoint
		current  execution.Activation
		intent   execution.EffectIntent
		receipt  execution.EffectReceipt
		artifact []byte
	}{"unknown package", r, bad, a, i, receipt, output})
	badReceipt := receipt
	badReceipt.OutputDigest = strings.Repeat("e", 64)
	cases = append(cases, struct {
		name     string
		recipe   Recipe
		cp       Checkpoint
		current  execution.Activation
		intent   execution.EffectIntent
		receipt  execution.EffectReceipt
		artifact []byte
	}{"unbound receipt output", r, c, a, i, badReceipt, output})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if VerifyCheckpointEvidence(tc.recipe, tc.cp, tc.current, tc.intent, tc.receipt, tc.artifact) == nil {
				t.Fatal("accepted mismatched evidence")
			}
		})
	}
	if _, err := NewCheckpointIntent(r, "publish", "app", c.InputDigest, a, 7); err == nil {
		t.Fatal("publication must be separately authorized")
	}
	retry, err := NewCheckpointIntent(r, c.Phase, c.Package, c.InputDigest, next, 7)
	if err != nil || retry.ID != i.ID {
		t.Fatalf("logical operation identity not replay stable: %v", err)
	}
}
