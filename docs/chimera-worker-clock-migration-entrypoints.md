# Worker checkpoint database clock and guarded migration commands

Validation-only, HIGH risk. Exact parent #416 retains #415, #414, #413, #412,
#411 and all required predecessor histories. #413 hosted lint, test, build
and read-only queue regression passed; CodeRabbit skipped and formal
independent approval remains outstanding. Cloud #1457 is independent.

## Guarded repository migration entrypoints

The existing database wrapper remains the sole migration compatibility
guard. The root Makefile now invokes its Go command for up and explicit
single-step down, using DATABASE_URL from the environment, not CLI args.
The command requires a canonical migration directory and does not alter
the migration ledger or try to repair historical conflicts. The old
Makefile entrypoint regression failed because raw Goose was unavailable;
the new subprocess tests prove both actual Makefile commands reject the
legacy outbox-027 database without changing the row or ledger. A fresh
canonical SQLite fixture upgrades, rolls back one step and upgrades again.
Raw externally invoked Goose still bypasses the wrapper; status/version
remain existing diagnostic commands. Use reviewed exclusive migration
admission and backups. The destructive db-reset target is not a recovery
or reconciliation command.

Actual PostgreSQL 18.7 in a resource-bounded disposable rootless
container: reconstructed legacy 027, rejected up/down, pg_dump custom
archive and pg_restore --single-transaction into a separate database.
Compared complete synthetic outbox row and applied-version ledger
projections before/after restoration, and after both guarded command
denials. All were byte-identical. Archive and logs retained outside the
repository. This proves fixture backup/restore custody, not an approved
production reconciliation or a production restore SLA. No actual
deployment database was inspected. No historical migration file changed.

## Worker checkpoint deadline

The existing run-row transaction is unchanged as authority. Database
time is sampled after locking, after bounded signature/custody
verification, and immediately before commit; PostgreSQL uses
clock_timestamp(), not the frozen transaction timestamp. SQLite uses
the database's UTC millisecond-resolution clock. The persisted receipt
creation timestamp uses database time. Unknown drivers fail closed.
This is not a new lease authority and does not mint a grant. The
existing server-owned resolver remains unwired; signer and custody
provisioning, authoritative epoch admission, lease acquisition/renewal
clock semantics and strict concurrent revocation policy require further
qualification. A clock sample before COMMIT is not a hard real-time
guarantee that the commit completes before that instant's lease deadline.

Tests: missing clock contract RED on the earlier #415-based local candidate;
#416 supplies the single clock implementation and the local test is adapted; SQLite clock progression and
expired-during-verification denial; actual PostgreSQL 18.7 race-detector
fixture verifies fresh clock progression within one transaction, denial
after a real competing row lock outlives the lease (before custody access),
and denial during verification before any fresh evidence is committed.
Existing valid receipt, replay, signature, revoked issuer and stale
token tests remain. No live worker activation, network-backed resolver,
external effects, production mutations or paid commitments. No new
external dependency; existing PostgreSQL and SQLite drivers are reused.

The independently developed #415-based local candidate 138a0bbfe85c75ad6f8cc8334134a9bf5d266053 is preserved without publishing a competing clock.
