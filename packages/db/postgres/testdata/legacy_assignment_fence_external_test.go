package db

import (
	"context"
	"errors"
	"github.com/lib/pq"
	"os"
	"strings"
	"testing"
)

func TestLegacyAssignmentFenceExternal(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_FENCE_LEGACY_URL")
	worker := os.Getenv("DEVPLANE_FENCE_LEGACY_WORKER")
	if dsn == "" || worker == "" {
		t.Fatal("fixture required")
	}
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	var name, role string
	if e = a.QueryRow("SELECT current_database(),session_user").Scan(&name, &role); e != nil || name != "devplane_fencequal" || role != "fence_fixture_legacy" {
		t.Fatal("wrong fixture")
	}
	ctx := context.Background()
	for _, op := range []func() error{
		func() error { return a.RedeemBoundDispatch(ctx, worker, "managed", 2, strings.Repeat("a", 64)) },
		func() error { return a.FinishWorkerDispatch(ctx, worker, "managed", 2, false) },
	} {
		e = op()
		var p *pq.Error
		if !errors.As(e, &p) || string(p.Code) != "42501" {
			t.Fatalf("expected restricted old binary SQL denial: %v", e)
		}
	}
	t.Log("actual #285 code rejected both redemption and cancellation by restricted login")
}
