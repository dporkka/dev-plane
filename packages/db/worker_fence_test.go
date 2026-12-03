package db

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
)

func exerciseWorkerFence(t *testing.T, a, b *DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	policy := scheduler.WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	worker := fmt.Sprintf("worker-%d", time.Now().UnixNano())
	if err := a.RegisterWorker(ctx, worker); err != nil {
		t.Fatal(err)
	}
	obs := func(g uint64) scheduler.WorkerObservation {
		return scheduler.WorkerObservation{WorkerID: worker, Generation: g, ObservedAt: time.Now().UTC(), PrimaryFreeMiB: 61440, FastFreeMiB: 61440, InventoryComplete: true}
	}
	if err := a.TransitionWorker(ctx, worker, scheduler.WorkerReady, obs(1), policy); err != nil {
		t.Fatal(err)
	}
	// Both requests individually fit; only one fits after aggregate reservation.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, pool := range []*DB{a, b} {
		wg.Add(1)
		go func(i int, pool *DB) {
			defer wg.Done()
			<-start
			results <- pool.ReserveWorkerDispatch(ctx, worker, fmt.Sprintf("r%d", i), obs(2), policy, 25000, 20000)
		}(i, pool)
	}
	close(start)
	wg.Wait()
	close(results)
	n := 0
	for err := range results {
		if err == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected exactly one admission, got %d", n)
	}
	var id string
	if err := a.QueryRowContext(ctx, "SELECT reservation_id FROM worker_dispatch_reservations WHERE worker_id=$1", worker).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := b.TransitionWorker(ctx, worker, scheduler.WorkerDraining, obs(2), policy); err != nil {
		t.Fatal(err)
	}
	if err := a.StartWorkerDispatch(ctx, worker, id, 2); err == nil {
		t.Fatal("stale dispatch after drain")
	}
	if err := b.TransitionWorker(ctx, worker, scheduler.WorkerMaintenance, obs(3), policy); err == nil {
		t.Fatal("maintenance with unresolved reservation")
	}
	if err := a.FinishWorkerDispatch(ctx, worker, id, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := b.TransitionWorker(ctx, worker, scheduler.WorkerMaintenance, obs(3), policy); err != nil {
		t.Fatal(err)
	}
	o := obs(4)
	o.MaintenanceComplete = true
	if err := a.TransitionWorker(ctx, worker, scheduler.WorkerRecovering, o, policy); err != nil {
		t.Fatal(err)
	}
	if err := b.TransitionWorker(ctx, worker, scheduler.WorkerReady, obs(5), policy); err != nil {
		t.Fatal(err)
	}
	if err := a.ReserveWorkerDispatch(ctx, worker, "live", obs(6), policy, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := b.StartWorkerDispatch(ctx, worker, "live", 6); err != nil {
		t.Fatal(err)
	}
	if err := a.StartWorkerDispatch(ctx, worker, "live", 6); err == nil {
		t.Fatal("replayed dispatch")
	}
	if err := a.FinishWorkerDispatch(ctx, worker, "live", 6, false); err == nil {
		t.Fatal("cancelled a dispatched workload")
	}
	if err := b.TransitionWorker(ctx, worker, scheduler.WorkerDraining, obs(6), policy); err != nil {
		t.Fatal(err)
	}
	if err := a.TransitionWorker(ctx, worker, scheduler.WorkerMaintenance, obs(7), policy); err == nil {
		t.Fatal("forgot durable running claim")
	}
	if err := b.FinishWorkerDispatch(ctx, worker, "live", 6, true); err != nil {
		t.Fatal(err)
	}
	if err := a.TransitionWorker(ctx, worker, scheduler.WorkerMaintenance, obs(7), policy); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerFenceSQLite(t *testing.T) {
	path := "file:" + filepath.Join(t.TempDir(), "worker.db")
	a, e := New(path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	b, e := New(path)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	exerciseWorkerFence(t, a, b)
}

func TestWorkerFencePostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL database")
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
	exerciseWorkerFence(t, a, b)
}

func TestWorkerFencePostgresRaceAndProcessRecovery(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL database")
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, p := range []*DB{a, b} {
		if e = requireEvidenceMergeTestDatabase(ctx, p); e != nil {
			t.Fatal(e)
		}
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	policy := scheduler.WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	newWorker := func(id string) func(uint64) scheduler.WorkerObservation {
		t.Helper()
		obs := func(g uint64) scheduler.WorkerObservation {
			return scheduler.WorkerObservation{WorkerID: id, Generation: g, ObservedAt: time.Now().UTC(), PrimaryFreeMiB: 61440, FastFreeMiB: 61440, InventoryComplete: true}
		}
		if e := a.RegisterWorker(ctx, id); e != nil {
			t.Fatal(e)
		}
		if e := a.TransitionWorker(ctx, id, scheduler.WorkerReady, obs(1), policy); e != nil {
			t.Fatal(e)
		}
		return obs
	}
	t.Run("drain races with dispatch", func(t *testing.T) {
		for i := 0; i < 12; i++ {
			id := fmt.Sprintf("race-%d-%d", time.Now().UnixNano(), i)
			obs := newWorker(id)
			if e := a.ReserveWorkerDispatch(ctx, id, "one", obs(2), policy, 1, 1); e != nil {
				t.Fatal(e)
			}
			begin := make(chan struct{})
			done := make(chan error, 1)
			drain := make(chan error, 1)
			go func() { <-begin; done <- a.StartWorkerDispatch(ctx, id, "one", 2) }()
			go func() { <-begin; drain <- b.TransitionWorker(ctx, id, scheduler.WorkerDraining, obs(2), policy) }()
			close(begin)
			dispatchErr := <-done
			if e := <-drain; e != nil {
				t.Fatal(e)
			}
			if e := b.TransitionWorker(ctx, id, scheduler.WorkerMaintenance, obs(3), policy); e == nil {
				t.Fatal("drain lost outstanding claim")
			}
			if e := a.StartWorkerDispatch(ctx, id, "one", 2); e == nil {
				t.Fatal("post-drain replay succeeded")
			}
			if e := a.FinishWorkerDispatch(ctx, id, "one", 2, dispatchErr == nil); e != nil {
				t.Fatal(e)
			}
			if e := b.TransitionWorker(ctx, id, scheduler.WorkerMaintenance, obs(3), policy); e != nil {
				t.Fatal(e)
			}
		}
	})
	t.Run("committed intent survives process exit; uncommitted write rolls back", func(t *testing.T) {
		id := fmt.Sprintf("crash-%d", time.Now().UnixNano())
		obs := newWorker(id)
		if e := a.ReserveWorkerDispatch(ctx, id, "child", obs(2), policy, 1, 1); e != nil {
			t.Fatal(e)
		}
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkerFenceChildProcess$")
		cmd.Env = append(os.Environ(), "DEVPLANE_FENCE_CHILD_WORKER="+id)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("child failed: %v %s", e, out)
		}
		// Child used its own pool and exited without deferred close or completion.
		if e := b.StartWorkerDispatch(ctx, id, "child", 2); e == nil {
			t.Fatal("replayed committed intent")
		}
		if e := b.TransitionWorker(ctx, id, scheduler.WorkerDraining, obs(2), policy); e != nil {
			t.Fatal(e)
		}
		if e := a.TransitionWorker(ctx, id, scheduler.WorkerMaintenance, obs(3), policy); e == nil {
			t.Fatal("crash lost committed claim")
		}
		if e := a.FinishWorkerDispatch(ctx, id, "child", 2, true); e != nil {
			t.Fatal(e)
		}
		if e := b.TransitionWorker(ctx, id, scheduler.WorkerMaintenance, obs(3), policy); e != nil {
			t.Fatal(e)
		}
	})
}

func TestWorkerFenceChildProcess(t *testing.T) {
	id := os.Getenv("DEVPLANE_FENCE_CHILD_WORKER")
	if id == "" {
		return
	}
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if e := validateEvidenceMergeTestDSN(dsn); e != nil {
		t.Fatal(e)
	}
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if e = requireEvidenceMergeTestDatabase(ctx, a); e != nil {
		t.Fatal(e)
	}
	if e = a.StartWorkerDispatch(ctx, id, "child", 2); e != nil {
		t.Fatal(e)
	}
	tx, e := a.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = lockWorker(ctx, tx, id); e != nil {
		t.Fatal(e)
	}
	// This uncommitted cancellation must not survive disconnect.
	if _, e = tx.ExecContext(ctx, "UPDATE worker_dispatch_reservations SET status='completed' WHERE worker_id=$1 AND reservation_id='child'", id); e != nil {
		t.Fatal(e)
	}
	os.Exit(0)
}
