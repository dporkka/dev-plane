# Live End-to-End Integration Tests

The [worker integration suite](../apps/worker/internal/integration) covers
selected paths using NATS JetStream, Docker, direct model providers, and a
disposable GitHub repository. The resume test uses a fake model. These tests
do not qualify canonical NuLang Cloud worker admission, repository merge,
or deployment.

## Before running

- Use an isolated worker and a **dedicated** NATS instance. Tests create and
  consume task, run, and approval events; do not point them at a shared or
  deployment broker.
- Use only a disposable GitHub repository and a credential scoped to that
  repository. The suite can create branches and pull requests. Live model
  calls can incur charges.
- Supply approved credentials using your local secret mechanism. Do not copy
  them into this guide, shell history, or test evidence. Check the exact
  source revision before running and distinguish skipped tests from passes.

With the isolated broker, Docker, and test repository configured, run:

```sh
make live-e2e
```

This target sets `RUN_LIVE_E2E=1`. Ordinary test runs leave the live cases
disabled by default.

## Required Environment Variables

| Variable | Purpose |
|---|---|
| `RUN_LIVE_E2E=1` | Enables the live tests (without this they skip). |
| `NATS_URL` | NATS URL. Defaults to `nats://localhost:4222`. |
| `GITHUB_TOKEN` | Repository-scoped credential that permits the required branch push and PR creation. |
| `GITHUB_TEST_OWNER` | Owner of the disposable GitHub repository. |
| `GITHUB_TEST_REPO` | Name of the disposable GitHub repository. |

`GITHUB_TOKEN`, `GITHUB_TEST_OWNER`, and `GITHUB_TEST_REPO` are required only for `TestLiveModelProviderRun` and `TestLivePRCreation`.

> **Note:** The integration tests currently hard-code their runtimes and use temporary directories. `WORKSPACE_RUNTIME` and `WORKSPACE_BASE_DIR` are respected by the production worker binary, but not by these tests.

At least one model provider key is required for `TestLiveModelProviderRun`:

- `OPENAI_API_KEY`
- `ANTHROPIC_API_KEY`
- `GEMINI_API_KEY`
- `GROQ_API_KEY`
- `FIREWORKS_API_KEY`

> **Note:** The live gate currently requires one of the direct provider keys listed above. `BIFROST_API_KEY` is not checked by `TestLiveModelProviderRun`.

## Test Repository Setup

Create a disposable public repository on GitHub. The repository must:

1. Exist and be writable by `GITHUB_TOKEN`.
2. Contain a `README.md` file (the model run reads it).
3. Be safe to pollute with test branches and pull requests.

Example:

```bash
mkdir dev-plane-live-e2e
cd dev-plane-live-e2e
git init -b main
echo "# Dev Plane Live E2E" > README.md
git add README.md
git commit -m "initial"
git remote add origin https://github.com/YOUR_OWNER/dev-plane-live-e2e.git
git push -u origin main
```

## What Each Test Verifies

### `TestLiveModelProviderRun`

- Creates a task with a pre-built spec.
- Publishes `tasks.approved`.
- Worker provisions a Docker workspace and queues an implementer run.
- The implementer executes against a real model provider.
- Run completes and the worker generates a `review_reports` row.

### `TestLivePRCreation`

- Seeds a completed implementer run with a local workspace that already has a committed change.
- Publishes `review.completed` to trigger a `pr_create` approval request.
- Approves the request.
- Worker pushes the branch, creates a GitHub PR, and persists a `pull_requests` row.

### `TestLiveResumeAfterApproval`

- Seeds a queued implementer run with a local workspace.
- Uses a deterministic fake model that emits `request_approval` then `final_response`.
- Verifies the run pauses, an approval is created, and after approval the run resumes and step numbering continues.

## Timeout and Cost Notes

- `make live-e2e` sets a 20-minute timeout.
- `TestLiveModelProviderRun` will make one or more LLM calls to the configured provider. Review the model and spending limits first; the suite does not guarantee a fixed cost.
- The router scores all configured providers/models by capability, latency, and cost and selects the highest-scoring available one. Setting only one provider key restricts the pool to that provider, but it does not guarantee the cheapest model in that pool will be chosen.

## Cleanup

The tests create:

- Docker containers and volumes named `dev-plane-*`
- Git branches named `agent/*` and `agent/live-e2e-*`
- GitHub pull requests in the disposable repository

Stop only the dedicated test stack after collecting evidence. Clean up the specific test containers, volumes, branches, and PRs you created. Do not use global volume cleanup or delete shared broker state.
