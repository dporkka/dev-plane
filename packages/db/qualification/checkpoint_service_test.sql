\set ON_ERROR_STOP on
-- Run as the fixture's cluster owner, after the existing role fixture.
DO $$ BEGIN
 IF current_database() <> 'worker_checkpoint_test' THEN RAISE EXCEPTION 'not fixture'; END IF;
END $$;
-- A second run in the same tenant distinguishes tenant visibility from
-- exact admitted-run binding in the follow-up evidence scope regression.
INSERT INTO public.agent_runs(id,task_id,status)
VALUES ('a0000000-0000-4000-8000-000000000007','a0000000-0000-4000-8000-000000000005','queued');
CREATE ROLE checkpoint_fixture_worker LOGIN INHERIT PASSWORD 'fixture-only';
CREATE ROLE checkpoint_fixture_verifier LOGIN INHERIT PASSWORD 'fixture-only';
CREATE ROLE checkpoint_fixture_foreign LOGIN INHERIT PASSWORD 'fixture-only';
GRANT devplane_checkpoint_worker TO checkpoint_fixture_worker,checkpoint_fixture_foreign;
-- Original worker role could insert raw evidence; now it must fail.
SET SESSION AUTHORIZATION checkpoint_fixture_worker;
DO $$ BEGIN
 BEGIN
  INSERT INTO public.worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at)
  VALUES('unverified','a0000000-0000-4000-8000-000000000006',repeat('c',64),'{}','bad',repeat('a',64),'fixture');
  RAISE EXCEPTION 'worker accepted unverified evidence';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
RESET SESSION AUTHORIZATION;
GRANT devplane_checkpoint_verifier TO checkpoint_fixture_verifier;
INSERT INTO public.organizations(id,name,slug) VALUES ('b0000000-0000-4000-8000-000000000001','B','b');
INSERT INTO public.devplane_checkpoint_service_tenants(login_role,login_oid,organization_id)
SELECT rolname,oid,'a0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname IN ('checkpoint_fixture_worker','checkpoint_fixture_verifier');
INSERT INTO public.devplane_checkpoint_service_tenants(login_role,login_oid,organization_id)
SELECT rolname,oid,'b0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname='checkpoint_fixture_foreign';
-- Foreign login is mapped to another tenant. It must see nothing.
\connect worker_checkpoint_test checkpoint_fixture_foreign 127.0.0.1 5432
DO $$ BEGIN
 PERFORM set_config('app.organization_id','a0000000-0000-4000-8000-000000000001',false);
 IF session_user <> 'checkpoint_fixture_foreign' OR EXISTS(SELECT 1 FROM public.worker_checkpoint_admissions) OR EXISTS(SELECT 1 FROM public.worker_checkpoint_objects) OR EXISTS(SELECT 1 FROM public.worker_checkpoint_evidence) OR EXISTS(SELECT 1 FROM public.worker_checkpoint_issuers) THEN RAISE EXCEPTION 'foreign login visibility'; END IF;
END $$;
\connect worker_checkpoint_test checkpoint_fixture_worker 127.0.0.1 5432
DO $$ BEGIN
 IF session_user <> 'checkpoint_fixture_worker' OR NOT EXISTS(SELECT 1 FROM public.worker_checkpoint_admissions WHERE effect_id='fixture-effect') THEN RAISE EXCEPTION 'authorized login missing custody'; END IF;
 BEGIN
  INSERT INTO public.worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at) VALUES('unverified','a0000000-0000-4000-8000-000000000006',repeat('c',64),'{}','bad',repeat('a',64),'fixture');
  RAISE EXCEPTION 'worker inserted evidence';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
 BEGIN
  INSERT INTO public.devplane_checkpoint_service_tenants VALUES (session_user,0,'a0000000-0000-4000-8000-000000000001');
  RAISE EXCEPTION 'worker assigned tenant';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
\connect worker_checkpoint_test checkpoint_fixture_verifier 127.0.0.1 5432
BEGIN;
SELECT effect_id FROM public.worker_checkpoint_admissions WHERE effect_id='fixture-effect' FOR SHARE;
SELECT payload_hex FROM public.worker_checkpoint_objects WHERE effect_id='fixture-effect' FOR SHARE;
ROLLBACK;
DO $$ BEGIN
 IF NOT has_table_privilege(current_user,'public.worker_checkpoint_evidence','INSERT') THEN RAISE EXCEPTION 'verifier insert missing'; END IF;
 BEGIN
  INSERT INTO public.worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES('self-admission','a0000000-0000-4000-8000-000000000006',repeat('c',64),repeat('a',64),'{}','{}');
  RAISE EXCEPTION 'verifier self-admitted';
 EXCEPTION WHEN insufficient_privilege THEN NULL; END;
END $$;
SELECT 'service identity boundary passed' AS qualification;
