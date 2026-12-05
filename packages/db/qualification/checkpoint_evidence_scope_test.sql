\set ON_ERROR_STOP on
-- Run after checkpoint_service_test.sql, using its actual TCP verifier login.
DO $$ BEGIN
 IF current_database() <> 'worker_checkpoint_test' OR session_user <> 'checkpoint_fixture_verifier' THEN
  RAISE EXCEPTION 'not the disposable verifier fixture';
 END IF;
END $$;
BEGIN;
DO $$ BEGIN
 IF NOT public.devplane_checkpoint_run_visible('a0000000-0000-4000-8000-000000000007') THEN
  RAISE EXCEPTION 'second same-tenant run fixture missing';
 END IF;
END $$;
DO $$
DECLARE bad record;
BEGIN
 FOR bad IN SELECT * FROM (VALUES
  ('unknown-effect','a0000000-0000-4000-8000-000000000006'::uuid,repeat('c',64),repeat('a',64)),
  ('fixture-effect','a0000000-0000-4000-8000-000000000006'::uuid,repeat('d',64),repeat('a',64)),
  ('fixture-effect','a0000000-0000-4000-8000-000000000006'::uuid,repeat('c',64),repeat('d',64)),
  ('fixture-effect','a0000000-0000-4000-8000-000000000007'::uuid,repeat('c',64),repeat('a',64))
 ) AS candidates(effect_id,run_id,lease_pin,key_pin)
 LOOP
  BEGIN
   INSERT INTO public.worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at)
   VALUES(bad.effect_id,bad.run_id,bad.lease_pin,'{}','fixture',bad.key_pin,'fixture');
   RAISE EXCEPTION 'mismatched admission accepted: %',bad.effect_id;
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
 END LOOP;
 -- A matching scope must pass the SQL boundary; the trusted Go verifier,
 -- not SQL, remains responsible for signature and active-issuer validation.
 INSERT INTO public.worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at)
 VALUES('fixture-effect','a0000000-0000-4000-8000-000000000006',repeat('c',64),'{}','fixture',repeat('a',64),'fixture');
END $$;
ROLLBACK;
SELECT 'checkpoint evidence admission scope passed' AS qualification;
