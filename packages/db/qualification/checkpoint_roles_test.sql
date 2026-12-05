\set ON_ERROR_STOP on
-- Fresh disposable migrated DB with fixture run; no production identities.
DO $$ BEGIN
 IF current_database() <> 'worker_checkpoint_test' THEN RAISE EXCEPTION 'not fixture'; END IF;
END $$;
DO $$ BEGIN
 IF (SELECT count(*) FROM pg_roles WHERE rolname IN ('devplane_checkpoint_admission','devplane_checkpoint_issuer','devplane_checkpoint_custody','devplane_checkpoint_worker') AND NOT rolcanlogin AND NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolbypassrls) <> 4 THEN
  RAISE EXCEPTION 'unsafe role attributes';
 END IF;
 IF EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.roleid WHERE r.rolname IN ('devplane_checkpoint_admission','devplane_checkpoint_issuer','devplane_checkpoint_custody','devplane_checkpoint_worker')) THEN
  RAISE EXCEPTION 'unexpected automatic role membership';
 END IF;
END $$;
SET ROLE devplane_checkpoint_issuer;
INSERT INTO public.worker_checkpoint_issuers(run_id,key_sha256,provider,key_hex,max_artifact_bytes,valid_until)
VALUES ('a0000000-0000-4000-8000-000000000006',repeat('a',64),'fixture',repeat('b',64),1024,clock_timestamp()+interval '1 hour');
DO $$ BEGIN
 BEGIN
  UPDATE public.worker_checkpoint_issuers SET provider='foreign';
  RAISE EXCEPTION 'issuer altered identity';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  INSERT INTO public.worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES('issuer-self-admission','a0000000-0000-4000-8000-000000000006',repeat('c',64),repeat('a',64),'{}','{}');
  RAISE EXCEPTION 'issuer self-admitted';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
RESET ROLE;
SET ROLE devplane_checkpoint_admission;
INSERT INTO public.worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload)
VALUES ('fixture-effect','a0000000-0000-4000-8000-000000000006',repeat('c',64),repeat('a',64),'{}','{}');
DO $$ BEGIN
 BEGIN
  UPDATE public.worker_checkpoint_admissions SET recipe_payload='tampered';
  RAISE EXCEPTION 'admission mutated';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  INSERT INTO public.worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES('fixture-effect','ref','00');
  RAISE EXCEPTION 'admission wrote custody';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
RESET ROLE;
SET ROLE devplane_checkpoint_custody;
INSERT INTO public.worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES('fixture-effect','ref','ab');
DO $$ BEGIN
 BEGIN
  DELETE FROM public.worker_checkpoint_objects;
  RAISE EXCEPTION 'custody deleted bytes';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_objects SET payload_hex='ff';
  RAISE EXCEPTION 'custody altered bytes';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_issuers SET revoked_at=clock_timestamp();
  RAISE EXCEPTION 'custody revoked issuer';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
RESET ROLE;
SET ROLE devplane_checkpoint_worker;
BEGIN;
SELECT a.effect_id,i.provider FROM public.worker_checkpoint_admissions a JOIN public.worker_checkpoint_issuers i ON i.run_id=a.run_id AND i.key_sha256=a.key_sha256 WHERE a.effect_id='fixture-effect' FOR SHARE OF a,i;
SELECT payload_hex FROM public.worker_checkpoint_objects WHERE effect_id='fixture-effect' FOR SHARE;
DO $$ BEGIN
 BEGIN
  UPDATE public.worker_checkpoint_admissions SET effect_id='changed' WHERE effect_id='fixture-effect';
  RAISE EXCEPTION 'worker altered admission';
 EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_objects SET effect_id='changed' WHERE effect_id='fixture-effect';
  RAISE EXCEPTION 'worker altered custody';
 EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_issuers SET key_sha256=repeat('d',64);
  RAISE EXCEPTION 'worker altered issuer';
 EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN
  INSERT INTO public.worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES('foreign','a0000000-0000-4000-8000-000000000006',repeat('c',64),repeat('a',64),'{}','{}');
  RAISE EXCEPTION 'worker self-admitted';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  TRUNCATE public.worker_checkpoint_objects;
  RAISE EXCEPTION 'worker truncated custody';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_issuers SET revoked_at=clock_timestamp();
  RAISE EXCEPTION 'worker revoked issuer';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  UPDATE public.worker_checkpoint_evidence SET receipt_payload='tampered';
  RAISE EXCEPTION 'worker altered evidence';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
COMMIT;
RESET ROLE;
SET ROLE devplane_checkpoint_issuer;
UPDATE public.worker_checkpoint_issuers SET revoked_at=clock_timestamp() WHERE run_id='a0000000-0000-4000-8000-000000000006' AND key_sha256=repeat('a',64);
DO $$ BEGIN
 BEGIN
  UPDATE public.worker_checkpoint_issuers SET revoked_at=NULL WHERE key_sha256=repeat('a',64);
  RAISE EXCEPTION 'issuer resurrected key';
 EXCEPTION WHEN check_violation THEN NULL; END;
END $$;
RESET ROLE;
-- Even the ordinary migration owner cannot mutate custody without
-- deliberately disabling/dropping the append-only protections.
DO $$ BEGIN
 BEGIN
  UPDATE public.worker_checkpoint_objects SET payload_hex='ff' WHERE effect_id='fixture-effect';
  RAISE EXCEPTION 'owner mutated custody';
 EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN
  DELETE FROM public.worker_checkpoint_admissions WHERE effect_id='fixture-effect';
  RAISE EXCEPTION 'owner deleted admission';
 EXCEPTION WHEN check_violation THEN NULL; END;
 BEGIN
  TRUNCATE public.worker_checkpoint_evidence;
  RAISE EXCEPTION 'owner truncated evidence';
 EXCEPTION WHEN check_violation THEN NULL; END;
END $$;
SELECT 'checkpoint role boundary passed' AS qualification;
