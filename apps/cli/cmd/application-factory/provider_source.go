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
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxSourceFile = 256 * 1024
const maxSourceTotal = 1024 * 1024
const maxSourceResponse = 2 * 1024 * 1024

type sourcePin struct {
	Path   string `json:"path"`
	Blob   string `json:"blob"`
	SHA256 string `json:"sha256"`
}
type sourcePolicy struct {
	Version        int         `json:"version"`
	Provider       string      `json:"provider"`
	Repository     string      `json:"repository"`
	RepositoryID   int64       `json:"repository_id"`
	Principal      string      `json:"principal"`
	PrincipalID    int64       `json:"principal_id"`
	Commit         string      `json:"commit"`
	Tree           string      `json:"tree"`
	License        string      `json:"license"`
	Entitlement    string      `json:"entitlement"`
	Files          []sourcePin `json:"files"`
	policySHA256   string
	authorization  *sourceAuthorization
	authorityCheck func() error
}
type sourceAPI interface {
	get(context.Context, string, any) error
}
type githubSourceAPI struct{}
type sourceBuffer struct{ buf bytes.Buffer }

func (b *sourceBuffer) Write(p []byte) (int, error) {
	if len(p) > maxSourceResponse-b.buf.Len() {
		return 0, fmt.Errorf("source API response exceeds limit")
	}
	return b.buf.Write(p)
}
func (githubSourceAPI) get(ctx context.Context, endpoint string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "--method", "GET", endpoint)
	// Use the operator's existing authenticated GitHub CLI session. Never print
	// tokens, response bodies, or subprocess stderr on failure.
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	cmd.WaitDelay = 2 * time.Second
	var b sourceBuffer
	cmd.Stdout = &b
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("authenticated GitHub source request failed: %w", err)
	}
	return json.Unmarshal(b.buf.Bytes(), out)
}

var sourceSHA1 = regexp.MustCompile(`^[a-f0-9]{40}$`)
var sourceSHA256 = regexp.MustCompile(`^[a-f0-9]{64}$`)
var sourcePrincipal = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
var sourcePath = regexp.MustCompile(`^scaffolds/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*$`)

// Go source acquisition is intentionally narrower than a full repository
// export. Only the scaffold package and its license/notice may be resolved.
var goScaffoldPath = regexp.MustCompile(`^kit/scaffold/[A-Za-z0-9_-]+[.]go$`)

const apacheSourceLicenseSHA256 = "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"

func sourcePathAllowed(provider, name string) bool {
	switch provider {
	case "ferrakit":
		return sourcePath.MatchString(name)
	case "go-saas":
		return name == "LICENSE" || name == "NOTICE" || goScaffoldPath.MatchString(name)
	default:
		return false
	}
}

// Product repositories can be architectural references, never scaffold donors.
// This deny binds both the canonical repository name and its immutable GitHub ID.
func validateSourcePolicy(p sourcePolicy) error {
	if strings.EqualFold(p.Repository, "dporkka/adacavo") || p.RepositoryID == 1051766141 {
		return fmt.Errorf("reference application is not an eligible scaffold source")
	}

	if p.Version != 1 || p.Entitlement != "private-source-read" ||
		(p.Provider != "ferrakit" || p.License != "MIT") && (p.Provider != "go-saas" || p.License != "Apache-2.0") {
		return fmt.Errorf("explicit supported private-source-read policy and matching license required")
	}
	if !repositoryID.MatchString(p.Repository) || p.RepositoryID <= 0 || !sourcePrincipal.MatchString(p.Principal) || p.PrincipalID <= 0 || !sourceSHA1.MatchString(p.Commit) || !sourceSHA1.MatchString(p.Tree) || len(p.Files) == 0 || len(p.Files) > 16 {
		return fmt.Errorf("invalid provider identity or pins")
	}
	seen := map[string]bool{}
	var license, notice, scaffold bool
	for _, pin := range p.Files {
		if p.Provider == "go-saas" {
			switch pin.Path {
			case "LICENSE":
				if pin.SHA256 != apacheSourceLicenseSHA256 {
					return fmt.Errorf("unsupported Apache-2.0 license text pin")
				}
				license = true
			case "NOTICE":
				notice = true
			default:
				scaffold = scaffold || goScaffoldPath.MatchString(pin.Path)
			}
		}
		if !sourcePathAllowed(p.Provider, pin.Path) || path.Clean(pin.Path) != pin.Path || !filepath.IsLocal(pin.Path) || !sourceSHA1.MatchString(pin.Blob) || !sourceSHA256.MatchString(pin.SHA256) {
			return fmt.Errorf("invalid scaffold source pin")
		}
		for _, segment := range strings.Split(pin.Path, "/") {
			if strings.HasPrefix(segment, ".") || reservedGoModuleName(strings.ToLower(strings.Split(segment, ".")[0])) {
				return fmt.Errorf("unsupported path segment")
			}
		}
		key := strings.ToLower(pin.Path)
		if seen[key] {
			return fmt.Errorf("duplicate source path")
		}
		seen[key] = true
	}
	if p.Provider == "go-saas" && (!license || !notice || !scaffold) {
		return fmt.Errorf("go scaffold policy requires license, notice and scaffold file pins")
	}
	for key := range seen {
		for ancestor := path.Dir(key); ancestor != "."; ancestor = path.Dir(ancestor) {
			if seen[ancestor] {
				return fmt.Errorf("file and directory collision")
			}
		}
	}
	return nil
}

func privateSourceParent(parent string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", fmt.Errorf("private source resolution currently requires Linux filesystem permissions")
	}
	if parent == "" {
		return "", fmt.Errorf("private workspace parent required")
	}
	abs, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	actual, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	if abs != actual {
		return "", fmt.Errorf("private parent must not traverse symlinks")
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return "", fmt.Errorf("private parent must have mode 0700")
	}
	// Prevent accidental placement within ordinary Git worktrees or submodules.
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || !os.IsNotExist(err) {
			return "", fmt.Errorf("private parent must be outside Git worktrees")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return abs, nil
}

func resolvePrivateSource(ctx context.Context, p sourcePolicy, api sourceAPI, parent string) (string, error) {
	if err := validateSourcePolicy(p); err != nil {
		return "", err
	}
	parent, err := privateSourceParent(parent)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if p.authorization != nil {
		var expire context.CancelFunc
		ctx, expire = context.WithDeadline(ctx, p.authorization.ExpiresAt)
		defer expire()
	}
	checkAuthority := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.authorization != nil && !time.Now().Before(p.authorization.ExpiresAt) {
			return context.DeadlineExceeded
		}
		if p.authorityCheck != nil {
			if err := p.authorityCheck(); err != nil {
				return err
			}
		}
		if p.authorization != nil && !time.Now().Before(p.authorization.ExpiresAt) {
			return context.DeadlineExceeded
		}
		return ctx.Err()
	}
	request := func(endpoint string, out any) error {
		if err := checkAuthority(); err != nil {
			return err
		}
		if err := api.get(ctx, endpoint, out); err != nil {
			return err
		}
		return checkAuthority()
	}
	if err := checkAuthority(); err != nil {
		return "", err
	}
	var user struct {
		Login string
		ID    int64
	}
	if err = request("user", &user); err != nil {
		return "", err
	}
	if user.Login != p.Principal || user.ID != p.PrincipalID {
		return "", fmt.Errorf("authenticated principal does not match policy")
	}
	repoPath := "repos/" + p.Repository
	var repo struct {
		FullName   string `json:"full_name"`
		ID         int64
		Private    bool
		Visibility string
		License    struct {
			SPDX string `json:"spdx_id"`
		}
		Permissions struct{ Pull bool }
	}
	if err = request(repoPath, &repo); err != nil {
		return "", err
	}
	if repo.FullName != p.Repository || repo.ID != p.RepositoryID || !repo.Private || repo.Visibility != "private" || !repo.Permissions.Pull || repo.License.SPDX != p.License {
		return "", fmt.Errorf("repository identity, visibility, license or read entitlement mismatch")
	}
	var commit struct {
		SHA  string
		Tree struct{ SHA string }
	}
	if err = request(repoPath+"/git/commits/"+p.Commit, &commit); err != nil {
		return "", err
	}
	if commit.SHA != p.Commit || commit.Tree.SHA != p.Tree {
		return "", fmt.Errorf("commit/tree pin mismatch")
	}
	type treeEntry struct {
		Path, Mode, Type, SHA string
		Size                  int
	}
	var tree struct {
		SHA       string
		Truncated bool
		Tree      []treeEntry
	}
	if err = request(repoPath+"/git/trees/"+p.Tree+"?recursive=1", &tree); err != nil {
		return "", err
	}
	if tree.SHA != p.Tree || tree.Truncated {
		return "", fmt.Errorf("tree pin mismatch or incomplete tree")
	}
	entries := map[string]treeEntry{}
	for _, entry := range tree.Tree {
		if _, ok := entries[entry.Path]; ok {
			return "", fmt.Errorf("duplicate tree entry")
		}
		entries[entry.Path] = entry
	}
	files := map[string][]byte{}
	total := 0
	for _, pin := range p.Files {
		entry, ok := entries[pin.Path]
		if !ok || entry.Mode != "100644" || entry.Type != "blob" || entry.SHA != pin.Blob || entry.Size < 0 || entry.Size > maxSourceFile {
			return "", fmt.Errorf("scaffold entry does not match regular-file pin")
		}
		for dir := path.Dir(pin.Path); dir != "."; dir = path.Dir(dir) {
			e, ok := entries[dir]
			if !ok || e.Mode != "040000" || e.Type != "tree" || !sourceSHA1.MatchString(e.SHA) {
				return "", fmt.Errorf("scaffold parent is not a regular tree")
			}
		}
		var blob struct {
			SHA, Encoding, Content string
			Size                   int
		}
		if err = request(repoPath+"/git/blobs/"+pin.Blob, &blob); err != nil {
			return "", err
		}
		if blob.SHA != pin.Blob || blob.Encoding != "base64" || blob.Size != entry.Size {
			return "", fmt.Errorf("blob metadata mismatch")
		}
		if len(blob.Content) > maxSourceFile*2 {
			return "", fmt.Errorf("encoded blob exceeds limit")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(blob.Content)
		if err != nil {
			return "", fmt.Errorf("invalid blob encoding")
		}
		if len(data) != entry.Size || digest(data) != pin.SHA256 {
			return "", fmt.Errorf("blob content digest mismatch")
		}
		h := sha1.New()
		_, _ = fmt.Fprintf(h, "blob %d%c", len(data), 0)
		_, _ = h.Write(data)
		if fmt.Sprintf("%x", h.Sum(nil)) != pin.Blob {
			return "", fmt.Errorf("git blob identity mismatch")
		}
		total += len(data)
		if total > maxSourceTotal {
			return "", fmt.Errorf("source bundle exceeds limit")
		}
		files[pin.Path] = data
	}
	if err = checkAuthority(); err != nil {
		return "", err
	}
	// Receipt stays private, with the source. It describes acquisition only,
	// not a premium entitlement, qualified provider, or deployable application.
	receipt, err := json.MarshalIndent(struct {
		Policy        sourcePolicy         `json:"policy"`
		Status        string               `json:"status"`
		PolicySHA256  string               `json:"policy_sha256,omitempty"`
		Authorization *sourceAuthorization `json:"authorization,omitempty"`
	}{p, "source-resolved-unqualified", p.policySHA256, p.authorization}, "", "  ")
	if err != nil {
		return "", err
	}
	files["source-receipt.json"] = append(receipt, '\n')
	workspace, err := os.MkdirTemp(parent, "factory-provider-")
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(workspace)
		}
	}()
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	for name, data := range files {
		if err = checkAuthority(); err != nil {
			return "", err
		}
		if dir := path.Dir(name); dir != "." {
			if err = root.MkdirAll(dir, 0700); err != nil {
				return "", err
			}
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		n, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if n != len(data) {
			return "", io.ErrShortWrite
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	if err = checkAuthority(); err != nil {
		return "", err
	}
	complete = true
	return workspace, nil
}

func sourcePolicyFile(filename, pin string) (sourcePolicy, error) {
	var p sourcePolicy
	if !sourceSHA256.MatchString(pin) {
		return p, fmt.Errorf("invalid source policy digest pin")
	}
	f, err := openReceipt(filename)
	if err != nil {
		return p, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxHandoffBytes+1))
	if err != nil {
		return p, err
	}
	if len(raw) > maxHandoffBytes {
		return p, fmt.Errorf("source policy exceeds limit")
	}
	if digest(raw) != pin {
		return p, fmt.Errorf("source policy digest mismatch")
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	// The local policy uses canonical struct JSON, optionally formatted. This
	// rejects unknown/duplicate keys and ambiguous case variants.
	canonical, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	var compact bytes.Buffer
	if err = json.Compact(&compact, raw); err != nil || !bytes.Equal(compact.Bytes(), canonical) {
		return p, fmt.Errorf("source policy must be canonical JSON")
	}
	p.policySHA256 = pin
	return p, validateSourcePolicy(p)
}
