package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/ai-dev-control-plane/scheduler"
	"github.com/pressly/goose/v3"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func exerciseBoundWorker(t *testing.T, a, b *DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id := fmt.Sprintf("bound-%d", time.Now().UnixNano())
	if err := a.RegisterWorker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := a.EnrollWorkerInventory(ctx, id, "root", "fast"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	report := func(g, seq uint64, at time.Time, free uint64) scheduler.NLCBuildInventory {
		return scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: id, Sequence: seq, ObservedAtMS: at.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "root", FreeMiB: free}, Fast: scheduler.WorkerVolume{UUID: "fast", FreeMiB: free}}}
	}
	ev := func(g uint64) scheduler.WorkerInventoryEvidence {
		return scheduler.WorkerInventoryEvidence{NodeID: id, Generation: g, ObservedAt: time.Now().UTC(), Complete: true}
	}
	subject := "nlc.placement.inventory." + id
	r := report(1, 1, now, 61440)
	if err := a.AcceptBoundInventory(ctx, id, subject, r, ev(1)); err != nil {
		t.Fatal(err)
	}
	if err := b.AcceptBoundInventory(ctx, id, subject, r, ev(1)); err == nil {
		t.Fatal("replayed cursor")
	}
	if err := a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("test command"))
	hash := hex.EncodeToString(digest[:])
	if err := a.ReserveBoundDispatch(ctx, id, "old", 2, hash, 1, 1); err == nil {
		t.Fatal("used previous generation observation")
	}
	r = report(2, 2, now, 61440)
	if err := a.AcceptBoundInventory(ctx, id, subject, r, ev(2)); err != nil {
		t.Fatal(err)
	}
	if err := b.AcceptBoundInventory(ctx, id, subject, report(2, 1, now, 61440), ev(2)); err == nil {
		t.Fatal("older cursor accepted")
	}
	unsafe := report(2, 3, now, 61440)
	unsafe.Healthy = false
	if err := a.AcceptBoundInventory(ctx, id, subject, unsafe, ev(2)); err == nil {
		t.Fatal("accepted unhealthy report")
	}
	if err := b.AcceptBoundInventory(ctx, id, subject, report(2, 3, now, 61440), ev(2)); err == nil {
		t.Fatal("unsafe cursor replay reenabled worker")
	}
	if err := a.ReserveBoundDispatch(ctx, id, "unhealthy", 2, hash, 1, 1); err == nil {
		t.Fatal("unsafe report did not revoke admission")
	}
	if err := a.AcceptBoundInventory(ctx, id, subject, report(2, 4, now, 61440), ev(2)); err != nil {
		t.Fatal(err)
	}
	if err := a.ReserveBoundDispatch(ctx, id, "job", 2, hash, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := a.StartWorkerDispatch(ctx, id, "job", 2); err == nil {
		t.Fatal("legacy bypass")
	}
	if err := a.RedeemBoundDispatch(ctx, id, "job", 2, hex.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("wrong command digest")
	}
	if err := a.RedeemBoundDispatch(ctx, "other", "job", 2, hash); err == nil {
		t.Fatal("wrong worker")
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, p := range []*DB{a, b} {
		wg.Add(1)
		go func(p *DB) { defer wg.Done(); <-start; errs <- p.RedeemBoundDispatch(ctx, id, "job", 2, hash) }(p)
	}
	close(start)
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("redemption winners: %d", success)
	}
	if err := b.RedeemBoundDispatch(ctx, id, "job", 2, hash); err == nil {
		t.Fatal("replayed redemption")
	}
	if err := a.TransitionBoundWorker(ctx, id, 2, scheduler.WorkerDraining); err != nil {
		t.Fatal(err)
	}
	if err := a.AcceptBoundInventory(ctx, id, subject, report(3, 5, now, 61440), ev(3)); err != nil {
		t.Fatal(err)
	}
	if err := b.TransitionBoundWorker(ctx, id, 3, scheduler.WorkerMaintenance); err == nil {
		t.Fatal("lost outstanding claim")
	}
	if err := a.FinishWorkerDispatch(ctx, id, "job", 2, true); err != nil {
		t.Fatal(err)
	}
	if err := b.TransitionBoundWorker(ctx, id, 3, scheduler.WorkerMaintenance); err != nil {
		t.Fatal(err)
	}
}
func TestBoundWorkerSQLite(t *testing.T) {
	url := "file:" + filepath.Join(t.TempDir(), "bound.db")
	a, e := New(url)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	b, e := New(url)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	exerciseBoundWorker(t, a, b)
}
func TestBoundWorkerPostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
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
	exerciseBoundWorker(t, a, b)
}

func exerciseBoundRollback(t *testing.T, a *DB) {
	t.Helper()
	ctx := context.Background()
	if err := goose.SetDialect(gooseDialect(a.Driver)); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(a.DB, "migrations", 26); err != nil {
		t.Fatal(err)
	}
	if err := a.RunMigrations("migrations"); err != nil {
		t.Fatal(err)
	}
	id := "rollback-fixture"
	if err := a.RegisterWorker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := a.EnrollWorkerInventory(ctx, id, "root", "fast"); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(a.DB, "migrations", 26); err == nil {
		t.Fatal("rollback silently discarded enrollment")
	}
	var n int
	if err := a.QueryRow("SELECT COUNT(*) FROM worker_inventory_bindings WHERE worker_id=$1", id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("enrollment lost: %d %v", n, err)
	}
}
func TestBoundRollbackSQLite(t *testing.T) {
	a, e := New("file:" + filepath.Join(t.TempDir(), "rollback.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseBoundRollback(t, a)
}

func TestBoundRollbackPostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	if e := validateEvidenceMergeTestDSN(dsn); e != nil {
		t.Fatal(e)
	}
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = requireEvidenceMergeTestDatabase(context.Background(), a); e != nil {
		t.Fatal(e)
	}
	a.SetMaxOpenConns(1)
	schema := fmt.Sprintf("bound_rollback_%d", time.Now().UnixNano())
	if _, e = a.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Exec("SET search_path TO " + schema); e != nil {
		t.Fatal(e)
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseBoundRollback(t, a)
}
