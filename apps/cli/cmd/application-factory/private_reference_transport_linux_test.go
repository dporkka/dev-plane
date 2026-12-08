//go:build linux

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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
	mode := os.Getenv("FACTORY_TEST_GH_CHILD_MODE")
	if mode != "" && filepath.Base(os.Args[0]) == "gh" {
		if len(os.Args) != 7 || os.Args[1] != "api" || os.Args[2] != "--hostname" || os.Args[3] != "github.com" || os.Args[4] != "--method" || os.Args[5] != "GET" || os.Args[6] != "user" {
			os.Exit(46)
		}
		if mode == "exit" {
			os.Exit(48)
		}
		if mode != "block" {
			os.Exit(46)
		}
		conn, err := net.DialTimeout("unix", os.Getenv("FACTORY_TEST_GH_CONTROL"), 5*time.Second)
		if err != nil {
			os.Exit(47)
		}
		if err = conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
			os.Exit(47)
		}
		if _, err = fmt.Fprintln(conn, os.Getpid()); err != nil {
			os.Exit(47)
		}
		// The test owns the peer and may release this blocking child independently
		// of the transport. Closing the peer produces EOF even on a cancellation regression.
		if _, err = io.Copy(io.Discard, conn); err != nil {
			os.Exit(49)
		}
		os.Exit(48)
	}
	os.Exit(m.Run())
}

func setupReferenceChild(t *testing.T, mode, control string) {
	t.Helper()
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(exe, filepath.Join(dir, "gh")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FACTORY_TEST_GH_CHILD_MODE", mode)
	t.Setenv("FACTORY_TEST_GH_CONTROL", control)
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
	dir, err := os.MkdirTemp("", "gh-control-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	}()
	address := filepath.Join(dir, "control.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: address, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	setupReferenceChild(t, "block", address)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan referenceCancellationResult, 1)
	var peer net.Conn
	finished := false
	// Always release the test-owned control peer and cancel. The child's own
	// bounded dial/read deadline is a backstop if readiness fails.
	defer func() {
		cancel()
		if peer != nil {
			_ = peer.Close()
		}
		_ = listener.Close()
		if !finished {
			select {
			case <-done:
			case <-time.After(35 * time.Second):
				t.Error("transport cleanup did not finish")
			}
		}
	}()
	go func() {
		api := &referenceCancellationAPI{}
		receipt, err := verifyPrivateReference(ctx, []byte(privateMetadataFixture), digest([]byte(privateMetadataFixture)), api)
		done <- referenceCancellationResult{receipt, err, api.err}
	}()
	if err = listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	peer, err = listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if err = peer.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(io.LimitReader(peer, 64)).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || pid <= 1 {
		t.Fatalf("invalid test transport readiness: %q", line)
	}
	select {
	case r := <-done:
		finished = true
		t.Fatalf("transport completed before cancellation: %v", r.transportErr)
	default:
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
