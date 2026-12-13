//go:build linux

package securityscan

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestBoundedScannerCommandCanceledBeforeLaunch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cmd := exec.Command("/bin/true")
	if _, e := runBoundedScannerCommand(ctx, cmd); !errors.Is(e, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", e)
	}
	if cmd.Process != nil {
		t.Fatal("canceled scanner launched")
	}
}

// Exercise a real foreground process, not a sleep-based observation of
// cmd.Process from a different goroutine. The stderr marker establishes that
// the child was launched before cancellation. This is not a cgroup teardown
// qualification for arbitrary descendants.
func TestBoundedScannerCommandCancelRunningProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "printf ready >&2; exec /bin/sleep 30")
	marker := &scannerReadyWriter{ready: make(chan struct{})}
	cmd.Stderr = marker
	done := make(chan error, 1)
	go func() { _, e := runBoundedScannerCommand(ctx, cmd); done <- e }()
	select {
	case <-marker.ready:
		cancel()
	case <-ctx.Done():
		t.Fatal("process readiness not observed")
	}
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", e)
		}
		if cmd.ProcessState == nil {
			t.Fatal("process not reaped")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scanner cancellation did not reap foreground process")
	}
}

type scannerReadyWriter struct {
	ready chan struct{}
	once  sync.Once
}

func (w *scannerReadyWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.ready) })
	return len(b), nil
}
