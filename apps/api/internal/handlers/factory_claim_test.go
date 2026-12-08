package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

func preparedClaimFixture(t *testing.T, db *sql.DB) (*Handler, factoryAdmissionRequest, string) {
	t.Helper()
	h, req := admissionFixture(t, db)
	r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "approve", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var approved factoryReviewReceipt
	if e := json.Unmarshal(r.Body.Bytes(), &approved); e != nil {
		t.Fatal(e)
	}
	req.ApprovalID = approved.ID
	receipt, created, e := h.prepareFactoryAdmission(context.Background(), req)
	if e != nil || !created {
		t.Fatal(receipt, created, e)
	}
	return h, req, receipt.ID
}

func TestFactoryPromotionAndFencedClaim(t *testing.T) {
	checkFactoryPromotionAndFencedClaim(t, factoryDraftDB(t))
}
func checkFactoryPromotionAndFencedClaim(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, e := h.promoteFactoryWork(ctx, req, req.ApprovalID); e == nil {
		t.Fatal("wrong preparation accepted")
	}
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil || len(ids) != 2 {
		t.Fatal(ids, e)
	}
	replay, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil || len(replay) != 2 || replay[0] != ids[0] || replay[1] != ids[1] {
		t.Fatal(replay, e)
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[1], "worker-a", now, time.Minute); e == nil {
		t.Fatal("pending dependency allowed")
	}
	c, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-a", now, time.Minute)
	if e != nil || c.Generation != 1 || c.ExecutionAuthorized {
		t.Fatal(c, e)
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[0], "worker-b", now, time.Minute); e == nil {
		t.Fatal("double claim")
	}
	if e = h.checkFactoryClaim(ctx, req, prep, c, now); e != nil {
		t.Fatal(e)
	}
	if e = h.checkFactoryClaim(ctx, req, prep, c, now.Add(time.Minute)); e == nil {
		t.Fatal("expired lease accepted")
	}
	next, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-b", now.Add(time.Minute), time.Minute)
	if e != nil || next.Generation != 2 {
		t.Fatal(next, e)
	}
	if e = h.checkFactoryClaim(ctx, req, prep, c, now.Add(time.Minute)); e == nil {
		t.Fatal("stale generation accepted")
	}
	bad := next
	bad.Generation++
	if e = h.checkFactoryClaim(ctx, req, prep, bad, now.Add(time.Minute)); e == nil {
		t.Fatal("forged generation accepted")
	}
	r := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	if e = h.checkFactoryClaim(ctx, req, prep, next, now.Add(time.Minute)); e == nil {
		t.Fatal("revoked lease accepted")
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[0], "worker-c", now.Add(2*time.Minute), time.Minute); e == nil {
		t.Fatal("revoked reclaim accepted")
	}
	for table, want := range map[string]int{"work_items": 2, "tasks": 0, "agent_runs": 0, "model_attempt_authorities": 0} {
		var n int
		if e = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
}

func TestFactoryClaimConcurrentSQLite(t *testing.T) {
	checkFactoryClaimConcurrent(t, factoryDraftDB(t))
}
func checkFactoryClaimConcurrent(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	out := make(chan factoryClaimReceipt, 8)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker", now, time.Minute)
			if e == nil {
				out <- c
			}
		}()
	}
	wg.Wait()
	close(out)
	if len(out) != 1 {
		t.Fatal("successful claims", len(out))
	}
	winner := <-out
	if e = h.checkFactoryClaim(ctx, req, prep, winner, now); e != nil {
		t.Fatal("winner lease not durable", e)
	}
	next, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-next", now.Add(time.Minute), time.Minute)
	if e != nil || next.Generation != winner.Generation+1 {
		t.Fatal(next, e)
	}
	if e = h.checkFactoryClaim(ctx, req, prep, winner, now.Add(time.Minute)); e == nil {
		t.Fatal("stale lease accepted")
	}
	if e = h.checkFactoryClaim(ctx, req, prep, next, now.Add(time.Minute)); e != nil {
		t.Fatal("new lease not durable", e)
	}

	if _, e = db.Exec("UPDATE work_items SET state='landed' WHERE id=$1", ids[0]); e != nil {
		t.Fatal(e)
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[1], "worker", now, time.Minute); e == nil {
		t.Fatal("unverified dependency completion accepted")
	}
}

func TestFactoryClaimPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_CLAIM_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_claim_test" {
		t.Fatal("refusing non-disposable database")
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
	seedFactoryDraftDB(t, db)
	checkFactoryClaimConcurrent(t, db)
}

func TestFactoryPromotionRollbackAndClaimIntegrity(t *testing.T) {
	db := factoryDraftDB(t)
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	if _, e := db.Exec("CREATE TRIGGER reject_second_work BEFORE INSERT ON work_items WHEN (SELECT COUNT(*) FROM work_items)>0 BEGIN SELECT RAISE(ABORT,'injected'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := h.promoteFactoryWork(ctx, req, prep); e == nil {
		t.Fatal("partial promotion succeeded")
	}
	var n int
	if e := db.QueryRow("SELECT COUNT(*) FROM work_items").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if _, e := db.Exec("DROP TRIGGER reject_second_work"); e != nil {
		t.Fatal(e)
	}
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker", now, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("UPDATE work_items SET lease_until=$1 WHERE id=$2", now.Add(3*time.Minute), ids[0]); e != nil {
		t.Fatal(e)
	}
	if e = h.checkFactoryClaim(ctx, req, prep, c, now); e == nil {
		t.Fatal("lease column drift accepted")
	}
}
