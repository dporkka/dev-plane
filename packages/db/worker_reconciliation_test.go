package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

func exerciseUnresolvedBoundDispatch(t *testing.T, a, b *DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id := fmt.Sprintf("reconcile-%d", time.Now().UnixNano())
	if err := a.RegisterWorker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := a.EnrollWorkerInventory(ctx, id, "root", "fast"); err != nil {
		t.Fatal(err)
	}
	observe := func(g, seq uint64) {
		t.Helper()
		now := time.Now().UTC()
		r := scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: id, Sequence: seq, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "root", FreeMiB: 61440}, Fast: scheduler.WorkerVolume{UUID: "fast", FreeMiB: 61440}}}
		e := scheduler.WorkerInventoryEvidence{NodeID: id, Generation: g, ObservedAt: now, Complete: true}
		if err := a.AcceptBoundInventory(ctx, id, "nlc.placement.inventory."+id, r, e); err != nil {
			t.Fatal(err)
		}
	}
	observe(1, 1)
	if err := a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady); err != nil {
		t.Fatal(err)
	}
	observe(2, 2)
	digest := strings.Repeat("a", 64)
	for _, job := range []string{"a-intent", "b-reserved", "c-completed", "d-cancelled"} {
		if err := a.ReserveBoundDispatch(ctx, id, job, 2, digest, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, job := range []string{"a-intent", "c-completed"} {
		if err := a.RedeemBoundDispatch(ctx, id, job, 2, digest); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.FinishWorkerDispatch(ctx, id, "c-completed", 2, true); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishWorkerDispatch(ctx, id, "d-cancelled", 2, false); err != nil {
		t.Fatal(err)
	}
	if err := a.TransitionBoundWorker(ctx, id, 2, scheduler.WorkerDraining); err != nil {
		t.Fatal(err)
	}
	observe(3, 3)
	rows, err := b.ListUnresolvedBoundDispatch(ctx, id, "", 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("page1: %+v %v", rows, err)
	}
	r := rows[0]
	if r.WorkerID != id || r.ReservationID != "a-intent" || r.Generation != 2 || r.CurrentGeneration != 3 || r.Status != "dispatched" || r.CommandSHA256 != digest || r.PrimaryMiB != 1 || r.FastMiB != 1 || r.NotAfterMS <= 0 {
		t.Fatalf("incorrect committed intent %+v", r)
	}
	rows, err = b.ListUnresolvedBoundDispatch(ctx, id, r.ReservationID, 1)
	if err != nil || len(rows) != 1 || rows[0].ReservationID != "b-reserved" || rows[0].Status != "reserved" {
		t.Fatalf("page2: %+v %v", rows, err)
	}
	rows, err = b.ListUnresolvedBoundDispatch(ctx, id, "b-reserved", 1)
	if err != nil || len(rows) != 0 {
		t.Fatalf("terminal rows included: %+v %v", rows, err)
	}
	rows, err = b.ListUnresolvedBoundDispatch(ctx, "other-fixture", "", 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("cross-worker rows: %+v %v", rows, err)
	}
	for _, limit := range []int{0, -1, 101} {
		if _, err = b.ListUnresolvedBoundDispatch(ctx, id, "", limit); err == nil {
			t.Fatal("invalid limit accepted")
		}
	}
	if _, err = b.ListUnresolvedBoundDispatch(ctx, "", "", 1); err == nil {
		t.Fatal("missing worker accepted")
	}
	if _, err = b.ListUnresolvedBoundDispatch(ctx, id, " "+id, 1); err == nil {
		t.Fatal("invalid cursor accepted")
	}
	if err := a.TransitionBoundWorker(ctx, id, 3, scheduler.WorkerMaintenance); err == nil {
		t.Fatal("read model released unresolved intent")
	}
	if err := a.RedeemBoundDispatch(ctx, id, "a-intent", 2, digest); err == nil {
		t.Fatal("read model enabled replay")
	}
}

func TestUnresolvedBoundDispatchSQLite(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "reconcile.db")
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	b, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	exerciseUnresolvedBoundDispatch(t, a, b)
}
func TestUnresolvedBoundDispatchPostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	if e := validateEvidenceMergeTestDSN(dsn); e != nil {
		t.Fatal(e)
	}
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	for _, p := range []*DB{a, b} {
		if e = requireEvidenceMergeTestDatabase(context.Background(), p); e != nil {
			t.Fatal(e)
		}
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseUnresolvedBoundDispatch(t, a, b)
}
