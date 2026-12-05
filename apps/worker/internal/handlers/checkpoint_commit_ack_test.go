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

// Fixture-only plaintext PostgreSQL relay. Exactly one restricted local
// connection; no packet contents, authentication data or credentials logged.
// Drop the server's COMMIT CommandComplete frame after receiving it in full.
func checkpointDropCommitAck(ctx context.Context, t *testing.T, fixture *url.URL) (*sql.DB, <-chan error) {
	t.Helper()
	if fixture == nil || fixture.Hostname() != "127.0.0.1" || fixture.Path != "/worker_checkpoint_test" || fixture.RawQuery != "sslmode=disable" || fixture.Port() == "" {
		t.Fatal("not disposable PostgreSQL fixture")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	result := make(chan error, 1)
	go func() {
		result <- relayCheckpointCommitAck(ctx, l, fixture.Host)
	}()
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

func relayCheckpointCommitAck(ctx context.Context, l net.Listener, upstream string) error {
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
	go func() { _, _ = io.Copy(server, client); _ = server.Close(); close(copied) }()
	defer func() { _ = client.Close(); _ = server.Close(); <-copied }()
	var header [5]byte
	for {
		if _, err = io.ReadFull(server, header[:]); err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(header[1:])
		if size < 4 || size > 8<<20 {
			return errors.New("fixture backend frame outside bounds")
		}
		payload := make([]byte, int(size)-4)
		if _, err = io.ReadFull(server, payload); err != nil {
			return err
		}
		if header[0] == 'C' && bytes.Equal(payload, []byte("COMMIT\x00")) {
			return nil
		}
		if _, err = io.Copy(client, io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(payload))); err != nil {
			return err
		}
	}
}
