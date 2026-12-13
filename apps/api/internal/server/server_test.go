package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ai-dev-control-plane/api/internal/config"
)

func TestNew(t *testing.T) {
	cfg := &config.Config{
		NATSURL:        "", // no NATS to avoid real connection
		JWTSecret:      "test-secret-that-is-at-least-thirty-two-bytes",
		Port:           "8080",
		LogLevel:       "info",
		AllowedOrigins: []string{"http://localhost:3000"},
	}
	logger := slog.Default()

	s := New(cfg, nil, logger)
	if s == nil {
		t.Fatal("expected non-nil Server")
	}
	if s.router == nil {
		t.Fatal("expected non-nil router")
	}
}

func TestHandler(t *testing.T) {
	cfg := &config.Config{
		NATSURL:        "",
		JWTSecret:      "test-secret-that-is-at-least-thirty-two-bytes",
		Port:           "8080",
		LogLevel:       "info",
		AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())
	h := s.Handler()
	if h == nil {
		t.Fatal("expected non-nil HTTP handler")
	}
}

func TestClose_NilDB(t *testing.T) {
	cfg := &config.Config{
		NATSURL:        "",
		JWTSecret:      "test-secret-that-is-at-least-thirty-two-bytes",
		Port:           "8080",
		LogLevel:       "info",
		AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())
	if err := s.Close(); err != nil {
		t.Fatalf("Close() with nil DB should not error: %v", err)
	}
}

func TestHealthEndpoint(t *testing.T) {
	cfg := &config.Config{
		NATSURL:        "",
		JWTSecret:      "test-secret-that-is-at-least-thirty-two-bytes",
		Port:           "8080",
		LogLevel:       "info",
		AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())

	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("health endpoint request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}
}

func TestReadyEndpoint(t *testing.T) {
	cfg := &config.Config{
		NATSURL:        "",
		JWTSecret:      "test-secret-that-is-at-least-thirty-two-bytes",
		Port:           "8080",
		LogLevel:       "info",
		AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())

	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/ready")
	if err != nil {
		t.Fatalf("ready endpoint request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}
}

func TestUntrustedForwardedAddressDoesNotReplaceSocketPeer(t *testing.T) {
	s := New(&config.Config{JWTSecret: "test-secret-that-is-at-least-thirty-two-bytes"}, nil, slog.Default())
	s.router.Get("/test-peer", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.RemoteAddr)) })
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP", "True-Client-IP"} {
		req := httptest.NewRequest(http.MethodGet, "/test-peer", nil)
		req.RemoteAddr = "192.0.2.12:1234"
		req.Header.Set(header, "203.0.113.99")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != req.RemoteAddr || w.Body.String() != "192.0.2.12:1234" {
			t.Fatalf("%s replaced peer: status=%d body=%q", header, w.Code, w.Body.String())
		}
	}
}
