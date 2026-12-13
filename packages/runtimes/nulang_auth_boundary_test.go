package runtimes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNulangAuthRejectsRedirectBeforeAnyForeignRequest(t *testing.T) {
	for _, status := range []int{301, 302, 307, 308} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var foreign atomic.Int32
			dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				foreign.Add(1)
				w.Write([]byte(`{"status":"running","guest_ready":true}`))
			}))
			defer dst.Close()
			src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Internal-Auth-Token") != "fixture-token" {
					t.Error("missing initial auth")
				}
				http.Redirect(w, r, dst.URL, status)
			}))
			defer src.Close()
			client := src.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
			p := NewNulangCloudProvider(src.URL, "fixture-token").WithHTTPClient(client)
			if _, err := p.GetStatus(context.Background(), "fixture"); err == nil {
				t.Error("redirect accepted")
			}
			if foreign.Load() != 0 {
				t.Error("request reached foreign destination")
			}
		})
	}
}

func TestNulangAuthRejectsBlankTokenWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"status":"running","guest_ready":true}`))
	}))
	defer s.Close()
	p := NewNulangCloudProvider(s.URL, "  ")
	if _, err := p.GetStatus(context.Background(), "fixture"); err == nil {
		t.Error("blank token accepted")
	}
	if calls.Load() != 0 {
		t.Error("unauthenticated network request")
	}
}

func TestNulangVerificationTenantDoesNotMutateExistingProvider(t *testing.T) {
	received := make(chan string, 3)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("X-NLC-Tenant")
		w.Write([]byte(`{"status":"running","guest_ready":true}`))
	}))
	defer s.Close()
	base := NewNulangCloudProvider(s.URL, "fixture-token")
	a, err := NewNulangVerificationProvider(base, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewNulangVerificationProvider(base, "tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		provider Provider
		tenant   string
	}{{a, "tenant-a"}, {b, "tenant-b"}, {base, ""}} {
		if _, err := x.provider.GetStatus(context.Background(), "fixture"); err != nil {
			t.Fatal(err)
		}
		if got := <-received; got != x.tenant {
			t.Errorf("got tenant %q, want %q", got, x.tenant)
		}
	}
}

func TestNulangVerificationRejectsRebindingAndRetainsTenantOnClientOverride(t *testing.T) {
	received := make(chan string, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("X-NLC-Tenant")
		w.Write([]byte(`{"status":"running","guest_ready":true}`))
	}))
	defer s.Close()
	base := NewNulangCloudProvider(s.URL, "fixture-token")
	a, err := NewNulangVerificationProvider(base, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewNulangVerificationProvider(a.NulangCloudProvider, "tenant-b"); err == nil {
		t.Fatal("rebound an already scoped provider")
	}
	a.WithHTTPClient(s.Client())
	if _, err := a.GetStatus(context.Background(), "fixture"); err != nil {
		t.Fatal(err)
	}
	if got := <-received; got != "tenant-a" {
		t.Fatalf("client override lost tenant: %q", got)
	}
}

func TestNulangAuthRejectsRedirectBeforeMutationReplay(t *testing.T) {
	for _, status := range []int{307, 308} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var foreign atomic.Int32
			dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				foreign.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer dst.Close()
			src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "fixture-key" {
					t.Error("wrong mutation identity")
				}
				http.Redirect(w, r, dst.URL, status)
			}))
			defer src.Close()
			p := NewNulangCloudProvider(src.URL, "fixture-token")
			if err := p.doJSON(context.Background(), http.MethodPost, "/workspaces", map[string]string{"id": "fixture"}, nil, "fixture-key"); err == nil {
				t.Fatal("redirect accepted")
			}
			if foreign.Load() != 0 {
				t.Fatal("mutation reached foreign endpoint")
			}
		})
	}
}
