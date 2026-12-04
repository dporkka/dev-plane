package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
	"github.com/ai-dev-control-plane/scheduler"
	"github.com/lib/pq"
)

// This test creates synthetic roles only in an explicitly dedicated local
// disposable database. Never use a production DSN. Installation is opt-in.
func TestPostgresAssignmentDatabaseFence(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_FENCE_TEST_URL")
	if dsn == "" {
		t.Skip("dedicated disposable PostgreSQL required")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/devplane_fencequal" || u.RawQuery != "sslmode=disable" || u.User == nil || u.User.Username() != "fixture" || u.Fragment != "" {
		t.Fatal("refusing non-fixture database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	a, e := New(dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	var database, username string
	if e = a.QueryRowContext(ctx, "SELECT current_database(),current_user").Scan(&database, &username); e != nil || database != "devplane_fencequal" || username != "fixture" {
		t.Fatal("wrong fixture database")
	}
	if e = a.RunMigrations("migrations"); e != nil {
		t.Fatal(e)
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	sqlExec := func(q string, args ...any) { t.Helper(); _, e := a.ExecContext(ctx, q, args...); must(e) }
	// Synthetic role is unique per cluster. Refuse existing role rather than
	// modifying or adopting it. Never grants server-level authority.
	password := os.Getenv("DEVPLANE_FENCE_LEGACY_PASSWORD")
	if len(password) < 32 {
		t.Fatal("synthetic fixture password required")
	}
	sqlExec("CREATE ROLE fence_fixture_legacy LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS PASSWORD " + pq.QuoteLiteral(password))
	sqlExec("GRANT USAGE ON SCHEMA public TO fence_fixture_legacy")
	sqlExec("GRANT SELECT ON worker_lifecycle_state,worker_dispatch_reservations,worker_inventory_bindings,worker_dispatch_bindings TO fence_fixture_legacy")
	sqlExec("GRANT UPDATE(generation) ON worker_lifecycle_state TO fence_fixture_legacy")
	id := "fence-worker"
	ids := make([]string, 7)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1)
	}
	org, user, project, repo, task, run, run2 := ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6]
	sqlExec("INSERT INTO organizations(id,name,slug) VALUES($1,'fixture',$2)", org, id)
	sqlExec("INSERT INTO users(id,organization_id,email) VALUES($1,$2,'fixture@example.invalid')", user, org)
	sqlExec("INSERT INTO projects(id,organization_id,name,slug) VALUES($1,$2,'fixture',$3)", project, org, id)
	sqlExec("INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES($1,$2,'fixture','repo','fixture/repo','https://example.invalid/repo')", repo, project)
	sqlExec("INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES($1,$2,$3,$4,'fixture')", task, project, repo, user)
	for _, r := range []string{run, run2} {
		sqlExec("INSERT INTO agent_runs(id,task_id,status,execution_lease_token,execution_lease_expires_at) VALUES($1,$2,'running','lease',$3)", r, task, time.Now().UTC().Add(time.Hour))
	}
	must(a.RegisterWorker(ctx, id))
	must(a.EnrollWorkerInventory(ctx, id, "root", "fast"))
	observe := func(g, seq uint64) {
		t.Helper()
		now := time.Now().UTC()
		r := scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: id, Sequence: seq, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "root", FreeMiB: 61440}, Fast: scheduler.WorkerVolume{UUID: "fast", FreeMiB: 61440}}}
		ev := scheduler.WorkerInventoryEvidence{NodeID: id, Generation: g, ObservedAt: now, Complete: true}
		must(a.AcceptBoundInventory(ctx, id, "nlc.placement.inventory."+id, r, ev))
	}
	observe(1, 1)
	must(a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady))
	observe(2, 2)
	x, key := signedAssignmentFixture(t)
	x.WorkerID = id
	x.ReservationID = "managed"
	x.RunID = run
	x.OrganizationID = org
	x.RepositoryID = repo
	r := x.Receipt.Record
	r.WorkerID = id
	x.Receipt, e = rp.SignRemoteCIReceipt(r, x.Policy.SignerKeyID, key)
	must(e)
	must(a.ReserveBoundDispatch(ctx, id, x.ReservationID, 2, x.CommandSHA256, 1, 1))
	must(a.IssueDispatchAssignment(ctx, x))
	// RED reproduces pre-fence raw SQL commit in a transaction without a
	// durable state change: force deferred constraints before rollback.
	deniedSQL := func(q string, args ...any) {
		t.Helper()
		tx, e := a.BeginTx(ctx, nil)
		must(e)
		defer tx.Rollback()
		_, e = tx.ExecContext(ctx, q, args...)
		if e == nil {
			_, e = tx.ExecContext(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
		}
		if e == nil {
			t.Fatal("unfenced SQL transition accepted")
		}
		var p *pq.Error
		if !errors.As(e, &p) || string(p.Code) != "23514" {
			t.Fatalf("expected invariant denial, got %v", e)
		}
	}
	if os.Getenv("DEVPLANE_FENCE_EXPECT_RED") == "1" {
		deniedSQL("UPDATE worker_dispatch_reservations SET status='dispatched' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
		t.Fatal("RED did not reproduce")
	}
	raw, e := os.ReadFile("postgres/assignment_fence.sql")
	must(e)
	_, e = a.ExecContext(ctx, string(raw))
	must(e)
	deniedSQL("UPDATE worker_dispatch_reservations SET status='dispatched' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("UPDATE worker_dispatch_reservations SET status='cancelled' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("UPDATE worker_dispatch_reservations SET primary_mib=0 WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("DELETE FROM scheduler_dispatch_assignments WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("UPDATE scheduler_dispatch_assignments SET command_sha256=$3 WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID, strings.Repeat("b", 64))
	deniedSQL("UPDATE worker_dispatch_bindings SET command_sha256=$3 WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID, strings.Repeat("b", 64))
	// A genuine restricted login, separate from migration owner, cannot
	// mutate assignment, receipt, reservation, or create a shadow function.
	legacy := *u
	legacy.User = url.UserPassword("fence_fixture_legacy", password)
	b, e := New(legacy.String())
	must(e)
	defer b.Close()
	if e = b.QueryRowContext(ctx, "SELECT session_user,current_user").Scan(&database, &username); e != nil || database != "fence_fixture_legacy" || username != "fence_fixture_legacy" {
		t.Fatal("not restricted login")
	}
	for _, q := range []string{
		"UPDATE worker_dispatch_reservations SET status='dispatched'",
		"UPDATE scheduler_dispatch_assignments SET state='consumed'",
		"INSERT INTO scheduler_terminal_receipts(worker_id,reservation_id,receipt_sha256,receipt_json,outcome,finished_at_ms,recorded_at_ms) VALUES('x','x','x','x','passed',1,1)",
		"DELETE FROM artifact_dispatch_runs",
		"ALTER TABLE worker_dispatch_reservations DISABLE TRIGGER ALL",
		"TRUNCATE scheduler_terminal_receipts",
		"DELETE FROM scheduler_host_quiescence_receipts",
	} {
		_, e = b.ExecContext(ctx, q)
		var p *pq.Error
		if !errors.As(e, &p) || string(p.Code) != "42501" {
			t.Fatalf("expected role denial: %v", e)
		}
	}
	if old := os.Getenv("DEVPLANE_FENCE_LEGACY_BINARY"); old != "" {
		cmd := exec.CommandContext(ctx, old, "-test.run=^TestLegacyAssignmentFenceExternal$", "-test.v")
		cmd.Env = []string{"DEVPLANE_FENCE_LEGACY_URL=" + legacy.String(), "DEVPLANE_FENCE_LEGACY_WORKER=" + id}
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("legacy binary failed: %v %s", e, out)
		}
		t.Log(string(out))
	} else {
		t.Log("optional exact old binary not supplied")
	}
	exerciseDispatchRoleAudit(t, a)
	// The previous audit-clean role was not proved operational. Use a
	// real independent LOGIN with no ownership or privileged memberships.
	secret := make([]byte, 32)
	_, e = rand.Read(secret)
	must(e)
	controllerPassword := hex.EncodeToString(secret)
	sqlExec("ALTER ROLE fence_fixture_controller PASSWORD " + pq.QuoteLiteral(controllerPassword))
	controllerURL := *u
	controllerURL.User = url.UserPassword("fence_fixture_controller", controllerPassword)
	controller, e := New(controllerURL.String())
	must(e)
	defer controller.Close()
	must(controller.QueryRowContext(ctx, "SELECT session_user,current_user").Scan(&database, &username))
	if database != "fence_fixture_controller" || username != "fence_fixture_controller" {
		t.Fatal("controller is not restricted login")
	}
	findings, e := a.AuditPostgresDispatchRole(ctx, "fence_fixture_controller", "controller")
	must(e)
	if len(findings) != 0 {
		t.Fatalf("controller audit: %v", findings)
	}
	if e = NewDurableAssignmentRedemption(controller).RedeemBoundDispatch(ctx, id, x.ReservationID, 2, x.CommandSHA256); e == nil {
		t.Fatal("under-granted controller unexpectedly operated")
	}
	t.Log("audit-clean but under-granted controller cannot redeem (actual negative control)")
	// PostgreSQL FOR SHARE on scope tables requires UPDATE privilege on
	// at least one column. These are explicitly fixture grants, not a
	// production minimal privilege manifest or a tenant isolation proof.
	sqlExec("GRANT SELECT ON worker_lifecycle_state,worker_inventory_bindings,worker_dispatch_reservations,worker_dispatch_bindings,artifact_dispatch_runs,scheduler_terminal_receipts,scheduler_host_quiescence_receipts,agent_runs,tasks,projects,repositories,organizations TO fence_fixture_controller")
	sqlExec("GRANT UPDATE(generation) ON worker_lifecycle_state TO fence_fixture_controller")
	sqlExec("GRANT INSERT,UPDATE(status) ON worker_dispatch_reservations TO fence_fixture_controller")
	sqlExec("GRANT INSERT ON worker_dispatch_bindings,artifact_dispatch_runs,scheduler_terminal_receipts,scheduler_host_quiescence_receipts TO fence_fixture_controller")
	sqlExec("GRANT UPDATE(execution_lease_token) ON agent_runs TO fence_fixture_controller")
	// No direct tenant table UPDATE privileges.

	findings, e = a.AuditPostgresDispatchRole(ctx, "fence_fixture_controller", "controller")
	must(e)
	if len(findings) != 0 {
		t.Fatalf("controller audit: %v", findings)
	}
	if os.Getenv("DEVPLANE_SCOPE_EXPECT_RED") != "1" {
		raw, e := os.ReadFile("postgres/dispatch_scope_lock.sql")
		must(e)
		sqlExec("CREATE ROLE fence_fixture_scope_owner NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS")
		sqlExec("GRANT USAGE ON SCHEMA public TO fence_fixture_scope_owner")
		sqlExec("GRANT SELECT ON agent_runs,tasks,projects,repositories,organizations TO fence_fixture_scope_owner")
		sqlExec("GRANT UPDATE(title) ON tasks TO fence_fixture_scope_owner")
		sqlExec("GRANT UPDATE(name) ON projects,repositories,organizations TO fence_fixture_scope_owner")
		sqlExec(string(raw))
		sqlExec("ALTER FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) OWNER TO fence_fixture_scope_owner")
		sqlExec("GRANT EXECUTE ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) TO fence_fixture_controller")
		exerciseScopedCapabilityAudit(t, a)
		// Audit must continue to surface this explicit security-definer capability.
		findings, e = a.AuditPostgresDispatchRole(ctx, "fence_fixture_controller", "controller")
		must(e)
		if len(findings) != 1 || !strings.Contains(findings[0], "lock_dispatch_tenant_scope") {
			t.Fatalf("unexpected scoped audit: %v", findings)
		}
		for _, q := range []string{"UPDATE tasks SET title='forged'", "UPDATE projects SET name='forged'", "UPDATE repositories SET name='forged'", "UPDATE organizations SET name='forged'", "SET ROLE fence_fixture_scope_owner"} {
			_, e = controller.ExecContext(ctx, q)
			var pe *pq.Error
			if !errors.As(e, &pe) || string(pe.Code) != "42501" {
				t.Fatalf("direct scope mutation not denied: %v", e)
			}
		}
		var ok bool
		must(controller.QueryRowContext(ctx, "SELECT public.lock_dispatch_tenant_scope($1,$2,$3)", run, user, repo).Scan(&ok))
		if ok {
			t.Fatal("foreign tenant lock accepted")
		}
		// Verify real row-lock lifetime using a separate owner connection and a
		// short lock timeout; no concurrent scope changes may pass.
		tx, e := controller.BeginTx(ctx, nil)
		must(e)
		must(tx.QueryRowContext(ctx, "SELECT public.lock_dispatch_tenant_scope($1,$2,$3)", run, org, repo).Scan(&ok))
		if !ok {
			t.Fatal("valid scope denied")
		}
		other, e := a.BeginTx(ctx, nil)
		must(e)
		_, e = other.ExecContext(ctx, "SET LOCAL lock_timeout='100ms'")
		must(e)
		_, e = other.ExecContext(ctx, "UPDATE tasks SET title=title WHERE id=$1", task)
		var pe *pq.Error
		if !errors.As(e, &pe) || string(pe.Code) != "55P03" {
			t.Fatalf("scope row lock absent: %v", e)
		}
		must(other.Rollback())
		must(tx.Rollback())
		t.Log("direct tenant writes and owner SET ROLE denied; real scope lock blocked concurrent metadata update")
		controller, e = controller.WithScopedDispatchLocks()
		must(e)
	}
	must(NewDurableAssignmentRedemption(controller).RedeemBoundDispatch(ctx, id, x.ReservationID, 2, x.CommandSHA256))
	deniedSQL("UPDATE worker_dispatch_reservations SET status='completed' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("UPDATE scheduler_dispatch_assignments SET state='revoked' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)

	// Reproduce the old #290 SQL shape using a valid provider receipt,
	// without host evidence. The deferred constraint must reject commit.
	terminalRecord := x.Receipt.Record
	terminalRecord.State = rp.CIStateTerminal
	terminalRecord.Outcome = rp.CIOutcomePassed
	code := 0
	terminalRecord.ExitCode = &code
	terminalRecord.StartedAt = terminalRecord.AssignedAt
	terminalRecord.FinishedAt = time.Now().UTC()
	providerOnly, e := rp.SignRemoteCIReceipt(terminalRecord, x.Policy.SignerKeyID, key)
	must(e)
	rawProvider, e := json.Marshal(providerOnly)
	must(e)
	deniedSQL(`WITH ins AS (INSERT INTO scheduler_terminal_receipts(worker_id,reservation_id,receipt_sha256,receipt_json,outcome,finished_at_ms,recorded_at_ms) VALUES($1,$2,$3,$4,'passed',$5,$5) RETURNING worker_id,reservation_id) UPDATE worker_dispatch_reservations d SET status='completed' FROM ins WHERE d.worker_id=ins.worker_id AND d.reservation_id=ins.reservation_id`, id, x.ReservationID, assignmentHash(rawProvider), string(rawProvider), terminalRecord.FinishedAt.UnixMilli())
	exerciseTerminalReceipt(t, controller, x, key)
	deniedSQL("UPDATE scheduler_host_quiescence_receipts SET receipt_json='changed' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("DELETE FROM scheduler_host_quiescence_receipts WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)

	deniedSQL("DELETE FROM scheduler_terminal_receipts WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("UPDATE scheduler_terminal_receipts SET receipt_json='changed' WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	deniedSQL("DELETE FROM artifact_dispatch_runs WHERE worker_id=$1 AND reservation_id=$2", id, x.ReservationID)
	// Legitimate revocation is still atomic and works with the fence.
	y := x
	y.ReservationID = "revoked"
	y.RunID = run2
	y.Policy.AttemptID = "revoke"
	r = x.Receipt.Record
	r.AttemptID = y.Policy.AttemptID
	y.Receipt, e = rp.SignRemoteCIReceipt(r, y.Policy.SignerKeyID, key)
	must(e)
	must(controller.ReserveBoundDispatch(ctx, id, y.ReservationID, 2, y.CommandSHA256, 1, 1))
	must(controller.IssueDispatchAssignment(ctx, y))
	must(controller.RevokeDispatchAssignment(ctx, id, y.ReservationID, 2, y.CommandSHA256))
	t.Log("actual nonowner controller login reserved, issued, redeemed, completed and revoked; audit clean")
	t.Log("FENCE actual owner SQL guard, restricted login, valid redemption/completion/revocation passed")
}
