package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const syntyrManifest = `{"version":1,"name":"inventory-demo","backend":"go","ui":"syntyr","database":"postgres","deployment":"local"}`

func TestSyntyrGeneratesPinnedPublicAssetsAndCompiles(t *testing.T) {
	r, err := generate(strings.NewReader(syntyrManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, sha := range map[string]string{
		"web/syntyr.css":         "da465516fddf8f9d851738b265c1b55ccba6d53140f146eb19a864bc7dde194d",
		"web/SYNTYR-LICENSE.txt": "42f56369ac06362dbfe433d2d50b178bf74c369a55ea22337ab40fd9433521bf",
	} {
		b, err := os.ReadFile(filepath.Join(r.Workspace, name))
		if err != nil {
			t.Fatal(err)
		}
		if digest(b) != sha {
			t.Fatalf("altered upstream asset %s", name)
		}
	}
	found := false
	for _, p := range r.Providers {
		if p.Step == "ui" && p.ID == "syntyr" && p.Version == "0.3.0-alpha.5" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing pinned Syntyr provider")
	}
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = r.Workspace
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GOMAXPROCS=2")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated application tests: %v %s", err, b)
	}
}

func TestSyntyrReceiptCompatibleWithExactCommitHandoff(t *testing.T) {
	r, err := generate(strings.NewReader(syntyrManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := r.Workspace
	gitTest(t, dir, "init", "-q")
	gitTest(t, dir, "add", ".")
	gitTest(t, dir, "commit", "-qm", "initial syntyr scaffold")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	h, err := handoff(context.Background(), strings.NewReader(syntyrManifest), bytes.NewReader(receiptJSON(t, r)), dir, "local/inventory-demo", head)
	if err != nil {
		t.Fatal(err)
	}
	if h.WorkItem.State != "draft" || h.TreeSHA256 != r.TreeSHA256 {
		t.Fatal("unsafe handoff")
	}
}

func TestExistingHeadlessReceiptUnchanged(t *testing.T) {
	r, err := generate(strings.NewReader(scaffoldManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if r.TreeSHA256 != "2bf06ffa70beb025b90fc0def75fcef446ca67a4571b7e79a62565330a557bf8" || r.PlanSHA256 != "801afd503eb0613dd1f11bac35adf9400c5148ff4960b4c41dc9dea2f0b8a193" {
		t.Fatal("historical reference changed")
	}
}

func TestSyntyrUnsupportedCapabilitiesFailClosed(t *testing.T) {
	for _, manifest := range []string{valid, strings.Replace(syntyrManifest, `"go"`, `"rust"`, 1), strings.Replace(syntyrManifest, `"local"`, `"nulang-cloud"`, 1)} {
		parent := t.TempDir()
		if _, err := generate(strings.NewReader(manifest), parent); err == nil {
			t.Fatal("unsupported plan accepted")
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			t.Fatalf("unexpected files %v %v", entries, err)
		}
	}
}
