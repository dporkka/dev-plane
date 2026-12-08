//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A self-contained synthetic gh executable, reached only through a private
// test-created symlink and the explicit test child environment.
func TestMain(m *testing.M) {
	if os.Getenv("FACTORY_TEST_GH_BLOCKING_CHILD") == "1" && filepath.Base(os.Args[0]) == "gh" {
		if len(os.Args) != 7 || os.Args[1] != "api" || os.Args[2] != "--hostname" || os.Args[3] != "github.com" || os.Args[4] != "--method" || os.Args[5] != "GET" || os.Args[6] != "user" {
			os.Exit(46)
		}
		if err := os.WriteFile(os.Getenv("FACTORY_TEST_PID"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			os.Exit(47)
		}
		// A live Go timer, no external executable or inherited PATH dependency.
		time.Sleep(30 * time.Second)
		os.Exit(48)
	}
	os.Exit(m.Run())
}

type referenceCancellationResult struct {
	receipt      privateReferenceReceipt
	verifyErr    error
	transportErr error
}

type referenceCancellationAPI struct{ err error }

func (a *referenceCancellationAPI) get(ctx context.Context, endpoint string, out any) error {
	a.err = githubSourceAPI{}.get(ctx, endpoint, out)
	return a.err
}

func validateReferenceCancellation(r referenceCancellationResult) error {
	if r.receipt != (privateReferenceReceipt{}) || r.verifyErr == nil || r.verifyErr.Error() != "private reference principal lookup failed" {
		return fmt.Errorf("unexpected verification outcome: %v", r.verifyErr)
	}
	var exit *exec.ExitError
	if !errors.As(r.transportErr, &exit) {
		return fmt.Errorf("missing transport exit evidence: %v", r.transportErr)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		return fmt.Errorf("transport was not killed by cancellation: %v", r.transportErr)
	}
	return nil
}

func TestPrivateReferenceTransportCancellationReapsChild(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "pid")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(exe, filepath.Join(dir, "gh")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FACTORY_TEST_GH_BLOCKING_CHILD", "1")
	t.Setenv("FACTORY_TEST_PID", marker)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan referenceCancellationResult, 1)
	// The cleanup always joins the test goroutine, including an early failure.
	finished := false
	defer func() {
		cancel()
		if !finished {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("transport cleanup did not finish")
			}
		}
	}()
	go func() {
		api := &referenceCancellationAPI{}
		receipt, err := verifyPrivateReference(ctx, []byte(privateMetadataFixture), digest([]byte(privateMetadataFixture)), api)
		done <- referenceCancellationResult{receipt, err, api.err}
	}()
	until := time.Now().Add(5 * time.Second)
	var pid int
	for time.Now().Before(until) {
		select {
		case r := <-done:
			finished = true
			t.Fatalf("transport completed before cancellation: %v", r.transportErr)
		default:
		}
		if b, err := os.ReadFile(marker); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			if pid > 1 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid <= 1 {
		t.Fatal("test transport child did not become ready")
	}
	if err = syscall.Kill(pid, 0); err != nil {
		t.Fatalf("child was not live before cancellation: %v", err)
	}
	cancel()
	select {
	case r := <-done:
		finished = true
		if err = validateReferenceCancellation(r); err != nil {
			t.Fatal(err)
		}
		if err = syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("child was not reaped: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("transport ignored cancellation")
	}
}
