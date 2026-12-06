package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFastifyCandidatePinsAndNoGeneration(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	var catalog bytes.Buffer
	if err := run([]string{"registry"}, strings.NewReader(""), &catalog); err != nil {
		t.Fatal(err)
	}
	var providers []provider
	if err := json.Unmarshal(catalog.Bytes(), &providers); err != nil {
		t.Fatal(err)
	}
	var candidate *provider
	for i := range providers {
		if providers[i].Step == "backend" && providers[i].ID == "typescript" {
			candidate = &providers[i]
		}
	}
	if candidate == nil || candidate.Readiness != "review-required" || len(candidate.Templates) < 10 {
		t.Fatalf("missing pinned review-only foundation: %+v", candidate)
	}
	var result bytes.Buffer
	if err := run([]string{"verify-foundation", root}, strings.NewReader(""), &result); err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		GenerationAuthorized bool   `json:"generation_authorized"`
		ProviderSHA256       string `json:"provider_sha256"`
		Files                int    `json:"files"`
	}
	if err := json.Unmarshal(result.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.GenerationAuthorized || receipt.ProviderSHA256 != providerIdentity(*candidate) || receipt.Files != len(candidate.Templates) {
		t.Fatal(receipt)
	}
	parent := t.TempDir()
	manifest := strings.Replace(scaffoldManifest, `"go"`, `"typescript"`, 1)
	if _, err := generate(strings.NewReader(manifest), parent); err == nil || !strings.Contains(err.Error(), "review required") {
		t.Fatalf("candidate should fail closed: %v", err)
	}
	if files, err := os.ReadDir(parent); err != nil || len(files) != 0 {
		t.Fatalf("generation wrote files: %v %v", files, err)
	}
}
func TestFastifyCandidateVerificationRejectsTamper(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	var candidate provider
	for _, p := range providerRegistry() {
		if p.Step == "backend" && p.ID == "typescript" {
			candidate = p
		}
	}
	fixture := fstest.MapFS{}
	for _, pin := range candidate.Templates {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pin.Source)))
		if err != nil {
			t.Fatal(err)
		}
		fixture[pin.Source] = &fstest.MapFile{Data: data}
	}
	if _, err := verifyFoundationPins(fixture); err != nil {
		t.Fatal(err)
	}
	fixture[candidate.Templates[0].Source] = &fstest.MapFile{Data: []byte("tampered")}
	if _, err := verifyFoundationPins(fixture); err == nil {
		t.Fatal("accepted tampered bytes")
	}
	delete(fixture, candidate.Templates[0].Source)
	if _, err := verifyFoundationPins(fixture); err == nil {
		t.Fatal("accepted missing pin")
	}
}
