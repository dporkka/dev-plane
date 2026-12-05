-- Explicit PostgreSQL-only candidate, after checkpoint_client_registry.sql.
-- A private transaction-local (insert then deferred delete) fence. The
-- trusted verifier must not issue SET CONSTRAINTS or arbitrary SQL.
BEGIN;
CREATE TABLE public.devplane_checkpoint_commit_fences (
 transaction_id xid8 PRIMARY KEY,
 deadline timestamptz NOT NULL
);
REVOKE ALL ON public.devplane_checkpoint_commit_fences FROM PUBLIC,
 devplane_checkpoint_verifier,devplane_checkpoint_worker,
 devplane_checkpoint_admission,devplane_checkpoint_issuer,devplane_checkpoint_custody;
CREATE FUNCTION public.devplane_checkpoint_finish_deadline() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.transaction_id<>pg_current_xact_id() OR NEW.deadline<=clock_timestamp() THEN
  RAISE EXCEPTION 'checkpoint transaction deadline expired' USING ERRCODE='23514';
 END IF;
 DELETE FROM public.devplane_checkpoint_commit_fences WHERE transaction_id=NEW.transaction_id;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_finish_deadline() FROM PUBLIC;
CREATE CONSTRAINT TRIGGER checkpoint_transaction_end
 AFTER INSERT ON public.devplane_checkpoint_commit_fences
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 EXECUTE FUNCTION public.devplane_checkpoint_finish_deadline();

CREATE FUNCTION public.devplane_checkpoint_arm_client(target uuid,token text,effect text,pin text,peer_expiry timestamptz) RETURNS timestamptz
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE expiry timestamptz; issuer_expiry timestamptz;
BEGIN
 IF peer_expiry IS NULL OR NOT isfinite(peer_expiry) THEN RETURN NULL; END IF;
 -- Reuse the existing tenant/ownership/run/certificate/admission locks.
 expiry:=public.devplane_checkpoint_lock_client(target,token,effect,pin);
 IF expiry IS NULL THEN RETURN NULL; END IF;
 SELECT i.valid_until INTO issuer_expiry
 FROM public.worker_checkpoint_admissions a
 JOIN public.worker_checkpoint_issuers i ON i.run_id=a.run_id AND i.key_sha256=a.key_sha256
 WHERE a.effect_id=effect AND a.run_id=target AND i.revoked_at IS NULL
 FOR SHARE OF a,i;
 IF issuer_expiry IS NULL THEN RETURN NULL; END IF;
 expiry:=LEAST(expiry,issuer_expiry,peer_expiry);
 IF expiry<=clock_timestamp() THEN RETURN NULL; END IF;
 SET CONSTRAINTS public.checkpoint_transaction_end DEFERRED;
 INSERT INTO public.devplane_checkpoint_commit_fences(transaction_id,deadline)
 VALUES(pg_current_xact_id(),expiry);
 RETURN expiry;
END $$;
REVOKE ALL ON FUNCTION public.devplane_checkpoint_arm_client(uuid,text,text,text,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.devplane_checkpoint_arm_client(uuid,text,text,text,timestamptz) TO devplane_checkpoint_verifier;
COMMIT;
