package budget

import (
	"context"
	"database/sql"
	"errors"
	"github.com/ai-dev-control-plane/api/internal/modelrouter"
	_ "github.com/lib/pq"
	"github.com/pressly/goose/v3"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	attemptOrg     = "a0000000-0000-4000-8000-000000000001"
	attemptUser    = "a0000000-0000-4000-8000-000000000002"
	attemptProject = "a0000000-0000-4000-8000-000000000003"
	attemptRepo    = "a0000000-0000-4000-8000-000000000004"
	attemptTask    = "a0000000-0000-4000-8000-000000000005"
	attemptRun     = "a0000000-0000-4000-8000-000000000006"
)

var attemptPin = strings.Repeat("a", 64)

func attemptDB(t *testing.T) *sql.DB {
	t.Helper()
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "attempt.db")+"?_foreign_keys=on&_busy_timeout=5000")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	raw, e := os.ReadFile("../../../../packages/db/schema.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(string(raw)); e != nil {
		t.Fatal(e)
	}
	seedAttemptDB(t, db)
	return db
}
func seedAttemptDB(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, q := range []string{
		"INSERT INTO organizations(id,name,slug) VALUES ('" + attemptOrg + "','A','a')",
		"INSERT INTO users(id,organization_id,email) VALUES ('" + attemptUser + "','" + attemptOrg + "','fixture@example.invalid')",
		"INSERT INTO projects(id,organization_id,name,slug) VALUES ('" + attemptProject + "','" + attemptOrg + "','A','a')",
		"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('" + attemptRepo + "','" + attemptProject + "','example','a','example/a','https://example.invalid/a')",
		"INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES ('" + attemptTask + "','" + attemptProject + "','" + attemptRepo + "','" + attemptUser + "','Fixture')",
		"INSERT INTO agent_runs(id,task_id,status) VALUES ('" + attemptRun + "','" + attemptTask + "','running')",
	} {
		if _, e := db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
}
func insertAttemptAuthority(t *testing.T, db *sql.DB, budgetCap int64, maxAttempts int) {
	t.Helper()
	if _, e := db.Exec("INSERT INTO model_attempt_authorities(run_id,organization_id,policy_sha256,max_spend_microusd,max_attempts) VALUES($1,$2,$3,$4,$5)", attemptRun, attemptOrg, attemptPin, budgetCap, maxAttempts); e != nil {
		t.Fatal(e)
	}
}
func TestAttemptLedgerDeniesMissingZeroWrongScopeAndRevoked(t *testing.T) {
	db := attemptDB(t)
	ctx := context.Background()
	l := NewRunAttemptLedger(db, attemptOrg, attemptRun, attemptPin)
	if _, e := l.Reserve(ctx, "fixture", "model", 1); e == nil {
		t.Fatal("missing authority")
	}
	insertAttemptAuthority(t, db, 0, 3)
	if _, e := l.Reserve(ctx, "fixture", "model", 1); e == nil {
		t.Fatal("zero budget authorized")
	}
	if _, e := db.Exec("UPDATE model_attempt_authorities SET max_spend_microusd=30 WHERE run_id=$1", attemptRun); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []*RunAttemptLedger{NewRunAttemptLedger(nil, attemptOrg, attemptRun, attemptPin), NewRunAttemptLedger(db, "b0000000-0000-4000-8000-000000000001", attemptRun, attemptPin), NewRunAttemptLedger(db, attemptOrg, attemptRun, strings.Repeat("b", 64))} {
		if _, e := bad.Reserve(ctx, "fixture", "model", 1); e == nil {
			t.Fatal("invalid scope")
		}
	}
	if _, e := l.Reserve(ctx, "fixture", "model", 0); e == nil {
		t.Fatal("zero quote")
	}
	id, e := l.Reserve(ctx, "fixture", "model", 10)
	if e != nil {
		t.Fatal(e)
	}
	if e = l.Record(ctx, id, "unknown"); e != nil {
		t.Fatal(e)
	}
	if e = l.Record(ctx, id, "succeeded"); e == nil {
		t.Fatal("rewrote outcome")
	}
	if _, e = db.Exec("UPDATE model_attempt_authorities SET revoked_at=CURRENT_TIMESTAMP WHERE run_id=$1", attemptRun); e != nil {
		t.Fatal(e)
	}
	if _, e = l.Reserve(ctx, "fixture", "model", 1); e == nil {
		t.Fatal("revoked authority")
	}
	var count int
	var amount int64
	if e = db.QueryRow("SELECT attempts_reserved, reserved_microusd FROM model_attempt_authorities WHERE run_id=$1", attemptRun).Scan(&count, &amount); e != nil || count != 1 || amount != 10 {
		t.Fatal(count, amount, e)
	}
}
func TestAttemptLedgerConcurrentReservationNeverExceedsCap(t *testing.T) {
	checkAttemptConcurrent(t, attemptDB(t))
}
func checkAttemptConcurrent(t *testing.T, db *sql.DB) {
	t.Helper()
	insertAttemptAuthority(t, db, 30, 3)
	l := NewRunAttemptLedger(db, attemptOrg, attemptRun, attemptPin)
	var wg sync.WaitGroup
	out := make(chan string, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for retry := 0; retry < 5; retry++ {
				id, e := l.Reserve(context.Background(), "fixture", "model", 10)
				if e == nil {
					out <- id
					return
				}
			}
		}()
	}
	wg.Wait()
	close(out)
	ids := map[string]bool{}
	for id := range out {
		if ids[id] {
			t.Fatal("duplicate attempt id")
		}
		ids[id] = true
	}
	if len(ids) != 3 {
		t.Fatalf("reserved %d, want 3", len(ids))
	}
	var n int
	var amount int64
	if e := db.QueryRow("SELECT COUNT(*),SUM(reserved_microusd) FROM model_provider_attempts").Scan(&n, &amount); e != nil || n != 3 || amount != 30 {
		t.Fatal(n, amount, e)
	}
	if _, e := l.Reserve(context.Background(), "fixture", "model", 1); e == nil {
		t.Fatal("exhausted cap")
	}
	for id := range ids {
		if e := l.Record(context.Background(), id, "unknown"); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := l.Reserve(context.Background(), "fixture", "model", 1); e == nil {
		t.Fatal("unknown outcome refunded")
	}
}

func TestAttemptLedgerRollsBackAndDeniesInactiveRun(t *testing.T) {
	db := attemptDB(t)
	insertAttemptAuthority(t, db, 30, 3)
	l := NewRunAttemptLedger(db, attemptOrg, attemptRun, attemptPin)
	ctx := context.Background()
	if _, e := db.Exec("CREATE TRIGGER reject_attempt BEFORE INSERT ON model_provider_attempts BEGIN SELECT RAISE(ABORT,'injected'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := l.Reserve(ctx, "fixture", "model", 10); e == nil {
		t.Fatal("unexpected insert success")
	}
	var amount int64
	var count int
	if e := db.QueryRow("SELECT reserved_microusd,attempts_reserved FROM model_attempt_authorities").Scan(&amount, &count); e != nil || amount != 0 || count != 0 {
		t.Fatal(amount, count, e)
	}
	if _, e := db.Exec("DROP TRIGGER reject_attempt"); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("UPDATE agent_runs SET status='completed'"); e != nil {
		t.Fatal(e)
	}
	if _, e := l.Reserve(ctx, "fixture", "model", 10); e == nil {
		t.Fatal("inactive run authorized")
	}
}

func TestAttemptLedgerConcurrentPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_ATTEMPT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires explicitly provisioned local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_attempt_test" {
		t.Fatal("refusing non-disposable PostgreSQL URL")
	}
	db, e := sql.Open("postgres", raw)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if e = goose.SetDialect("postgres"); e != nil {
		t.Fatal(e)
	}
	if e = goose.Up(db, "../../../../packages/db/migrations"); e != nil {
		t.Fatal(e)
	}
	seedAttemptDB(t, db)
	checkAttemptConcurrent(t, db)
}

type ledgerBoundedFixture struct {
	t     *testing.T
	db    *sql.DB
	calls int
}

func (p *ledgerBoundedFixture) Name() string      { return "fixture" }
func (p *ledgerBoundedFixture) IsAvailable() bool { return true }
func (p *ledgerBoundedFixture) Models() []modelrouter.ModelInfo {
	return []modelrouter.ModelInfo{{Name: "fixture-model", Provider: "fixture", MaxContext: 4096, CodingStrength: 10}}
}
func (p *ledgerBoundedFixture) MaxAttemptCostMicrousd(modelrouter.CallRequest) (int64, error) {
	return 10, nil
}
func (p *ledgerBoundedFixture) Call(ctx context.Context, _ modelrouter.CallRequest) (*modelrouter.CallResult, error) {
	p.calls++
	var n int
	var amount int64
	if e := p.db.QueryRowContext(ctx, "SELECT COUNT(*),SUM(reserved_microusd) FROM model_provider_attempts WHERE outcome='reserved'").Scan(&n, &amount); e != nil || n != 1 || amount != 10 {
		p.t.Fatal("call before durable reservation", n, amount, e)
	}
	return nil, errors.New("synthetic uncertain result")
}

func TestAttemptLedgerGuardedRouterIntegration(t *testing.T) {
	db := attemptDB(t)
	ctx := context.Background()
	p := &ledgerBoundedFixture{t: t, db: db}
	router := modelrouter.NewRouter(nil, p)
	l := NewRunAttemptLedger(db, attemptOrg, attemptRun, attemptPin)
	req := modelrouter.CallRequest{TaskType: modelrouter.TaskTypeCode, ContextSize: 100}
	if _, e := router.RouteCallGuarded(ctx, req, l); e == nil || p.calls != 0 {
		t.Fatal("missing authority dispatched")
	}
	// These values are entirely synthetic, not real spending permission.
	insertAttemptAuthority(t, db, 10, 1)
	if _, e := router.RouteCallGuarded(ctx, req, l); e == nil || p.calls != 1 {
		t.Fatal("expected one synthetic ambiguous attempt", e)
	}
	var outcome string
	if e := db.QueryRow("SELECT outcome FROM model_provider_attempts").Scan(&outcome); e != nil || outcome != "unknown" {
		t.Fatal(outcome, e)
	}
	if _, e := router.RouteCallGuarded(ctx, req, l); e == nil || p.calls != 1 {
		t.Fatal("exhausted budget dispatched")
	}
}
