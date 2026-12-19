# Dev Plane

Dev Plane is a self-hostable control plane for AI-assisted software development.
It tracks tasks, workspaces, agent runs, review evidence, and approvals. A task
can go from a specification to a code change and a pull request; creating,
merging, and deploying that change are separate decisions.

[![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go)](go.work)
[![Next.js 16](https://img.shields.io/badge/Next.js-16-000000?logo=next.js)](apps/web/package.json)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

## Start with a read-only readiness check

You only need Git, Make, and the Go toolchain pinned in [go.work](go.work)
(Go 1.26.8). No Dev Plane server, credentials, Docker, or model provider is
needed for the inspection itself.

```sh
git clone https://github.com/dporkka/dev-plane.git
cd dev-plane
make build-cli
./bin/dev-plane inspect --path=. --json
```

Use `--path` to inspect a different checkout. Omit `--json` for a human-readable
report. Inspect reads repository signals such as setup instructions,
verification commands, and CI configuration. It does not execute the
repository's commands or grant permission to run it. A readiness report is not
proof that tests were executed or deployment was approved.

## Run the local stack

Follow the [local development guide](docs/local-dev.md) for the full setup,
including Node.js 24, dependency installation, Goose migrations, and SQLite
paths shared by the API and worker. The usual entry point is `make dev`. It
starts NATS, runs SQLite migrations, and launches the web app, API, worker, and
runner. The default [Compose file](docker-compose.yml) runs infrastructure, not
the application services.

| Component | Local address | Role |
| --- | --- | --- |
| [Web app](apps/web) | `http://localhost:3000` | Tasks, workspaces, runs, reviews, and approvals |
| [API](apps/api) | `http://localhost:8080` | HTTP API, auth, persistence, and event publishing |
| [Worker](apps/worker) | `http://localhost:8081/health` | Consumes events and executes queued runs; port shown is its health endpoint |
| [Runner](apps/runner) | `http://localhost:8082` | Workspace runtime service, used when configured |
| [NATS JetStream](packages/events/bus.go) | `nats://localhost:4222` | Task and run events; monitoring is on port 8222 |

API status endpoints are `/health` and `/ready`. On this version neither
probes dependencies. The OpenAPI specification is at `/api/openapi.json`, and
business routes use `/api/v1`.

## What is available

- **Task intake:** Web, CLI, authenticated HTTP API, and configured webhooks.
  Builder's Brief handoff and voice-transcript intake create normal tasks.
- **Execution:** The worker consumes JetStream events and calls the shared agent
  executor. The executor uses a configured model provider and workspace runtime.
  Local execution is for trusted code only. The Docker provider needs
  [qualification on the target host](docs/runtime-providers.md#docker-runtime).
- **Review and approvals:** Runs can pause for approval. Review reports and
  verification evidence are persisted. GitHub PR creation requires configured
  credentials and explicit approval; a passing run is not merge or deploy
  authority.
- **Integrations:** GitHub OAuth and signed GitHub webhooks are separate
  configurations. Linear, Slack, Discord, Bifrost, AgentVault, and the Temporal
  Compose profile are optional. The normal worker loop uses JetStream, not
  Temporal. The [TypeScript SDK](packages/sdk/typescript) is experimental and
  lives in this repository.

The repository does not certify a production deployment of these capabilities.
In particular, local execution leases and isolated placement tests are not
evidence of an admitted NuLang Cloud repository run. See
[production readiness](docs/production-readiness.md) and
[shared platform boundaries](docs/SHARED_PLATFORM.md).

## CLI reference

```text
./bin/dev-plane inspect --path=. --json
./bin/dev-plane agents local --json
./bin/dev-plane login --base-url=http://localhost:8080
./bin/dev-plane tasks list --project-id=<id>
./bin/dev-plane tasks readiness <id>
./bin/dev-plane runs logs <id>
./bin/dev-plane approvals list --org-id=<id>
```

`inspect` and `agents local` are read-only local commands; `agents local`
queries Herdr and requires it to be available. The authenticated commands use the
server and a bearer token. See `./bin/dev-plane --help` for the create and
approval-response commands, which change server state.

## Documentation

| Guide | Covers |
| --- | --- |
| [Local development](docs/local-dev.md) | Install, configure, run, and troubleshoot the stack |
| [Architecture](docs/architecture.md) | Service boundaries, task flow, and persistence |
| [Agent system](docs/agent-system.md) and [repository protocol](docs/repository-protocol.md) | Agent behavior and repository configuration |
| [Runtime providers](docs/runtime-providers.md) and [security](docs/security.md) | Isolation, runtime settings, and permissions |
| [Execution evidence](docs/execution-evidence.md) and [remote CI attestation](docs/remote-ci-attestation.md) | What verification records prove |
| [Live end-to-end gates](docs/live-e2e.md) and [production readiness](docs/production-readiness.md) | Checks to run against a specific target |

When contributing, run `make lint` and `make test` with the tooling and dependencies
described in the local guide. Report problems in [GitHub Issues](https://github.com/dporkka/dev-plane/issues).
Dev Plane is licensed under the [MIT License](LICENSE).
