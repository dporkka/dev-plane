package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type fixtureAPI map[string]any

func (a fixtureAPI) get(_ context.Context, endpoint string, out any) error {
	v, ok := a[endpoint]
	if !ok {
		return fmt.Errorf("unexpected API endpoint %s", endpoint)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func fixturePolicy() (sourcePolicy, fixtureAPI, []byte) {
	data := []byte("private fixture\n")
	oid := fmt.Sprintf("%x", sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...)))
	commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	p := sourcePolicy{Version: 1, Provider: "ferrakit", Repository: "example/private", RepositoryID: 7, Principal: "operator", PrincipalID: 9, Commit: commit, Tree: tree, License: "MIT", Entitlement: "private-source-read", Files: []sourcePin{{Path: "scaffolds/example.txt", Blob: oid, SHA256: digest(data)}}}
	a := fixtureAPI{
		"user":                  map[string]any{"login": "operator", "id": 9},
		"repos/example/private": map[string]any{"full_name": "example/private", "id": 7, "private": true, "visibility": "private", "license": map[string]any{"spdx_id": "MIT"}, "permissions": map[string]any{"pull": true}},
		"repos/example/private/git/commits/" + commit:              map[string]any{"sha": commit, "tree": map[string]any{"sha": tree}},
		"repos/example/private/git/trees/" + tree + "?recursive=1": map[string]any{"sha": tree, "truncated": false, "tree": []any{map[string]any{"path": "scaffolds/example.txt", "mode": "100644", "type": "blob", "sha": oid, "size": len(data)}, map[string]any{"path": "scaffolds", "mode": "040000", "type": "tree", "sha": strings.Repeat("d", 40)}}},
		"repos/example/private/git/blobs/" + oid:                   map[string]any{"sha": oid, "encoding": "base64", "content": base64.StdEncoding.EncodeToString(data), "size": len(data)},
	}
	return p, a, data
}
func privateParent(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("private source resolution requires Linux filesystem permissions")
	}
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	return d
}
func TestPrivateSourceResolvesPinnedBytes(t *testing.T) {
	p, a, data := fixturePolicy()
	dir, err := resolvePrivateSource(context.Background(), p, a, privateParent(t))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "scaffolds/example.txt"))
	if err != nil || string(got) != string(data) {
		t.Fatalf("resolved bytes mismatch %v", err)
	}
	f, err := os.Stat(filepath.Join(dir, "scaffolds/example.txt"))
	if err != nil || f.Mode().Perm() != 0600 {
		t.Fatal("file not private")
	}
	b, err := os.ReadFile(filepath.Join(dir, "source-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), p.Commit) || strings.Contains(string(b), string(data)) {
		t.Fatal("incorrect provenance")
	}
}
func TestPrivateSourceDeniesMissingEntitlementAndTamper(t *testing.T) {
	for _, kind := range []string{"entitlement", "principal", "repo", "public", "internal", "missing-visibility", "permission", "license", "commit", "truncated", "mode", "digest", "blob", "path"} {
		t.Run(kind, func(t *testing.T) {
			p, a, _ := fixturePolicy()
			parent := privateParent(t)
			repo := a["repos/example/private"].(map[string]any)
			tree := a["repos/example/private/git/trees/"+p.Tree+"?recursive=1"].(map[string]any)
			entry := tree["tree"].([]any)[0].(map[string]any)
			switch kind {
			case "entitlement":
				p.Entitlement = ""
			case "principal":
				p.PrincipalID = 10
			case "repo":
				p.RepositoryID = 8
			case "public":
				repo["private"] = false
				repo["visibility"] = "public"
			case "internal":
				repo["visibility"] = "internal"
			case "missing-visibility":
				delete(repo, "visibility")
			case "permission":
				repo["permissions"] = map[string]any{"pull": false}
			case "license":
				repo["license"] = map[string]any{"spdx_id": "NOASSERTION"}
			case "commit":
				a["repos/example/private/git/commits/"+p.Commit] = map[string]any{"sha": p.Commit, "tree": map[string]any{"sha": strings.Repeat("c", 40)}}
			case "truncated":
				tree["truncated"] = true
			case "mode":
				entry["mode"] = "120000"
			case "digest":
				p.Files[0].SHA256 = strings.Repeat("0", 64)
			case "blob":
				a["repos/example/private/git/blobs/"+p.Files[0].Blob].(map[string]any)["content"] = base64.StdEncoding.EncodeToString([]byte("forged content\n"))
			case "path":
				p.Files[0].Path = "../escape"
			}
			if _, err := resolvePrivateSource(context.Background(), p, a, parent); err == nil {
				t.Fatal("unsafe resolution accepted")
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatal("partial output leaked")
			}
		})
	}
}
func TestPrivateSourceRejectsGitWorkspaceParent(t *testing.T) {
	p, a, _ := fixturePolicy()
	parent := privateParent(t)
	if err := os.Mkdir(filepath.Join(parent, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePrivateSource(context.Background(), p, a, parent); err == nil {
		t.Fatal("accepted Git workspace")
	}
}

func TestPrivateSourceResponseCapCannotBeBypassedByCopy(t *testing.T) {
	var b sourceBuffer
	if _, err := io.Copy(&b, io.LimitReader(bytes.NewReader(make([]byte, maxSourceResponse+1)), maxSourceResponse+1)); err == nil {
		t.Fatal("oversize response accepted")
	}
}
func TestPrivateSourcePolicyFileRejectsUnknownDuplicateAndPremium(t *testing.T) {
	p, _, _ := fixturePolicy()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "policy.json")
	for _, bad := range [][]byte{
		bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1),
		bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"approved":true`), 1),
		bytes.Replace(raw, []byte("private-source-read"), []byte("premium-source-read"), 1),
	} {
		if err = os.WriteFile(f, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = sourcePolicyFile(f, digest(bad)); err == nil {
			t.Fatal("unsafe local policy accepted")
		}
	}
}
func TestPrivateSourceRejectsNonPrivateParent(t *testing.T) {
	p, a, _ := fixturePolicy()
	d := privateParent(t)
	if err := os.Chmod(d, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePrivateSource(context.Background(), p, a, d); err == nil {
		t.Fatal("non-private parent accepted")
	}
}

func TestPrivateSourcePlatformContract(t *testing.T) {
	if runtime.GOOS == "linux" {
		return
	}
	if _, err := privateSourceParent(t.TempDir()); err == nil {
		t.Fatal("unsupported platform accepted")
	}
}

func TestPrivateSourceCLIRequiresIndependentContentPin(t *testing.T) {
	p, _, _ := fixturePolicy()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	parent := privateParent(t)
	f := filepath.Join(t.TempDir(), "policy.json")
	// A mismatched digest must fail before any GitHub request. Invalid JSON
	// also lets us exercise legacy argument rejection without network access.
	if err = os.WriteFile(f, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = run([]string{"resolve-private-source", f, parent}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "usage:") || out.Len() != 0 {
		t.Fatalf("legacy unpinned invocation not rejected at dispatch: %v", err)
	}
	if err = os.WriteFile(f, raw, 0600); err != nil {
		t.Fatal(err)
	}
	err = run([]string{"resolve-private-source", f, strings.Repeat("0", 64), "unused-grant", parent}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "source policy digest mismatch") || out.Len() != 0 {
		t.Fatalf("wrong pin did not fail at the policy boundary: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal("acquisition output created on policy rejection", err)
	}
}

func TestPrivateSourcePinnedFileReceipt(t *testing.T) {
	p, api, _ := fixturePolicy()
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(f, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pin := digest(raw)
	got, err := sourcePolicyFile(f, pin)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := resolvePrivateSource(context.Background(), got, api, privateParent(t))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := os.ReadFile(filepath.Join(dir, "source-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Status       string `json:"status"`
		PolicySHA256 string `json:"policy_sha256"`
	}
	if err := json.Unmarshal(receipt, &r); err != nil || r.Status != "source-resolved-unqualified" || r.PolicySHA256 != pin {
		t.Fatalf("receipt did not bind reviewed raw bytes: %v", err)
	}
	if err := os.WriteFile(f, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := sourcePolicyFile(f, pin); err == nil {
		t.Fatal("exact-byte mutation admitted")
	}
}

func TestPrivateSourceDeniesReferenceApplicationDonor(t *testing.T) {
	for _, tc := range []struct {
		repo string
		id   int64
	}{
		{"dporkka/adacavo", 7},
		{"DPORKKA/Adacavo", 7},
		{"example/renamed", 1051766141},
	} {
		p, _, _ := fixturePolicy()
		p.Repository, p.RepositoryID = tc.repo, tc.id
		if err := validateSourcePolicy(p); err == nil {
			t.Fatalf("reference-only repository admitted: %s", tc.repo)
		}
	}
}
