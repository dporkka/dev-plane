package db

import (
	"context"
	"strings"
	"testing"
)

func exerciseScopedCapabilityAudit(t *testing.T, a *DB) {
	t.Helper()
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, e := a.ExecContext(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	check := func(needle string) {
		t.Helper()
		findings, e := a.AuditScopedDispatchCapability(ctx, "fence_fixture_controller", "fence_fixture_scope_owner")
		if e != nil {
			t.Fatal(e)
		}
		if needle == "" && len(findings) != 0 {
			t.Fatalf("unexpected findings: %v", findings)
		}
		if needle != "" && !strings.Contains(strings.Join(findings, "\n"), needle) {
			t.Fatalf("missing %s: %v", needle, findings)
		}
	}
	check("")
	run("GRANT EXECUTE ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) TO PUBLIC")
	check("execution ACL")
	run("REVOKE EXECUTE ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) FROM PUBLIC")
	run("GRANT EXECUTE ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) TO fence_fixture_controller WITH GRANT OPTION")
	check("execution ACL")
	run("REVOKE GRANT OPTION FOR EXECUTE ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) FROM fence_fixture_controller")
	run("ALTER ROLE fence_fixture_scope_owner LOGIN")
	check("owner attributes")
	run("ALTER ROLE fence_fixture_scope_owner NOLOGIN")
	run("GRANT fence_fixture_scope_owner TO fence_fixture_controller WITH INHERIT FALSE, SET TRUE")
	check("owner membership")
	run("REVOKE fence_fixture_scope_owner FROM fence_fixture_controller")
	run("GRANT UPDATE(title) ON tasks TO fence_fixture_controller")
	check("controller tenant mutation")
	run("REVOKE UPDATE(title) ON tasks FROM fence_fixture_controller")
	run("ALTER FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) SET search_path TO public")
	check("function definition")
	run("ALTER FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) SET search_path TO pg_catalog,public")
	run("CREATE OR REPLACE FUNCTION public.lock_dispatch_tenant_scope(run_id uuid,org_id uuid,repo_id uuid) RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$BEGIN RETURN TRUE; END$$")
	check("function definition")
	// Restore byte-exact definition using trusted checked-in SQL.
	run(strings.Replace(scopeCapabilityDDL, "CREATE FUNCTION", "CREATE OR REPLACE FUNCTION", 1))
	check("")
	findings, e := a.AuditPostgresDispatchRole(ctx, "fence_fixture_controller", "controller")
	if e != nil || len(findings) != 1 || !strings.Contains(findings[0], "lock_dispatch_tenant_scope") {
		t.Fatalf("general audit finding lost: %v %v", findings, e)
	}
	t.Log("exact scoped function definition, ACL and owner audit passed; six negative controls; general SECURITY DEFINER finding preserved")
}
