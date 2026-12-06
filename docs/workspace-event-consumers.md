# Workspace event consumers

## Source and delivery

Dev Plane's existing NATS JetStream bus owns workspace observations. API startup creates the established core streams through `events.Bus.CreateStreams()`, then separately attempts `CreateWorkspaceStream()`. If the optional workspace stream cannot be provisioned, the API logs a warning and keeps existing task/agent/audit/webhook event publishing enabled. The `WORKSPACES` stream has:

- subject filter `workspaces.>`
- file storage
- limits retention (independent subscribers do not consume one another's messages)
- maximum age of 30 days
- maximum message size of 32 KiB (oversized lifecycle and agent-state events are rejected at JetStream ingress)

Typed publishers and JSON Schemas live in `packages/events`: `schema/workspace-event-v1.schema.json` and `schema/workspace-agent-state-v1.schema.json`. Workspace lifecycle messages use `factory.workspace.v1`; agent-state messages use `factory.agent.v1`.

## Tenant-scoped subjects

The tenant organization ID is included in both the JSON payload and NATS subject:

| Event | Subject |
|---|---|
| Workspace created | `workspaces.<organization-id>.created` |
| Workspace closed | `workspaces.<organization-id>.closed` |
| Agent state | `workspaces.<organization-id>.agent.state` |

Organization IDs are validated as a single safe NATS token. Wildcards, dots, whitespace and empty IDs are rejected. A service consumer for one organization should subscribe only to that tenant's exact subject family (for example `workspaces.org-123.>`) and use NATS account/subject permissions to restrict its credentials. Payload organization ID must still be checked against the authenticated tenant context; a subject is not an authorization grant.

## Event semantics

Each payload contains a protocol version, event ID, organization ID, workspace ID and UTC occurrence timestamp. Workspace lifecycle events also identify backend, action and optional label. The CLI deliberately omits local absolute paths from event payloads to avoid disclosing host usernames, directory layout and private repository locations. Agent-state messages retain per-agent sequence, previous state and current state.

Consumers must:

1. Deduplicate durable event IDs.
2. Enforce monotonically increasing per-agent sequence and previous-state transitions.
3. Treat events as observations, not commands.
4. Never interpret `needs_approval` as approval; check the authoritative approval/policy service.
5. Avoid returning local working-directory paths or other host details to clients unless the authenticated tenant is permitted to see them.
6. Make reconnect/replay behavior explicit. The current CLI uses best-effort publish after a successful local mutation; it is not an outbox and does not provide atomic exactly-once delivery.

## Syntyr integration boundary

The current Syntyr Console Kit is a private static HTML prototype without a live backend, authentication or billing. It is not a safe direct NATS consumer. Do not embed NATS credentials in browser code, inject tenant events into static files, or imply that its screens show live agent state.

The Dev Plane API now exposes `GET /api/v1/workspaces/events` as an authenticated SSE relay. Its organization scope is derived exclusively from the JWT; it rechecks active membership and ignores any client-supplied organization selector. Each connection creates a non-durable JetStream consumer filtered to `workspaces.<org>.>` and replays the currently retained 30-day history on first connect. `Last-Event-ID` resumes after a previously delivered stream sequence, and the relay verifies that the cursor belongs to one of the same organization's allowed event subjects before subscribing. Absolute working-directory paths are removed before SSE serialization. A bounded buffer disconnects slow consumers rather than silently dropping events; clients should reconnect with their last delivered cursor.

The first-connect replay is not a complete authoritative snapshot: sessions older than the 30-day retention window are not represented. The authenticated API still needs a canonical snapshot source for interactive Herdr/tmux/Zellij workspaces before Syntyr can claim a full current-state view.

A future hosted Syntyr operator console should consume this endpoint rather than connect to NATS directly:
- Authenticate with a Dev Plane JWT using a server-side fetch/SSE client; native browser EventSource cannot set Authorization headers.
- On initial load, obtain an authorized workspace snapshot from a future canonical interactive-session provider; the retained event history is not a full snapshot for sessions older than 30 days.
- On reconnect, resume from the last emitted `id` and handle 400 expired/cross-tenant cursors by reloading the snapshot.
- Persist or replay cursor/dedup state server-side; the in-memory UI is not authoritative.
- Treat event metadata and workspace labels as untrusted display strings.

The authenticated Dev Plane SSE relay is implemented, but the hosted Syntyr client and canonical snapshot provider remain separate release work. No public event feed, browser NATS credentials, or unauthenticated console endpoint is added.

## Local CLI publishing

```bash
export NATS_URL=nats://localhost:4222

dev-plane workspaces create \
  --key=review-42 --cwd=/work/repo --backend=tmux --mode=headless \
  --publish-events --organization-id=org-123

dev-plane workspaces close review-42 \
  --backend=tmux --publish-events --organization-id=org-123
```

Publishing is opt-in. The CLI requires an explicit tenant ID and publishes only after the local operation succeeds. A publish error is reported as a partial-success condition; the workspace mutation is not rolled back, and callers must not blindly retry create/close. The API service is responsible for provisioning the JetStream stream. Use a CLI NATS credential that can publish only to the relevant tenant subjects.
