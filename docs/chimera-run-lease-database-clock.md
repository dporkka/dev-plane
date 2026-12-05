# Run lease database time — validation-only

Exact parent #418 preserves #417 through #412 and all predecessor ancestry.
Original local alternatives, Cloud #1457 and WORKER-CLOCK-SHA256SUMS remain
unchanged. #417 has no hosted build/test/lint result on its stacked base;
CodeRabbit skipped its automatic review. HIGH risk, independent approval
required, no merge/deployment.

The existing worker lease manager now samples the same database clock as
checkpoint evidence. Acquire and Renew no longer accept a caller-provided
timestamp. Both obtain the existing run-row lock before sampling time:
PostgreSQL SELECT FOR UPDATE, SQLite serialized writer transaction.
Existing atomic claim/renew predicates, token, recovery marker and terminal
status handling remain the authority; no second scheduler, lease or epoch
store is introduced. The advisory review sweep uses a database-time snapshot.
Existing explicit-time SQL helpers are private and used by deterministic
historical test fixtures; live callers use the public database-time methods.
Unknown database drivers fail closed. The ownership transaction is bounded
by a five-second context and checks the new expiry once more before commit.
No additional dependencies.

RED: a caller clock 24 hours ahead persisted an invalid future heartbeat.
GREEN: public API removes the caller timestamp, SQLite tests pass. Actual
PostgreSQL 18.7 race-detector test observed a waiting renewal in
pg_stat_activity while a competing transaction held the run-row lock.
A canceled lock wait also failed. After lease expiry the renewal failed,
expiry remained unchanged, and the
advisory review sweep marked the run without re-execution. The existing
migrated checkpoint/registry suite also passed through version 037.

A final database clock sample is not a strict real-time COMMIT guarantee.
This is not automatic reclamation of expired runs or proof of exactly-once
external effects. Review transaction contention, serialization errors,
execution cancellation, and live activation admission before rollout.
The existing resolver remains unwired to a production caller.

## Trust role qualification blocker

Actual disposable PostgreSQL probe created a NOLOGIN role with SELECT only
on worker_checkpoint_issuers. Ordinary SELECT succeeded; SELECT FOR SHARE
failed with permission denied. The current resolver requires shared row
locks on issuer, admission and custody records to serialize revocation and
replacement. Do not grant workers broad UPDATE privileges merely to enable
row locks. Qualify a narrowly scoped locking interface (e.g. reviewed
SECURITY DEFINER routines with fixed schema/search_path, minimal EXECUTE
grants, explicit ownership, PUBLIC revocation and negative privilege tests)
before connecting the trust registry to an operational worker. Verify
issuer/admission/custody writer separation, lock/revocation ordering, and
inherited/default privileges against actual non-superuser connections.
No production roles, grants, keys or trust records were created.
The SELECT-only probe preceded #418. That concurrent candidate retains the
existing FOR SHARE resolver and provides explicit NOLOGIN capability roles,
identity-column locking privileges and immutable-data triggers. This successor
preserves that exact script; the actual disposable PostgreSQL 18.7 role fixture
passed, including denied identity writes and one-way revocation. Production login memberships, tenant RLS and
reviewed grants/ownership remain separate. Prior local #417-based candidate
dc25f83ff0adf10f1953a21fa09fa1aad509752c is retained independently.

No actual historical database was changed. Previous synthetic backup/restore
proof remains preserved; historical reconciliation needs separately approved
provenance and restoration procedures. Native OS, CI runner integration,
supervision, package publishing and other qualification lanes remain separate.
