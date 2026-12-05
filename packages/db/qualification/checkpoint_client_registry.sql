-- Explicit owner-controlled certificate registration, after verifier lock SQL.
-- External approved CA issues certificates. This registry confers no build
-- permission and stores no private keys. No service can self-provision.
BEGIN;
CREATE TABLE public.devplane_checkpoint_clients (
 cert_sha256 text PRIMARY KEY CHECK (cert_sha256 ~ '^[0-9a-f]{64}$'),
 effect_id text NOT NULL REFERENCES public.worker_checkpoint_admissions(effect_id),
 valid_until timestamptz NOT NULL,
 revoked_at timestamptz
);
REVOKE ALL ON public.devplane_checkpoint_clients FROM PUBLIC;
CREATE FUNCTION public.devplane_checkpoint_client_revoke_only() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF TG_OP <> 'UPDATE' THEN RAISE EXCEPTION 'certificate history is append-only' USING ERRCODE='23514'; END IF;
 IF OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL
 OR ROW(NEW.cert_sha256,NEW.effect_id,NEW.valid_until) IS DISTINCT FROM ROW(OLD.cert_sha256,OLD.effect_id,OLD.valid_until) THEN
  RAISE EXCEPTION 'only one-way certificate revocation allowed' USING ERRCODE='23514';
 END IF;
 NEW.revoked_at:=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER checkpoint_client_revoke_only BEFORE UPDATE OR DELETE ON public.devplane_checkpoint_clients FOR EACH ROW EXECUTE FUNCTION public.devplane_checkpoint_client_revoke_only();
CREATE TRIGGER checkpoint_client_no_truncate BEFORE TRUNCATE ON public.devplane_checkpoint_clients FOR EACH STATEMENT EXECUTE FUNCTION public.devplane_checkpoint_client_revoke_only();
REVOKE ALL ON FUNCTION public.devplane_checkpoint_client_revoke_only() FROM PUBLIC;

CREATE FUNCTION public.devplane_checkpoint_lock_client(target uuid,token text,effect text,pin text) RETURNS timestamptz
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE expiry timestamptz; cert_expiry timestamptz;
BEGIN
 expiry:=public.devplane_checkpoint_lock_run(target,token);
 IF expiry IS NULL THEN RETURN NULL; END IF;
 -- Existing checkpoint_lock_run already fences the authenticated mapping
 -- and the ownership chain under exact #424; do not duplicate that authority.
 SELECT c.valid_until INTO cert_expiry FROM public.devplane_checkpoint_clients c
 JOIN public.worker_checkpoint_admissions a ON a.effect_id=c.effect_id
 WHERE c.cert_sha256=pin AND c.effect_id=effect AND a.run_id=target
 AND a.lease_sha256=encode(sha256(convert_to(token,'UTF8')),'hex')
 AND c.revoked_at IS NULL
 FOR SHARE OF c,a;
 IF cert_expiry IS NULL OR LEAST(expiry,cert_expiry)<=clock_timestamp() THEN RETURN NULL; END IF;
 RETURN LEAST(expiry,cert_expiry);
END $$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_lock_client(uuid,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.devplane_checkpoint_lock_client(uuid,text,text,text) TO devplane_checkpoint_verifier;
COMMIT;
