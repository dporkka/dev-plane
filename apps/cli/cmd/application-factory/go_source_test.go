package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func goSourceFixture(t *testing.T) (sourcePolicy, fixtureAPI) {
	t.Helper()
	p, a, _ := fixturePolicy()
	p.Provider = "go-saas"
	p.License = "Apache-2.0"
	p.Files = nil
	a["repos/example/private"].(map[string]any)["license"] = map[string]any{"spdx_id": "Apache-2.0"}
	license, err := os.ReadFile("testdata/apache-2.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	entries := []any{
		map[string]any{"path": "kit", "mode": "040000", "type": "tree", "sha": strings.Repeat("d", 40)},
		map[string]any{"path": "kit/scaffold", "mode": "040000", "type": "tree", "sha": strings.Repeat("e", 40)},
	}
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"LICENSE", license}, {"NOTICE", []byte("Synthetic fixture notice\n")}, {"kit/scaffold/example.go", []byte("package scaffold\n")},
	} {
		oid := fmt.Sprintf("%x", sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(f.data))), f.data...)))
		p.Files = append(p.Files, sourcePin{Path: f.name, Blob: oid, SHA256: digest(f.data)})
		entries = append(entries, map[string]any{"path": f.name, "mode": "100644", "type": "blob", "sha": oid, "size": len(f.data)})
		a["repos/example/private/git/blobs/"+oid] = map[string]any{"sha": oid, "encoding": "base64", "content": base64.StdEncoding.EncodeToString(f.data), "size": len(f.data)}
	}
	a["repos/example/private/git/trees/"+p.Tree+"?recursive=1"] = map[string]any{"sha": p.Tree, "truncated": false, "tree": entries}
	return p, a
}

func TestGoSourceAcquisition(t *testing.T) {
	p, a := goSourceFixture(t)
	dir, err := resolvePrivateSource(context.Background(), p, a, privateParent(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		data, err := os.ReadFile(filepath.Join(dir, f.Path))
		if err != nil || digest(data) != f.SHA256 {
			t.Fatal("wrong acquired bytes", f.Path, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "source-receipt.json"))
	if err != nil || !strings.Contains(string(b), "source-resolved-unqualified") {
		t.Fatal("missing unqualified receipt", err)
	}
}

func TestGoSourceDeniesUnrecognizedLicenseAndPaths(t *testing.T) {
	for _, name := range []string{"missing-license", "wrong-license-hash", "missing-notice", "no-scaffold", "private-path", "premium", "wrong-repo-license", "symlink"} {
		t.Run(name, func(t *testing.T) {
			p, a := goSourceFixture(t)
			switch name {
			case "missing-license":
				p.Files = p.Files[1:]
			case "wrong-license-hash":
				p.Files[0].SHA256 = strings.Repeat("0", 64)
			case "missing-notice":
				p.Files = append(p.Files[:1], p.Files[2:]...)
			case "no-scaffold":
				p.Files = p.Files[:2]
			case "private-path":
				p.Files[2].Path = "internal/secrets.go"
			case "premium":
				p.Entitlement = "premium-source-read"
			case "wrong-repo-license":
				a["repos/example/private"].(map[string]any)["license"] = map[string]any{"spdx_id": "NOASSERTION"}
			case "symlink":
				a["repos/example/private/git/trees/"+p.Tree+"?recursive=1"].(map[string]any)["tree"].([]any)[4].(map[string]any)["mode"] = "120000"
			}
			parent := privateParent(t)
			if _, err := resolvePrivateSource(context.Background(), p, a, parent); err == nil {
				t.Fatal("unsafe acquisition accepted")
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatal("partial output", err)
			}
		})
	}
}
