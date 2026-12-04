package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const scaffoldManifest = `{"version":1,"name":"inventory-demo","backend":"go","ui":"none","database":"postgres","deployment":"local"}`

func TestGenerateDeterministicReceiptAndPrivateWorkspace(t *testing.T) {
	parent := t.TempDir()
	a, err := generate(strings.NewReader(scaffoldManifest), parent)
	if err != nil {
		t.Fatal(err)
	}
	b, err := generate(strings.NewReader(scaffoldManifest), parent)
	if err != nil {
		t.Fatal(err)
	}
	if a.Workspace == b.Workspace {
		t.Fatal("workspace reused")
	}
	if a.PlanSHA256 != b.PlanSHA256 || a.TreeSHA256 != b.TreeSHA256 {
		t.Fatal("non-reproducible content")
	}
	if a.Qualification != "pending" {
		t.Fatal("false qualification")
	}
	for _, f := range a.Files {
		data, err := os.ReadFile(filepath.Join(a.Workspace, f.Path))
		if err != nil {
			t.Fatal(err)
		}
		if digest(data) != f.SHA256 {
			t.Fatalf("digest mismatch: %s", f.Path)
		}
	}
	for _, name := range []string{"go.mod", "main.go", "main_test.go", "migrations/001_bootstrap.sql", "devplane.yaml"} {
		if _, err := os.Stat(filepath.Join(a.Workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(a.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("workspace mode %o", info.Mode().Perm())
	}
}

func TestGenerateRejectsUnreadyProviderBeforeWriting(t *testing.T) {
	for _, manifest := range []string{
		valid,
		strings.Replace(scaffoldManifest, `"go"`, `"rust"`, 1),
		strings.Replace(scaffoldManifest, `"none"`, `"syntyr"`, 1),
		strings.Replace(scaffoldManifest, `"local"`, `"nulang-cloud"`, 1),
		strings.Replace(scaffoldManifest, `"deployment":"local"`, `"deployment":"local","capabilities":["identity"]`, 1),
	} {
		parent := t.TempDir()
		if _, err := generate(strings.NewReader(manifest), parent); err == nil {
			t.Fatal("accepted unready provider")
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			t.Fatalf("unexpected files %v %v", entries, err)
		}
	}
}

func TestProviderPinRejectsTamper(t *testing.T) {
	p := templatePin{Path: "main.go", Source: "templates/main.go.txt", SHA256: strings.Repeat("0", 64)}
	if err := verifyPin(p, []byte("tampered")); err == nil {
		t.Fatal("accepted changed template")
	}
}

func TestGenerateCLI(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"generate", t.TempDir()}, strings.NewReader(scaffoldManifest), &out); err != nil {
		t.Fatal(err)
	}
	var receipt GenerationReceipt
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Qualification != "pending" {
		t.Fatal("qualification not pending")
	}
}
