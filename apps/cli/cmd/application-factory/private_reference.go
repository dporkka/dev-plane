package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
)

type privateReferencePolicy struct {
	Version         int    `json:"version"`
	ReferenceSHA256 string `json:"reference_sha256"`
	Target          string `json:"target"`
	Repository      string `json:"repository"`
	RepositoryID    int64  `json:"repository_id"`
	Principal       string `json:"principal"`
	PrincipalID     int64  `json:"principal_id"`
	Commit          string `json:"commit"`
	Tree            string `json:"tree"`
}

type privateReferenceReceipt struct {
	Status               string `json:"status"`
	PolicySHA256         string `json:"policy_sha256"`
	GenerationAuthorized bool   `json:"generation_authorized"`
	DeploymentAuthorized bool   `json:"deployment_authorized"`
}

func decodePrivateReference(raw []byte, pin string) (privateReferencePolicy, error) {
	var p privateReferencePolicy
	if len(raw) > maxManifestBytes || !sourceSHA256.MatchString(pin) || digest(raw) != pin {
		return p, fmt.Errorf("private reference size or digest mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := factoryspec.CheckJSON(d, 0); err != nil {
		return p, fmt.Errorf("invalid private reference JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return p, fmt.Errorf("trailing private reference data")
	}
	if _, err := exactRegistryObject(raw, "version", "reference_sha256", "target", "repository", "repository_id", "principal", "principal_id", "commit", "tree"); err != nil {
		return p, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return privateReferencePolicy{}, fmt.Errorf("invalid private reference fields")
	}
	if p.Version != 1 || !sourceSHA256.MatchString(p.ReferenceSHA256) || !repositoryID.MatchString(p.Repository) || !sourcePrincipal.MatchString(p.Principal) || p.PrincipalID <= 0 || p.RepositoryID <= 0 || !sourceSHA1.MatchString(p.Commit) || !sourceSHA1.MatchString(p.Tree) || (p.Target != "web" && p.Target != "mobile" && p.Target != "desktop") {
		return privateReferencePolicy{}, fmt.Errorf("invalid private reference identity or pins")
	}
	for _, s := range strings.Split(p.Repository, "/") {
		if s == "." || s == ".." {
			return privateReferencePolicy{}, fmt.Errorf("invalid repository segment")
		}
	}
	return p, nil
}

// This attests only the operator-pinned GitHub metadata, not reference bytes,
// redistribution rights, runtime qualification, or authorization to generate.
func verifyPrivateReference(ctx context.Context, raw []byte, pin string, api sourceAPI) (privateReferenceReceipt, error) {
	var result privateReferenceReceipt
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	p, err := decodePrivateReference(raw, pin)
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	var user struct {
		Login string
		ID    int64
	}
	if err = api.get(ctx, "user", &user); err != nil {
		return result, fmt.Errorf("private reference principal lookup failed")
	}
	if user.Login != p.Principal || user.ID != p.PrincipalID {
		return result, fmt.Errorf("private reference principal mismatch")
	}
	var repo struct {
		FullName    string `json:"full_name"`
		ID          int64
		Private     bool
		Visibility  string
		Permissions struct{ Pull bool }
	}
	endpoint := "repos/" + p.Repository
	if err = api.get(ctx, endpoint, &repo); err != nil {
		return result, fmt.Errorf("private reference repository lookup failed")
	}
	if repo.FullName != p.Repository || repo.ID != p.RepositoryID || !repo.Private || repo.Visibility != "private" || !repo.Permissions.Pull {
		return result, fmt.Errorf("private reference repository identity or access mismatch")
	}
	var commit struct {
		SHA  string
		Tree struct{ SHA string }
	}
	if err = api.get(ctx, endpoint+"/git/commits/"+p.Commit, &commit); err != nil {
		return result, fmt.Errorf("private reference commit lookup failed")
	}
	if commit.SHA != p.Commit || commit.Tree.SHA != p.Tree {
		return result, fmt.Errorf("private reference commit or tree mismatch")
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	return privateReferenceReceipt{Status: "metadata-verified", PolicySHA256: pin}, nil
}

// Only the standalone CLI owns the process and may terminate it to interrupt
// an inherited blocking descriptor. Stop the watchdog before any network
// call so it cannot orphan a GitHub subprocess. The remaining context budget
// governs metadata verification. A timeout emits no success receipt.
func runPrivateReferenceProcess(in io.Reader, out io.Writer, pin string, api sourceAPI, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	timer := time.AfterFunc(timeout, func() { os.Exit(124) })
	raw, err := io.ReadAll(io.LimitReader(in, maxManifestBytes+1))
	if !timer.Stop() {
		cancel()
		os.Exit(124)
	}
	defer cancel()
	if err != nil {
		return err
	}
	return writePrivateReference(ctx, raw, pin, api, out)
}

func writePrivateReference(ctx context.Context, raw []byte, pin string, api sourceAPI, out io.Writer) error {
	result, err := verifyPrivateReference(ctx, raw, pin, api)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
