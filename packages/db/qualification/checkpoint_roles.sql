-- Explicit PostgreSQL-only provisioning candidate. Run once, as migration
-- owner with CREATEROLE, after migration 037. No login roles or memberships
-- are created. An existing role name fails the entire transaction.
BEGIN;
CREATE ROLE devplane_checkpoint_admission NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE devplane_checkpoint_issuer NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE devplane_checkpoint_custody NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE devplane_checkpoint_worker NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT USAGE ON SCHEMA public TO devplane_checkpoint_admission,devplane_checkpoint_issuer,devplane_checkpoint_custody,devplane_checkpoint_worker;
REVOKE ALL ON public.worker_checkpoint_issuers,public.worker_checkpoint_admissions,public.worker_checkpoint_objects,public.worker_checkpoint_evidence FROM PUBLIC;

CREATE FUNCTION public.devplane_checkpoint_append_only() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 RAISE EXCEPTION 'checkpoint custody is append-only' USING ERRCODE='23514';
END $$;
CREATE FUNCTION public.devplane_checkpoint_revoke_only() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF TG_OP <> 'UPDATE' THEN
  RAISE EXCEPTION 'issuer history is append-only' USING ERRCODE='23514';
 END IF;
 IF OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL
 OR ROW(NEW.run_id,NEW.key_sha256,NEW.provider,NEW.key_hex,NEW.max_artifact_bytes,NEW.valid_until)
 IS DISTINCT FROM ROW(OLD.run_id,OLD.key_sha256,OLD.provider,OLD.key_hex,OLD.max_artifact_bytes,OLD.valid_until) THEN
  RAISE EXCEPTION 'only one-way issuer revocation is allowed' USING ERRCODE='23514';
 END IF;
 -- Record the revocation at the database rather than trusting caller time.
 NEW.revoked_at := clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER checkpoint_admission_immutable BEFORE UPDATE OR DELETE ON public.worker_checkpoint_admissions FOR EACH ROW EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_objects_immutable BEFORE UPDATE OR DELETE ON public.worker_checkpoint_objects FOR EACH ROW EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_evidence_immutable BEFORE UPDATE OR DELETE ON public.worker_checkpoint_evidence FOR EACH ROW EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_issuers_revoke_only BEFORE UPDATE OR DELETE ON public.worker_checkpoint_issuers FOR EACH ROW EXECUTE FUNCTION public.devplane_checkpoint_revoke_only();
CREATE TRIGGER checkpoint_admission_no_truncate BEFORE TRUNCATE ON public.worker_checkpoint_admissions FOR EACH STATEMENT EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_objects_no_truncate BEFORE TRUNCATE ON public.worker_checkpoint_objects FOR EACH STATEMENT EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_evidence_no_truncate BEFORE TRUNCATE ON public.worker_checkpoint_evidence FOR EACH STATEMENT EXECUTE FUNCTION public.devplane_checkpoint_append_only();
CREATE TRIGGER checkpoint_issuers_no_truncate BEFORE TRUNCATE ON public.worker_checkpoint_issuers FOR EACH STATEMENT EXECUTE FUNCTION public.devplane_checkpoint_append_only();
REVOKE ALL ON FUNCTION public.devplane_checkpoint_append_only(),public.devplane_checkpoint_revoke_only() FROM PUBLIC;

GRANT INSERT ON public.worker_checkpoint_admissions TO devplane_checkpoint_admission;
GRANT INSERT,SELECT ON public.worker_checkpoint_issuers TO devplane_checkpoint_issuer;
GRANT UPDATE(revoked_at) ON public.worker_checkpoint_issuers TO devplane_checkpoint_issuer;
GRANT INSERT ON public.worker_checkpoint_objects TO devplane_checkpoint_custody;
GRANT SELECT ON public.worker_checkpoint_issuers,public.worker_checkpoint_admissions,public.worker_checkpoint_objects,public.worker_checkpoint_evidence TO devplane_checkpoint_worker;
GRANT INSERT ON public.worker_checkpoint_evidence TO devplane_checkpoint_worker;
-- PostgreSQL FOR SHARE needs UPDATE on at least one column of each locked
-- table. Only immutable identity columns are granted; triggers deny writes.
GRANT UPDATE(key_sha256) ON public.worker_checkpoint_issuers TO devplane_checkpoint_worker;
GRANT UPDATE(effect_id) ON public.worker_checkpoint_admissions,public.worker_checkpoint_objects TO devplane_checkpoint_worker;
COMMIT;
