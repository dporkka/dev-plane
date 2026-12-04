package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Factory Test", "-c", "user.email=factory@example.invalid", "-c", "core.hooksPath=/dev/null"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func referenceFixture(t *testing.T) (GenerationReceipt, string, string) {
	t.Helper()
	r, err := generate(strings.NewReader(scaffoldManifest), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := r.Workspace
	gitTest(t, dir, "init", "-q")
	gitTest(t, dir, "add", ".")
	gitTest(t, dir, "commit", "-qm", "generated reference")
	return r, dir, gitTest(t, dir, "rev-parse", "HEAD")
}
func receiptJSON(t *testing.T, r GenerationReceipt) []byte {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHandoffBindsCanonicalReceiptToExactGitCommit(t *testing.T) {
	r, dir, head := referenceFixture(t)
	r.Workspace = "/not/a/trusted/workspace"
	result, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", head)
	if err != nil {
		t.Fatal(err)
	}
	if result.CandidateHead != head || result.TreeSHA256 != r.TreeSHA256 || result.PlanSHA256 != r.PlanSHA256 {
		t.Fatalf("incorrect binding: %+v", result)
	}
	item := result.WorkItem
	if err := item.Validate(); err != nil {
		t.Fatal(err)
	}
	if item.State != "draft" || item.CanClaim() || item.BaseSHA != head || item.Repository != "example/inventory" {
		t.Fatalf("unsafe work state: %+v", item)
	}
	if len(item.RequiredGates) != 4 || strings.Join(item.RequiredGates, ",") != "fast,full,independent_review,human_approval" {
		t.Fatalf("missing gates: %v", item.RequiredGates)
	}
	if len(result.ChangedPaths) != len(r.Files) || len(item.OwnershipPaths) != len(r.Files) {
		t.Fatal("missing paths")
	}
	again, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", head)
	if err != nil || again.WorkItem.ID != item.ID {
		t.Fatalf("non-deterministic work item: %v %v", again, err)
	}
}
func TestHandoffRejectsForgedReceipts(t *testing.T) {
	r, dir, head := referenceFixture(t)
	for _, change := range []func(*GenerationReceipt){
		func(r *GenerationReceipt) { r.Qualification = "passed" },
		func(r *GenerationReceipt) { r.TreeSHA256 = strings.Repeat("0", 64) },
		func(r *GenerationReceipt) { r.Providers[0].Templates[0].SHA256 = strings.Repeat("0", 64) },
		func(r *GenerationReceipt) { r.Files[0].Path = "../other" },
		func(r *GenerationReceipt) { r.PlanSHA256 = strings.Repeat("1", 64) },
	} {
		var forged GenerationReceipt
		if err := json.Unmarshal(receiptJSON(t, r), &forged); err != nil {
			t.Fatal(err)
		}
		change(&forged)
		if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, forged)), dir, "example/inventory", head); err == nil {
			t.Fatal("accepted forged receipt")
		}
	}
	raw := receiptJSON(t, r)
	raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1)
	if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(raw), dir, "example/inventory", head); err == nil {
		t.Fatal("accepted duplicate receipt key")
	}
}
func TestHandoffRejectsChangedCommittedTreeAndWrongHead(t *testing.T) {
	for _, kind := range []string{"modified", "extra", "symlink", "executable"} {
		t.Run(kind, func(t *testing.T) {
			r, dir, head := referenceFixture(t)
			switch kind {
			case "modified":
				if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0600); err != nil {
					t.Fatal(err)
				}
			case "extra":
				if err := os.WriteFile(filepath.Join(dir, "extra.go"), []byte("package main"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Remove(filepath.Join(dir, "README.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("main.go", filepath.Join(dir, "README.md")); err != nil {
					t.Fatal(err)
				}
			case "executable":
				if err := os.Chmod(filepath.Join(dir, "main.go"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			gitTest(t, dir, "add", "-A")
			gitTest(t, dir, "commit", "-qm", "tampered")
			current := gitTest(t, dir, "rev-parse", "HEAD")
			for _, sha := range []string{head, current} {
				if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", sha); err == nil {
					t.Fatalf("accepted %s at %s", kind, sha)
				}
			}
		})
	}
}
func TestHandoffRejectsUntrustedIdentifiers(t *testing.T) {
	r, dir, head := referenceFixture(t)
	for _, id := range []string{"../escape", "owner/repo/extra", "https://example.com/repo", "owner/.."} {
		if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, id, head); err == nil {
			t.Fatalf("accepted identifier %s", id)
		}
	}
	if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", "HEAD"); err == nil {
		t.Fatal("accepted mutable ref")
	}
}

func TestHandoffCLIWithFormattedReceipt(t *testing.T) {
	r, dir, head := referenceFixture(t)
	f := filepath.Join(t.TempDir(), "receipt.json")
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(f, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = run([]string{"handoff", f, dir, "example/inventory", head}, strings.NewReader(scaffoldManifest), &out); err != nil {
		t.Fatal(err)
	}
	var result Handoff
	if err = json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.WorkItem.State != "draft" || result.CandidateHead != head {
		t.Fatalf("unexpected handoff: %+v", result)
	}
}

func TestHandoffIgnoresInheritedGitOverrides(t *testing.T) {
	r, dir, head := referenceFixture(t)
	_, other, _ := referenceFixture(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", head); err != nil {
		t.Fatal(err)
	}
}

func TestHandoffRejectsOversizedAndUnknownReceiptFields(t *testing.T) {
	r, dir, head := referenceFixture(t)
	raw := receiptJSON(t, r)
	for _, bad := range [][]byte{append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), maxHandoffBytes)...), bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"approved":true`), 1)} {
		if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(bad), dir, "example/inventory", head); err == nil {
			t.Fatal("accepted invalid receipt")
		}
	}
}

func TestHandoffRejectsLaterEmptyCommit(t *testing.T) {
	r, dir, _ := referenceFixture(t)
	gitTest(t, dir, "commit", "--allow-empty", "-qm", "later commit")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	if _, err := handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", head); err == nil {
		t.Fatal("accepted non-initial commit")
	}
}

func TestHandoffRejectsNonBlobObjectInRegularFileEntry(t *testing.T) {
	r, dir, head := referenceFixture(t)
	blob := gitTest(t, dir, "rev-parse", head+":README.md")
	gitTest(t, dir, "tag", "-a", "-m", "tag of blob", "blob-tag", blob)
	tagID := gitTest(t, dir, "rev-parse", "refs/tags/blob-tag")
	// Construct the raw tree to bypass mktree object type validation.
	rawCmd := exec.Command("git", "-C", dir, "ls-tree", "-z", head)
	entries, err := rawCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var tree bytes.Buffer
	for _, entry := range bytes.Split(bytes.TrimSuffix(entries, []byte{0}), []byte{0}) {
		meta, name, _ := strings.Cut(string(entry), "\t")
		parts := strings.Fields(meta)
		oid := parts[2]
		if name == "README.md" {
			oid = tagID
		}
		object, err := hex.DecodeString(oid)
		if err != nil {
			t.Fatal(err)
		}
		mode := strings.TrimLeft(parts[0], "0")
		tree.WriteString(mode + " " + name)
		tree.WriteByte(0)
		tree.Write(object)
	}
	hash := exec.Command("git", "-C", dir, "hash-object", "--literally", "-w", "-t", "tree", "--stdin")
	hash.Stdin = &tree
	treeID, err := hash.Output()
	if err != nil {
		t.Fatal(err)
	}
	newHead := gitTest(t, dir, "commit-tree", strings.TrimSpace(string(treeID)), "-m", "malformed root")
	gitTest(t, dir, "update-ref", "HEAD", newHead)
	if _, err = handoff(context.Background(), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "example/inventory", newHead); err == nil {
		t.Fatal("accepted non-blob tree object")
	}
}
