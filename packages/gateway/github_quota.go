package gateway

import (
	"context"
	"net/http"
	"strconv"
	"sync"
)

// GitHubQuotaNumber distinguishes an absent or invalid header from zero.
type GitHubQuotaNumber struct {
	Value int64
	Known bool
}

// GitHubQuotaObservation describes a logical gateway HTTP call. No token,
// URL, repository name, response body or arbitrary provider text is retained.
type GitHubQuotaObservation struct {
	Method                                               string
	Status                                               int
	Resource                                             string
	Limit, Remaining, Used, ResetUnix, RetryAfterSeconds GitHubQuotaNumber
}

type GitHubQuotaSnapshot struct {
	Calls, RateLimited, TransportErrors uint64
	Last                                GitHubQuotaObservation
}

// GitHubQuotaRecorder is process-local and concurrency safe. Callers should
// use a separate recorder for each trusted quota identity; Last represents
// completion order, not an authoritative balance across installations.
type GitHubQuotaRecorder struct {
	mu       sync.Mutex
	snapshot GitHubQuotaSnapshot
}

type githubQuotaKey struct{}

// WithGitHubQuotaRecorder opts a trusted caller into telemetry. It does not
// grant access or change API authorization, retries, request routing or caching.
func WithGitHubQuotaRecorder(ctx context.Context, r *GitHubQuotaRecorder) context.Context {
	return context.WithValue(ctx, githubQuotaKey{}, r)
}

func (r *GitHubQuotaRecorder) Snapshot() GitHubQuotaSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot
}

func quotaNumber(h http.Header, key string) GitHubQuotaNumber {
	values := h.Values(key)
	if len(values) != 1 {
		return GitHubQuotaNumber{}
	}
	n, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || n < 0 || strconv.FormatInt(n, 10) != values[0] {
		return GitHubQuotaNumber{}
	}
	return GitHubQuotaNumber{Value: n, Known: true}
}

func quotaResource(h http.Header) string {
	values := h.Values("X-RateLimit-Resource")
	if len(values) == 1 {
		switch values[0] {
		case "core", "search", "graphql", "integration_manifest", "source_import", "code_scanning_upload", "actions_runner_registration", "scim", "dependency_snapshots", "code_search":
			return values[0]
		}
	}
	return "unknown"
}

func recordGitHubQuota(ctx context.Context, req *http.Request, resp *http.Response, err error) {
	r, _ := ctx.Value(githubQuotaKey{}).(*GitHubQuotaRecorder)
	if r == nil {
		return
	}
	o := GitHubQuotaObservation{Method: req.Method, Resource: "unknown"}
	if resp != nil {
		o.Status = resp.StatusCode
		// Redirected responses from another origin do not describe this API quota.
		if resp.Request != nil && resp.Request.URL != nil && resp.Request.URL.Scheme == req.URL.Scheme && resp.Request.URL.Host == req.URL.Host {
			h := resp.Header
			o.Resource = quotaResource(h)
			o.Limit = quotaNumber(h, "X-RateLimit-Limit")
			o.Remaining = quotaNumber(h, "X-RateLimit-Remaining")
			o.Used = quotaNumber(h, "X-RateLimit-Used")
			o.ResetUnix = quotaNumber(h, "X-RateLimit-Reset")
			o.RetryAfterSeconds = quotaNumber(h, "Retry-After")
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.Calls++
	if err != nil {
		r.snapshot.TransportErrors++
	}
	if o.Status == http.StatusTooManyRequests || o.Status == http.StatusForbidden && ((o.Remaining.Known && o.Remaining.Value == 0) || o.RetryAfterSeconds.Known) {
		r.snapshot.RateLimited++
	}
	r.snapshot.Last = o
}
