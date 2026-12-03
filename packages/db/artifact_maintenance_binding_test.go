package db

import (
	"context"
	"fmt"
	rp "github.com/ai-dev-control-plane/repoprotocol"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/scheduler"
	"github.com/pressly/goose/v3"
)

func exerciseArtifactMaintenanceOwnership(t *testing.T, a *DB, id, run, repo, org string, observe func(uint64, uint64)) {
	t.Helper()
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	deny := func(name string, e error) {
		t.Helper()
		if e == nil {
			t.Fatalf("%s unexpectedly accepted", name)
		}
	}
	exec := func(s string, args ...any) { t.Helper(); _, e := a.ExecContext(ctx, s, args...); must(e) }
	// No resource is yet registered, so 029 may roll back. 028 must preserve
	// existing run ownership. The test DB is disposable.
	must(goose.SetDialect(gooseDialect(a.Driver)))
	deny("nonempty ownership downgrade", goose.DownTo(a.DB, "migrations", 27))
	var n int
	must(a.QueryRowContext(ctx, "SELECT COUNT(*) FROM artifact_dispatch_runs WHERE worker_id=$1", id).Scan(&n))
	if n != 3 {
		t.Fatalf("downgrade lost ownership: %d", n)
	}
	must(a.RunMigrations("migrations"))
	// Managed assignment must be signed and redeemed via #287 authority.
	h := strings.Repeat("a", 64)
	x, key := signedAssignmentFixture(t)
	x.WorkerID = id
	x.ReservationID = "managed"
	x.RunID = run
	x.OrganizationID = org
	x.RepositoryID = repo
	x.CommandSHA256 = h
	x.Policy.PipelineID = id
	x.Policy.AttemptID = "maintenance-fixture"
	r := x.Receipt.Record
	r.WorkerID = id
	r.PipelineID = x.Policy.PipelineID
	r.AttemptID = x.Policy.AttemptID
	var e error
	x.Receipt, e = rp.SignRemoteCIReceipt(r, x.Policy.SignerKeyID, key)
	must(e)
	must(a.ReserveBoundDispatch(ctx, id, "managed", 2, h, 1, 1))
	must(a.IssueDispatchAssignment(ctx, x))
	must(NewDurableAssignmentRedemption(a).RedeemBoundDispatch(ctx, id, "managed", 2, h))
	digest := strings.Repeat("c", 64)
	// Terminal evidence must be signed by the same pinned authority and
	// correlated to the original assigned observation.
	terminal := x.Receipt.Record
	terminal.State = rp.CIStateTerminal
	terminal.Outcome = rp.CIOutcomePassed
	zero := 0
	terminal.ExitCode = &zero
	terminal.StartedAt = terminal.AssignedAt
	terminal.FinishedAt = time.Now().UTC()
	terminal.Artifacts = []rp.CIArtifact{{Name: "qualification.json", SHA256: digest, SizeBytes: 10}}
	signed := func(r rp.RemoteCIRecord) rp.RemoteCIReceipt {
		t.Helper()
		v, e := rp.SignRemoteCIReceipt(r, x.Policy.SignerKeyID, key)
		must(e)
		return v
	}
	good := signed(terminal)
	record := func(assigned, finished rp.RemoteCIReceipt) error {
		return a.RecordAssignmentTerminalReceipt(ctx, id, "managed", 2, h, x.Policy, assigned, finished)
	}
	deny("wrong worker receipt", a.RecordAssignmentTerminalReceipt(ctx, "other", "managed", 2, h, x.Policy, x.Receipt, good))
	deny("nonterminal", record(x.Receipt, x.Receipt))
	bad := good
	bad.Signature = "invalid"
	deny("bad signature", record(x.Receipt, bad))
	badRecord := terminal
	badRecord.HeadSHA = strings.Repeat("f", 40)
	deny("wrong head", record(x.Receipt, signed(badRecord)))
	badRecord = terminal
	badRecord.AttemptID = "other"
	deny("wrong attempt", record(x.Receipt, signed(badRecord)))
	badRecord = terminal
	badRecord.WorkerID = "other"
	deny("wrong worker", record(x.Receipt, signed(badRecord)))
	badRecord = terminal
	badRecord.FinishedAt = time.Now().UTC().Add(time.Hour)
	deny("future terminal", record(x.Receipt, signed(badRecord)))
	badRecord = x.Receipt.Record
	badRecord.QueuedAt = badRecord.QueuedAt.Add(-time.Second)
	deny("different original receipt", record(signed(badRecord), good))
	must(record(x.Receipt, good))
	deny("terminal receipt replay", record(x.Receipt, good))
	var receiptState string
	must(a.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id='managed'", id).Scan(&receiptState))
	if receiptState != "dispatched" {
		t.Fatal("provider receipt released physical capacity")
	}
	reg := func(res, resource, lease string) error {
		return a.RegisterBoundCIArtifact(ctx, id, res, 2, resource, lease)
	}
	deny("unknown reservation", reg("unknown", "unknown", "lease"))
	deny("unmanaged dispatch", reg("job", "unmanaged", "lease"))
	deny("wrong origin lease", reg("managed", "wrong", "wrong"))
	must(reg("managed", "volume-one", "lease"))
	deny("duplicate resource", reg("managed", "volume-one", "lease"))
	deny("different reservation adopts resource", reg("second", "volume-one", "lease"))
	qualify := func(lease, receipt string) error {
		return a.QualifyBoundCIArtifact(ctx, id, "managed", 2, "volume-one", lease, receipt)
	}
	deny("running run cannot qualify", qualify("lease", digest))
	exec("UPDATE agent_runs SET status='completed' WHERE id=$1", run)
	deny("bad evidence", qualify("lease", "bad"))
	deny("wrong qualification lease", qualify("wrong", digest))
	must(qualify("lease", digest))
	deny("qualification replay", qualify("lease", digest))
	claim := func(g uint64, token, receipt string) error {
		return a.ClaimBoundCIArtifact(ctx, id, g, "volume-one", token, receipt)
	}
	deny("ready mode", claim(2, "one", digest))
	exec("UPDATE agent_runs SET execution_lease_token=NULL,execution_lease_expires_at=NULL WHERE id=$1", run)
	for _, r := range []string{"job", "second", "atomic"} {
		must(a.FinishWorkerDispatch(ctx, id, r, 2, true))
	}
	deny("managed completion requires terminal authority", a.FinishWorkerDispatch(ctx, id, "managed", 2, true))
	// Test-only simulation of a future verified terminal receipt. No
	// production completion path exists, and the real legacy API denied it.
	exec("UPDATE worker_dispatch_reservations SET status='completed' WHERE worker_id=$1 AND reservation_id='managed'", id)
	must(a.TransitionBoundWorker(ctx, id, 2, scheduler.WorkerDraining))
	observe(3, 3)
	must(a.TransitionBoundWorker(ctx, id, 3, scheduler.WorkerMaintenance))
	deny("stale maintenance generation", claim(3, "one", digest))
	deny("wrong evidence", claim(4, "one", strings.Repeat("d", 64)))
	exec("UPDATE agent_runs SET recovery_review_required_at=$1 WHERE id=$2", time.Now().UTC(), run)
	deny("unresolved review", claim(4, "one", digest))
	exec("UPDATE agent_runs SET recovery_review_required_at=NULL WHERE id=$1", run)
	exec("UPDATE repositories SET deleted_at=$1 WHERE id=$2", time.Now().UTC(), repo)
	deny("deleted repo", claim(4, "one", digest))
	exec("UPDATE repositories SET deleted_at=NULL WHERE id=$1", repo)
	// Two independent transactions contend on the same worker row. SQLite uses
	// one writer connection; PostgreSQL uses the same durable lock across pools.
	var wg sync.WaitGroup
	results := make(chan struct {
		token string
		err   error
	}, 2)
	for _, token := range []string{"one", "two"} {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			results <- struct {
				token string
				err   error
			}{token, claim(4, token, digest)}
		}(token)
	}
	wg.Wait()
	close(results)
	winner := ""
	for r := range results {
		if r.err == nil {
			if winner != "" {
				t.Fatal("two claims won")
			}
			winner = r.token
		}
	}
	if winner == "" {
		t.Fatal("no claim won")
	}
	deny("claim takeover", claim(4, "retry", digest))
	observe(4, 4)
	// Make maintenance completion otherwise admissible.
	exec("UPDATE worker_inventory_bindings SET maintenance_complete=TRUE WHERE worker_id=$1", id)
	deny("pending maintenance blocks recovery", a.TransitionBoundWorker(ctx, id, 4, scheduler.WorkerRecovering))
	deny("wrong claim token", a.MarkBoundCIArtifactUncertain(ctx, id, 4, "volume-one", "wrong"))
	must(a.MarkBoundCIArtifactUncertain(ctx, id, 4, "volume-one", winner))
	deny("uncertain retry", claim(4, "retry", digest))
	deny("uncertain maintenance blocks recovery", a.TransitionBoundWorker(ctx, id, 4, scheduler.WorkerRecovering))
	deny("resource registry downgrade", goose.DownTo(a.DB, "migrations", 29))
	var state string
	must(a.QueryRowContext(ctx, "SELECT state FROM artifact_ci_resources WHERE worker_id=$1 AND resource_id='volume-one'", id).Scan(&state))
	if state != "uncertain" {
		t.Fatal(fmt.Sprintf("unexpected retained state %s", state))
	}
}

func TestArtifactMaintenanceOwnershipSQLite(t *testing.T) {
	a, e := New("file:" + filepath.Join(t.TempDir(), "maintenance.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseArtifactRunBinding(t, a, true)
}
func TestArtifactMaintenanceOwnershipPostgres(t *testing.T) {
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
	schema := fmt.Sprintf("artifact_maintenance_%d", time.Now().UnixNano())
	if _, e = a.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Exec("SET search_path TO " + schema); e != nil {
		t.Fatal(e)
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	exerciseArtifactRunBinding(t, a, true)
}
