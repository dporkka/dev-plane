-- Opt-in PostgreSQL rollout candidate, not an automatic Goose migration.
-- Install as trusted schema owner in public only, after draining old writers.
BEGIN;
CREATE FUNCTION public.guard_managed_dispatch_identity() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE managed boolean;
BEGIN
 IF TG_TABLE_NAME='scheduler_dispatch_assignments' THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'assignment history immutable' USING ERRCODE='23514'; END IF;
  IF (to_jsonb(NEW)-'state') IS DISTINCT FROM (to_jsonb(OLD)-'state') OR
     (NEW.state<>OLD.state AND NOT(OLD.state='issued' AND NEW.state IN ('consumed','revoked'))) THEN
   RAISE EXCEPTION 'assignment identity or state immutable' USING ERRCODE='23514';
  END IF;
 ELSIF TG_TABLE_NAME IN ('scheduler_terminal_receipts','scheduler_host_quiescence_receipts') THEN
  RAISE EXCEPTION 'terminal receipt immutable' USING ERRCODE='23514';
 ELSE
  SELECT EXISTS(SELECT 1 FROM public.scheduler_dispatch_assignments WHERE worker_id=OLD.worker_id AND reservation_id=OLD.reservation_id) INTO managed;
  IF managed THEN
   IF TG_OP='DELETE' THEN RAISE EXCEPTION 'managed history immutable' USING ERRCODE='23514'; END IF;
   IF TG_TABLE_NAME='worker_dispatch_reservations' THEN
    IF (to_jsonb(NEW)-'status') IS DISTINCT FROM (to_jsonb(OLD)-'status') OR
       (NEW.status<>OLD.status AND NOT((OLD.status='reserved' AND NEW.status IN ('dispatched','cancelled')) OR (OLD.status='dispatched' AND NEW.status='completed'))) THEN
     RAISE EXCEPTION 'managed reservation identity or state immutable' USING ERRCODE='23514';
    END IF;
   ELSIF to_jsonb(NEW) IS DISTINCT FROM to_jsonb(OLD) THEN
    RAISE EXCEPTION 'managed artifact ownership immutable' USING ERRCODE='23514';
   END IF;
  END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;

CREATE FUNCTION public.check_managed_dispatch_state() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE wid text; rid text; a public.scheduler_dispatch_assignments%ROWTYPE; d public.worker_dispatch_reservations%ROWTYPE; owned boolean; terminal boolean; host_quiescent boolean;
BEGIN
 IF TG_OP='DELETE' THEN wid:=OLD.worker_id; rid:=OLD.reservation_id; ELSE wid:=NEW.worker_id; rid:=NEW.reservation_id; END IF;
 SELECT * INTO a FROM public.scheduler_dispatch_assignments WHERE worker_id=wid AND reservation_id=rid;
 IF NOT FOUND THEN RETURN NULL; END IF;
 SELECT * INTO d FROM public.worker_dispatch_reservations WHERE worker_id=wid AND reservation_id=rid;
 IF NOT FOUND OR d.generation<>a.generation THEN RAISE EXCEPTION 'managed dispatch identity mismatch' USING ERRCODE='23514'; END IF;
 IF NOT EXISTS(SELECT 1 FROM public.worker_dispatch_bindings b WHERE b.worker_id=wid AND b.reservation_id=rid AND b.command_sha256=a.command_sha256) THEN RAISE EXCEPTION 'managed command binding mismatch' USING ERRCODE='23514'; END IF;
 SELECT EXISTS(SELECT 1 FROM public.artifact_dispatch_runs b WHERE b.worker_id=wid AND b.reservation_id=rid AND b.generation=a.generation AND b.command_sha256=a.command_sha256 AND b.run_id=a.run_id AND b.organization_id=a.organization_id AND b.repository_id=a.repository_id AND b.lease_sha256=a.lease_sha256) INTO owned;
 SELECT EXISTS(SELECT 1 FROM public.scheduler_terminal_receipts t WHERE t.worker_id=wid AND t.reservation_id=rid) INTO terminal;
 SELECT EXISTS(SELECT 1 FROM public.scheduler_host_quiescence_receipts h WHERE h.worker_id=wid AND h.reservation_id=rid) INTO host_quiescent;
 IF NOT (
   (a.state='issued' AND d.status='reserved' AND NOT owned AND NOT terminal AND NOT host_quiescent) OR
   (a.state='revoked' AND d.status='cancelled' AND NOT owned AND NOT terminal AND NOT host_quiescent) OR
   (a.state='consumed' AND owned AND ((d.status='dispatched' AND NOT terminal AND NOT host_quiescent) OR (d.status='completed' AND terminal AND host_quiescent)))
 ) THEN RAISE EXCEPTION 'managed dispatch transaction inconsistent' USING ERRCODE='23514'; END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION public.guard_managed_dispatch_identity() FROM PUBLIC;
REVOKE ALL ON FUNCTION public.check_managed_dispatch_state() FROM PUBLIC;
CREATE TRIGGER guard_assignment_identity BEFORE UPDATE OR DELETE ON public.scheduler_dispatch_assignments FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE TRIGGER guard_terminal_identity BEFORE UPDATE OR DELETE ON public.scheduler_terminal_receipts FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE TRIGGER guard_host_receipt_identity BEFORE UPDATE OR DELETE ON public.scheduler_host_quiescence_receipts FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE TRIGGER guard_reservation_identity BEFORE UPDATE OR DELETE ON public.worker_dispatch_reservations FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE TRIGGER guard_artifact_owner BEFORE UPDATE OR DELETE ON public.artifact_dispatch_runs FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE TRIGGER guard_command_binding BEFORE UPDATE OR DELETE ON public.worker_dispatch_bindings FOR EACH ROW EXECUTE FUNCTION public.guard_managed_dispatch_identity();
CREATE CONSTRAINT TRIGGER check_assignment_state AFTER INSERT OR UPDATE ON public.scheduler_dispatch_assignments DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_managed_dispatch_state();
CREATE CONSTRAINT TRIGGER check_reservation_state AFTER INSERT OR UPDATE ON public.worker_dispatch_reservations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_managed_dispatch_state();
CREATE CONSTRAINT TRIGGER check_terminal_state AFTER INSERT ON public.scheduler_terminal_receipts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_managed_dispatch_state();
CREATE CONSTRAINT TRIGGER check_host_receipt_state AFTER INSERT ON public.scheduler_host_quiescence_receipts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_managed_dispatch_state();
CREATE CONSTRAINT TRIGGER check_artifact_owner_state AFTER INSERT OR UPDATE ON public.artifact_dispatch_runs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_managed_dispatch_state();
COMMIT;
