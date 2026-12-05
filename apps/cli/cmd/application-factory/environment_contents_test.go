package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentContentsCLI(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"version":1,"name":"demo","backend":"go","ui":"none","database":"postgres","deployment":"local"}`
	files := []string{"source fixture", strings.Repeat("toolchain fixture", 16384), "dependencies fixture", "policy fixture"}
	paths := make([]string, len(files))
	for i, v := range files {
		paths[i] = filepath.Join(dir, string(rune('a'+i)))
		if err := os.WriteFile(paths[i], []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	recipe := `{"version":1,"name":"demo","source_sha256":"` + digest([]byte(files[0])) + `","toolchain_sha256":"` + digest([]byte(files[1])) + `","dependencies_sha256":"` + digest([]byte(files[2])) + `","policy_sha256":"` + digest([]byte(files[3])) + `","target":"linux-amd64-musl","style":"go","packages":[{"name":"app","requires":[]}]}`
	rp := filepath.Join(dir, "recipe.json")
	if err := os.WriteFile(rp, []byte(recipe), 0600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"verify-environment-contents", rp, digest([]byte(recipe))}, paths...)
	var out bytes.Buffer
	if err := run(args, strings.NewReader(manifest), &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Mode       string `json:"mode"`
		Verified   bool   `json:"content_digests_verified"`
		Authorized bool   `json:"execution_authorized"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Authorized || result.Mode != "advisory-content-verified" {
		t.Fatalf("%+v", result)
	}
	for i, path := range paths {
		if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := run(args, strings.NewReader(manifest), &out); err == nil || out.Len() != 0 {
			t.Fatalf("tampered content %d accepted", i)
		}
		if err := os.WriteFile(path, []byte(files[i]), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
