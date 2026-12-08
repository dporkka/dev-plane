package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentLockCLI(t *testing.T) {
	manifest := `{"version":1,"name":"demo","backend":"go","ui":"none","database":"postgres","deployment":"local"}`
	pin := strings.Repeat("a", 64)
	recipe := `{"version":1,"name":"demo","source_sha256":"` + pin + `","toolchain_sha256":"` + pin + `","dependencies_sha256":"` + pin + `","policy_sha256":"` + pin + `","target":"linux-amd64-musl","style":"go","packages":[{"name":"app","requires":[]}]}`
	path := filepath.Join(t.TempDir(), "recipe.json")
	if err := os.WriteFile(path, []byte(recipe), 0600); err != nil {
		t.Fatal(err)
	}
	var a, b bytes.Buffer
	args := []string{"lock-environment", path, digest([]byte(recipe))}
	if err := run(args, strings.NewReader(manifest), &a); err != nil {
		t.Fatal(err)
	}
	if err := run(args, strings.NewReader(manifest), &b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("non-deterministic lock")
	}
	var got struct {
		PlanSHA256       string     `json:"plan_sha256"`
		RecipeSHA256     string     `json:"recipe_sha256"`
		RecipeFileSHA256 string     `json:"recipe_file_sha256"`
		Providers        []provider `json:"providers"`
		Authorized       bool       `json:"execution_authorized"`
	}
	if err := json.Unmarshal(a.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Providers) == 0 || len(got.PlanSHA256) != 64 || len(got.RecipeSHA256) != 64 || got.RecipeFileSHA256 != args[2] || got.Authorized {
		t.Fatalf("bad lock: %s", a.String())
	}
	for _, tc := range []struct{ name, manifest, pin string }{
		{"wrong recipe pin", manifest, strings.Repeat("b", 64)},
		{"wrong application", strings.Replace(manifest, "demo", "other", 1), args[2]},
		{"unsupported provider", strings.Replace(manifest, `"go"`, `"rust"`, 1), args[2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run([]string{"lock-environment", path, tc.pin}, strings.NewReader(tc.manifest), &out); err == nil || out.Len() != 0 {
				t.Fatalf("error=%v output=%s", err, out.String())
			}
		})
	}
}
