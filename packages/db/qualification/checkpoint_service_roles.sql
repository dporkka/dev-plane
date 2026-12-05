-- Explicit, reviewed PostgreSQL provisioning after checkpoint_roles.sql.
-- No service login, membership or tenant assignment is created here.
BEGIN;
CREATE ROLE devplane_checkpoint_verifier NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT USAGE ON SCHEMA public TO devplane_checkpoint_verifier;
REVOKE INSERT ON public.worker_checkpoint_evidence FROM devplane_checkpoint_worker;
GRANT SELECT ON public.worker_checkpoint_issuers,public.worker_checkpoint_admissions,public.worker_checkpoint_objects,public.worker_checkpoint_evidence TO devplane_checkpoint_verifier;
GRANT INSERT ON public.worker_checkpoint_evidence TO devplane_checkpoint_verifier;
GRANT UPDATE(key_sha256) ON public.worker_checkpoint_issuers TO devplane_checkpoint_verifier;
GRANT UPDATE(effect_id) ON public.worker_checkpoint_admissions,public.worker_checkpoint_objects TO devplane_checkpoint_verifier;

CREATE TABLE public.devplane_checkpoint_service_tenants (
 login_role name PRIMARY KEY,
 login_oid oid NOT NULL UNIQUE,
 organization_id uuid NOT NULL REFERENCES public.organizations(id)
);
REVOKE ALL ON public.devplane_checkpoint_service_tenants FROM PUBLIC;
-- The provisioning owner is trusted. Pin both name and OID, and use the
-- authenticated session identity, never current_user or a caller-set GUC.
CREATE FUNCTION public.devplane_checkpoint_run_visible(target uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog AS $$
 SELECT EXISTS(
 SELECT 1 FROM public.devplane_checkpoint_service_tenants m
 JOIN pg_catalog.pg_roles r ON r.rolname=m.login_role AND r.oid=m.login_oid
 JOIN public.projects p ON p.organization_id=m.organization_id
 JOIN public.tasks t ON t.project_id=p.id
 JOIN public.agent_runs a ON a.task_id=t.id
 JOIN public.repositories repo ON repo.id=t.repository_id AND repo.project_id=p.id
 WHERE r.rolname=session_user AND r.rolcanlogin AND a.id=target
 AND p.deleted_at IS NULL AND t.deleted_at IS NULL
 )
$$;
CREATE FUNCTION public.devplane_checkpoint_effect_visible(target text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog AS $$
 SELECT EXISTS(SELECT 1 FROM public.worker_checkpoint_admissions a
 WHERE a.effect_id=target AND public.devplane_checkpoint_run_visible(a.run_id))
$$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_run_visible(uuid),public.devplane_checkpoint_effect_visible(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.devplane_checkpoint_run_visible(uuid),public.devplane_checkpoint_effect_visible(text)
TO devplane_checkpoint_admission,devplane_checkpoint_issuer,devplane_checkpoint_custody,devplane_checkpoint_worker,devplane_checkpoint_verifier;

ALTER TABLE public.worker_checkpoint_issuers ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.worker_checkpoint_admissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.worker_checkpoint_objects ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.worker_checkpoint_evidence ENABLE ROW LEVEL SECURITY;
CREATE POLICY checkpoint_issuer_scope ON public.worker_checkpoint_issuers
 TO devplane_checkpoint_issuer,devplane_checkpoint_worker,devplane_checkpoint_verifier
 USING(public.devplane_checkpoint_run_visible(run_id)) WITH CHECK(public.devplane_checkpoint_run_visible(run_id));
CREATE POLICY checkpoint_admission_scope ON public.worker_checkpoint_admissions
 TO devplane_checkpoint_admission,devplane_checkpoint_worker,devplane_checkpoint_verifier
 USING(public.devplane_checkpoint_run_visible(run_id)) WITH CHECK(public.devplane_checkpoint_run_visible(run_id));
CREATE POLICY checkpoint_object_scope ON public.worker_checkpoint_objects
 TO devplane_checkpoint_custody,devplane_checkpoint_worker,devplane_checkpoint_verifier
 USING(public.devplane_checkpoint_effect_visible(effect_id)) WITH CHECK(public.devplane_checkpoint_effect_visible(effect_id));
-- Existing evidence stays readable by its authorized tenant. Fresh writes
-- must also bind to the exact immutable admitted tuple. This is not a
-- signature verifier or a substitute for the existing run-row transaction.
CREATE POLICY checkpoint_evidence_scope ON public.worker_checkpoint_evidence
 TO devplane_checkpoint_worker,devplane_checkpoint_verifier
 USING(public.devplane_checkpoint_run_visible(run_id))
 WITH CHECK (
 public.devplane_checkpoint_run_visible(run_id)
 AND EXISTS (
 SELECT 1 FROM public.worker_checkpoint_admissions a
 WHERE a.effect_id=worker_checkpoint_evidence.effect_id
 AND a.run_id=worker_checkpoint_evidence.run_id
 AND a.lease_sha256=worker_checkpoint_evidence.lease_sha256
 AND a.key_sha256=worker_checkpoint_evidence.issuer_key_sha256
 ));
COMMIT;
