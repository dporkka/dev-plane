// Opt-in dedicated verifier process; no automatic provisioning or listener
// registration in the normal worker. Credentials are supplied by the operator.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ai-dev-control-plane/worker/internal/handlers"
	_ "github.com/lib/pq"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9443", "literal loopback TCP address")
	flag.Parse()
	if err := run(*addr); err != nil {
		log.Fatal(err)
	}
}

func run(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("verifier requires literal loopback address")
	}
	dsn := os.Getenv("CHECKPOINT_VERIFIER_DATABASE_URL")
	if dsn == "" {
		return errors.New("verifier database configuration required")
	}
	cert, err := tls.LoadX509KeyPair(os.Getenv("CHECKPOINT_VERIFIER_TLS_CERT"), os.Getenv("CHECKPOINT_VERIFIER_TLS_KEY"))
	if err != nil {
		return errors.New("verifier TLS configuration invalid")
	}
	pem, err := os.ReadFile(os.Getenv("CHECKPOINT_VERIFIER_CLIENT_CA"))
	ca := x509.NewCertPool()
	if err != nil || !ca.AppendCertsFromPEM(pem) {
		return errors.New("verifier client CA configuration invalid")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return errors.New("verifier database configuration invalid")
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(5 * time.Minute)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.New("verifier listen failed")
	}
	defer func() { _ = l.Close() }()
	if err = handlers.ServeCheckpointVerifier(ctx, l, db, cert, ca); err != nil {
		return errors.New("verifier hosting failed")
	}
	return nil
}
