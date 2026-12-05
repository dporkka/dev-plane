package agentrunner

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/ai-dev-control-plane/api/internal/capability"
	"github.com/ai-dev-control-plane/execution"
)

// The row was eligible when read, but the final conditional mutation must
// also require the same run, operation and a still-live expiry.
func TestApprovalConsumptionRechecksScopeAndExpiryAtCAS(t *testing.T) {
	fixture := openAuthorityConsumptionDB(t)
	grant := execution.Grant{Operation: capability.OpWriteFile, Resource: "fixture.txt", Revision: "git-tree:fixture"}
	insertApprovedCapabilityGrant(t, fixture, "approval", "run", grant)
	var raw string
	if err := fixture.QueryRow("SELECT metadata FROM approvals").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT id, metadata, expires_at FROM approvals").WithArgs("run", "capability:"+grant.Operation, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id", "metadata", "expires_at"}).AddRow("approval", raw, nil))
	mock.ExpectExec("UPDATE approvals SET metadata = \\$1, updated_at = \\$2 WHERE id = \\$3 AND metadata = \\$4 AND response = 'approved' AND agent_run_id = \\$5 AND approval_type = \\$6 AND \\(expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP\\) AND expires_at IS NOT DISTINCT FROM \\$7").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "approval", raw, "run", "capability:"+grant.Operation, nil).WillReturnResult(sqlmock.NewResult(0, 0))
	consumed, err := (&Runner{db: db}).consumeApprovedAuthority(context.Background(), "run", grant)
	if err != nil || consumed {
		t.Fatalf("stale approval CAS must deny: consumed=%v err=%v", consumed, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestApprovalConsumptionConcurrentAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authority.sqlite")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=5000&_journal_mode=WAL")
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		return db
	}
	first := open()
	defer func() { _ = first.Close() }()
	if _, err := first.Exec(`CREATE TABLE approvals (
 id TEXT PRIMARY KEY,agent_run_id TEXT,approval_type TEXT NOT NULL,response TEXT,
 responded_at TIMESTAMP,expires_at TIMESTAMP,metadata TEXT NOT NULL DEFAULT '{}',
 created_at TIMESTAMP NOT NULL,updated_at TIMESTAMP NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	grant := execution.Grant{Operation: capability.OpWriteFile, Resource: "fixture.txt", Revision: "git-tree:fixture"}
	insertApprovedCapabilityGrant(t, first, "approval", "run", grant)
	if _, err := first.Exec("UPDATE approvals SET expires_at = ?", time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	second := open()
	defer func() { _ = second.Close() }()
	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, db := range []*sql.DB{first, second} {
		wg.Add(1)
		go func(db *sql.DB) {
			defer wg.Done()
			<-start
			ok, err := (&Runner{db: db}).consumeApprovedAuthority(context.Background(), "run", grant)
			results <- result{ok, err}
		}(db)
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.ok {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("expected one durable winner, got %d", winners)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := open()
	defer func() { _ = reopened.Close() }()
	if ok, err := (&Runner{db: reopened}).consumeApprovedAuthority(context.Background(), "run", grant); err != nil || ok {
		t.Fatalf("replayed after reopen: %v %v", ok, err)
	}
	var metadata string
	if err := reopened.QueryRow("SELECT metadata FROM approvals WHERE id='approval'").Scan(&metadata); err != nil || !strings.Contains(metadata, "authority_consumed_at") {
		t.Fatal("durable consumption receipt absent", err)
	}
}
