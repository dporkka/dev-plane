package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRecipeContractAcrossCLIProcesses(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	tmp := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	build := func(module, cmd, name string) string {
		t.Helper()
		path := filepath.Join(tmp, name+suffix)
		c := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", path, cmd)
		c.Dir = filepath.Join(root, module)
		c.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK="+filepath.Join(root, "go.work"))
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v: %s", name, err, out)
		}
		return path
	}
	standalone := build("packages/execution", "./cmd/build-recipe", "recipe")
	factory := build("apps/cli", "./cmd/application-factory", "factory")
	runCmd := func(bin, input string, args ...string) ([]byte, error) {
		t.Helper()
		c := exec.CommandContext(ctx, bin, args...)
		c.Stdin = strings.NewReader(input)
		var stderr bytes.Buffer
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			t.Logf("command rejected: %s", stderr.String())
		}
		return out, err
	}
	recipe, err := os.ReadFile(filepath.Join(root, "docs/examples/build-recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":1,"name":"example","backend":"go","ui":"none","database":"postgres","deployment":"local"}`
	a, err := runCmd(standalone, string(recipe))
	if err != nil {
		t.Fatal(err)
	}
	b, err := runCmd(factory, string(recipe), "plan-build")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("CLI plan output diverged")
	}
	var plan struct {
		Digest     string `json:"recipe_sha256"`
		Target     string `json:"target"`
		Authorized bool   `json:"execution_authorized"`
	}
	if err = json.Unmarshal(a, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Authorized || len(plan.Digest) != 64 {
		t.Fatalf("unsafe or invalid plan: %s", a)
	}
	recipePath := filepath.Join(tmp, "recipe.json")
	if err = os.WriteFile(recipePath, recipe, 0600); err != nil {
		t.Fatal(err)
	}
	pin := digest(recipe)
	raw, err := runCmd(factory, manifest, "lock-environment", recipePath, pin)
	if err != nil {
		t.Fatal(err)
	}
	var lock EnvironmentLock
	if err = json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	if lock.ExecutionAuthorized || lock.RecipeSHA256 != plan.Digest || lock.Target != plan.Target || lock.RecipeFileSHA256 != pin {
		t.Fatal("lock and plan diverged")
	}
	lockPath := filepath.Join(tmp, "lock.json")
	if err = os.WriteFile(lockPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCmd(factory, manifest, "verify-environment-lock", recipePath, pin, lockPath); err != nil || len(out) != 0 {
		t.Fatalf("valid lock rejected or unexpected output: %v %s", err, out)
	}
	for _, tc := range []struct{ name, manifest, pin string }{
		{"wrong pin", manifest, strings.Repeat("b", 64)},
		{"changed manifest", strings.Replace(manifest, `"none"`, `"syntyr"`, 1), pin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if out, err := runCmd(factory, tc.manifest, "verify-environment-lock", recipePath, tc.pin, lockPath); err == nil || len(out) != 0 {
				t.Fatalf("drift accepted: %v %s", err, out)
			}
		})
	}
	for _, bad := range [][]byte{
		bytes.Replace(raw, []byte(`"execution_authorized":false`), []byte(`"execution_authorized":true`), 1),
		bytes.Replace(raw, []byte(pin), []byte(strings.Repeat("b", 64)), 1),
		append(append([]byte(nil), raw...), []byte("{}")...),
		bytes.Replace(raw, []byte(`"version":"1.0.0"`), []byte(`"version":"9.0.0"`), 1),
		bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1),
	} {
		if bytes.Equal(raw, bad) {
			t.Fatal("bad fixture unchanged")
		}
		if err = os.WriteFile(lockPath, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := runCmd(factory, manifest, "verify-environment-lock", recipePath, pin, lockPath); err == nil || len(out) != 0 {
			t.Fatalf("tampered lock accepted: %v %s", err, out)
		}
	}
	// The #408 content verification is a separate evidence stage. Use real
	// fixture bytes, not the illustrative placeholder pins in the example.
	var evidenceRecipe map[string]any
	if err = json.Unmarshal(recipe, &evidenceRecipe); err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, name := range []string{"source", "toolchain", "dependencies", "policy"} {
		payload := []byte("synthetic " + name + " evidence")
		path := filepath.Join(tmp, name+".bin")
		if err = os.WriteFile(path, payload, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		evidenceRecipe[name+"_sha256"] = digest(payload)
	}
	contentRecipe, err := json.Marshal(evidenceRecipe)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(recipePath, contentRecipe, 0600); err != nil {
		t.Fatal(err)
	}
	contentPin := digest(contentRecipe)
	args := append([]string{"verify-environment-contents", recipePath, contentPin}, paths...)
	verified, err := runCmd(factory, manifest, args...)
	if err != nil {
		t.Fatal(err)
	}
	var content struct {
		EnvironmentLock
		ContentDigestsVerified bool `json:"content_digests_verified"`
	}
	if err = json.Unmarshal(verified, &content); err != nil {
		t.Fatal(err)
	}
	if !content.ContentDigestsVerified || content.ExecutionAuthorized || content.Mode != "advisory-content-verified" || content.RecipeFileSHA256 != contentPin {
		t.Fatalf("invalid content evidence: %s", verified)
	}
	expected, err := runCmd(factory, manifest, "lock-environment", recipePath, contentPin)
	if err != nil {
		t.Fatal(err)
	}
	var contentLock EnvironmentLock
	if err = json.Unmarshal(expected, &contentLock); err != nil {
		t.Fatal(err)
	}
	if contentLock.RecipeSHA256 != content.RecipeSHA256 || contentLock.ScaffoldTreeSHA256 != content.ScaffoldTreeSHA256 {
		t.Fatal("content and advisory lock diverged")
	}
	if err = os.WriteFile(lockPath, verified, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCmd(factory, manifest, "verify-environment-lock", recipePath, contentPin, lockPath); err == nil || len(out) != 0 {
		t.Fatal("content report silently accepted as canonical advisory lock")
	}
	if err = os.WriteFile(paths[2], []byte("tampered dependency evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCmd(factory, manifest, args...); err == nil || len(out) != 0 {
		t.Fatal("tampered content verified")
	}
	for _, bin := range []string{standalone, factory} {
		args := []string{}
		if bin == factory {
			args = []string{"plan-build"}
		}
		if out, err := runCmd(bin, string(recipe)+" {}", args...); err == nil || len(out) != 0 {
			t.Fatal("invalid recipe emitted output")
		}
	}
}
