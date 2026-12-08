# Chimera continuation: worker lease checkpoint evidence

Preserve #414 and #413 as exact ordered merge parents and all predecessors.
Use one migration-custody guard: #413's ledger/table checks and both migration
directions, with #414's required-column probes. A test reproduced rollback
of incomplete draft tables before convergence; the unified guard denies it.
Preserve #413's concurrent synthetic-effect test and #414's checkpoint writer.

The worker evidence writer uses the actual agent_runs execution lease token
and existing RunLeaseManager rather than a planning claim. It locks the run
row in a serializable transaction, checks running state, no recovery marker,
current token and fresh expiration, and asks a server-owned resolver for
the exact pre-admitted activation, intent, current issuer and immutable
custody scoped to run, lease fingerprint and effect ID. The resolver must
bind this lease to an already admitted intent and must serialize issuer
revocation with commit (including appropriate policy-row locks). It must
not perform network or dispatch operations. No production resolver or
runtime invocation is wired. The verifier authenticates before custody access.
The new worker_checkpoint_evidence table retains signature, key fingerprint,
receipt and lease fingerprint, never the raw token. Same-lease identical
replay is allowed only after current trust and custody verification; other
leases are not permitted to reuse this evidence. A five-second context bound
and 4 MiB artifact/64 KiB receipt limits apply. A fresh host clock is checked
again before commit; this is not a database-clock or strict commit-time
deadline guarantee. Production clock/lock contention, transaction-safe key
revocation, key/custody provisioning and authenticated admission remain
independent review gates. No automatic retry, new execution permission,
external effect, endpoint or provider activation is introduced.

Focused SQLite and PostgreSQL fixtures passed. The final PostgreSQL test
uses all migrations through 036, real UUID tenant/repository/task/run
records and the actual worker evidence table. The fixture's issuer and
artifact resolver are synthetic, not production authority. Missing trust,
wrong token, bad signature before custody access, same-lease replay,
revoked issuer and expired lease are tested. PostgreSQL canonical migration
027 upgrades to 036; legacy outbox 027 denies upgrade/rollback and
preserves data. Planning checkpoint and concurrent synthetic-effect
PostgreSQL tests also passed. Full repository tests passed before the
final PostgreSQL fixture refinement; final full suite is rerun. Independent
Codex review failed before review due to unavailable configured credential.
Hosted lint on #413 passed; #414 had no reported hosted test/lint checks
at initial audit. Candidate remains HIGH risk and draft.

Bounded Bubblewrap CPU probe reused existing systemd user cgroup controls:
50% CPU quota, 3.000 wall-seconds, 1.498 CPU-seconds, ratio 0.4994;
unit removed. Prior memory/PID exhaustion, native musl Rust and APK
qualification retained. No production Bubblewrap adapter or adversarial
descendant escape qualification. ThinkPad allocated metadata 94.45% with
substantial free/unallocated capacity; conservative VM deferral remains.
No production migration, paid commitment, key retrieval, branch protection
change or automatic merge.
