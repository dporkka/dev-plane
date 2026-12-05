package agentrunner

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/ai-dev-control-plane/api/internal/capability"
	"github.com/ai-dev-control-plane/execution"
)

// Only run in an explicitly admitted disposable PostgreSQL instance.
// The database must be named approval_fixture and have no existing approvals
// table. No existing table is ever dropped or truncated.
func TestApprovalConsumptionPostgresFixture(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_APPROVAL_FIXTURE_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL approval fixture")
	}
	open := func() *sql.DB {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	first, second, observer := open(), open(), open()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var name string
	if err := first.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "approval_fixture" {
		t.Fatal("not an approval fixture database", err)
	}
	if _, err := first.ExecContext(ctx, `CREATE TABLE approvals (
 id TEXT PRIMARY KEY,agent_run_id TEXT,approval_type TEXT NOT NULL,response TEXT,
 responded_at TIMESTAMPTZ,expires_at TIMESTAMPTZ,metadata JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL,updated_at TIMESTAMPTZ NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	grant := execution.Grant{Operation: capability.OpWriteFile, Resource: "fixture.txt", Revision: "git-tree:fixture"}
	fixture := openAuthorityConsumptionDB(t)
	insertApprovedCapabilityGrant(t, fixture, "approval", "run", grant)
	var metadata string
	if err := fixture.QueryRow("SELECT metadata FROM approvals").Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	insert := func(id string, expiry time.Time) {
		t.Helper()
		if _, err := first.ExecContext(ctx, `INSERT INTO approvals (id,agent_run_id,approval_type,response,responded_at,expires_at,metadata,created_at,updated_at) VALUES ($1,'run',$2,'approved',CURRENT_TIMESTAMP,$3,$4,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, "capability:"+grant.Operation, expiry, metadata); err != nil {
			t.Fatal(err)
		}
	}
	insert("one", time.Now().Add(time.Minute))
	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, db := range []*sql.DB{first, second} {
		wg.Add(1)
		go func(db *sql.DB) {
			defer wg.Done()
			<-start
			ok, err := (&Runner{db: db}).consumeApprovedAuthority(ctx, "run", grant)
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
		t.Fatalf("expected one PostgreSQL winner, got %d", winners)
	}
	// A freshly connected runner must reject replay.
	if ok, err := (&Runner{db: open()}).consumeApprovedAuthority(ctx, "run", grant); err != nil || ok {
		t.Fatalf("PostgreSQL replay: %v %v", ok, err)
	}
	expiry := time.Now().Add(3 * time.Second)
	insert("late", expiry)
	var pid int
	if err := second.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	tx, err := first.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	var locked string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM approvals WHERE id='late' FOR UPDATE").Scan(&locked); err != nil {
		t.Fatal(err)
	}
	resultCh := make(chan result, 1)
	go func() {
		ok, err := (&Runner{db: second}).consumeApprovedAuthority(ctx, "run", grant)
		resultCh <- result{ok, err}
	}()
	// Observe the actual CAS waiting on a row lock, not an assumed sleep.
	deadline := time.Now().Add(2 * time.Second)
	for {
		var waiting bool
		if err := observer.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1 AND wait_event_type='Lock' AND query LIKE '%UPDATE approvals%')", pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("did not observe CAS lock wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(time.Until(expiry) + 100*time.Millisecond)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-resultCh:
		if r.err != nil || r.ok {
			t.Fatalf("approval admitted after lock-wait expiry: %v %v", r.ok, r.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	// Exact source selection uses the same durable CAS, without falling
	// back to another approval carrying identical authority metadata.
	grant = execution.Grant{Operation: privateSourceReadOperation, Resource: "policy:fixture", Revision: "signed-grant:fixture"}
	insertApprovedCapabilityGrant(t, fixture, "source", "run", grant)
	if err := fixture.QueryRow("SELECT metadata FROM approvals WHERE id='source'").Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	insert("source-exact", time.Now().Add(time.Minute))
	insert("source-sibling", time.Now().Add(time.Minute))
	results = make(chan result, 2)
	start = make(chan struct{})
	for _, db := range []*sql.DB{first, second} {
		wg.Add(1)
		go func(db *sql.DB) {
			defer wg.Done()
			<-start
			ok, err := (&Runner{db: db}).consumeExactApprovedAuthority(ctx, "run", "source-exact", grant)
			results <- result{ok, err}
		}(db)
	}
	close(start)
	wg.Wait()
	close(results)
	winners = 0
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.ok {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("exact source winners: %d", winners)
	}
	if ok, err := (&Runner{db: open()}).consumeExactApprovedAuthority(ctx, "run", "source-exact", grant); err != nil || ok {
		t.Fatalf("exact source replay: %v %v", ok, err)
	}
	var siblingUnconsumed bool
	if err := observer.QueryRowContext(ctx, "SELECT NOT (metadata ? 'authority_consumed_at') FROM approvals WHERE id='source-sibling'").Scan(&siblingUnconsumed); err != nil || !siblingUnconsumed {
		t.Fatalf("sibling consumed: %v %v", siblingUnconsumed, err)
	}

}
