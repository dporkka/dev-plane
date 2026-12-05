package handlers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/lib/pq"
)

const checkpointHostConnections = 16

func checkpointHostServer(handler http.Handler, cert tls.Certificate, ca *x509.CertPool) (*http.Server, error) {
	if handler == nil || len(cert.Certificate) == 0 || cert.PrivateKey == nil || ca == nil {
		return nil, ErrRunLeaseUnavailable
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	srv := &http.Server{
		Handler:   handler,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.Clone(), SessionTicketsDisabled: true},
		Protocols: protocols, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 2 * time.Second, MaxHeaderBytes: 8192,
	}
	srv.SetKeepAlivesEnabled(false)
	return srv, nil
}

type checkpointLimitedListener struct {
	net.Listener
	slots chan struct{}
	done  chan struct{}
	once  sync.Once
}

func newCheckpointLimitedListener(l net.Listener, n int) *checkpointLimitedListener {
	return &checkpointLimitedListener{Listener: l, slots: make(chan struct{}, n), done: make(chan struct{})}
}
func (l *checkpointLimitedListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case l.slots <- struct{}{}:
	}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &checkpointLimitedConn{Conn: c, release: func() { <-l.slots }}, nil
}
func (l *checkpointLimitedListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type checkpointLimitedConn struct {
	net.Conn
	release func()
	once    sync.Once
}

func (c *checkpointLimitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

// Only the explicitly provisioned verifier login may host this listener.
// These startup checks supplement, not replace, the reviewed role audit.
func checkpointHostDB(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return ErrRunLeaseUnavailable
	}
	if _, ok := db.Driver().(*pq.Driver); !ok {
		return ErrRunLeaseUnavailable
	}
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT current_user=session_user AND rolcanlogin AND NOT rolsuper AND NOT rolbypassrls AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication
 AND pg_has_role(session_user,'devplane_checkpoint_verifier','USAGE')
 AND NOT pg_has_role(session_user,'devplane_checkpoint_admission','MEMBER')
 AND NOT pg_has_role(session_user,'devplane_checkpoint_issuer','MEMBER')
 AND NOT pg_has_role(session_user,'devplane_checkpoint_custody','MEMBER')
 AND NOT pg_has_role(session_user,'devplane_checkpoint_worker','MEMBER')
 AND NOT has_any_column_privilege(session_user,'public.agent_runs','SELECT,UPDATE,INSERT')
 AND NOT has_table_privilege(session_user,'public.worker_checkpoint_admissions','INSERT')
 AND NOT has_table_privilege(session_user,'public.worker_checkpoint_objects','INSERT')
 AND has_table_privilege(session_user,'public.worker_checkpoint_evidence','INSERT')
 AND has_function_privilege(session_user,'public.devplane_checkpoint_arm_client(uuid,text,text,text,timestamptz)','EXECUTE')
 FROM pg_catalog.pg_roles WHERE rolname=session_user`).Scan(&ok)
	if err != nil || !ok {
		return ErrRunLeaseUnavailable
	}
	return nil
}

// ServeCheckpointVerifier is a dedicated loopback-only service. Its caller
// owns the dedicated DB pool and supplies externally issued TLS credentials.
func ServeCheckpointVerifier(ctx context.Context, l net.Listener, db *sql.DB, cert tls.Certificate, ca *x509.CertPool) error {
	if ctx == nil || l == nil || db == nil {
		return ErrRunLeaseUnavailable
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		return ErrRunLeaseUnavailable
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := checkpointHostDB(checkCtx, db)
	cancel()
	if err != nil {
		return err
	}
	h := newRegistryCheckpointVerifierHandler(db)
	srv, err := checkpointHostServer(h, cert, ca)
	if err != nil {
		return err
	}
	limited := newCheckpointLimitedListener(l, checkpointHostConnections)
	defer func() { _ = limited.Close() }()
	return serveCheckpointHost(ctx, limited, srv, true)
}

func serveCheckpointHost(ctx context.Context, l net.Listener, srv *http.Server, useTLS bool) error {
	shutdownDone := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := srv.Shutdown(shutdown)
			if err != nil {
				_ = srv.Close()
			}
			shutdownDone <- err
		case <-serveDone:
			shutdownDone <- nil
		}
	}()
	var err error
	if useTLS {
		err = srv.ServeTLS(l, "", "")
	} else {
		err = srv.Serve(l)
	}
	close(serveDone)
	shutdownErr := <-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return shutdownErr
	}
	return err
}
