package handlers

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
)

var errClaimCleanupFailure = errors.New("fixture rows close failure")

type claimCleanupConnector struct{}

func (claimCleanupConnector) Connect(context.Context) (driver.Conn, error) {
	return claimCleanupConn{}, nil
}
func (claimCleanupConnector) Driver() driver.Driver { return claimCleanupDriver{} }

type claimCleanupDriver struct{}

func (claimCleanupDriver) Open(string) (driver.Conn, error) { return claimCleanupConn{}, nil }

type claimCleanupConn struct{}

func (claimCleanupConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (claimCleanupConn) Close() error              { return nil }
func (claimCleanupConn) Begin() (driver.Tx, error) { return nil, errors.New("unexpected begin") }
func (claimCleanupConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &claimCleanupRows{}, nil
}

type claimCleanupRows struct{ delivered bool }

func (*claimCleanupRows) Columns() []string { return []string{"id", "metadata"} }
func (*claimCleanupRows) Close() error      { return errClaimCleanupFailure }
func (r *claimCleanupRows) Next(dest []driver.Value) error {
	if r.delivered {
		return io.EOF
	}
	r.delivered = true
	dest[0] = nil // Scanning NULL into the canonical string ID must fail.
	dest[1] = "{}"
	return nil
}
func TestSchedulerAdmissionPreservesScanAndCleanupErrors(t *testing.T) {
	db := sql.OpenDB(claimCleanupConnector{})
	defer db.Close()
	a := NewSchedulerAdmission(db, SchedulerCapacity{})
	_, _, err := a.loadRunningClaims(context.Background(), schedulerTaskRow{ID: "candidate", ProjectID: "project", RepositoryID: "repo"})
	if err == nil || !strings.Contains(err.Error(), "scan running scheduler claim") || !strings.Contains(err.Error(), "converting NULL to string") {
		t.Fatalf("original scan failure lost: %v", err)
	}
	if !errors.Is(err, errClaimCleanupFailure) {
		t.Fatalf("cleanup failure lost: %v", err)
	}
}
