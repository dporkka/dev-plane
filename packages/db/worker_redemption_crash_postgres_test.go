package db

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

// The child deliberately exits without closing its DB connection after the
// commit. No external command is launched by this fixture.
func TestBoundRedemptionCrashChild(t *testing.T) {
	id := os.Getenv("DEVPLANE_BOUND_CRASH_FIXTURE_ID")
	if id == "" {
		return
	}
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if e := validateEvidenceMergeTestDSN(dsn); e != nil {
		t.Fatal(e)
	}
	db, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if e = requireEvidenceMergeTestDatabase(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = db.RedeemBoundDispatch(ctx, id, "crash-job", 2, strings.Repeat("a", 64)); e != nil {
		t.Fatal(e)
	}
	os.Exit(42)
}

func TestBoundRedemptionControllerCrashPostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	if e := validateEvidenceMergeTestDSN(dsn); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = requireEvidenceMergeTestDatabase(ctx, a); e != nil {
		t.Fatal(e)
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	id := fmt.Sprintf("crash-fixture-%d", time.Now().UnixNano())
	if e = a.RegisterWorker(ctx, id); e != nil {
		t.Fatal(e)
	}
	if e = a.EnrollWorkerInventory(ctx, id, "root", "fast"); e != nil {
		t.Fatal(e)
	}
	observe := func(db *DB, g, seq uint64) {
		t.Helper()
		now := time.Now().UTC()
		r := scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: id, Sequence: seq, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "root", FreeMiB: 61440}, Fast: scheduler.WorkerVolume{UUID: "fast", FreeMiB: 61440}}}
		ev := scheduler.WorkerInventoryEvidence{NodeID: id, Generation: g, ObservedAt: now, Complete: true}
		if e := db.AcceptBoundInventory(ctx, id, "nlc.placement.inventory."+id, r, ev); e != nil {
			t.Fatal(e)
		}
	}
	observe(a, 1, 1)
	if e = a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady); e != nil {
		t.Fatal(e)
	}
	observe(a, 2, 2)
	digest := strings.Repeat("a", 64)
	if e = a.ReserveBoundDispatch(ctx, id, "crash-job", 2, digest, 1, 1); e != nil {
		t.Fatal(e)
	}
	if e = a.Close(); e != nil {
		t.Fatal(e)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBoundRedemptionCrashChild$")
	child.Env = append(os.Environ(), "DEVPLANE_BOUND_CRASH_FIXTURE_ID="+id)
	out, e := child.CombinedOutput()
	exit, ok := e.(*exec.ExitError)
	if !ok || exit.ExitCode() != 42 {
		t.Fatalf("child did not exit after commit: %v %s", e, out)
	}
	// A fresh controller pool must see the committed intent even though the
	// original process never recorded a launch or gracefully shut down.
	b, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if e = requireEvidenceMergeTestDatabase(ctx, b); e != nil {
		t.Fatal(e)
	}
	var state string
	if e = b.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id=$2", id, "crash-job").Scan(&state); e != nil || state != "dispatched" {
		t.Fatalf("state=%s err=%v", state, e)
	}
	if e = b.RedeemBoundDispatch(ctx, id, "crash-job", 2, digest); e == nil {
		t.Fatal("automatic replay accepted")
	}
	if e = b.FinishWorkerDispatch(ctx, id, "crash-job", 2, false); e == nil {
		t.Fatal("dispatched intent cancelled without proof")
	}
	if e = b.TransitionBoundWorker(ctx, id, 2, scheduler.WorkerDraining); e != nil {
		t.Fatal(e)
	}
	observe(b, 3, 3)
	if e = b.TransitionBoundWorker(ctx, id, 3, scheduler.WorkerMaintenance); e == nil {
		t.Fatal("maintenance ignored unresolved intent")
	}
}
