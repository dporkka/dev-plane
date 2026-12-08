package runtimes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCommanderStreamOutlivesUnaryTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Accept") != "text/event-stream" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		select {
		case <-release:
			fmt.Fprint(w, "data: {\"message\":\"after unary deadline\"}\n\n")
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := NewRemoteProvider(server.URL, "fixture")
	p.client.Timeout = 100 * time.Millisecond
	lines, err := p.StreamLogs(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond)
	close(release)
	select {
	case line, ok := <-lines:
		if !ok || line.Message != "after unary deadline" {
			t.Fatalf("stream ended before late log: %+v, open=%v", line, ok)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestCommanderStreamCancellationClosesChannel(t *testing.T) {
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(disconnected)
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines, err := NewRemoteProvider(server.URL, "").StreamLogs(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case _, ok := <-lines:
		if ok {
			t.Fatal("unexpected log")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not close")
	}
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not see cancellation")
	}
}

func TestCommanderStreamEstablishmentRetainsDeadline(t *testing.T) {
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(disconnected)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	custom := server.Client()
	custom.Timeout = 100 * time.Millisecond
	p := NewRemoteProvider(server.URL, "").WithHTTPClient(custom)
	_, err := p.StreamLogs(ctx, "session")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected establishment deadline, got %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("caller deadline fired instead of establishment deadline")
	}
	if custom.Timeout != 100*time.Millisecond {
		t.Fatal("shared client timeout changed")
	}
	select {
	case <-disconnected:
	case <-ctx.Done():
		t.Fatal("server did not see cancellation")
	}
}

func TestCommanderStreamRespectsOpenCircuit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("open circuit reached server")
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	breaker := NewCircuitBreaker(CircuitBreakerConfig{FailureThreshold: 1, RecoveryTimeout: time.Minute})
	breaker.RecordFailure()
	p := NewRemoteProvider(server.URL, "").WithCircuitBreaker(breaker)
	if _, err := p.StreamLogs(context.Background(), "session"); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected open circuit, got %v", err)
	}
}

func TestCommanderStreamPreservesMissingAndUnauthorizedResponses(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "denied", status)
			}))
			defer server.Close()
			lines, err := NewRemoteProvider(server.URL, "").StreamLogs(context.Background(), "session")
			if lines != nil || err == nil {
				t.Fatalf("unexpected stream: %v %v", lines, err)
			}
			if status == http.StatusNotFound && !errors.Is(err, ErrSessionNotFound) {
				t.Fatal(err)
			}
			if status == http.StatusUnauthorized && !strings.Contains(err.Error(), "401") {
				t.Fatal(err)
			}
		})
	}
}
