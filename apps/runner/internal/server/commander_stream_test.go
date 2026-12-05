package server

import (
	"context"
	"errors"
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

type commanderFiniteProvider struct {
	stubProvider
	lines <-chan runtimes.LogLine
}

func (p commanderFiniteProvider) StreamLogs(context.Context, string) (<-chan runtimes.LogLine, error) {
	return p.lines, nil
}

type failedLogWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *failedLogWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, errors.New("fixture disconnected")
}

func TestCommanderFailedStreamWriteStopsDelivery(t *testing.T) {
	ch := make(chan runtimes.LogLine, 2)
	ch <- runtimes.LogLine{Message: "first"}
	ch <- runtimes.LogLine{Message: "second"}
	close(ch)
	r := chi.NewRouter()
	NewHandler(commanderFiniteProvider{lines: ch}, testLogger(t)).RegisterRoutes(r)
	w := &failedLogWriter{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/workspaces/session/logs", nil))
	if w.writes != 1 {
		t.Fatalf("continued writing after disconnect: %d", w.writes)
	}
}

func TestCommanderRemoteProviderRunnerInteroperability(t *testing.T) {
	ch := make(chan runtimes.LogLine, 1)
	r := chi.NewRouter()
	NewHandler(commanderFiniteProvider{lines: ch}, testLogger(t)).RegisterRoutes(r)
	ts := httptest.NewServer(r)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := ts.Client()
	client.Timeout = 250 * time.Millisecond
	provider := runtimes.NewRemoteProvider(ts.URL, "").WithHTTPClient(client)
	lines, err := provider.StreamLogs(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	ch <- runtimes.LogLine{Message: "late runner log"}
	close(ch)
	select {
	case line, ok := <-lines:
		if !ok || line.Message != "late runner log" {
			t.Fatalf("stream payload mismatch: %+v %v", line, ok)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case _, ok := <-lines:
		if ok {
			t.Fatal("unexpected additional line")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
