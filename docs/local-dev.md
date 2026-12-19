# Local development

Use a private development machine or VM and a disposable checkout. The sample
Compose file publishes ports without production broker authentication. Do not
expose this stack or its monitoring endpoints to an untrusted network.

## Prerequisites

- Go 1.26.8 and Node.js 24 with npm, matching [mise.toml](../mise.toml) and
  [CI](../.github/workflows/ci.yml).
- Git, Make, and a C compiler for the Go SQLite driver.
- Docker with Compose and the `goose` CLI on PATH for `make dev`.
- SQLC and golangci-lint for regeneration and linting respectively. Air is
  optional for API reloads. See [tool targets](../Makefile); do not install
  tools on a shared worker without operator approval.

## Quick start

From the repository root:

```sh
cp .env.example .env
(cd packages/sdk/typescript && npm ci && npm run build)
(cd apps/web && npm ci)

make dev \
  DATABASE_URL="file:$(pwd)/data/dev.db?_journal_mode=WAL" \
  WORKSPACE_BASE_DIR="$(pwd)/data/workspaces" \
  WORKSPACE_TMPFS_DISABLE=1 \
  WORKSPACE_RUNTIME=local \
  RUNNER_URL=
```

This example uses trusted local code only and does not configure a model
provider. The absolute paths keep sub-Make targets from resolving the database
and workspace relative to different application directories. Put equivalent
absolute values in your local `.env` if you run individual Make targets. Do
not replace an existing `.env`; keep credentials out of Git and replace the
example signing and encryption values before storing real data.

`make dev` starts the NATS container, waits for its monitor, applies SQLite
migrations with Goose, and starts the web app, API, worker, and runner. It does
not install npm dependencies. With `RUNNER_URL=` the worker uses its configured
in-process provider even though the runner is started. See
[runtime providers](runtime-providers.md) before choosing Docker or a separate
runner.

### Verify startup

```sh
curl -fsS http://localhost:8222/healthz   # NATS monitor
curl -fsS http://localhost:8080/health  # API process
curl -fsS http://localhost:8080/ready   # API status only; no dependency probe
curl -fsS http://localhost:8081/health  # Worker HTTP health
```

Open the web UI at `http://localhost:3000` and the API browser at
`http://localhost:8080/api/docs`. The runner’s `/health` endpoint requires the runtime API bearer token when
`RUNNER_AUTH_TOKEN` is set. API status does not prove that the broker, agent
execution, providers, or PR creation are ready. For browser sign-in, configure
GitHub OAuth and its callback; use
`OAUTH_COOKIE_SECURE=false` only for local HTTP development if required.
Use HTTPS and secure cookies for real deployments.

### Run individual services

Run `make docker-up` for the core broker, then `make migrate` using the same
absolute SQLite DSN. Start `make dev-api`, `make dev-worker`, `make dev-web`,
and, if needed, `make dev-runner` in separate terminals. The API also applies
migrations at startup. Optional Temporal is started separately using
`docker compose --profile temporal up -d temporal`; it is not required for
the normal JetStream worker loop.

## Data and migration commands

| Task | Command or location |
| --- | --- |
| Apply/check SQLite migrations | `make migrate` / `make db-status` |
| Migration source | [packages/db/migrations](../packages/db/migrations) |
| Regenerate SQLC queries | `make gen-db` after updating [query/schema inputs](../packages/db) |
| Reset the default local database | `make db-reset` deletes local `./data/dev.db` and sidecars before applying migrations |

The Make migration and status recipes explicitly pass `sqlite3`. **Do not point
them at PostgreSQL.** For a disposable PostgreSQL environment, use the API's
driver-aware startup migration path (with an explicit DSN) or invoke Goose with
the `postgres` driver. Take a verified backup and review migrations before
pointing any migration-capable process at persistent data. PostgreSQL is not a
default Compose service; the file contains only a commented example.

## Settings and integrations

These are the relevant starting points, not a complete list. Begin with
[.env.example](../.env.example), the [API config loader](../apps/api/internal/config/config.go),
and the [worker](../apps/worker/cmd/worker/main.go) and
[runner](../apps/runner/cmd/runner/main.go) entry points.

| Setting | Notes |
| --- | --- |
| `DATABASE_URL`, `NATS_URL` | Use the same database and broker across API and worker. |
| `JWT_SECRET`, `SECRET_ENCRYPTION_KEYS` | API requires a JWT secret of at least 32 characters. Configure independent encryption keys before storing secrets. |
| `NEXT_PUBLIC_API_URL`, `ALLOWED_ORIGINS` | Values must agree with the browser's API and origin. Do not put secrets in frontend variables. |
| `WORKSPACE_RUNTIME`, `WORKSPACE_BASE_DIR`, `RUNNER_URL`, `RUNNER_AUTH_TOKEN` | Choose execution location explicitly and follow the runtime guide. |
| `DEV_PLANE_RUN_LEASE_ENABLED` | Optional worker execution lease and review of expired runs. Requires the migrated schema. It does not enable canonical placement. |
| `BIFROST_URL`, `BIFROST_API_KEY`, direct provider credentials | Only needed for configured model calls. Bifrost is externally hosted; see the [gateway directory](../gateway/bifrost). |

GitHub sign-in uses an OAuth app and callback at
`/api/v1/auth/github/callback`. Signed GitHub webhook deliveries go to
`/api/v1/webhooks/github` and use `GITHUB_APP_WEBHOOK_SECRET`; configure
webhook secrets and repository permissions separately from OAuth. Prefer
credentials scoped to a disposable repository for live PR tests. Do not put
actual tokens or signing keys in examples, chat, logs, or committed files.
Linear, Slack, and Discord have their own integration settings and endpoints.

For optional [AgentVault](https://github.com/dporkka/agentvault) task logging,
configure `AGENTVAULT_URL`, `AGENTVAULT_TOKEN`, and optionally
`AGENTVAULT_PROJECT` (default `dev-plane`). This hook is best-effort;
it is not a required dependency or a replacement for Dev Plane audit records.

## Test and troubleshoot

Run `make help` for the full Make target list.

- `make test-cli`, `make test-api`, and `make test-worker` run focused Go
  suites. `make test` runs the Go and SDK gates. The web package also has
  `npm run lint`, `npm run typecheck`, and `npm test`.
- `make lint` uses golangci-lint for Go and Biome for the web app. Follow
  [live E2E](live-e2e.md) for credentialed checks; they are not ordinary smoke
  tests and may create branches or PRs in a disposable repository.
- For a port conflict, identify the process with `ss -ltnp` or
  `lsof -nP -iTCP -sTCP:LISTEN` and stop only the dev process you own.
  Do not kill unrelated listeners.
- If the API and worker see different tables, verify their absolute SQLite DSNs
  and stop duplicate development processes gracefully before retrying.
- Use `make docker-status` and `make docker-logs-nats` for broker faults.
  `make docker-down` stops the local Compose services without deleting
  volumes; volume cleanup is separate and destructive.
