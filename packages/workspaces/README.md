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

## Initial scope

This package provides contracts, validation and deterministic backend selection. Concrete OS/terminal adapters are intentionally implemented behind this interface and qualified independently. The existing dotfiles `factory-workspace` command currently supports Herdr, tmux and opt-in Zellij; ET remains a transport (not a workspace manager), while pyinfra remains a provisioning tool (not a terminal multiplexer).

## Test

```bash
go test ./...
```
