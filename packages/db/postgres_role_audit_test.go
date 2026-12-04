package db

import (
	"context"
	"strings"
	"testing"
)

// Called only by the dedicated disposable fence fixture, after the real
// older-binary proof. These roles have no relation to deployed services.
func exerciseDispatchRoleAudit(t *testing.T, a *DB) {
	t.Helper()
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, e := a.ExecContext(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	check := func(role, kind, needle string) {
		t.Helper()
		findings, e := a.AuditPostgresDispatchRole(ctx, role, kind)
		if e != nil {
			t.Fatal(e)
		}
		joined := strings.Join(findings, "\n")
		if needle == "" && len(findings) != 0 {
			t.Fatalf("unexpected findings: %s", joined)
		}
		if needle != "" && !strings.Contains(joined, needle) {
			t.Fatalf("missing finding %s: %s", needle, joined)
		}
	}
	check("fence_fixture_legacy", "legacy", "worker_lifecycle_state: UPDATE")
	run("REVOKE UPDATE(generation) ON worker_lifecycle_state FROM fence_fixture_legacy")
	run("REVOKE TEMPORARY ON DATABASE devplane_fencequal FROM PUBLIC")
	check("fence_fixture_legacy", "legacy", "")
	run("CREATE ROLE fence_fixture_parent NOLOGIN")
	run("GRANT UPDATE(command_sha256) ON worker_dispatch_bindings TO fence_fixture_parent")
	run("GRANT fence_fixture_parent TO fence_fixture_legacy WITH INHERIT FALSE, SET TRUE")
	check("fence_fixture_legacy", "legacy", "worker_dispatch_bindings: UPDATE")
	run("REVOKE fence_fixture_parent FROM fence_fixture_legacy")
	check("fence_fixture_legacy", "legacy", "")
	run("GRANT CREATE ON SCHEMA public TO fence_fixture_legacy")
	check("fence_fixture_legacy", "legacy", "schema public: CREATE")
	run("REVOKE CREATE ON SCHEMA public FROM fence_fixture_legacy")
	check("fixture", "controller", "privileged role")
	run("CREATE ROLE fence_fixture_controller LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS")
	run("GRANT USAGE ON SCHEMA public TO fence_fixture_controller")
	run("GRANT SELECT,INSERT,UPDATE ON scheduler_dispatch_assignments TO fence_fixture_controller")
	check("fence_fixture_controller", "controller", "")
	run("GRANT TRUNCATE ON scheduler_dispatch_assignments TO fence_fixture_controller")
	check("fence_fixture_controller", "controller", "scheduler_dispatch_assignments: TRUNCATE")
	run("REVOKE TRUNCATE ON scheduler_dispatch_assignments FROM fence_fixture_controller")
	run("GRANT SELECT ON scheduler_terminal_receipts TO fence_fixture_controller WITH GRANT OPTION")
	check("fence_fixture_controller", "controller", "scheduler_terminal_receipts: SELECT WITH GRANT OPTION")
	run("REVOKE GRANT OPTION FOR SELECT ON scheduler_terminal_receipts FROM fence_fixture_controller")
	check("fence_fixture_controller", "controller", "")
	if _, e := a.AuditPostgresDispatchRole(ctx, "no_such_fixture_role", "legacy"); e == nil {
		t.Fatal("unknown role accepted")
	}
	if _, e := a.AuditPostgresDispatchRole(ctx, "fence_fixture_legacy", "other"); e == nil {
		t.Fatal("unknown policy accepted")
	}
	t.Log("read-only role audit: direct and SET-only inherited column grant, schema CREATE, privileged owner, controller TRUNCATE/grant option and clean restricted login verified")
}
