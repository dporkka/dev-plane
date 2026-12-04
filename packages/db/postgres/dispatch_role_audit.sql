-- Parameterized, read-only query. $1 login name, $2 legacy/controller.
-- Treat every reachable role as usable, including SET-only memberships.
WITH target AS (
 SELECT oid,rolname,rolcanlogin FROM pg_catalog.pg_roles WHERE rolname=$1
), reachable AS (
 SELECT r.* FROM pg_catalog.pg_roles r CROSS JOIN target t
 WHERE r.oid=t.oid OR pg_catalog.pg_has_role(t.oid,r.oid,'MEMBER')
), protected_names(name) AS (
 VALUES ('worker_lifecycle_state'),('worker_inventory_bindings'),
 ('worker_dispatch_reservations'),('worker_dispatch_bindings'),
 ('artifact_dispatch_runs'),('scheduler_dispatch_assignments'),
 ('scheduler_terminal_receipts'),('scheduler_host_quiescence_receipts'),
 ('artifact_ci_resources'),('agent_runs'),('tasks'),('repositories'),('projects'),('organizations')
), protected AS (
 SELECT n.name,c.oid,c.relowner FROM protected_names n
 LEFT JOIN pg_catalog.pg_namespace s ON s.nspname='public'
 LEFT JOIN pg_catalog.pg_class c ON c.relnamespace=s.oid AND c.relname=n.name AND c.relkind IN ('r','p')
), forbidden(priv) AS (
 SELECT unnest(CASE WHEN $2='legacy' THEN ARRAY['INSERT','UPDATE','DELETE','TRUNCATE','REFERENCES','TRIGGER','MAINTAIN']
 ELSE ARRAY['DELETE','TRUNCATE','REFERENCES','TRIGGER','MAINTAIN'] END)
), findings AS (
 SELECT 'role cannot login' AS finding FROM target WHERE NOT rolcanlogin
 UNION ALL SELECT 'privileged role: '||r.rolname FROM reachable r
 WHERE r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls OR r.rolname LIKE 'pg\_%' ESCAPE '\'
 UNION ALL SELECT 'database owner: '||r.rolname FROM reachable r JOIN pg_catalog.pg_database d ON d.datdba=r.oid WHERE d.datname=pg_catalog.current_database()
 UNION ALL SELECT 'database CREATE: '||r.rolname FROM reachable r WHERE pg_catalog.has_database_privilege(r.oid,pg_catalog.current_database(),'CREATE')
 UNION ALL SELECT 'database TEMPORARY: '||r.rolname FROM reachable r WHERE pg_catalog.has_database_privilege(r.oid,pg_catalog.current_database(),'TEMPORARY')
 UNION ALL SELECT 'schema '||s.nspname||': CREATE via '||r.rolname FROM reachable r CROSS JOIN pg_catalog.pg_namespace s
 WHERE s.nspname NOT LIKE 'pg\_%' ESCAPE '\' AND s.nspname<>'information_schema' AND pg_catalog.has_schema_privilege(r.oid,s.oid,'CREATE')
 UNION ALL SELECT 'missing protected table: '||p.name FROM protected p WHERE p.oid IS NULL
 UNION ALL SELECT p.name||': owner '||r.rolname FROM protected p JOIN reachable r ON p.relowner=r.oid
 UNION ALL SELECT p.name||': '||f.priv||' via '||r.rolname FROM protected p CROSS JOIN reachable r CROSS JOIN forbidden f
 WHERE p.oid IS NOT NULL AND (pg_catalog.has_table_privilege(r.oid,p.oid,f.priv) OR
 (f.priv IN ('INSERT','UPDATE','REFERENCES') AND pg_catalog.has_any_column_privilege(r.oid,p.oid,CASE WHEN f.priv IN ('INSERT','UPDATE','REFERENCES') THEN f.priv ELSE 'SELECT' END)))
 UNION ALL SELECT p.name||': '||g.priv||' WITH GRANT OPTION via '||r.rolname FROM protected p CROSS JOIN reachable r
 CROSS JOIN (VALUES ('SELECT'),('INSERT'),('UPDATE'),('DELETE'),('TRUNCATE'),('REFERENCES'),('TRIGGER'),('MAINTAIN')) g(priv)
 WHERE p.oid IS NOT NULL AND (pg_catalog.has_table_privilege(r.oid,p.oid,g.priv||' WITH GRANT OPTION') OR
 (g.priv IN ('SELECT','INSERT','UPDATE','REFERENCES') AND pg_catalog.has_any_column_privilege(r.oid,p.oid,(CASE WHEN g.priv IN ('SELECT','INSERT','UPDATE','REFERENCES') THEN g.priv ELSE 'SELECT' END)||' WITH GRANT OPTION')))
 UNION ALL SELECT 'public security definer executable: '||f.oid::regprocedure::text||' via '||r.rolname FROM reachable r CROSS JOIN pg_catalog.pg_proc f
 JOIN pg_catalog.pg_namespace s ON s.oid=f.pronamespace
 WHERE s.nspname='public' AND f.prosecdef AND pg_catalog.has_function_privilege(r.oid,f.oid,'EXECUTE')
)
SELECT DISTINCT finding FROM findings ORDER BY finding;
