\set ON_ERROR_STOP on
-- Explicit disposable qualification only; NOT a migration or production grant.
DO $$ BEGIN
 IF current_database() <> 'factory_repair_test' THEN RAISE EXCEPTION 'not disposable repair fixture'; END IF;
END $$;
BEGIN;
CREATE TABLE repair_qualification.reservations (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 tenant text NOT NULL, repository text NOT NULL, work_item text NOT NULL,
 head_sha text NOT NULL CHECK (head_sha ~ '^[0-9a-f]{40}$'),
 generation bigint NOT NULL CHECK (generation > 0), holder text NOT NULL,
 pipeline_id text NOT NULL, run_id text NOT NULL, job_id text NOT NULL, attempt_id text NOT NULL,
 evidence_sha256 text NOT NULL CHECK (evidence_sha256 ~ '^[0-9a-f]{64}$'),
 outcome text NOT NULL CHECK (outcome='tests_failed'),
 created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL,
 max_spend_microusd bigint NOT NULL DEFAULT 0 CHECK (max_spend_microusd=0),
 execution_authorized boolean NOT NULL DEFAULT false CHECK (NOT execution_authorized),
 UNIQUE (tenant,repository,work_item,head_sha),
 CHECK (expires_at>created_at AND expires_at<=created_at+interval '5 minutes'),
 FOREIGN KEY (tenant,repository,work_item) REFERENCES repair_qualification.claims
);
REVOKE ALL ON SCHEMA repair_qualification FROM PUBLIC;
REVOKE ALL ON ALL TABLES IN SCHEMA repair_qualification FROM PUBLIC;
CREATE FUNCTION repair_qualification.reserve(
 p_tenant text,p_repo text,p_work text,p_head text,p_generation bigint,p_holder text,
 p_pipeline text,p_run text,p_job text,p_attempt text,p_evidence text,p_outcome text
) RETURNS TABLE(reservation_id bigint,fresh boolean)
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE c repair_qualification.claims%ROWTYPE;
 r repair_qualification.reservations%ROWTYPE;
 t timestamptz; deadline timestamptz;
BEGIN
 IF p_outcome IS DISTINCT FROM 'tests_failed' OR p_head IS NULL OR p_head !~ '^[0-9a-f]{40}$'
 OR p_evidence IS NULL OR p_evidence !~ '^[0-9a-f]{64}$' OR p_generation IS NULL OR p_generation<=0
 OR EXISTS (SELECT 1 FROM unnest(ARRAY[p_tenant,p_repo,p_work,p_holder,p_pipeline,p_run,p_job,p_attempt]) AS u(v)
 WHERE v IS NULL OR length(v) NOT BETWEEN 1 AND 256 OR v !~ '^[A-Za-z0-9][A-Za-z0-9_./:-]*$')
 THEN RAISE EXCEPTION 'invalid repair observation'; END IF;
 -- Model a trusted, transaction-scoped claim resolver. The fixture's owner
 -- supplies identities; no agent-facing SQL privilege is provided.
 SELECT * INTO c FROM repair_qualification.claims
 WHERE tenant=p_tenant AND repository=p_repo AND work_item=p_work FOR UPDATE;
 t:=clock_timestamp();
 IF NOT FOUND OR NOT c.active OR c.head_sha<>p_head OR c.generation<>p_generation
 OR c.holder<>p_holder OR NOT isfinite(c.deadline) OR c.deadline<=t
 THEN RAISE EXCEPTION 'invalid or expired claim'; END IF;
 SELECT * INTO r FROM repair_qualification.reservations
 WHERE tenant=p_tenant AND repository=p_repo AND work_item=p_work AND head_sha=p_head;
 IF FOUND THEN
  IF r.generation<>p_generation OR r.holder<>p_holder OR r.pipeline_id<>p_pipeline
   OR r.run_id<>p_run OR r.job_id<>p_job OR r.attempt_id<>p_attempt OR r.evidence_sha256<>p_evidence
   OR r.expires_at<=t
  THEN RAISE EXCEPTION 'reservation conflict'; END IF;
  RETURN QUERY SELECT r.id,false; RETURN;
 END IF;
 deadline:=LEAST(c.deadline,t+interval '5 minutes');
 INSERT INTO repair_qualification.reservations(tenant,repository,work_item,head_sha,generation,holder,pipeline_id,run_id,job_id,attempt_id,evidence_sha256,outcome,created_at,expires_at)
 VALUES(p_tenant,p_repo,p_work,p_head,p_generation,p_holder,p_pipeline,p_run,p_job,p_attempt,p_evidence,p_outcome,t,deadline)
 RETURNING * INTO r;
 RETURN QUERY SELECT r.id,true;
END $$;
REVOKE ALL ON FUNCTION repair_qualification.reserve(text,text,text,text,bigint,text,text,text,text,text,text,text) FROM PUBLIC;
COMMIT;
