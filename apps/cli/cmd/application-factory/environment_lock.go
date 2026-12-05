package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

// EnvironmentLock is an advisory content binding for a supported local
// scaffold, not evidence of a resolved or installed dependency environment.
type EnvironmentLock struct {
	Version             int        `json:"version"`
	Mode                string     `json:"mode"`
	Name                string     `json:"name"`
	PlanSHA256          string     `json:"plan_sha256"`
	ScaffoldTreeSHA256  string     `json:"scaffold_tree_sha256"`
	RecipeSHA256        string     `json:"recipe_sha256"`
	RecipeFileSHA256    string     `json:"recipe_file_sha256"`
	SourceSHA256        string     `json:"source_sha256"`
	ToolchainSHA256     string     `json:"toolchain_sha256"`
	DependenciesSHA256  string     `json:"dependencies_sha256"`
	PolicySHA256        string     `json:"policy_sha256"`
	Target              string     `json:"target"`
	Providers           []provider `json:"providers"`
	ExecutionAuthorized bool       `json:"execution_authorized"`
}

func lockEnvironment(manifest, recipe io.Reader, pin string) (EnvironmentLock, error) {
	var result EnvironmentLock
	raw, err := io.ReadAll(io.LimitReader(recipe, maxManifestBytes+1))
	if err != nil {
		return result, err
	}
	if len(raw) > maxManifestBytes || !sourceSHA256.MatchString(pin) || digest(raw) != pin {
		return result, fmt.Errorf("recipe size or pinned digest mismatch")
	}
	r, err := buildrecipe.Decode(bytes.NewReader(raw))
	if err != nil {
		return result, err
	}
	p, err := plan(manifest)
	if err != nil {
		return result, err
	}
	if r.Name != p.Name {
		return result, fmt.Errorf("recipe application mismatch")
	}
	for _, step := range p.Steps {
		if step.ID == "backend" && step.Provider != r.Style {
			return result, fmt.Errorf("recipe backend mismatch")
		}
	}
	receipt, _, err := renderPlan(p)
	if err != nil {
		return result, err
	}
	id, err := r.Digest()
	if err != nil {
		return result, err
	}
	return EnvironmentLock{Version: 1, Mode: "advisory-only", Name: p.Name, PlanSHA256: receipt.PlanSHA256, ScaffoldTreeSHA256: receipt.TreeSHA256, RecipeSHA256: id, RecipeFileSHA256: pin, SourceSHA256: r.Source, ToolchainSHA256: r.Toolchain, DependenciesSHA256: r.Dependencies, PolicySHA256: r.Policy, Target: r.Target, Providers: receipt.Providers}, nil
}

// writeEnvironmentLock defines the exact advisory lock serialization used by
// both generation and verification. It does not sign or authorize anything.
func writeEnvironmentLock(out io.Writer, lock EnvironmentLock) error {
	return json.NewEncoder(out).Encode(lock)
}

// verifyEnvironmentLock recomputes the lock from the caller's pinned recipe
// and manifest. Exact byte comparison rejects extra, duplicate, or reordered
// fields as well as drift. It proves consistency, not artifact custody.
func verifyEnvironmentLock(manifest, recipe, candidate io.Reader, pin string) error {
	expected, err := lockEnvironment(manifest, recipe, pin)
	if err != nil {
		return err
	}
	var canonical bytes.Buffer
	if err := writeEnvironmentLock(&canonical, expected); err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(candidate, int64(canonical.Len())+1))
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, canonical.Bytes()) {
		return fmt.Errorf("environment lock differs from canonical manifest and pinned recipe")
	}
	return nil
}
