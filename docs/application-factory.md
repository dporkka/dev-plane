# Application Factory v1: deterministic planning

The application factory is a planning and constrained local scaffolding command in the existing Dev Plane CLI module. It is not a second scheduler or a deployment tool.

From the repository root:

```sh
cd apps/cli
go run ./cmd/application-factory plan < ../../docs/examples/application-factory.json
```

The version-1 JSON manifest accepts:

| Field | Values |
| --- | --- |
| version | 1 |
| name | Lowercase slug, starting with a letter, at most 63 characters |
| backend | go, rust, typescript, nulang |
| ui | syntyr, none |
| database | postgres |
| capabilities | Optional array: identity, organizations, authorization, billing, audit, files, notifications, reporting |
| deployment | local, nulang-cloud |

Unknown, duplicate and null keys, duplicate capabilities, unsupported values, trailing JSON and inputs larger than 64 KiB fail closed. The output is deterministic even when the requested capability order changes.

The output is a versioned JSON plan with a dependency-ordered list of steps and explicit prerequisite IDs. For example, billing automatically includes identity, organizations and authorization. Qualification requires every construction step; deployment planning depends on qualification.

Provider labels express desired integrations, not verified adapter availability. No provider is invoked. The plan does not certify generated code, pin template revisions, or authorize a deployment. It accepts no shell commands, secrets, template URLs or output paths, and only writes JSON to stdout on a valid manifest.

## Next integration boundary

Before enabling generation, resolve each provider through an independently reviewed, versioned registry with immutable content digests; render into an isolated new workspace; bind the resulting tree to Dev Plane's existing execution and verification evidence. Reuse the existing scheduler, repository protocol and verifier instead of creating parallel systems. No deployment or external side effects should occur without the existing admission and approval path.

## Local scaffold generation

```sh
cd apps/cli
go run ./cmd/application-factory registry
go run ./cmd/application-factory generate /path/to/existing/trusted/workspace-parent < ../../docs/examples/application-factory-go.json
```

Generation is deliberately limited to Go, PostgreSQL, no UI, no additional
capabilities, and a local deployment plan. Other combinations remain valid
for planning but fail closed for generation before creating a workspace.
Go generation also rejects reserved module path names (con, prn, aux, nul,
com1–com9 and lpt1–lpt9) before creating a workspace.
Registry entries pin embedded template bytes by SHA-256, identify a version
and plan contract version, and distinguish scaffold-only, contract-only,
and plan-only readiness. Changing a template requires updating its pin and
reviewing the resulting provider version.

The generator creates a fresh private directory under the caller's trusted
local parent. It never overwrites existing files, executes commands, connects
to PostgreSQL, fetches external templates, or deploys. Output is a JSON
receipt with a plan digest, provider pins, sorted generated-file digests and
a digest of that file list (not a Git tree SHA). A failed receipt write
removes the newly generated workspace; cleanup failures are reported.
Plan SHA-256 covers compact Go JSON of the v1 plan. Tree SHA-256 covers
compact Go JSON of the sorted path and content-digest list, excluding file
modes, workspace location and provider metadata. Provider entries separately
identify template pins and provider versions. Manifest, plan, receipt, and
repository protocol versions are separate contracts, all initially v1. The receipt's qualification
status is always pending. The generated repository contract requests
independent exact-head review and uses existing Dev Plane verification
profiles; the generator does not fabricate a verifier EvidenceBundle.
The Go service is a compilable loopback-only health endpoint with an unapplied
bootstrap migration, not a functional multitenant application. Ferrakit,
Syntyr, capability adapters, domain modeling and NuLang Cloud execution
remain unavailable pending separately verified integrations.

## Qualification handoff

Review and commit the generated files to a clean candidate repository.
Use the existing Dev Plane work-item admission and verifier path with the
exact candidate SHA, explicit fast and full required gates, and actual
changed paths (including migration paths). The migration risk rule also
requires independent review and human approval. A generated contract does
not itself schedule verification. Only real verifier execution evidence
can establish the status of executable gates. Never treat a scaffold receipt
as qualification, independent review, or deployment authorization.
