# Authenticated workspace event relay

## Endpoint

`GET /api/v1/workspaces/events`

The endpoint is mounted inside the existing JWT-authenticated API route group. It does not accept an organization ID in a path, query parameter, or request body. The organization is taken exclusively from the validated JWT claims, and active user membership is rechecked against the `users` table for every new connection.

The handler requires a configured NATS event bus and returns 503 when the optional `WORKSPACES` stream or relay is unavailable. It never passes NATS credentials to the browser.

## SSE protocol

- Content type: `text/event-stream`
- Initial control event: `ready` with `live=true` and `resumable=true`
- A 20-second heartbeat refreshes the HTTP write deadline (30 seconds per write), so the API's global 30-second `WriteTimeout` does not terminate an active SSE connection; stalled clients still time out.
- Workspace creation: `event: workspace.created`
- Workspace closure: `event: workspace.closed`
- Agent state: `event: workspace.agent.state`
- SSE `id`: JetStream stream sequence number
- Resume header: `Last-Event-ID: <positive-stream-sequence>`

The first connection replays the currently retained 30-day event history for that organization using a fresh, non-durable consumer. Reconnects resume after the last event sequence. Before using a resume cursor, the server retrieves that exact stream message and verifies that its subject is one of the authenticated organization's allowed workspace subjects. Missing, expired, malformed, or cross-tenant cursors return 400.

The cursor is a stream-wide sequence, not a tenant counter. Events for other organizations may occupy sequence numbers between this tenant's events; the subject filter ensures those messages are not delivered to this connection.

## Security and resource limits

- Only the JWT organization is subscribed; no client-selected organization is accepted.
- Organization membership must still be active in the database.
- Each connection has its own ephemeral JetStream consumer with no durable consumer name.
- The NATS subject is restricted to `workspaces.<org>.>`.
- Each connection uses a 128-message bounded buffer and the stream rejects event payloads over 32 KiB. At the configured maximum, queued payload memory is bounded to approximately 4 MiB per connection. A slow or oversized stream disconnects rather than silently dropping events; the client can reconnect using the last delivered sequence.
- Every payload's organization ID and protocol/state contract are validated again before forwarding.
- Absolute working-directory paths are removed from lifecycle events before serialization.
- `needs_approval` is an informational state, never an authorization grant.
- The endpoint streams observations only. It does not invoke workspace commands, terminal attachment, approvals, or mutations.

## Current-state limitation

The retained history covers at most 30 days. It can be used to reconstruct events in that window, but it is not a complete authoritative snapshot of interactive terminal sessions that started before the retention boundary. The existing `workspaces` SQL table stores the platform's task/runtime workspaces; it is not yet the canonical store for the local Herdr/tmux/Zellij sessions managed by the new CLI.

A future hosted Syntyr console must therefore display the retention boundary and avoid claiming full current state until a separately authorized snapshot provider for interactive sessions is implemented. The current static Syntyr Console Kit is unchanged and must not connect directly to NATS.

## Browser integration

Use `fetch()` with the authenticated bearer token and parse the response stream. The browser's native `EventSource` API does not let callers set the Authorization header, so do not silently drop bearer authentication or put a NATS credential in browser storage.

Example request shape:

```http
GET /api/v1/workspaces/events HTTP/1.1
Authorization: Bearer <dev-plane-jwt>
Accept: text/event-stream
Last-Event-ID: 452
```

The initial connection may omit `Last-Event-ID`; it replays the retained tenant history. Reconnect with the last event ID emitted by the server.
