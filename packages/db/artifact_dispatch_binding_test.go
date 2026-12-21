package db

import (
	"context"
	"fmt"
	"github.com/ai-dev-control-plane/scheduler"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func exerciseArtifactRunBinding(t *testing.T, a *DB, maintenance ...bool) {
	t.Helper()
	ctx := context.Background()
	id := fmt.Sprintf("artifact-bind-%d", time.Now().UnixNano())
	// Stable UUIDs within the dedicated test database, randomized per test.
	ids := make([]string, 9)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012x", (uint64(time.Now().UnixNano())+uint64(i))&0xffffffffffff)
	}
	org, user, project, repo, task, run, run2 := ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6]
	exec := func(s string, args ...any) {
		t.Helper()
		if _, e := a.ExecContext(ctx, s, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO organizations(id,name,slug) VALUES($1,'fixture',$2)", org, id)
	exec("INSERT INTO users(id,organization_id,email) VALUES($1,$2,$3)", user, org, id+"@example.invalid")
	exec("INSERT INTO projects(id,organization_id,name,slug) VALUES($1,$2,'fixture',$3)", project, org, id)
	exec("INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES($1,$2,'fixture','repo','fixture/repo','https://example.invalid/repo')", repo, project)
	exec("INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES($1,$2,$3,$4,'fixture')", task, project, repo, user)
	for _, r := range []string{run, run2} {
		exec("INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES($1,$2,'running','lease',$3)", r, task, time.Now().UTC().Add(time.Hour))
	}
	if e := a.RegisterWorker(ctx, id); e != nil {
		t.Fatal(e)
	}
	if e := a.EnrollWorkerInventory(ctx, id, "root", "fast"); e != nil {
		t.Fatal(e)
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
	if e := a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady); e != nil {
		t.Fatal(e)
	}
	observe(2, 2)
	h := strings.Repeat("a", 64)
	if e := a.ReserveBoundDispatch(ctx, id, "job", 2, h, 1, 1); e != nil {
		t.Fatal(e)
	}
	bind := func(worker, reservation string, g uint64, digest, r, o, p, lease string) error {
		return a.BindArtifactDispatchRun(ctx, worker, reservation, g, digest, r, o, p, lease)
	}
	deny := func(name string, e error) {
		t.Helper()
		if e == nil {
			t.Fatalf("%s unexpectedly accepted", name)
		}
	}
	deny("unredeemed", bind(id, "job", 2, h, run, org, repo, "lease"))
	if e := a.RedeemBoundDispatch(ctx, id, "job", 2, h); e != nil {
		t.Fatal(e)
	}
	deny("wrong worker", bind("other", "job", 2, h, run, org, repo, "lease"))
	deny("wrong generation", bind(id, "job", 1, h, run, org, repo, "lease"))
	deny("wrong digest", bind(id, "job", 2, strings.Repeat("b", 64), run, org, repo, "lease"))
	deny("wrong tenant", bind(id, "job", 2, h, run, user, repo, "lease"))
	deny("wrong repository", bind(id, "job", 2, h, run, org, project, "lease"))
	deny("wrong lease", bind(id, "job", 2, h, run, org, repo, "wrong"))
	exec("UPDATE agent_runs SET recovery_review_required_at=$1 WHERE id=$2", time.Now().UTC(), run)
	deny("review fence", bind(id, "job", 2, h, run, org, repo, "lease"))
	exec("UPDATE agent_runs SET recovery_review_required_at=NULL WHERE id=$1", run)
	if e := bind(id, "job", 2, h, run, org, repo, "lease"); e != nil {
		t.Fatal(e)
	}
	deny("replay", bind(id, "job", 2, h, run, org, repo, "lease"))
	deny("adopt reservation", bind(id, "job", 2, h, run2, org, repo, "lease"))
	if e := a.ReserveBoundDispatch(ctx, id, "second", 2, h, 1, 1); e != nil {
		t.Fatal(e)
	}
	if e := a.RedeemBoundDispatch(ctx, id, "second", 2, h); e != nil {
		t.Fatal(e)
	}
	deny("reuse run", bind(id, "second", 2, h, run, org, repo, "lease"))
	exec("UPDATE agent_runs SET execution_lease_expires_at=$1 WHERE id=$2", time.Now().UTC().Add(-time.Hour), run2)
	deny("expired lease", bind(id, "second", 2, h, run2, org, repo, "lease"))
	exec("UPDATE agent_runs SET execution_lease_expires_at=$1 WHERE id=$2", time.Now().UTC().Add(time.Hour), run2)
	if e := bind(id, "second", 2, h, run2, org, repo, "lease"); e != nil {
		t.Fatal(e)
	}
	// Atomic redemption must leave the reservation reserved on binding failure.
	run3 := ids[7]
	exec("INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES($1,$2,'running','lease',$3)", run3, task, time.Now().UTC().Add(time.Hour))
	if e := a.ReserveBoundDispatch(ctx, id, "atomic", 2, h, 1, 1); e != nil {
		t.Fatal(e)
	}
	atomic := func(r, o, p, l string) error {
		return a.RedeemAndBindArtifactDispatchRun(ctx, id, "atomic", 2, h, r, o, p, l)
	}
	reserved := func() {
		t.Helper()
		var state string
		if e := a.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id='atomic'", id).Scan(&state); e != nil || state != "reserved" {
			t.Fatalf("atomic rollback: %s %v", state, e)
		}
	}
	deny("atomic wrong tenant", atomic(run3, user, repo, "lease"))
	reserved()
	deny("atomic wrong lease", atomic(run3, org, repo, "wrong"))
	reserved()
	deny("atomic existing run", atomic(run, org, repo, "lease"))
	reserved()
	exerciseAssignmentRedemptionHTTP(t, a, id, run3, org, repo, h, reserved)
	deny("atomic replay", atomic(run3, org, repo, "lease"))
	var state, boundRun string
	if e := a.QueryRowContext(ctx, "SELECT d.status,b.run_id FROM worker_dispatch_reservations d JOIN artifact_dispatch_runs b ON b.worker_id=d.worker_id AND b.reservation_id=d.reservation_id WHERE d.worker_id=$1 AND d.reservation_id='atomic'", id).Scan(&state, &boundRun); e != nil || state != "dispatched" || boundRun != run3 {
		t.Fatalf("atomic outcome %s %s %v", state, boundRun, e)
	}
	var count int
	if e := a.QueryRowContext(ctx, "SELECT COUNT(*) FROM artifact_dispatch_runs WHERE worker_id=$1", id).Scan(&count); e != nil || count != 3 {
		t.Fatalf("bindings=%d err=%v", count, e)
	}
	run4 := ids[8]
	exec("INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES($1,$2,'running','lease',$3)", run4, task, time.Now().UTC().Add(time.Hour))
	if len(maintenance) > 0 && maintenance[0] {
		exerciseArtifactMaintenanceOwnership(t, a, id, run4, repo, org, observe)
		return
	}
	exerciseDurableAssignment(t, a, id, run4, org, repo, h)
}
func TestArtifactDispatchBindingSQLite(t *testing.T) {
	a, e := New("file:" + filepath.Join(t.TempDir(), "artifact.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseArtifactRunBinding(t, a)
}
func TestArtifactDispatchBindingPostgres(t *testing.T) {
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
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseArtifactRunBinding(t, a)
}
