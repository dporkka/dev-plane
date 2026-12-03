-- Qualification-only PostgreSQL contract. Not an installed migration.
-- Trusted host adapters must verify provenance and evidence; no public SQL grants.
CREATE TABLE artifact_resource_registry (
 worker_id text NOT NULL CHECK (worker_id<>''),
 resource_id text NOT NULL CHECK (resource_id<>''),
 run_id uuid NOT NULL REFERENCES agent_runs(id),
 owner_lease text NOT NULL CHECK (owner_lease<>''),
 evidence_sha256 text CHECK (evidence_sha256 ~ '^[0-9a-f]{64}$'),
 state text NOT NULL DEFAULT 'registered' CHECK (state IN ('registered','qualified','claimed','uncertain','removed')),
 claim_token text CHECK (claim_token<>''),
 PRIMARY KEY(worker_id,resource_id),
 CHECK ((state='registered')=(evidence_sha256 IS NULL)),
 CHECK ((state IN ('claimed','uncertain','removed'))=(claim_token IS NOT NULL))
);
CREATE FUNCTION artifact_register_ci_volume(w text,r text,run uuid,lease text)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
 PERFORM 1 FROM agent_runs WHERE id=run AND status IN ('admitting','running')
 AND execution_lease_token=lease AND execution_lease_expires_at>clock_timestamp()
 AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 INSERT INTO artifact_resource_registry(worker_id,resource_id,run_id,owner_lease)
 VALUES(w,r,run,lease) ON CONFLICT DO NOTHING;
 RETURN FOUND;
END $$;
-- Receipt digest identifies independently verified evidence, not proof by itself.
-- Register before physical allocation and qualify before execution lease release.
CREATE FUNCTION artifact_qualify_ci_volume(w text,r text,run uuid,lease text,receipt text)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
 IF receipt IS NULL OR receipt !~ '^[0-9a-f]{64}$' THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run AND status='completed'
 AND execution_lease_token=lease AND execution_lease_expires_at>clock_timestamp()
 AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE artifact_resource_registry SET state='qualified', evidence_sha256=receipt
 WHERE worker_id=w AND resource_id=r AND run_id=run AND owner_lease=lease AND state='registered';
 RETURN FOUND;
END $$;
-- No expiry-based takeover. A claim alone never authorizes physical deletion.
CREATE FUNCTION artifact_claim_ci_volume(w text,r text,run uuid,receipt text,claim text)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
 IF claim IS NULL OR claim='' OR receipt IS NULL THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run AND status='completed'
 AND execution_lease_token IS NULL AND execution_lease_expires_at IS NULL
 AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE artifact_resource_registry SET state='claimed',claim_token=claim
 WHERE worker_id=w AND resource_id=r AND run_id=run AND evidence_sha256=receipt AND state='qualified';
 RETURN FOUND;
END $$;
-- Only a trusted removal receipt can indicate success. Uncertain is terminal
-- until a separately reviewed recovery protocol exists.
CREATE FUNCTION artifact_finish_ci_volume(w text,r text,run uuid,claim text,removed boolean)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
 IF removed IS NULL THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE artifact_resource_registry SET state=CASE WHEN removed THEN 'removed' ELSE 'uncertain' END
 WHERE worker_id=w AND resource_id=r AND run_id=run AND claim_token=claim AND state='claimed';
 RETURN FOUND;
END $$;
REVOKE ALL ON FUNCTION artifact_register_ci_volume(text,text,uuid,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_qualify_ci_volume(text,text,uuid,text,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_claim_ci_volume(text,text,uuid,text,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_finish_ci_volume(text,text,uuid,text,boolean) FROM PUBLIC;
