-- Verification only. Uses #269 worker lifecycle row as the common lock.
-- Install only in a disposable database; no grants to existing application roles.
CREATE TABLE artifact_maintenance_claims (
 worker_id text NOT NULL, resource_id text NOT NULL,
 authority_generation bigint NOT NULL CHECK(authority_generation>0),
 token text NOT NULL CHECK(token<>''),
 outcome text NOT NULL DEFAULT 'pending' CHECK(outcome IN ('pending','uncertain','removed')),
 removal_sha256 text CHECK(removal_sha256 ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(worker_id,resource_id),
 FOREIGN KEY(worker_id,resource_id) REFERENCES artifact_resource_registry(worker_id,resource_id),
 CHECK ((outcome='removed')=(removal_sha256 IS NOT NULL))
);
-- Existing lifecycle methods already serialize on this row. Do not permit
-- leaving maintenance while cleanup is unresolved; no-op lock updates allowed.
CREATE FUNCTION artifact_guard_worker_transition() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
BEGIN
 IF (NEW.mode,NEW.generation) IS DISTINCT FROM (OLD.mode,OLD.generation)
 AND EXISTS(SELECT 1 FROM artifact_maintenance_claims WHERE worker_id=OLD.worker_id AND outcome IN ('pending','uncertain')) THEN
 RAISE EXCEPTION 'unresolved artifact maintenance claim';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER artifact_worker_transition_guard BEFORE UPDATE ON worker_lifecycle_state
 FOR EACH ROW EXECUTE FUNCTION artifact_guard_worker_transition();

-- Verification adapter: reservation_id=run UUID is a proposed correlation
-- contract, not yet implemented by production dispatch callers.
CREATE FUNCTION artifact_register_dispatch_volume(w text,g bigint,r text,run uuid,org uuid,repo uuid,lease text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
BEGIN
 PERFORM 1 FROM worker_lifecycle_state WHERE worker_id=w AND generation=g AND mode='ready' FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 PERFORM 1 FROM worker_dispatch_reservations WHERE worker_id=w AND reservation_id=run::text AND generation=g AND status='dispatched' FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run AND status IN ('admitting','running') AND execution_lease_token=lease
 AND execution_lease_expires_at>clock_timestamp() AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND OR NOT artifact_run_scope_matches(run,org,repo) THEN RETURN false; END IF;
 INSERT INTO artifact_resource_registry(worker_id,worker_generation,organization_id,repository_id,resource_id,run_id,owner_lease)
 VALUES(w,g::text,org,repo,r,run,lease) ON CONFLICT DO NOTHING;
 RETURN FOUND;
END $$;
CREATE FUNCTION artifact_qualify_dispatch_volume(w text,g bigint,r text,run uuid,org uuid,repo uuid,lease text,receipt text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
BEGIN
 -- A workload finishing during drain retains its original dispatch generation.
 PERFORM 1 FROM worker_lifecycle_state WHERE worker_id=w AND mode IN ('ready','draining') FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 PERFORM 1 FROM worker_dispatch_reservations WHERE worker_id=w AND reservation_id=run::text AND generation=g AND status='dispatched' FOR UPDATE;
 IF NOT FOUND OR receipt IS NULL OR receipt !~ '^[0-9a-f]{64}$' THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run AND status='completed' AND execution_lease_token=lease
 AND execution_lease_expires_at>clock_timestamp() AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND OR NOT artifact_run_scope_matches(run,org,repo) THEN RETURN false; END IF;
 UPDATE artifact_resource_registry SET state='qualified',evidence_sha256=receipt WHERE worker_id=w AND worker_generation=g::text
 AND resource_id=r AND run_id=run AND organization_id=org AND repository_id=repo AND owner_lease=lease AND state='registered';
 RETURN FOUND;
END $$;
-- Current maintenance generation is independent from immutable origin generation.
-- Must hold external host maintenance fence and verify evidence/physical identity.
CREATE FUNCTION artifact_begin_maintenance(w text,g bigint,r text,run uuid,org uuid,repo uuid,receipt text,claim text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
BEGIN
 PERFORM 1 FROM worker_lifecycle_state WHERE worker_id=w AND generation=g AND mode='maintenance' FOR UPDATE;
 IF NOT FOUND OR claim IS NULL OR claim='' THEN RETURN false; END IF;
 IF EXISTS(SELECT 1 FROM worker_dispatch_reservations WHERE worker_id=w AND status IN ('reserved','dispatched')) THEN RETURN false; END IF;
 PERFORM 1 FROM agent_runs WHERE id=run AND status='completed' AND execution_lease_token IS NULL
 AND execution_lease_expires_at IS NULL AND recovery_review_required_at IS NULL FOR UPDATE;
 IF NOT FOUND OR NOT artifact_run_scope_matches(run,org,repo) THEN RETURN false; END IF;
 UPDATE artifact_resource_registry a SET state='claimed',claim_token=claim
 WHERE a.worker_id=w AND a.resource_id=r AND a.run_id=run AND a.organization_id=org AND a.repository_id=repo
 AND a.evidence_sha256=receipt AND a.state='qualified'
 AND EXISTS(SELECT 1 FROM worker_dispatch_reservations d WHERE d.worker_id=w AND d.reservation_id=run::text AND d.generation::text=a.worker_generation AND d.status='completed');
 IF NOT FOUND THEN RETURN false; END IF;
 INSERT INTO artifact_maintenance_claims(worker_id,resource_id,authority_generation,token) VALUES(w,r,g,claim);
 RETURN true;
END $$;
-- No expiry or takeover. Only a trusted host adapter can provide a removal
-- receipt digest; it is not evidence verification by itself.
CREATE FUNCTION artifact_record_maintenance(w text,g bigint,r text,claim text,receipt text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE next_state text;
BEGIN
 PERFORM 1 FROM worker_lifecycle_state WHERE worker_id=w AND generation=g AND mode='maintenance' FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 IF receipt IS NOT NULL AND receipt !~ '^[0-9a-f]{64}$' THEN RETURN false; END IF;
 next_state:=CASE WHEN receipt IS NULL THEN 'uncertain' ELSE 'removed' END;
 UPDATE artifact_maintenance_claims SET outcome=next_state,removal_sha256=receipt WHERE worker_id=w AND resource_id=r
 AND authority_generation=g AND token=claim AND outcome='pending';
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE artifact_resource_registry SET state=next_state WHERE worker_id=w AND resource_id=r AND claim_token=claim AND state='claimed';
 IF NOT FOUND THEN RAISE EXCEPTION 'registry claim mismatch'; END IF;
 RETURN true;
END $$;
REVOKE ALL ON TABLE artifact_maintenance_claims FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_guard_worker_transition() FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_register_dispatch_volume(text,bigint,text,uuid,uuid,uuid,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_qualify_dispatch_volume(text,bigint,text,uuid,uuid,uuid,text,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_begin_maintenance(text,bigint,text,uuid,uuid,uuid,text,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION artifact_record_maintenance(text,bigint,text,text,text) FROM PUBLIC;
CREATE ROLE artifact_fixture_controller NOLOGIN;
GRANT USAGE ON SCHEMA public TO artifact_fixture_controller;
GRANT EXECUTE ON FUNCTION artifact_register_dispatch_volume(text,bigint,text,uuid,uuid,uuid,text),artifact_qualify_dispatch_volume(text,bigint,text,uuid,uuid,uuid,text,text),artifact_begin_maintenance(text,bigint,text,uuid,uuid,uuid,text,text),artifact_record_maintenance(text,bigint,text,text,text) TO artifact_fixture_controller;
