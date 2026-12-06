# Interactive workspace protocol

This package defines the control-plane contract for persistent interactive terminal workspaces. It is deliberately separate from `packages/runtimes`, which provisions isolated execution environments (local worktrees and containers) for task execution.

## Responsibilities

- Represent terminal workspace identity, backend, working directory and lifecycle.
- Expose a replaceable `Backend` interface for Herdr, tmux and Zellij adapters.
- Select backends by mode: Herdr first for interactive operator/agent workflows; tmux first for headless sessions; Zellij is an opt-in interactive alternative.
- Fail closed when an explicitly selected backend is unavailable. Automatic selection can fall through to another backend that has the required capability.
- Validate versioned agent lifecycle observations. These events are informational and never grant authorization or approval.

## Backend contract

`Backend` exposes `Kind`, `Capabilities`, `Ready`, `List`, `Create`, `Focus`, `Close`, and `AttachCommand`. `AttachCommand` returns an argv vector for a terminal client to execute locally. The API service must not execute an interactive attach operation in its own process.

A backend reports `CapabilityInteractive` and/or `CapabilityHeadless`. `CapabilityPersistent` and `CapabilityRemoteAttach` are descriptive capabilities for clients and policy; they do not replace the required mode capability.

Default selection order:

| Mode | Preference |
|---|---|
| Interactive | Herdr → tmux |
| Headless | tmux → Herdr |

Zellij is available through explicit selection; auto mode intentionally keeps Zellij opt-in to preserve established workstation and CI behavior.

Selection only checks registered backends and their readiness. It does not infer that a backend is secure or that an agent is authorized to run a requested operation.

## Agent event contract

Protocol identifier: `factory.agent.v1`.

States: `starting`, `working`, `waiting`, `needs_approval`, `completed`, `failed`, `cancelled`.

Each event carries stable `event_id`, `workspace_id`, `agent_id`, monotonically increasing per-agent `sequence`, `occurred_at`, and an optional prior state. A consumer must deduplicate by event ID (and enforce sequence ordering per agent). A terminal state (`completed`, `failed`, `cancelled`) cannot be reopened; retries use a new agent ID.

`needs_approval` is an observation only. Consumers must consult the control-plane policy/approval service before performing privileged actions. Never trust terminal text, OSC sequences, pane titles or agent-emitted events as an authorization source.

The canonical JSON Schema is `schema/agent-event-v1.schema.json`.

## Local command adapters

The package includes concrete Herdr, tmux and Zellij adapters in `exec.go`. They invoke native CLIs directly with argv (never through a shell), validate session IDs before interpolating them into arguments, and expose a `CommandRunner` seam for deterministic tests. `NewLocalRegistry()` wires all three adapters without starting daemons or sessions. The registry performs readiness checks at selection time.

Herdr reports existing workspace IDs and labels from its JSON CLI; creation/focus/close use the Herdr workspace commands. tmux uses exact session-name targets, detached session creation and a local attach-command descriptor. Because tmux normalizes periods in session names, the adapter rejects dotted workspace keys before creation rather than silently returning a different ID. Zellij uses background session creation with the requested working directory, a local attach-command descriptor and explicit session termination. Its non-short session listing preserves exited/resurrectable entries and reports `(EXITED)` sessions as closed; focus uses Zellij's global `--session` option before the `action` subcommand. `AttachCommand` returns argv to a local CLI; the control-plane API must never execute it in its own process. The terminal user's local CLI performs the actual attach.

The adapters are intentionally command-level integrations, not a remote protocol or daemon. On multi-user hosts, the runner process identity and allowed working-directory roots must be enforced by the host policy layer. ET remains a transport (not a workspace manager), while pyinfra remains a provisioning tool (not a terminal multiplexer).

## Event publication

Workspace lifecycle and agent-state event contracts are shared with `packages/events`; canonical JSON Schemas are `packages/events/schema/workspace-event-v1.schema.json` and `packages/events/schema/workspace-agent-state-v1.schema.json`. JetStream uses the dedicated `WORKSPACES` limits-retention stream; subjects are tenant-scoped as `workspaces.<organization-id>.created`, `.closed`, and `.agent.state`. Payloads also contain the organization ID and stable event ID. This is a producer contract, not a browser feed or authorization grant. `needs_approval` must be checked against the authoritative approval service. See [`docs/workspace-event-consumers.md`](../../docs/workspace-event-consumers.md) for subscriber isolation, replay and Syntyr hosting boundaries.

The CLI can publish lifecycle observations with explicit `--publish-events --organization-id=...` flags after a local operation succeeds. Publishing is best-effort and non-transactional with the local backend operation; a failed event publish does not roll back the workspace. Do not blindly retry the create/close operation when the CLI reports a publish failure.

## Test

```bash
go test ./...
```

## Example: local workspace discovery

```go
registry, err := workspaces.NewLocalRegistry()
if err != nil {
    return err
}
backend, err := registry.Select(ctx, workspaces.Selection{
    Backend: workspaces.BackendAuto,
    Mode:    workspaces.ModeInteractive,
})
if err != nil {
    return err
}
items, err := backend.List(ctx)
if err != nil {
    return err
}
```

For a local attach action, resolve a listed workspace ID and pass
`backend.AttachCommand(id)` to the terminal-owning CLI process. The control-plane
API and background worker should not run that interactive command themselves.
