# Artifact registry PostgreSQL qualification candidate

Stacked on #271. **Not a migration, not enabled, not qualified.** The SQL and harness are isolated in verification/ until independently reviewed and proven. The fixture incorporates the Up portions of canonical migrations 007 and 025 from #271, with minimal tasks/workspaces stubs, not a full schema migration test.

Proposed state machine: register under a live run lease before creating an exclusively named disposable CI volume; record a verified evidence digest before releasing the execution lease; claim only after completed status, released lease and absence of recovery review; retain uncertain outcome or a permanent tombstone. The SQL serializes transitions by locking the run row first. No automatic claim expiration or takeover.

Remaining mandatory gates:
- Resolve actual resource identity (worker generation, repository and organization scope) through the trusted allocator, bind creation and reference fencing to it, restrict SQL privileges to a dedicated role, and verify qualification receipt against durable evidence. These functions cannot establish those facts by themselves.
- Wire the existing RunLeaseManager, scheduler, worker resource allocator and #271 eligibility helper; ensure worker crashes, stale lease release and concurrent dispatch cannot authorize deletion. Persist recovery intents and reconcile ambiguous outcomes without destructive retries.
- Add full migration ledger/SQLite compatibility strategy and canonical schema parity before allocating a migration number. Check pending migration PRs.
- Run the provided PostgreSQL test against an isolated no-network fixture under the canonical host admission guard. The current run was refused with exit 75 on both workers; no SQL executed. The local fixture launcher is a qualification helper, not an operational cleanup command; it expects a verified cached image and removes only its own ephemeral test container. Review the hardcoded image identity before using on another host.
- Exercise actual disposable Podman volume allocation, reference checks, non-force deletion, crash recovery and concurrent allocator/collector fencing. The current harness tests registry state only, not real volume removal.
- No archive or deduplication executor is implemented. Integrate existing host budget work before adding new storage limits.

Do not deploy or merge until independent review, actual PostgreSQL qualification and integration acceptance are complete.
