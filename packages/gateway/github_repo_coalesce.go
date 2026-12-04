package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	client          *http.Client
	endpoint        string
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
	base, err := url.Parse(gateway.apiBaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.Opaque != "" || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || base.RawPath != "" || (base.Path != "" && base.Path != "/") || (base.Scheme != "https" && !(base.Scheme == "http" && base.Hostname() == "127.0.0.1")) {
		return nil, errors.New("invalid repository-read API origin")
	}
	// Trust only operator-configured transport, not caller context. Freeze client
	// settings, do not share its cookie jar, and never follow a redirect.
	client := http.Client{Timeout: 10 * time.Second}
	if gateway.httpClient != nil {
		client.Transport = gateway.httpClient.Transport
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	base.Path = "/repos/" + scope.Owner + "/" + scope.Repository
	return &GitHubRepoReadCoalescer{client: &client, endpoint: base.String(), scope: scope, tokenDigest: sha256.Sum256([]byte(token.AccessToken))}, nil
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
	repo, err := c.fetchBoundRepo(WithGitHubQuotaRecorder(ctx, &c.quota), token)
	c.mu.Lock()
	f.repo, f.err = repo, err
	c.flight = nil
	close(f.done)
	c.mu.Unlock()
}

// fetchBoundRepo is deliberately separate from the legacy OAuth gateway.
// Non-refreshable bearer credentials are sent only to the frozen endpoint.
func (c *GitHubRepoReadCoalescer) fetchBoundRepo(ctx context.Context, token *oauth2.Token) (*GitHubRepo, error) {
	if !repoReadTokenValid(token) {
		return nil, errors.New("expired or invalid repository-read credential")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid bound repository request")
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.client.Do(req)
	recordGitHubQuota(ctx, req, resp, err)
	if err != nil {
		return nil, errors.New("repository-read transport failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("repository-read HTTP status %d", resp.StatusCode)
	}
	const maxRepoBody = 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRepoBody+1))
	if err != nil || len(body) > maxRepoBody {
		return nil, errors.New("invalid or oversized repository-read response")
	}
	var repo GitHubRepo
	if json.Unmarshal(body, &repo) != nil || repo.ID <= 0 {
		return nil, errors.New("invalid repository-read response")
	}
	return &repo, nil
}
