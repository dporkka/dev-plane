package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/url"
	"testing"
	"time"
)

// The fixture uses a one-connection plaintext local relay, never a deployed
// database proxy. The hook runs only upon the complete frontend COMMIT query.
func checkpointFrontendCommit(ctx context.Context, t *testing.T, fixture *url.URL, hook func() (bool, error)) (*sql.DB, <-chan error) {
	t.Helper()
	if fixture == nil || fixture.Hostname() != "127.0.0.1" || fixture.Path != "/worker_checkpoint_test" || fixture.RawQuery != "sslmode=disable" || fixture.Port() == "" || hook == nil {
		t.Fatal("not disposable PostgreSQL fixture")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	result := make(chan error, 1)
	go func() { result <- relayFrontendCommit(ctx, l, fixture.Host, hook) }()
	v := *fixture
	v.Host = l.Addr().String()
	v.User = url.UserPassword("checkpoint_rpc_verifier", "fixture-only")
	db, err := sql.Open("postgres", v.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db, result
}

func relayFrontendCommit(ctx context.Context, l net.Listener, upstream string, hook func() (bool, error)) error {
	defer func() { _ = l.Close() }()
	client, err := l.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	_ = l.Close()
	server, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp4", upstream)
	if err != nil {
		return err
	}
	defer func() { _ = server.Close() }()
	deadline := time.Now().Add(8 * time.Second)
	if err = client.SetDeadline(deadline); err != nil {
		return err
	}
	if err = server.SetDeadline(deadline); err != nil {
		return err
	}
	copied := make(chan struct{})
	go func() { _, _ = io.Copy(client, server); _ = client.Close(); close(copied) }()
	defer func() { _ = client.Close(); _ = server.Close(); <-copied }()
	// libpq sslmode=disable sends an untyped startup packet, then typed messages.
	var startup [4]byte
	if _, err = io.ReadFull(client, startup[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(startup[:])
	if n < 8 || n > 64<<10 {
		return errors.New("invalid startup frame")
	}
	payload := make([]byte, int(n)-4)
	if _, err = io.ReadFull(client, payload); err != nil {
		return err
	}
	if binary.BigEndian.Uint32(payload[:4]) != 196608 {
		return errors.New("unexpected startup protocol")
	}
	if _, err = io.Copy(server, io.MultiReader(bytes.NewReader(startup[:]), bytes.NewReader(payload))); err != nil {
		return err
	}
	var header [5]byte
	for {
		if _, err = io.ReadFull(client, header[:]); err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(header[1:])
		if size < 4 || size > 8<<20 {
			return errors.New("invalid frontend frame")
		}
		payload = make([]byte, int(size)-4)
		if _, err = io.ReadFull(client, payload); err != nil {
			return err
		}
		if header[0] == 'Q' && bytes.Equal(payload, []byte("COMMIT\x00")) {
			forward, err := hook()
			if err != nil || !forward {
				return err
			}
			if _, err = io.Copy(server, io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(payload))); err != nil {
				return err
			}
			// Allow the real database response to reach the driver. Return when the
			// caller closes its single-connection pool.
			_, err = io.Copy(server, client)
			return err
		}
		if _, err = io.Copy(server, io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(payload))); err != nil {
			return err
		}
	}
}
