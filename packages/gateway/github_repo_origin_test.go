package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"
)

func TestGitHubCoalescerRejectsRedirectAndBindsOrigin(t *testing.T) {
	var unexpected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unexpected.Add(1)
		_, _ = w.Write([]byte(`{"id":999}`))
	}))
	defer other.Close()
	var requests atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app" || r.Header.Get("Authorization") != "Bearer fixture-only" {
			t.Error("incorrect bound request")
		}
		if requests.Add(1) == 1 {
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{"id":17,"name":"app"}`))
	}))
	defer origin.Close()
	g := testGateway(origin)
	scope := GitHubRepoReadScope{Tenant: "tenant-a", CredentialID: "credential-a", Owner: "acme", Repository: "app"}
	token := &oauth2.Token{AccessToken: "fixture-only"}
	c, e := NewGitHubRepoReadCoalescer(g, scope, token)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Read(context.Background(), scope, token); e == nil || unexpected.Load() != 0 {
		t.Fatalf("redirect was followed: %v unexpected=%d", e, unexpected.Load())
	}
	g.apiBaseURL = other.URL
	got, e := c.Read(context.Background(), scope, token)
	if e != nil || got.ID != 17 || unexpected.Load() != 0 {
		t.Fatalf("endpoint changed: %+v %v", got, e)
	}
}

func TestGitHubCoalescerRejectsUnboundedResponseAndProviderText(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.WriteHeader(403)
			_, _ = w.Write([]byte("fixture-private-response"))
		case 2:
			_, _ = w.Write([]byte(`{"id":17,"description":"` + strings.Repeat("x", 2*1024*1024) + `"}`))
		default:
			_, _ = w.Write([]byte(`{"id":17}{"id":18}`))
		}
	}))
	defer srv.Close()
	g := testGateway(srv)
	scope := GitHubRepoReadScope{Tenant: "tenant-a", CredentialID: "credential-a", Owner: "acme", Repository: "app"}
	token := &oauth2.Token{AccessToken: "fixture-only"}
	c, e := NewGitHubRepoReadCoalescer(g, scope, token)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 3; i++ {
		if got, e := c.Read(context.Background(), scope, token); e == nil || got != nil || strings.Contains(e.Error(), "fixture-private-response") {
			t.Fatalf("response not rejected safely: attempt %d %v", i, e)
		}
	}
	g.apiBaseURL = "http://example.invalid"
	if _, e = NewGitHubRepoReadCoalescer(g, scope, token); e == nil {
		t.Fatal("nonloopback plaintext origin accepted")
	}
}
