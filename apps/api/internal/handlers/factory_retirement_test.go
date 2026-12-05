package handlers

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

func TestFactoryRetirementPreservesEvidence(t *testing.T) {
	checkFactoryRetirement(t, factoryDraftDB(t), false)
}

func checkFactoryRetirement(t *testing.T, db *sql.DB, postgres bool) {
	t.Helper()
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker", now, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = h.recordFactorySyntheticEffect(ctx, req, prep, c, now, 1, []byte("fixture")); e != nil {
		t.Fatal(e)
	}
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, req, prep, reviewCreator); e == nil {
		t.Fatal("retirement without revocation")
	}
	// Hold a real PostgreSQL planning transaction open and prove the review
	// writer cannot commit a revocation across that fence. No sleep-based
	// inference: the second connection has an explicit cancellation deadline.
	if postgres {
		tx, _, err := h.factoryActivationTx(ctx, req, prep, c, now)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		blockedCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		_, _, err = h.persistFactoryReview(blockedCtx, reviewCreator, reviewOrg, reviewProject, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke")
		cancel()
		if err == nil {
			t.Fatal("revocation escaped active planning fence")
		}
		if err = tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		var n int
		if err = db.QueryRow("SELECT COUNT(*) FROM factory_specification_reviews WHERE decision='revoke'").Scan(&n); err != nil || n != 0 {
			t.Fatal(n, err)
		}
	}
	r := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, req, prep, reviewMember); e == nil {
		t.Fatal("member retired")
	}
	bad := req
	bad.OrganizationID = reviewMember
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, bad, prep, reviewCreator); e == nil {
		t.Fatal("cross tenant retired")
	}
	// A retained digest cannot stand in for recomputation of the supplied
	// preparation revision and its bindings.
	changed := req
	changed.Preview.BaseSHA = strings.Repeat("f", 40)
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, changed, prep, reviewCreator); e == nil {
		t.Fatal("changed base retired under original preview digest")
	}
	changed = req
	changed.Preview.Specification = append(append([]byte(nil), req.Preview.Specification...), ' ')
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, changed, prep, reviewCreator); e == nil {
		t.Fatal("changed specification bytes retired under original digest")
	}
	first, created, e := h.retireRevokedFactoryPreparation(ctx, req, prep, reviewCreator)
	if e != nil || !created || first.ID == "" {
		t.Fatal(first, created, e)
	}
	same, created, e := h.retireRevokedFactoryPreparation(ctx, req, prep, reviewCreator)
	if e != nil || created || same != first {
		t.Fatal(same, created, e)
	}
	if _, _, e = h.retireRevokedFactoryPreparation(ctx, req, prep, reviewAdmin); e == nil {
		t.Fatal("retirement actor changed")
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[0], "next", now.Add(time.Minute), time.Minute); e == nil {
		t.Fatal("retired claim")
	}
	if _, _, e = h.recordFactorySyntheticEffect(ctx, req, prep, c, now, 2, []byte("fixture")); e == nil {
		t.Fatal("retired effect")
	}
	for table, want := range map[string]int{"factory_preparation_retirements": 1, "factory_execution_preparations": 1, "factory_specification_reviews": 2, "work_items": 2, "factory_synthetic_effects": 1, "agent_runs": 0, "model_attempt_authorities": 0} {
		var n int
		if e = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
}

func TestFactoryRetirementPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_RETIREMENT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_retirement_test" {
		t.Fatal("refusing non-disposable database")
	}
	db, e := sql.Open("postgres", raw)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(4)
	if e = goose.SetDialect("postgres"); e != nil {
		t.Fatal(e)
	}
	if e = goose.Up(db, "../../../../packages/db/migrations"); e != nil {
		t.Fatal(e)
	}
	seedFactoryDraftDB(t, db)
	checkFactoryRetirement(t, db, true)
}
