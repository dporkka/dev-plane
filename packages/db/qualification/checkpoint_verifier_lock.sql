-- Explicit provisioning after checkpoint_service_roles.sql. No login/grant
-- to ordinary workers, no broad agent_runs table privileges.
BEGIN;
CREATE FUNCTION public.devplane_checkpoint_lock_run(target uuid, token text) RETURNS timestamptz
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE expiry timestamptz;
BEGIN
 IF token IS NULL OR length(token) NOT BETWEEN 1 AND 256 OR NOT public.devplane_checkpoint_run_visible(target) THEN
  RETURN NULL;
 END IF;
 SELECT a.execution_lease_expires_at INTO expiry
 FROM public.agent_runs a
 WHERE a.id=target AND a.execution_lease_token=token AND a.status='running' AND a.recovery_review_required_at IS NULL
 FOR UPDATE;
 IF expiry IS NULL OR expiry<=clock_timestamp() THEN
  RETURN NULL;
 END IF;
 -- The locked run alone does not fence tenant reassignment or deletion.
 -- Lock the existing ownership chain and authenticated login mapping until
 -- the caller commits. In serializable transactions a concurrently changed
 -- row causes a serialization failure instead of stale authorization.
 PERFORM 1
 FROM public.devplane_checkpoint_service_tenants m
 JOIN pg_catalog.pg_roles r ON r.rolname=m.login_role AND r.oid=m.login_oid
 JOIN public.projects p ON p.organization_id=m.organization_id
 JOIN public.tasks t ON t.project_id=p.id
 JOIN public.agent_runs a ON a.task_id=t.id
 JOIN public.repositories repo ON repo.id=t.repository_id AND repo.project_id=p.id
 WHERE r.rolname=session_user AND r.rolcanlogin AND a.id=target
 AND p.deleted_at IS NULL AND t.deleted_at IS NULL
 FOR SHARE OF m,p,t,repo;
 IF NOT FOUND OR expiry<=clock_timestamp() THEN
  RETURN NULL;
 END IF;
 RETURN expiry;
END $$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_lock_run(uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.devplane_checkpoint_lock_run(uuid,text) TO devplane_checkpoint_verifier;
COMMIT;
