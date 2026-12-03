package hostbudget

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCanceledProbeStopsChild(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-survived")
	ready := filepath.Join(t.TempDir(), "ready")
	b, e := New(&fakeBudget{allow: true}, script(t, "(sleep 1; touch '"+marker+"') & touch '"+ready+"'; wait"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, _, err := b.CheckRunStart(ctx, "run"); result <- err }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("probe not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("probe did not cancel")
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("probe child survived cancellation")
	}
}
