package handlers

import (
	"context"
	"database/sql"
	"github.com/pressly/goose/v3"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestFactorySyntheticEffectFencedReplay(t *testing.T) {
	checkFactorySyntheticEffect(t, factoryDraftDB(t))
}

func checkFactorySyntheticEffect(t *testing.T, db *sql.DB) {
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
	first, replayed, e := h.recordFactorySyntheticEffect(ctx, req, prep, c, now, 1, []byte("fixture"))
	if e != nil || replayed {
		t.Fatal(first, replayed, e)
	}
	same, replayed, e := h.recordFactorySyntheticEffect(ctx, req, prep, c, now, 1, []byte("fixture"))
	if e != nil || !replayed || first != same {
		t.Fatal(same, replayed, e)
	}
	if _, _, e = h.recordFactorySyntheticEffect(ctx, req, prep, c, now, 1, []byte("changed")); e == nil {
		t.Fatal("changed operation replay accepted")
	}
	next, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-next", now.Add(time.Minute), time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = h.recordFactorySyntheticEffect(ctx, req, prep, c, now.Add(time.Minute), 2, []byte("fixture")); e == nil {
		t.Fatal("stale effect admitted")
	}
	same, replayed, e = h.recordFactorySyntheticEffect(ctx, req, prep, next, now.Add(time.Minute), 1, []byte("fixture"))
	if e != nil || !replayed || same != first {
		t.Fatal(same, replayed, e)
	}
	r := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	if _, _, e = h.recordFactorySyntheticEffect(ctx, req, prep, next, now.Add(time.Minute), 2, []byte("fixture")); e == nil {
		t.Fatal("revoked effect admitted")
	}
	for table, want := range map[string]int{"factory_synthetic_effects": 1, "agent_runs": 0, "model_attempt_authorities": 0} {
		var n int
		if e = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
}

func TestFactorySyntheticEffectPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_EFFECT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_effect_test" {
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
	checkFactorySyntheticEffect(t, db)
}
