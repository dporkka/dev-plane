package handlers

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// This test is a subprocess entrypoint, not a service or production command.
// It only starts against the existing isolated fixture's verifier role.
func TestCheckpointVerifierCrashChild(t *testing.T) {
	dir := os.Getenv("CHECKPOINT_CRASH_FIXTURE_DIR")
	if dir == "" {
		t.Skip("subprocess fixture")
	}
	raw := os.Getenv("CHECKPOINT_CRASH_FIXTURE_DSN")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/worker_checkpoint_test" || u.User == nil || u.User.Username() != "checkpoint_rpc_verifier" || u.RawQuery != "sslmode=disable" {
		t.Fatal("not disposable verifier fixture")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal("fixture connection")
	}
	defer func() { _ = db.Close() }()
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "server.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	caBytes, err := os.ReadFile(filepath.Join(dir, "clients.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caBytes) {
		t.Fatal("fixture CA")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err = os.WriteFile(filepath.Join(dir, "address"), []byte(l.Addr().String()), 0600); err != nil {
		t.Fatal(err)
	}
	if err = ServeCheckpointVerifier(context.Background(), l, db, cert, pool); err != nil {
		t.Fatal(err)
	}
}

func startCheckpointCrashChild(ctx context.Context, t *testing.T, fixtureURL *url.URL, cert tls.Certificate, clients ...*x509.Certificate) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	var certBytes, caBytes bytes.Buffer
	for _, der := range cert.Certificate {
		if err := pem.Encode(&certBytes, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
			t.Fatal(err)
		}
	}
	for _, leaf := range clients {
		if err := pem.Encode(&caBytes, &pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}); err != nil {
			t.Fatal(err)
		}
	}
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"server.pem": certBytes.Bytes(), "key.pem": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), "clients.pem": caBytes.Bytes()} {
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	u := *fixtureURL
	u.User = url.UserPassword("checkpoint_rpc_verifier", "fixture-only")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCheckpointVerifierCrashChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CHECKPOINT_CRASH_FIXTURE_DIR="+dir, "CHECKPOINT_CRASH_FIXTURE_DSN="+u.String())
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	finished := false
	t.Cleanup(func() {
		if !finished {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	var addr string
	for {
		raw, err := os.ReadFile(filepath.Join(dir, "address"))
		if err == nil && len(raw) > 0 {
			addr = string(raw)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture child did not publish address")
		}
		time.Sleep(20 * time.Millisecond)
	}
	crash := func() {
		t.Helper()
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		err := cmd.Wait()
		finished = true
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal("expected killed child", err)
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			t.Fatal("not SIGKILL", err)
		}
	}
	return addr, crash
}
