# Dev Plane architecture

Dev Plane coordinates repository work through a Go API and worker, a Next.js
UI, and a Go CLI. The database holds durable domain state. NATS JetStream
carries work and lifecycle events. Workspace runtimes execute commands under
the selected isolation profile; they are not an authorization boundary by
themselves.

## Service boundaries

| Area | Source | Responsibility |
| --- | --- | --- |
| Web and CLI | [apps/web](../apps/web), [apps/cli](../apps/cli) | Start and inspect work; the CLI also performs offline repository-readiness checks. |
| API | [server routes](../apps/api/internal/server/server.go) | Owns auth, task/spec and workspace APIs, approvals, audit, and signed webhook intake. |
| Worker | [worker entry point](../apps/worker/cmd/worker/main.go) | Consumes events, coordinates task and run transitions, invokes the shared agent executor, and handles approved PR creation. |
| Execution | [agent executor](../apps/api/pkg/agentexecutor), [runtimes](../packages/runtimes), [runner](../apps/runner) | The executor drives the model and tools. Workspace commands use the configured local, Docker, or remote runtime path when wired. |
| Persistence | [packages/db](../packages/db), [migrations](../packages/db/migrations) | SQLite for local development and PostgreSQL support. Stores tasks, specs, sessions, runs, approvals, reviews, and execution evidence. |
| Events | [packages/events](../packages/events/bus.go) | Work-queue streams and lifecycle notifications. A broker acknowledgment is not a verified terminal CI result. |
| Evidence | [verifier](../packages/verifier), [reviewer](../packages/reviewer) | Exact-head verification, review reports, and security findings with distinct trust boundaries. |

Normal task flow does not require the Temporal Compose profile. Model calls
require an explicitly configured provider; an external Bifrost gateway is
optional. See [local development](local-dev.md) for wiring and ports.

## Task to pull request

1. **Intake.** The UI, CLI, or an authorized integration creates a task. The
   API persists the task and can publish its lifecycle event. Builder's Briefs
   use `POST /api/v1/projects/{projectID}/brief-handoffs` with
   `repository_id` and a brief URL, ZIP URL, or inline documents; this records
   the handoff in the task, not authorization to run it.
2. **Plan and approve.** Spec generation saves the proposed work. Approval
   publishes `tasks.approved` for worker provisioning and queueing.
3. **Execute.** The worker prepares a workspace, queues a run, and invokes
   the shared executor on `runs.triggered`. The executor applies policy,
   approval, and budget checks before applicable tool calls. Workspace
   isolation depends on the selected runtime.
4. **Review and hand off.** Model actions can request approval or send a
   durable message to another role. When no handoff is waiting, review
   findings are persisted as a review report.
5. **Create a PR.** Explicit PR approval and configured GitHub credentials
   are required to push and create a real pull request. Read a successful run,
   PR creation, repository merge, and deployment as different outcomes.

See [agent system](agent-system.md) and [repository protocol](repository-protocol.md)
for agent and repository-specific behavior.

## Event streams

The following names and subject patterns come from
[`DefaultStreamConfigs`](../packages/events/bus.go). Each listed stream uses
JetStream work-queue retention and file storage.

| Stream | Subjects |
| --- | --- |
| `TASKS` | `tasks.*` |
| `AGENTS` | `agents.>` |
| `RUNS` | `runs.*`, `review.*`, `approval.*`, `pr.*` |
| `WEBHOOKS` | `webhooks.*` |
| `AUDIT` | `audit.>` |

Incoming GitHub deliveries are checked at the API boundary before publication.
This table is not a list of HTTP endpoints or a guarantee of exactly-once
execution. Use the migrations rather than a static table count to inspect the
schema for an exact checkout.

## Execution and release boundaries

- Repository-readiness inspection does not execute verification commands.
- The worker's optional execution lease guards local run ownership and flags
  expired runs for review; lease expiry is not evidence that a workload stopped.
  It is not a renewable NuLang Cloud placement reservation.
- [Local verification evidence](execution-evidence.md) and
  [remote CI attestation](remote-ci-attestation.md) answer different questions.
  Neither substitutes for review, approvals, or deployment authorization.
- [Shared platform contracts](SHARED_PLATFORM.md) define integration boundaries.
  Treat canonical placement and repository admission as separate qualification
  work; do not infer them from library types, draft PRs, or a healthy controller.
- Consult the [runtime guide](runtime-providers.md) and
  [production readiness checklist](production-readiness.md) before running
  untrusted workloads or claiming a live release path.
