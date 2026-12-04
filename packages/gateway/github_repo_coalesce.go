package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// GitHubRepoReadScope must come from trusted tenant and credential binding
// configuration, never from an untrusted request.
type GitHubRepoReadScope struct {
	Tenant, CredentialID, Owner, Repository string
}

type GitHubRepoReadStats struct {
	Started, Joined uint64
	Quota           GitHubQuotaSnapshot
}

type githubRepoFlight struct {
	done chan struct{}
	repo *GitHubRepo
	err  error
}

// GitHubRepoReadCoalescer is opt-in, bound to one exact repository and
// non-refreshable bearer credential. It shares only an outstanding GET,
// not completed results. It must never be used as authorization evidence.
type GitHubRepoReadCoalescer struct {
	gateway         *GitHubGateway
	scope           GitHubRepoReadScope
	tokenDigest     [32]byte
	mu              sync.Mutex
	flight          *githubRepoFlight
	started, joined uint64
	quota           GitHubQuotaRecorder
}

func repoReadComponent(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func repoReadTokenValid(token *oauth2.Token) bool {
	return token != nil && token.Valid() && token.RefreshToken == "" && strings.EqualFold(token.Type(), "Bearer") && len(token.AccessToken) <= 8192 && !strings.ContainsAny(token.AccessToken, "\x00\r\n")
}

func NewGitHubRepoReadCoalescer(gateway *GitHubGateway, scope GitHubRepoReadScope, token *oauth2.Token) (*GitHubRepoReadCoalescer, error) {
	if gateway == nil || gateway.oauthConfig == nil || !snapshotScopeValid(NuggitReceiptScope{Instance: scope.CredentialID, Tenant: scope.Tenant, Repository: scope.Owner + "/" + scope.Repository}) || !repoReadComponent(scope.Owner) || !repoReadComponent(scope.Repository) || !repoReadTokenValid(token) {
		return nil, errors.New("invalid trusted repository-read binding")
	}
	return &GitHubRepoReadCoalescer{gateway: gateway, scope: scope, tokenDigest: sha256.Sum256([]byte(token.AccessToken))}, nil
}

func (c *GitHubRepoReadCoalescer) Snapshot() GitHubRepoReadStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return GitHubRepoReadStats{Started: c.started, Joined: c.joined, Quota: c.quota.Snapshot()}
}

func (c *GitHubRepoReadCoalescer) Read(ctx context.Context, scope GitHubRepoReadScope, token *oauth2.Token) (*GitHubRepo, error) {
	if c == nil || scope != c.scope || !repoReadTokenValid(token) {
		return nil, errors.New("repository-read binding mismatch")
	}
	digest := sha256.Sum256([]byte(token.AccessToken))
	if subtle.ConstantTimeCompare(digest[:], c.tokenDigest[:]) != 1 {
		return nil, errors.New("repository-read credential mismatch")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	f := c.flight
	if f != nil {
		c.joined++
	} else {
		f = &githubRepoFlight{done: make(chan struct{})}
		c.flight = f
		c.started++
		// Copy only the validated bearer token fields. No caller transport,
		// context values, refresh token, or cancellation is inherited.
		auth := &oauth2.Token{AccessToken: token.AccessToken, TokenType: "Bearer", Expiry: token.Expiry}
		go c.fetch(f, auth)
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.err != nil {
			return nil, f.err
		}
		if f.repo == nil {
			return nil, errors.New("empty repository-read result")
		}
		result := *f.repo
		return &result, nil
	}
}

func (c *GitHubRepoReadCoalescer) fetch(f *githubRepoFlight, token *oauth2.Token) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	repo, err := c.gateway.GetRepo(WithGitHubQuotaRecorder(ctx, &c.quota), token, c.scope.Owner, c.scope.Repository)
	c.mu.Lock()
	f.repo, f.err = repo, err
	c.flight = nil
	close(f.done)
	c.mu.Unlock()
}
