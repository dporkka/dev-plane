# Nuggit WAL event pilot

Status: offline adapter only. No endpoint registration, scheduler changes, merge
authority, repository migration or production deployment.

The existing Nuggit repository (dporkka/nuggit) implements walgit, a Rust Git
server backed by an object-store WAL. Preserve its history and MIT attribution.
Use the documented wire contract in docs/EVENTS.md and crates/walgit-server/src/events.rs.

## Integration boundary

ParseNuggitRefBatch validates the complete raw signed POST using a configured
secret and one exact configured repository scope. SHA-1 is used only for the
upstream delivery identifier, not authentication. A valid event is an
observation, not permission to execute work or update protected references.
The adapter intentionally rejects unknown schemas, invalid ref transitions,
out-of-order sequences, ambiguous signature headers and bodies over 10 MiB.
The producer currently sends catch-up batches; negotiate a bounded producer
batch or other replay path before enabling the receiver, so a large backlog
cannot permanently stall delivery. Non-contiguous sequences are legal because
maintenance WAL entries produce no ref notifications.

Before registering a route:

1. Bind the configured forge instance, repository and secret to an authorized
   tenant. Do not derive authority from event payloads or request headers.
2. Persist a unique (forge instance, repository, WAL sequence, ref) receipt
   and its effect atomically. Compare repeated identities for conflicting
   payloads. Acknowledge only committed whole-batch ingestion; replay is normal.
3. Treat retention-gap alerts as a reconciliation requirement, not a numeric
   sequence gap. Recover via WAL/backfill or authoritative ref snapshot;
   do not guess missing events. Establish an initial baseline and reconcile
   out-of-order deliveries before dispatching work.
4. Preserve existing protected-merge policy. A webhook cannot approve a PR,
   bypass required checks, or confer execution/deployment authority.
5. Exercise actual Rust producer -> Go receiver interoperability, secret
   rotation, crash/replay, backlog, tenant isolation and failure injection.

## Forge ownership

Keep a single authoritative writer per repository. Initially use a separate
upstream-compatible Gitea sandbox for conventional PR/issue collaboration;
do not assume Gitea can directly use walgit storage. Keep GitHub authoritative
for existing repositories until a separately approved pilot cutover. An
explicit one-way mirror may replicate Git refs; it does not replicate PRs,
reviews, permissions, checks or merge eligibility. Never silently resolve
divergent refs with force-push.

Reuse Dev Plane for task orchestration, Woodpecker/Dagger for CI execution,
and NuLang Cloud for worker provisioning. Define an explicit provider instance
and repository identity before introducing a provider-neutral forge API.
Do not build a second scheduler.

## Verification

From packages/gateway:
    GOWORK=off go test -count=1 ./...
    GOWORK=off go vet ./...

This change requires independent review before merge. It has no live webhook
or durable deduplication implementation.
