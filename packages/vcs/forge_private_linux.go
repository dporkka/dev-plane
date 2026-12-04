//go:build linux

package vcs

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PrivateForgeRefReader binds a read-only Git transport to an operator-supplied
// repository and credential identity. This is not a process sandbox or a
// complete ref visibility proof. The caller owns token rotation and revocation.
type PrivateForgeRefReader struct {
	scope        ForgeRefScope
	credentialID string
	reader       *GitForgeRefReader
}

type privateForgeCredential struct {
	bearer string
	caFile string
}

func privateForgeComponent(s string) bool {
	if s == "" || len(s) > 200 || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func validPrivateBearer(s string) bool {
	if len(s) == 0 || len(s) > 8192 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~+/=", r)) {
			return false
		}
	}
	return true
}

// NewPrivateForgeRefReader accepts only trusted configuration and a
// non-refreshable bearer credential. caFile is an optional operator-trusted
// absolute certificate bundle path, not an agent-provided TLS override.
func NewPrivateForgeRefReader(scope ForgeRefScope, gitPath string, deadline time.Duration, credentialID, bearer, caFile string) (*PrivateForgeRefReader, error) {
	if !privateForgeComponent(credentialID) || !validPrivateBearer(bearer) || !validForgeScope(scope) {
		return nil, errors.New("invalid private forge binding")
	}
	owner, repo, _ := strings.Cut(scope.Repository, "/")
	u, err := url.Parse(scope.URL)
	if err != nil || !privateForgeComponent(owner) || !privateForgeComponent(repo) || (u.Path != "/"+scope.Repository && u.Path != "/"+scope.Repository+".git") {
		return nil, errors.New("invalid private forge repository path")
	}
	if caFile != "" {
		info, err := os.Stat(caFile)
		if !filepath.IsAbs(caFile) || strings.ContainsAny(caFile, "\r\n\x00") || err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("invalid trusted CA bundle")
		}
	}
	_, err = NewIsolatedForgeRefReader(scope, gitPath, deadline)
	if err != nil {
		return nil, err
	}
	// A fresh runner has no shared mutation or inherited credential state.
	runner := &isolatedForgeRunner{path: gitPath, deadline: deadline, scope: scope, private: &privateForgeCredential{bearer: bearer, caFile: caFile}}
	return &PrivateForgeRefReader{scope: scope, credentialID: credentialID, reader: NewGitForgeRefReader(runner)}, nil
}

func (r *PrivateForgeRefReader) ReadRefs(ctx context.Context, scope ForgeRefScope, credentialID string, refs []string) (ForgeRefObservation, error) {
	if r == nil || r.reader == nil || scope != r.scope || credentialID != r.credentialID {
		return ForgeRefObservation{}, errors.New("unbound private forge scope or credential")
	}
	return r.reader.ReadRefs(ctx, scope, refs, nil)
}
