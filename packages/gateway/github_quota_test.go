package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"golang.org/x/oauth2"
)

func TestGitHubQuotaPerCallObservations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Used", "5000")
		w.Header().Set("X-RateLimit-Reset", "1796400000")
		w.Header().Set("X-RateLimit-Resource", "core")
		if r.Method == http.MethodGet {
			w.Write([]byte(`{"id":1,"name":"repo"}`))
			return
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	g := testGateway(server)
	a, b := &GitHubQuotaRecorder{}, &GitHubQuotaRecorder{}
	token := &oauth2.Token{AccessToken: "test-only-token"}
	ctxA := WithGitHubQuotaRecorder(context.Background(), a)
	ctxB := WithGitHubQuotaRecorder(context.Background(), b)
	if _, err := g.GetRepo(ctxA, token, "owner", "repo"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.CreatePR(ctxB, token, "owner", "repo", NewPR{Title: "fixture"}); err == nil {
		t.Fatal("403 must remain an error")
	}
	sa, sb := a.Snapshot(), b.Snapshot()
	if sa.Calls != 1 || sa.RateLimited != 0 || sa.TransportErrors != 0 || sa.Last.Status != 200 || sa.Last.Resource != "core" || !sa.Last.Remaining.Known || sa.Last.Remaining.Value != 0 || sa.Last.Limit.Value != 5000 || sa.Last.Used.Value != 5000 || sa.Last.ResetUnix.Value != 1796400000 {
		t.Fatalf("read observation %+v", sa)
	}
	if sb.Calls != 1 || sb.RateLimited != 1 || sb.Last.Status != 403 || sb.Last.Method != "POST" || !sb.Last.RetryAfterSeconds.Known || sb.Last.RetryAfterSeconds.Value != 30 {
		t.Fatalf("limited observation %+v", sb)
	}
	// No context recorder: existing callers remain unaffected.
	if _, err := g.GetRepo(context.Background(), token, "owner", "repo"); err != nil {
		t.Fatal(err)
	}
	if a.Snapshot().Calls != 1 || b.Snapshot().Calls != 1 {
		t.Fatal("unscoped call leaked into recorder")
	}
}

func TestGitHubQuotaMissingInvalidAndConcurrent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "-1")
		w.Header().Set("X-RateLimit-Limit", "secret-marker")
		w.Header().Set("X-RateLimit-Resource", "untrusted-marker")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	g := testGateway(server)
	rec := &GitHubQuotaRecorder{}
	ctx := WithGitHubQuotaRecorder(context.Background(), rec)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.GetRepo(ctx, &oauth2.Token{AccessToken: "fixture"}, "owner", "repo"); err == nil {
				t.Error("429 not propagated")
			}
		}()
	}
	wg.Wait()
	s := rec.Snapshot()
	if s.Calls != 8 || s.RateLimited != 8 || s.Last.Remaining.Known || s.Last.Limit.Known || s.Last.Resource != "unknown" || s.Last.ResetUnix.Known {
		t.Fatalf("unexpected telemetry %+v", s)
	}
	server.Close()
	if _, err := g.GetRepo(ctx, &oauth2.Token{AccessToken: "fixture"}, "owner", "repo"); err == nil {
		t.Fatal("transport failure accepted")
	}
	s = rec.Snapshot()
	if s.Calls != 9 || s.TransportErrors != 1 || s.Last.Status != 0 || s.Last.Remaining.Known {
		t.Fatalf("transport observation %+v", s)
	}
}
