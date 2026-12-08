//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPrivateReferenceTransportCancellationReapsChild(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "pid")
	script := "#!/bin/sh\nprintf '%s' \"$$\" > \"$FACTORY_TEST_PID\"\nexec sleep 30\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("FACTORY_TEST_PID", marker)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		receipt, err := verifyPrivateReference(ctx, []byte(privateMetadataFixture), digest([]byte(privateMetadataFixture)), githubSourceAPI{})
		if receipt.Status != "" {
			done <- errors.New("unexpected receipt")
			return
		}
		done <- err
	}()
	until := time.Now().Add(3 * time.Second)
	var pid int
	for time.Now().Before(until) {
		if b, err := os.ReadFile(marker); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			if pid > 1 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid <= 1 {
		t.Fatal("test transport child did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled transport succeeded")
		}
		if err = syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("child was not reaped: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("transport ignored cancellation")
	}
}
