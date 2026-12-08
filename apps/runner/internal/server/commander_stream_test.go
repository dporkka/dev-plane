package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/runtimes"
	"github.com/go-chi/chi/v5"
)

type commanderSilentProvider struct{ stubProvider }

func (commanderSilentProvider) StreamLogs(ctx context.Context, sessionID string) (<-chan runtimes.LogLine, error) {
	if sessionID == "missing" {
		return nil, fmt.Errorf("lookup: %w", runtimes.ErrSessionNotFound)
	}
	return make(chan runtimes.LogLine), nil
}

func TestCommanderStreamFlushesHeadersBeforeFirstLog(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(commanderSilentProvider{}, testLogger(t)).RegisterRoutes(r)
	ts := httptest.NewServer(r)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/workspaces/silent/logs", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("idle stream did not establish: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected response: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestCommanderStreamDoesNotFlushBeforeProviderAcceptsSession(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(commanderSilentProvider{}, testLogger(t)).RegisterRoutes(r)
	ts := httptest.NewServer(r)
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/v1/workspaces/missing/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}
