# Checkpoint verifier crash and credential qualification

HIGH risk; validation only. Exact #426 retained. This successor retains
the local process-death qualification and exact concurrent #428 command
cleanup as ordered parents. The local alternative cleanup remains in its
parent history; the converged tree uses #428's stricter argument parser.
#425, #427 and #429 remain independent NuOS candidates.

Hosted #426 run 47572100760 failed specifically on gocritic exitAfterDefer
in the dedicated command. No other failure was established by that run.
The command now returns errors through a function that unwinds defers;
only main exits after cleanup. No lint suppression or workflow changes.

The PostgreSQL fixture uses a disposable ephemeral Ed25519 CA to sign
short-lived client leaves with clientAuth usage, and the verifier trusts
only that fixture CA. It is NOT an approved production issuance workflow.
The first verifier host runs in its own test subprocess, commits the
signed admitted checkpoint, and its exact child PID is SIGKILLed after
another connection observes the durable row and before the client reads
the response. A replacement host returns an idempotent replay; exactly
one durable row remains. This is process death after observed commit,
not a database crash or a lost commit acknowledgement inside the driver.
Temporary key files are test-only with mode 0600 and fixture cleanup.
The expanded fixture also denies an expired registration and atomically
replaces the privileged login mapping; the old existing connection loses
authority and the replacement non-superuser login can replay via TLS.
Only disposable fixture state is changed.

Independent admission audit: factoryAdmissionReceipt and
factoryClaimReceipt explicitly carry no execution authorization. The
factoryActivationTx helper yields a preparation-scoped planning identity,
not a UUID-backed live run or external-effect grant. SchedulerAdmission
checks capacity and budget for real run claims, but is not an independent
checkpoint-intent issuer. Do not translate a planning identity or
scheduler admission into a live grant or automatically populate the
checkpoint admission registry. A future reviewed integration must bind
an independently authorized canonical manifest, exact activation/epoch,
intent, issuer and lease to the existing UUID run in one fenced transaction.
Production CA and independent admission authority remain unwired.

The prior certificate/issuer/lease deadline checks are retained.
Expiration is checked against the database clock; strict commit-instant
expiry is still not proven. No production provisioning, paid commitment,
production mutation or automatic HIGH-risk merge. Independent review
remains mandatory. The configured Codex review credential was unavailable.

## #430/#429 convergence

This validation-only merge preserves ordered parents #430
15bf6b3ff8b489c48540a0ee9e4a492469ce97e5 and #429
0d002a3c63fcb756eb38799c5f64577eca161a30, including exact #428, #426,
#425, #424 and all predecessor histories. #427 offline worker plans and
#431 retirement and migration custody remain independent. No authority,
runtime provider, historical migration or production role is changed.

Hosted advisory run 47572943516 failed on the crash fixture's revive
context-as-argument diagnostic. The helper now takes context first;
the call site follows it. No suppression or workflow changes.
Actual disposable PostgreSQL 18.7 rerun passed both migrated worker
checkpoint and mTLS verifier race fixtures, including the exact child
SIGKILL after observed durable commit and replacement host replay.
The prior admission-red.patch and admission-red.log remain separate
and unchanged. The direct admission-write defect is unresolved; no
blocked provisioning repair was retried or bypassed.

Actual native Fedora tests passed all 16 NuOS tests using installed
libc, jemalloc and mimalloc paths. The existing cached Chimera image
60e57399ed7a6ea10d6a134947a4004931baa6a2fc24090fd925e2e98a327d87
ran the exact merged compiler probe with no network, read-only root
and source, dropped capabilities, bounded RAM/CPU/PIDs and temporary
scratch. All 21 checksummed samples passed (baseline/ThinLTO/PGO).
These synthetic observations establish harness functionality, not
native OS comparison or performance promotion. No new image or tools
were downloaded; native ARM64 and FreeBSD remain unqualified.

Independent admission/epoch authorization, signed private source broker,
global writer lock ordering, historical migration reconciliation,
Woodpecker/Dagger runner wiring and independent exact-head review
remain separate gates. No production mutation, paid commitment,
automatic merge or new execution authority. HIGH risk, validation only.
