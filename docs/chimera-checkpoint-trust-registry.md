# Chimera continuation: checkpoint trust registry

Preserve exact #415 and its #414/#413 ordered convergence, all predecessors
and prior qualification evidence. HIGH risk; no automatic merge or production
migration. Migration 037 adds run-scoped public issuer keys, pre-admitted
intent/recipe records and bounded opaque artifact byte records. PostgreSQL
resolver uses existing worker evidence transaction, not a new scheduler.
The actual run/lease fingerprint/effect identity select one admitted record;
a receipt cannot choose its issuer. Key bytes must match their SHA256 pin.
Recipe and intent are validated, and artifact bytes are opened only after
signature verification. PostgreSQL shared row locks on issuer, admission
and artifact prevent concurrent updates/deletion while evidence commits.
Revoked or expired issuer records deny new commits and replays. The
artifact is bounded, referenced by effect and exact opaque identifier;
digest verification catches replacement. Row locks give transaction-time
custody stability, not an immutable object store across transactions.
No production provisioning or admission writer is wired. The independently
authorized admission service must populate these records and enforce distinct
database roles, append-only artifact/admission rules, controlled revocation,
and provenance. Workers/issuers must not be able to provision their own
trust. Hex storage is a bounded initial adapter, not a bulk artifact system.

Worker lease validation uses PostgreSQL clock_timestamp() before and after
verification, and a database clock on the SQLite development lane. Issuer
expiry is rechecked at the final boundary. Run and policy locks serialize
ownership changes and revocation. A remaining gap exists between the final
clock check and database commit; strict commit-time deadline semantics and
cross-clock acquisition/renewal behavior are not qualified. No claim of
production execution authority or endpoint activation.

Actual tests: fresh migrated PostgreSQL through 037; four competing registry
checkpoint writes yield one fresh commit, serialization losers may retry;
policy revocation competes with held shared locks and times out; completed
revocation denies replay. Tampered bytes and lease expiry during delayed
verification reject. SQLite regression, worker race/vet, full repository
suite and real historical migration guard tests passed. Migration 027 legacy
upgrade/rollback remains denied without data loss. GitNexus impact/detect
attempt used stale index (350 commits behind; target unavailable); not
accepted as qualification. Independent review and hosted CI remain gates.

Bounded Bubblewrap/systemd test created a child in a separate session
ignoring SIGTERM; runtime expired and transient unit was removed. This
is a specific cleanup fixture, not adversarial sandbox certification.
Previous 49.94% CPU quota, memory/PID, Rust and APK evidence preserved.
Existing Chimera image lacks cargo and go; attempted Cargo workload could
not start. No new image or package download, no production mutation.
FreeBSD VM deferred under conservative Btrfs metadata admission; no storage
changes. Nuggit #17 and NuLang #2911 audited and preserved separately;
full native workloads, packaging/redistribution, portable service manifests,
and repeated cross-provider benchmarks remain pending.
