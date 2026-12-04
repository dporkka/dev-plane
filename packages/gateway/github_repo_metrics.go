package gateway

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// NewGitHubRepoMetricsHandler exposes one configured coalescer to an explicitly
// authorized operator collector. The caller supplies a trusted authorizer and
// must mount the handler behind its operator-only TLS/authorization boundary.
// No request parameter selects a tenant or repository. No dynamic labels,
// identities, credentials, response bodies, or provider text are exported.
func NewGitHubRepoMetricsHandler(c *GitHubRepoReadCoalescer, authorize func(*http.Request) bool) (http.Handler, error) {
	if c == nil || c.client == nil || authorize == nil {
		return nil, errors.New("missing trusted repository metrics binding")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !authorize(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.Error(w, "unsupported metrics query", http.StatusBadRequest)
			return
		}
		s := c.Snapshot()
		var b strings.Builder
		const prefix = "nuggit_github_repo_"
		counter := func(name string, v uint64) {
			_, _ = fmt.Fprintf(&b, "# TYPE %s%s counter\n%s%s %d\n", prefix, name, prefix, name, v)
		}
		gauge := func(name string, v int64) {
			_, _ = fmt.Fprintf(&b, "# TYPE %s%s gauge\n%s%s %d\n", prefix, name, prefix, name, v)
		}
		observed := func(name string, n GitHubQuotaNumber) {
			if n.Known {
				gauge(name+"_known", 1)
				gauge(name, n.Value)
			} else {
				gauge(name+"_known", 0)
			}
		}
		counter("reads_started_total", s.Started)
		counter("reads_joined_total", s.Joined)
		counter("upstream_calls_total", s.Quota.Calls)
		counter("rate_limited_total", s.Quota.RateLimited)
		counter("transport_errors_total", s.Quota.TransportErrors)
		// These values describe the last completed HTTP observation, not a shared
		// quota balance. Unknown values are omitted rather than exported as zero.
		observed("quota_limit", s.Quota.Last.Limit)
		observed("quota_remaining", s.Quota.Last.Remaining)
		observed("quota_used", s.Quota.Last.Used)
		observed("quota_reset_timestamp_seconds", s.Quota.Last.ResetUnix)
		observed("retry_after_seconds", s.Quota.Last.RetryAfterSeconds)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(b.String()))
	}), nil
}
