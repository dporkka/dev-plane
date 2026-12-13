package runtimes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNulangDurableCancelledBeforeDispatch(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "unexpected", 500) }))
	defer s.Close()
	p, e := NewNulangVerificationProvider(NewNulangCloudProvider(s.URL, "fixture"), "tenant-a")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e = p.ExecuteCommand(ctx, "ws-1", Command{Args: []string{"sleep", "120"}, Timeout: 2 * time.Minute})
	if !errors.Is(e, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("err=%v calls=%d", e, calls.Load())
	}
}
func TestNulangDurableLostStartAckDoesNotReplayMutation(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		c, _, e := h.Hijack()
		if e != nil {
			t.Error(e)
			return
		}
		c.Close()
	}))
	defer s.Close()
	p, e := NewNulangVerificationProvider(NewNulangCloudProvider(s.URL, "fixture"), "tenant-a")
	if e != nil {
		t.Fatal(e)
	}
	_, e = p.ExecuteCommand(context.Background(), "ws-1", Command{Args: []string{"sleep", "120"}, Timeout: 2 * time.Minute})
	if !errors.Is(e, ErrNulangStartOutcomeUnknown) || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", e, calls.Load())
	}
}
func TestNulangDurableCancellationFailureIsNotHidden(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/jobs"):
			var start nulangStartExecJobRequest
			if e := json.NewDecoder(r.Body).Decode(&start); e != nil {
				t.Error(e)
				return
			}
			cancel()
			json.NewEncoder(w).Encode(nulangExecJob{JobID: "job-1", RequestID: start.RequestID, State: nulangExecJobRunning})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/cancel"):
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	p, e := NewNulangVerificationProvider(NewNulangCloudProvider(s.URL, "fixture"), "tenant-a")
	if e != nil {
		t.Fatal(e)
	}
	_, e = p.ExecuteCommand(ctx, "ws-1", Command{Args: []string{"sleep", "120"}, Timeout: 2 * time.Minute})
	if !errors.Is(e, context.Canceled) || !errors.Is(e, ErrNulangCancellationUnconfirmed) {
		t.Fatalf("err=%v", e)
	}
}

func TestNulangDurableStartPreservesDefiniteNotFound(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer s.Close()
	p, e := NewNulangVerificationProvider(NewNulangCloudProvider(s.URL, "fixture"), "tenant-a")
	if e != nil {
		t.Fatal(e)
	}
	_, e = p.ExecuteCommand(context.Background(), "ws-1", Command{Args: []string{"sleep", "120"}, Timeout: 2 * time.Minute})
	if !errors.Is(e, ErrSessionNotFound) || errors.Is(e, ErrNulangStartOutcomeUnknown) {
		t.Fatalf("wrong classification: %v", e)
	}
}
