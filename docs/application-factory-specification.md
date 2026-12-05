# Factory Specification v1 (draft-only)

`application-factory plan-spec <sha256>` reads a bounded JSON specification from stdin. The caller must pin the exact bytes with a lowercase SHA-256. It delegates the application object to the existing Application Factory planner.

Required fields:
- `version`: `factory.spec.v1`.
- `source_sha256`: claimed SHA-256 of the source brief, not proof of its authenticity.
- `application`: existing version 1 Application Factory manifest, explicitly selected by an operator.
- `requirements`: nonempty array of unique IDs and descriptions.
- `tasks`: nonempty array of unique IDs, titles, dependencies, acceptance drafts and optional requirement IDs. Every requirement must be covered. Tasks are returned in deterministic dependency order.
- `spending_authorized`, `production_authorized`, `execution_authorized`: explicitly false.
- `review_required`: explicitly true.

Example (synthetic, no private producer data):

```json
{
  "version": "factory.spec.v1",
  "source_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "application": {"version":1,"name":"sample","backend":"go","ui":"none","database":"postgres","deployment":"local"},
  "requirements": [{"id":"REQ-001","description":"Provide a health endpoint"}],
  "tasks": [{"id":"T-001","title":"Health endpoint","requirement_id":"REQ-001","depends_on":[],"acceptance":["Health endpoint returns success"]}],
  "spending_authorized": false,
  "production_authorized": false,
  "execution_authorized": false,
  "review_required": true
}
```

The result is advisory and verification is `not-run`. Text is untrusted, not executable. No network calls, repository writes, persistence, task insertion, permissions, model spend, or deployment occur. A separate authenticated tenant-bound admission transaction, approval, authoritative budget and immutable receipt must precede any actual execution. The specification digest pins bytes, not authorization or source ownership. IDs are scoped to a specification revision; do not deduplicate globally by a task ID alone.

## Review-only API admission

The authenticated API accepts the exact same pinned bytes at
`POST /api/v1/projects/{projectID}/repositories/{repositoryID}/specification-drafts`
with `X-Specification-SHA256`. Active user, organization, project and repository
must match in the database transaction. The request body is bounded to 128 KiB.

A new draft returns 201; replay of identical bytes in the same scope returns
200 with the original receipt. Different exact bytes are a distinct revision.
The database retains the exact source JSON and one uniquely identified draft
task per revision in topological order, in one transaction. All authority flags
are false, and review remains required. The receipt does not authenticate the
producer or prove acceptance criteria were executed. These records are separate
from runnable tasks; there is deliberately no approval-to-dispatch transition.
A transient serialization error is safe to retry with the same bytes.

Migration 027 collides with a historical AgentVault outbox migration (the
historical outbox SQL is byte-identical to current 030). The shared migration
runner and API startup now deny an already-versioned database at 027 or
later if the expected factory draft and task columns are unavailable.
This is a schema compatibility stop gate, not proof of the original SQL
or an automatic reconciliation. Do not relabel Goose history, downgrade,
drop outbox rows, or run an upgrade against a live ambiguous database.
An independently approved, backup/restore-qualified reconciliation with
exact historical SQL and migration-ledger custody is still required for
the legacy lineage. Canonical 027 upgrades may proceed in disposable
qualification only; protected release remains separately gated.

## Review approval and terminal revocation

An active owner/admin of the owning organization may POST an empty body to
`.../specification-drafts/{draftID}/approve` with the exact
`X-Specification-SHA256` header. The draft creator cannot approve their own
draft. The server revalidates the exact source payload and separately persisted
ordered DAG before recording a review receipt. Claims of an admin role alone
are insufficient. A subsequent POST to `.../{draftID}/revoke` records a
separate linked event and permanently invalidates the approval for that
revision. Repeating the same decision by the original actor is idempotent,
except that a revoked approval cannot be replayed as active approval.

Review receipts are append-only through these API endpoints, not cryptographic
signatures or a defense against a privileged database administrator.
The database enforces a zero maximum spend in integer USD microunits. Review
approval does not authorize any paid or free model invocation, scheduler
dispatch, task promotion or deployment. Existing task budgets are not a safe
substitute for pre-call reservation: zero call limits may mean unlimited and
missing budgets can allow execution. No path to executable tasks is added
until dependency gating, fail-closed budget reservation, revocation checks and
runtime admission are independently qualified.

Migration 028 is a candidate-local additive migration. Reconcile numbering at
the protected release boundary.

## Advisory scheduler preview

The scheduler package's `PreviewFactoryDraft` consumes a pinned specification,
exact-byte-pinned repository verification configuration, explicit repository
and base SHA, and operator-supplied per-task ownership, resource cost and
criterion-to-gate bindings. It uses the existing dependency/ownership scheduler
to calculate hypothetical waves and includes the configured path gates plus
human approval and independent review. Work identifiers bind the normalized
operator mapping as well as repository, base, specification and config pins.
The output preserves criterion order, rejects unknown executable gate IDs,
and never turns a draft into claimable work. The real `NextWork` scheduler
rejects its draft items. Cost is a scheduler capacity unit, not a monetary
budget. No gate is executed and no verification result is claimed.

The caller must separately verify repository identity, actual base/config bytes,
current open PR conflicts, complete ownership boundaries, tenant and approval
revision. This preview is not an authorization or transactional promotion API.

## Guarded provider-attempt reservation (not activated)

The model router's separate `RouteCallGuarded` entry point requires a trusted
server-side attempt authority and a qualified adapter that provides and
enforces a conservative positive maximum cost for the exact attempt. Each
selected and fallback call consumes its own reservation before provider I/O.
A denial, unqualified adapter, invalid quote or accounting error is terminal.
Cancellation and uncertain results retain the entire reservation; this is a
conservative admission debit, not an actual provider invoice or measured usage.

The budget package's `RunAttemptLedger` binds reservations to an explicit
organization, running agent run, and policy SHA-256. A serializable transaction
increments the existing authority's aggregate cost and attempt counters and
inserts a fresh attempt row, or rolls back both. No implicit allowance exists
for a missing, zero, revoked, exhausted or mismatched authority. A reserved
attempt can record a single terminal local observation; failed/ambiguous
attempts are not refunded. Revocation prevents new reservations but is not a
promise to cancel a call already admitted. There is no grant provisioning API.

No live provider implements the qualified bound contract in this candidate.
Catalog estimates alone cannot provide such a bound, especially with gateway
rerouting and hidden retries. This is tested with synthetic providers only.
The legacy runner still uses its original router path; promotion is disabled.
Before activation, a privileged admission transaction must bind specification
approval, revision, tenant, organization/project/task policy, aggregate budget,
run and the verified provider contract. Claim/dispatch fencing, revocation,
crash recovery, authoritative usage reconciliation, and all other call sites
must be independently reviewed. Migration 029 is additive and candidate-local;
audit concurrent migration numbers again before protected release.

## Cumulative AgentVault migration qualification

The cumulative candidate retains factory migrations 027–029 and moves the
unpublished AgentVault outbox migration to 030. Preserve both original Git
histories. The disposable SQLite and PostgreSQL tests exercise upgrade from
29 to 30, rollback to 29 and reapplication, with existing factory draft,
review and zero-budget authority records retained. Rollback drops the outbox
and its contents; do not perform it on a database containing live receipts.
This is not a migration-history repair for a database that already applied
AgentVault's original 027. Inspect deployment migration custody independently
before any release. The guarded model route remains unactivated; no execution
admission, claim or dispatch authority is granted by this convergence.

## Privileged zero-spend execution preparation

Migration 031 persists a single non-executable preparation receipt per draft.
The internal preparation boundary requires an explicit owner/admin other than
the creator, an independent approval by a still-active owner/admin of the
owning tenant, an unrevoked exact specification revision, the exact persisted
DAG, repository identity, and the exact digest of the recomputed scheduler
preview (including base, configuration and task mappings). Preparation uses a
serializable transaction; exact replay returns the same receipt and mismatched
replay is rejected. Database-enforced monetary authority remains zero.

The live check revalidates membership, review, revocation, revision, preview
and receipt identity. It is not a claim token and must not be used as a
check-then-dispatch authority. A future fenced claim transaction must include
the same authority checks, dependency verification and actual repository and
configuration provenance. There is no new public route, runnable work item,
agent run, provider grant or dispatch side effect. No live adapters or legacy
runner paths are activated. Positive spending remains forbidden.

The PostgreSQL fixture applies migrations 001–031 and verifies concurrent
preparation replay and privilege removal. No deployed schema is changed.

## Internal factory promotion and planning lease fence

Migration 032 adds the preparation reference and monotonic claim generation to
the existing work-item store. Promotion recomputes and validates the exact
preparation inside a serializable transaction, namespaces all work IDs by the
preparation receipt, preserves the DAG and uses the existing scheduler's
dependency, cost and ownership decisions. The same repository-row write lock
serializes internal promotion and claims. Promotion is all-or-nothing and
idempotent. Another factory preparation for the same repository name is
conservatively rejected; this prototype has no retirement workflow.

Claims revalidate the live independent approval and exact persisted revision
inside their transaction. The stored serialized item and its indexed state,
holder, lease timestamp and generation must agree. Compare-and-update of the
generation prevents duplicate claims, and expired planning leases can be
reclaimed with a strictly higher generation. Generic work/evidence persistence
rejects the reserved factory namespace. These are internal planning leases,
not runner activation or external-effect authority.

No completion/landing transition is exposed yet: a bare landed state cannot
unblock dependencies. The authenticated verifier and exact-head landing
receipt must be connected before enabling that transition. A future worker
must consume the generation fence in its durable effect admission, using
the existing execution activation/epoch authority; read-only lease checks
are not sufficient to dispatch. No agent runs, paid model grants, production
effects or public routes are created. Legacy task scheduling and factory
planning lease capacity are not yet unified. The original AgentVault migration
history caveat remains; 032 is additive and candidate-local.

## Fenced execution identity and signed landing fixtures

The factory planning generation is now the epoch of the existing
`execution.Activation` primitive. The work/preparation-scoped logical
activation identity survives lease takeover. The transaction-scoped bridge
checks live preparation, review, holder, generation and expiry before an
internal effect may be recorded. Migration 033 records only a bounded
deterministic local digest fixture; the operation and output receipt commit
together. A higher generation replays the same logical result, conflicting
inputs fail closed, and revoked/stale leases cannot admit another effect.
There is no provider, command, tool callback, external dispatch or spend
authority, and no new public endpoint.

Migration 034 records a signed, canonical factory landing statement and its
exact CI artifact commitment. The existing signed remote CI policy must
pin repository, definition, signer and current attempt. A distinct trusted
landing issuer must establish actual ancestry/landing and independent human
approvals before signing. The statement binds tenant, preparation, work,
preview, base, head, generation and all required verifier gates. A server-only
resolver must independently supply the expected candidate head and live
transaction-scoped trust policy, never derive them from the receipt.
Completion and its durable evidence commit atomically under the planning
fence. Every subsequent factory claim revalidates landed dependencies.
Missing trust, wrong scope, unsigned evidence, tampering and bare landed
state fail closed. A landing statement is not a merge command.

No production trust resolver is configured. The SQLite and PostgreSQL tests
use synthetic issuer keys and independently pinned fixture policies.
Actual issuer provisioning, authenticated repository custody and policy
revocation, real runner and provider admission, unified legacy capacity,
preparation retirement, and a full autonomous application pilot remain
separate release requirements. Rollback of 033/034 drops evidence; preserve
durable custody first. Original AgentVault migration 027 history collision
remains a deployment reconciliation requirement.

## Terminal planning preparation retirement

Review approval/revocation, preparation and planning claims now acquire the
same tenant-scoped repository row lock before authority reads. PostgreSQL
serialization failures require a fresh transaction; they never authorize an
effect. The lock is scoped to active tenant/repository and privileged actor.
This does not serialize arbitrary external identity administration or worker
execution, which remain separate authorities.

Migration 038 adds an append-only-by-API retirement receipt for already-revoked,
zero-spend planning preparations. The exact linked approval and revocation,
preparation and preview digest and active administrative actor are rechecked in
the transaction. Exact same-actor replay returns the original receipt.
Historical work, leases, review, landing, checkpoint and effect evidence is
retained; no new execution authority is granted. Retirement does not recycle
capacity, terminate external processes or remove evidence. The existing
repository-wide promotion exclusion remains until the legacy/factory capacity
boundary and cancellation/retirement lifecycle are independently qualified.
No public retirement route or live landing trust is wired. A DBA can still
mutate these records; database role separation and custody are required for
production. Rolling back 038 loses retirement evidence.

## Exact retirement revision and verifier recovery qualification

Retirement recomputes the canonical scheduler preview even after review
revocation and checks both exact persisted bytes and their digest. The
caller cannot substitute changed base revision, specification bytes or
task bindings while retaining the original digest. The RED regression
reproduced the previous acceptance of a changed base; SQLite and disposable
PostgreSQL verify rejection after the repair. Prior work and evidence remain
unchanged, and retirement still cannot release capacity.

The converged worker verifier fixtures independently qualify actual SIGKILL
after observed durable commit and before client acknowledgement, replacement
host replay, and credential rotation/revocation on disposable PostgreSQL
18.7. This does not establish database-crash recovery or strict commit-instant
expiry. The sole verifier-admission authority remains separate from factory
planning. The upstream RED admission-provisioning finding remains unresolved:
do not infer independent intent authorization from a planning identity,
scheduler admission or caller-supplied lease digest. No live issuer or
external runner is activated.

Legacy scheduler capacity counts admitting/running agent_runs; factory
planning uses work_items and a different admission boundary. A future
integration must use one transactionally fenced capacity authority for
actual execution and retain proof of cancellation before recycling slots.
Do not translate planning lease expiry or retirement into external capacity
release. Independent review is required before enabling a real runner.
