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
 IF expiry IS NULL OR expiry<=clock_timestamp() OR NOT public.devplane_checkpoint_run_visible(target) THEN
  RETURN NULL;
 END IF;
 RETURN expiry;
END $$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_lock_run(uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.devplane_checkpoint_lock_run(uuid,text) TO devplane_checkpoint_verifier;
COMMIT;
