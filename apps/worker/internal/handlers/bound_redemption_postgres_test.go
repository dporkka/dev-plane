package handlers

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	dbpkg "github.com/ai-dev-control-plane/db"
	"github.com/ai-dev-control-plane/runtimes"
	"github.com/ai-dev-control-plane/scheduler"
)

// Isolated integration: real PostgreSQL redemption, real mTLS HTTP and local
// process, with fixture canonical placement replies (not a deployed authority).
func TestBoundRedemptionPostgresLocalExecution(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_BOUND_GATE_TEST_URL")
	if dsn == "" {
		t.Skip("requires dedicated disposable PostgreSQL")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/devplane_ciqual" || u.Fragment != "" || u.RawQuery != "sslmode=disable" {
		t.Fatal("refusing non-fixture database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, e := dbpkg.New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	var name string
	if e = store.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); e != nil || name != "devplane_ciqual" {
		t.Fatal("wrong fixture database")
	}
	if e = store.RunMigrations("../../../../packages/db/migrations"); e != nil {
		t.Fatal(e)
	}
	d, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	d.SetMaxOpenConns(1)
	if e = d.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); e != nil || name != "devplane_ciqual" {
		t.Fatal("wrong lease fixture database")
	}
	_, e = d.ExecContext(ctx, `CREATE TEMP TABLE tasks(id TEXT PRIMARY KEY,repository_id TEXT,deleted_at TIMESTAMPTZ);
 CREATE TEMP TABLE workspaces(id TEXT PRIMARY KEY,runtime_provider TEXT,deleted_at TIMESTAMPTZ);
 INSERT INTO workspaces VALUES('workspace-1','local',NULL);
 CREATE TEMP TABLE agent_runs(id TEXT PRIMARY KEY,task_id TEXT,workspace_id TEXT,status TEXT,metadata JSONB,execution_lease_token TEXT,execution_lease_expires_at TIMESTAMPTZ,execution_heartbeat_at TIMESTAMPTZ,recovery_review_required_at TIMESTAMPTZ);
 INSERT INTO tasks VALUES('task','repo',NULL);
 INSERT INTO agent_runs(id,task_id,workspace_id,status,metadata) VALUES('run-1','task','workspace-1','queued','{}')`)
	if e != nil {
		t.Fatal(e)
	}
	const worker = "build-1"
	if e = store.RegisterWorker(ctx, worker); e != nil {
		t.Fatal(e)
	}
	if e = store.EnrollWorkerInventory(ctx, worker, "root", "fast"); e != nil {
		t.Fatal(e)
	}
	observe := func(g, seq uint64) {
		t.Helper()
		now := time.Now().UTC()
		r := scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: worker, Sequence: seq, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "root", FreeMiB: 61440}, Fast: scheduler.WorkerVolume{UUID: "fast", FreeMiB: 61440}}}
		ev := scheduler.WorkerInventoryEvidence{NodeID: worker, Generation: g, ObservedAt: now, Complete: true}
		if e := store.AcceptBoundInventory(ctx, worker, "nlc.placement.inventory."+worker, r, ev); e != nil {
			t.Fatal(e)
		}
	}
	observe(1, 1)
	if e = store.TransitionBoundWorker(ctx, worker, 1, scheduler.WorkerReady); e != nil {
		t.Fatal(e)
	}
	observe(2, 2)
	f := &placementFixture{t: t}
	p := &CanonicalRunPlacement{db: d, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	cert, ca := gateCert(t)
	srv := httptest.NewUnstartedServer(dbpkg.NewWorkerRedemptionHandler(store, ca))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca}
	srv.StartTLS()
	defer srv.Close()
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	g, e := NewBoundRedemptionGate(p, srv.URL+"/v1/worker-dispatch/redeem", roots, cert)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture"}} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = repo
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("fixture git: %v %s", e, out)
		}
	}
	local := runtimes.NewLocalProvider(filepath.Join(t.TempDir(), "sessions"))
	session, e := local.CreateWorkspace(ctx, runtimes.CreateRequest{RepositoryID: "repo", CloneURL: repo, Branch: "fixture", BaseBranch: "main", WorktreeName: "worktree"})
	if e != nil {
		t.Fatal(e)
	}
	manager := NewRunLeaseManager(d, nil)
	e = manager.Execute(ctx, "run-1", func(ctx context.Context) error {
		return p.Execute(ctx, "run-1", func(ctx context.Context) error {
			s := runtimes.BoundCommandScope{WorkerID: worker, ReservationID: "fixture-command", Generation: 2, RunID: "run-1", RepositoryID: "repo", SessionID: session.ID, PlacementID: f.fence.ReservationID, PlacementEpoch: f.fence.Epoch, HolderSHA256: f.fence.HolderID}
			cmd := runtimes.Command{Args: []string{"echo", "qualified"}, Timeout: time.Second}
			digest, e := runtimes.BoundCommandDigest(s, cmd)
			if e != nil {
				t.Fatal(e)
			}
			if e = store.ReserveBoundDispatch(ctx, worker, s.ReservationID, 2, digest, 1, 1); e != nil {
				t.Fatal(e)
			}
			wrong := cmd
			wrong.Args = []string{"echo", "wrong"}
			if r, e := local.ExecuteBoundCommand(ctx, s, wrong, digest, g); e == nil || r != nil {
				t.Fatal("modified command launched")
			}
			r, e := local.ExecuteBoundCommand(ctx, s, cmd, digest, g)
			if e != nil || r == nil || r.ExitCode != 0 || r.Stdout != "qualified\n" {
				t.Fatalf("execution: %+v %v", r, e)
			}
			if r, e = local.ExecuteBoundCommand(ctx, s, cmd, digest, g); e == nil || r != nil {
				t.Fatal("replay launched")
			}
			var state string
			if e = store.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id=$2", worker, s.ReservationID).Scan(&state); e != nil || state != "dispatched" {
				t.Fatalf("state: %s %v", state, e)
			}
			_, e = d.ExecContext(ctx, "UPDATE agent_runs SET status='completed' WHERE id='run-1'")
			return e
		})
	})
	if e != nil {
		t.Fatal(e)
	}
}
