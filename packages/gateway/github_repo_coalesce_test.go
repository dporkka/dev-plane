package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestGitHubRepoReadCoalescingIsScopedAndInFlightOnly(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/app" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("unexpected request scope")
		}
		w.Header().Set("X-RateLimit-Remaining", "42")
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		_, _ = w.Write([]byte(`{"id":17,"name":"app","private":true}`))
	}))
	defer srv.Close()
	scope := GitHubRepoReadScope{Tenant: "tenant-a", CredentialID: "installation-a", Owner: "acme", Repository: "app"}
	token := &oauth2.Token{AccessToken: "fixture-token"}
	c, err := NewGitHubRepoReadCoalescer(testGateway(srv), scope, token)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		repo *GitHubRepo
		err  error
	}
	out := make(chan result, 2)
	read := func() { r, e := c.Read(ctx, scope, token); out <- result{r, e} }
	go read()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("leader not entered")
	}
	go read()
	deadline := time.Now().Add(time.Second)
	for c.Snapshot().Joined != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.Snapshot().Joined != 1 {
		close(release)
		t.Fatal("follower not joined")
	}
	wrong := scope
	wrong.Tenant = "other"
	if _, e := c.Read(ctx, wrong, token); e == nil {
		t.Error("cross tenant allowed")
	}
	if _, e := c.Read(ctx, scope, &oauth2.Token{AccessToken: "different"}); e == nil {
		t.Error("cross credential allowed")
	}
	close(release)
	a, b := <-out, <-out
	if a.err != nil || b.err != nil || a.repo == nil || b.repo == nil || a.repo.ID != 17 || b.repo.ID != 17 || a.repo == b.repo {
		t.Fatalf("coalesced results %+v %+v", a, b)
	}
	a.repo.Name = "mutated"
	if b.repo.Name != "app" {
		t.Fatal("shared result pointer")
	}
	if calls.Load() != 1 {
		t.Fatalf("requests %d", calls.Load())
	}
	if _, e := c.Read(ctx, scope, token); e != nil {
		t.Fatal(e)
	}
	s := c.Snapshot()
	if calls.Load() != 2 || s.Started != 2 || s.Joined != 1 || s.Quota.Calls != 2 || s.Quota.Last.Remaining.Value != 42 {
		t.Fatalf("unexpected stats %+v requests=%d", s, calls.Load())
	}
}

func TestGitHubRepoReadCoalescingRejectsRefreshAndDoesNotCacheErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(403)
	}))
	defer srv.Close()
	scope := GitHubRepoReadScope{Tenant: "tenant-a", CredentialID: "installation-a", Owner: "acme", Repository: "app"}
	g := testGateway(srv)
	token := &oauth2.Token{AccessToken: "fixture-token"}
	if _, e := NewGitHubRepoReadCoalescer(g, scope, &oauth2.Token{AccessToken: "fixture", RefreshToken: "refresh"}); e == nil {
		t.Fatal("refreshable credential accepted")
	}
	wrong := scope
	wrong.Repository = "../other"
	if _, e := NewGitHubRepoReadCoalescer(g, wrong, token); e == nil {
		t.Fatal("invalid repository accepted")
	}
	c, e := NewGitHubRepoReadCoalescer(g, scope, token)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if _, e = c.Read(context.Background(), scope, token); e == nil {
			t.Fatal("403 suppressed")
		}
	}
	if calls.Load() != 2 || c.Snapshot().Started != 2 {
		t.Fatal("failure cached")
	}
}
