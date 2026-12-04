package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

func TestGitHubRepoMetricsAuthorizationAndKnownZero(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Resource", "fixture-private-header")
		w.WriteHeader(429)
	}))
	defer upstream.Close()
	scope := GitHubRepoReadScope{Tenant: "fixture-tenant", CredentialID: "fixture-credential", Owner: "fixture-owner", Repository: "fixture-repo"}
	token := &oauth2.Token{AccessToken: "fixture-bearer"}
	c, err := NewGitHubRepoReadCoalescer(testGateway(upstream), scope, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Read(context.Background(), scope, token); err == nil {
		t.Fatal("rate limit not returned")
	}
	if _, err = NewGitHubRepoMetricsHandler(c, nil); err == nil {
		t.Fatal("missing authorization accepted")
	}
	handler, err := NewGitHubRepoMetricsHandler(c, func(r *http.Request) bool { return r.Header.Get("X-Fixture-Operator") == "fixture-operator" })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	scrape := func(method, path string, allowed bool) (int, http.Header, string) {
		t.Helper()
		req, e := http.NewRequest(method, srv.URL+path, nil)
		if e != nil {
			t.Fatal(e)
		}
		if allowed {
			req.Header.Set("X-Fixture-Operator", "fixture-operator")
		}
		resp, e := srv.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(resp.Body)
		if e != nil {
			t.Fatal(e)
		}
		return resp.StatusCode, resp.Header, string(body)
	}
	if status, _, body := scrape("GET", "/metrics", false); status != 403 || strings.Contains(body, "nuggit_github_") {
		t.Fatal("unauthorized telemetry")
	}
	if status, _, _ := scrape("POST", "/metrics", true); status != 405 {
		t.Fatal("write method accepted")
	}
	status, headers, body := scrape("GET", "/metrics", true)
	if status != 200 || headers.Get("Cache-Control") != "no-store" || !strings.Contains(headers.Get("Content-Type"), "version=0.0.4") {
		t.Fatalf("scrape status %d headers %v", status, headers)
	}
	for _, line := range []string{"nuggit_github_repo_reads_started_total 1", "nuggit_github_repo_reads_joined_total 0", "nuggit_github_repo_upstream_calls_total 1", "nuggit_github_repo_rate_limited_total 1", "nuggit_github_repo_quota_remaining_known 1", "nuggit_github_repo_quota_remaining 0", "nuggit_github_repo_quota_limit_known 0"} {
		if !strings.Contains(body, line+"\n") {
			t.Fatalf("missing metric %s", line)
		}
	}
	for _, secret := range []string{"fixture-tenant", "fixture-credential", "fixture-owner", "fixture-repo", "fixture-bearer", "fixture-private-header", "fixture-operator", upstream.URL, "nuggit_github_repo_quota_limit 0"} {
		if strings.Contains(body, secret) {
			t.Fatalf("unexpected telemetry field %q", secret)
		}
	}
	if status, _, _ := scrape("GET", "/metrics?repo=other", true); status != 400 {
		t.Fatal("request-supplied scope accepted")
	}
}
