package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	t.Setenv("CHECKPOINT_VERIFIER_DATABASE_URL", "")
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"non-loopback", []string{"-listen", "0.0.0.0:9443"}, "literal loopback"},
		{"hostname", []string{"-listen", "localhost:9443"}, "literal loopback"},
		{"missing database", nil, "database configuration required"},
		{"missing IPv6 database", []string{"-listen", "[::1]:9443"}, "database configuration required"},
		{"unexpected positional", []string{"unexpected"}, "unexpected positional"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	if err := run([]string{"-h"}); err != nil {
		t.Fatal(err)
	}
}

func TestRunReturnsListenFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(nil, cert, cert, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHECKPOINT_VERIFIER_TLS_CERT", certPath)
	t.Setenv("CHECKPOINT_VERIFIER_TLS_KEY", keyPath)
	t.Setenv("CHECKPOINT_VERIFIER_CLIENT_CA", certPath)
	// sql.Open is lazy; the occupied port prevents any DB connection.
	t.Setenv("CHECKPOINT_VERIFIER_DATABASE_URL", "postgres://fixture@127.0.0.1:1/fixture?sslmode=disable")
	if err = run([]string{"-listen", listener.Addr().String()}); err == nil || err.Error() != "verifier listen failed" {
		t.Fatalf("unexpected error: %v", err)
	}
}
