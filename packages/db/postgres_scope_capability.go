package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"
)

//go:embed postgres/dispatch_scope_lock.sql
var scopeCapabilityDDL string

// AuditScopedDispatchCapability checks the exact staged function and its
// dedicated owner and execution grants in one read-only catalog snapshot.
// It never suppresses the general SECURITY DEFINER audit finding. This is
// a narrow preflight, not a complete grant audit or authorization decision.
func (db *DB) AuditScopedDispatchCapability(ctx context.Context, controller, owner string) ([]string, error) {
	if db == nil || db.Driver != "postgres" || controller == "" || owner == "" || controller == owner || strings.TrimSpace(controller) != controller || strings.TrimSpace(owner) != owner {
		return nil, errors.New("invalid scoped capability audit")
	}
	parts := strings.Split(scopeCapabilityDDL, "AS $$")
	if len(parts) != 2 {
		return nil, errors.New("invalid embedded function")
	}
	body, _, ok := strings.Cut(parts[1], "$$;")
	if !ok {
		return nil, errors.New("invalid embedded function body")
	}
	tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var version int
	if e = tx.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::integer").Scan(&version); e != nil || version < 180000 {
		return nil, errors.New("PostgreSQL 18 required")
	}
	const query = `WITH roles AS(
 SELECT c.oid cid,o.oid oid,o.rolname,o.rolcanlogin,o.rolsuper,o.rolcreaterole,o.rolcreatedb,o.rolreplication,o.rolbypassrls
 FROM pg_catalog.pg_roles c CROSS JOIN pg_catalog.pg_roles o WHERE c.rolname=$1 AND o.rolname=$2
 ), fn AS(
 SELECT p.* FROM pg_catalog.pg_proc p WHERE p.oid=pg_catalog.to_regprocedure('public.lock_dispatch_tenant_scope(uuid,uuid,uuid)')
 ), checks AS(
 SELECT 'missing function or role' AS finding WHERE NOT EXISTS(SELECT 1 FROM roles CROSS JOIN fn)
 UNION ALL SELECT 'owner attributes' FROM roles WHERE rolcanlogin OR rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls
 UNION ALL SELECT 'owner membership' FROM roles r WHERE EXISTS(SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.roleid=r.oid OR m.member=r.oid)
 UNION ALL SELECT 'function definition' FROM fn f CROSS JOIN roles r WHERE
 f.proowner<>r.oid OR NOT f.prosecdef OR f.prosrc<>$3 OR f.prokind<>'f' OR f.proretset OR f.prorettype<>'boolean'::regtype
 OR f.prolang<>(SELECT oid FROM pg_catalog.pg_language WHERE lanname='plpgsql') OR f.provolatile<>'v'
 OR f.proisstrict OR f.proleakproof OR f.proparallel<>'u' OR f.pronargdefaults<>0 OR f.provariadic<>0
 OR f.proconfig IS DISTINCT FROM ARRAY['search_path=pg_catalog, public']::text[]
 OR f.proargnames IS DISTINCT FROM ARRAY['run_id','org_id','repo_id']::text[]
 UNION ALL SELECT 'execution ACL' FROM fn f CROSS JOIN roles r WHERE
 NOT pg_catalog.has_function_privilege(r.cid,f.oid,'EXECUTE')
 OR NOT EXISTS(SELECT 1 FROM pg_catalog.aclexplode(f.proacl) a WHERE a.grantee=r.cid AND a.grantor=r.oid AND a.privilege_type='EXECUTE' AND NOT a.is_grantable)
 OR EXISTS(SELECT 1 FROM pg_catalog.aclexplode(COALESCE(f.proacl,pg_catalog.acldefault('f',f.proowner))) a WHERE a.grantee<>r.oid AND (a.grantee<>r.cid OR a.grantor<>r.oid OR a.privilege_type<>'EXECUTE' OR a.is_grantable))
 UNION ALL SELECT 'controller tenant mutation' FROM roles r CROSS JOIN pg_catalog.pg_roles member CROSS JOIN (VALUES ('tasks'),('projects'),('repositories'),('organizations')) t(name)
 WHERE (member.oid=r.cid OR pg_catalog.pg_has_role(r.cid,member.oid,'MEMBER')) AND
 (pg_catalog.has_any_column_privilege(member.oid,pg_catalog.to_regclass('public.'||t.name),'UPDATE') OR pg_catalog.has_table_privilege(member.oid,pg_catalog.to_regclass('public.'||t.name),'INSERT,DELETE,TRUNCATE'))
 ) SELECT DISTINCT finding FROM checks ORDER BY finding`
	rows, e := tx.QueryContext(ctx, query, controller, owner, body)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	findings := []string{}
	for rows.Next() {
		var finding string
		if e = rows.Scan(&finding); e != nil {
			return nil, e
		}
		findings = append(findings, finding)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return findings, nil
}
