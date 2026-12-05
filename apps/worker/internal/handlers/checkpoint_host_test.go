package handlers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestCheckpointHostLimits(t *testing.T) {
	cert, _ := checkpointClientCert(t, 19)
	ca := x509.NewCertPool()
	_, leaf := checkpointClientCert(t, 20)
	ca.AddCert(leaf)
	srv, err := checkpointHostServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }), cert, ca)
	if err != nil {
		t.Fatal(err)
	}
	if srv.TLSConfig.MinVersion != tls.VersionTLS13 || srv.TLSConfig.ClientAuth != tls.RequireAndVerifyClientCert || !srv.TLSConfig.SessionTicketsDisabled || srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.MaxHeaderBytes > 8192 {
		t.Fatal("unsafe host defaults")
	}
	if _, err = checkpointHostServer(nil, cert, ca); err == nil {
		t.Fatal("nil handler")
	}
	if _, err = checkpointHostServer(srv.Handler, cert, nil); err == nil {
		t.Fatal("missing CA")
	}
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := newCheckpointLimitedListener(raw, 1)
	defer func() { _ = l.Close() }()
	c, err := net.Dial("tcp", raw.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	first, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	c2, err := net.Dial("tcp", raw.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c2.Close() }()
	done := make(chan error, 1)
	go func() {
		next, err := l.Accept()
		if err == nil {
			_ = next.Close()
		}
		done <- err
	}()
	select {
	case <-done:
		t.Fatal("connection bound bypassed")
	case <-time.After(50 * time.Millisecond):
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("connection slot not released")
	}
	// Close must unblock an accept waiting for a connection.
	go func() { _, err := l.Accept(); done <- err }()
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err == nil {
			t.Fatal("accepted on closed listener")
		}
	case <-time.After(time.Second):
		t.Fatal("close did not unblock accept")
	}
	if err = ServeCheckpointVerifier(context.Background(), nil, nil, cert, ca); err == nil {
		t.Fatal("nil dependencies accepted")
	}
}

func TestCheckpointHostDrainsActiveRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	srv := &http.Server{Handler: handler}
	done := make(chan error, 1)
	// Plain HTTP only for exercising shutdown mechanics; production uses TLS.
	go func() { done <- serveCheckpointHost(ctx, l, srv, false) }()
	response := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + l.Addr().String())
		if err == nil {
			_ = resp.Body.Close()
		}
		response <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	stop()
	select {
	case <-done:
		t.Fatal("host returned before active request drained")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err = <-response:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("request did not complete")
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("host did not drain")
	}
}
