-- Opt-in staged PostgreSQL function. Install in one transaction as trusted
-- migration owner; transfer to a dedicated NOLOGIN restricted role and grant
-- EXECUTE only to the trusted controller before committing rollout.
BEGIN;
CREATE FUNCTION public.lock_dispatch_tenant_scope(run_id uuid, org_id uuid, repo_id uuid)
RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
BEGIN
 PERFORM t.id FROM public.agent_runs ar
 JOIN public.tasks t ON t.id=ar.task_id
 JOIN public.projects p ON p.id=t.project_id
 JOIN public.repositories r ON r.id=t.repository_id AND r.project_id=p.id
 JOIN public.organizations o ON o.id=p.organization_id
 WHERE ar.id=run_id AND o.id=org_id AND r.id=repo_id
 AND t.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL AND o.deleted_at IS NULL
 FOR SHARE OF t,p,r,o;
 RETURN FOUND;
END
$$;
REVOKE ALL ON FUNCTION public.lock_dispatch_tenant_scope(uuid,uuid,uuid) FROM PUBLIC;
COMMIT;
