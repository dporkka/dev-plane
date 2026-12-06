package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestWorkspaceStreamReadinessIsDisabledWithoutNATS(t *testing.T) {
	cfg := &config.Config{
		NATSURL: "", JWTSecret: "test-secret-that-is-at-least-thirty-two-bytes",
		Port: "8080", LogLevel: "info", AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())
	if s.workspaceStreamReady {
		t.Fatal("workspace event relay must not be enabled without a verified JetStream stream")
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

func TestWorkspaceEventsCORSAllowsResumeHeader(t *testing.T) {
	cfg := &config.Config{
		NATSURL: "", JWTSecret: "test-secret-that-is-at-least-thirty-two-bytes",
		Port: "8080", LogLevel: "info", AllowedOrigins: []string{"https://console.example.test"},
	}
	s := New(cfg, nil, slog.Default())
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/workspaces/events", nil)
	req.Header.Set("Origin", "https://console.example.test")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "authorization,last-event-id")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preflight status = %d, body=%s", rec.Code, rec.Body.String())
	}
	allowed := strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers"))
	if !strings.Contains(allowed, "last-event-id") || !strings.Contains(allowed, "authorization") {
		t.Fatalf("CORS allowed headers = %q", allowed)
	}
}

func TestWorkspaceEventsEndpointRequiresBearerAuthentication(t *testing.T) {
	cfg := &config.Config{
		NATSURL: "", JWTSecret: "test-secret-that-is-at-least-thirty-two-bytes",
		Port: "8080", LogLevel: "info", AllowedOrigins: []string{"http://localhost:3000"},
	}
	s := New(cfg, nil, slog.Default())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces/events", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", rec.Code, rec.Body.String())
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
