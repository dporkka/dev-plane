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
| capabilities | Optional array: identity, organizations, authorization, billing, audit, files, notifications, reporting, api-client, data-grid, geospatial, offline-sync, media-capture, mobile-shell, desktop-shell, workflow, import-export, feedback; see the identity and commercial SaaS sections for additional options |
| deployment | local, nulang-cloud |

Unknown, duplicate and null keys, duplicate capabilities, unsupported values, trailing JSON and inputs larger than 64 KiB fail closed. The output is deterministic even when the requested capability order changes.

The output is a versioned JSON plan with a dependency-ordered list of steps and explicit prerequisite IDs. For example, billing automatically includes identity, organizations and authorization. Qualification requires every construction step; deployment planning depends on qualification.

Provider labels express desired integrations, not verified adapter availability. No provider is invoked. The plan does not certify generated code, pin template revisions, or authorize a deployment. It accepts no shell commands, secrets, template URLs or output paths, and only writes JSON to stdout on a valid manifest.

## Cross-platform capability planning

The generic capability catalog now describes optional web, mobile and desktop
construction steps. Shells depend on identity and an API client; offline sync
depends on authorization, the API client and audit. Media capture depends on
authorized files and an API client. These dependencies represent planning
prerequisites, not runtime implementations or authorization grants.

All ten additional capabilities are **plan-only**. They do not select a
specific private donor, fetch code, enable device permissions, or create an
application. Generation with any of these steps remains unavailable and must
fail before writing a workspace. Existing manifests without the new steps
retain their existing plan and provider pins.

Provider extraction requires a separately authorized, immutable source pin,
license and redistribution review, isolated qualification, and a private
catalog for entitled code. Never add private repository identities, source
pins or proprietary material to the public catalog. Offline synchronization
must additionally prove per-account isolation, durable replay, idempotency,
conflict handling and revocation before being promoted. Mobile and desktop
shells require actual target-platform build and runtime acceptance.

## Commercial SaaS capability planning

The advisory catalog includes onboarding, entitlements, usage-metering,
checkout, billing-portal, payment-recovery, notification-preferences,
file-management, resource-crud, application-search, dashboards,
scheduled-reports, jobs, webhooks, integrations, feature-flags,
customer-support, data-lifecycle, product-analytics and approvals.
Use `application-factory capabilities` to inspect the deterministic prerequisite
graph. These are desired capabilities, not provider selections or evidence of
payment, tenant isolation, external delivery or data deletion.

The commercial extension adds pricing-catalog, pricing-estimates,
payment-ledger, refund-reconciliation, usage-history, referral-attribution,
affiliate-commissions, partner-payouts, developer-portal, reseller-management,
white-label-branding, report-sharing and commercial-screens. These remain
advisory, including when all prerequisite steps are present. See
[commercial contract boundaries](application-factory-commerce.md).

The commercial golden path is an advisory plan covering identity,
organizations, onboarding, checkout, usage-metering, resource-crud,
notification-preferences, dashboards, billing-portal and data-lifecycle.
Existing web, mobile-shell and desktop-shell steps may be planned together
against one backend and API-client contract. Keep product-specific source
pins and target qualification receipts in the entitled private project;
neither planning nor catalog discovery grants generation, distribution,
deployment, paid build, or payment authority.

## Private registry discovery

Pass an operator-selected SHA-256 and the corresponding version-1 JSON
registry on stdin to `application-factory discover-private <sha256>`.
Keep the input and output in an access-controlled private workspace, not in
public Git, logs or CI artifacts. The exact object contains `version`,
`applications` (entries with `id`, `reference_sha256`, `targets`) and
`providers` (entries with `id`, `policy_sha256`). Targets are web, mobile
or desktop; supported provider IDs are go-saas and ferrakit. The catalog is
bounded and rejects duplicate/unknown keys, duplicate identifiers and
unsupported targets. Output is a deterministic advisory list of identifiers,
not the source pins themselves. The supplied digest is an integrity pin,
not evidence of authenticated access or redistribution permission.
Discovery never reads source policies, fetches source, generates files,
grants entitlement or authorizes deployment. Use the existing separate
private-source resolution command with independently authorized policy and
qualification evidence before source acquisition.

## Private reference metadata verification

Use `application-factory verify-private-reference <sha256>` with an
operator-pinned version-1 policy on stdin. The exact fields are
`version`, `reference_sha256`, `target`, `repository`,
`repository_id`, `principal`, `principal_id`, `commit` and `tree`.
Keep this policy and the resulting receipt in private custody. The existing
authenticated GitHub CLI transport performs three GET requests: current
principal, private repository identity/read permission, and pinned commit
and tree. Mismatches fail closed; no source blobs are retrieved.

The standalone command owns a 60-second input and metadata budget. An
input-only process watchdog exits with status 124 if stdin stalls, including
inherited shell pipes; it is stopped before any network request. Metadata
requests use the remaining context budget. No caller file deadlines are
changed, and the metadata verifier consumes bounded policy bytes rather
than an arbitrary blocking reader. The in-process command dispatcher
requires a finite reader; only the standalone CLI has the input watchdog.
Both regular-file redirection and inherited pipes are supported. Require
a successful process exit as well as a valid receipt.

The receipt binds the supplied policy digest and reports metadata
verification only. It is not a signed attestation, authorization grant,
proof that a commit is reachable from a protected branch, or evidence
of runtime qualification. The operator must independently verify the
reference document's bytes against the registry digest, its declared
targets and paths, and the provenance of the selected Git pins. No
generation or deployment is authorized by this command.

## Identity capability planning

See [identity capability contract](application-factory-identity.md) for the optional
identity deployment modes and identity feature prerequisites. All identity
extensions remain plan-only and preserve existing identity plans.

## Next integration boundary

Before enabling generation, resolve each provider through an independently reviewed, versioned registry with immutable content digests; render into an isolated new workspace; bind the resulting tree to Dev Plane's existing execution and verification evidence. Reuse the existing scheduler, repository protocol and verifier instead of creating parallel systems. No deployment or external side effects should occur without the existing admission and approval path.

## Local scaffold generation

```sh
cd apps/cli
go run ./cmd/application-factory registry
go run ./cmd/application-factory generate /path/to/existing/trusted/workspace-parent < ../../docs/examples/application-factory-go.json
```

Generation is deliberately limited to Go, PostgreSQL, either no UI or the
public Syntyr starter, no additional capabilities, and a local deployment plan. Other combinations remain valid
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
The Go service is a compilable loopback-only service with an unapplied
bootstrap migration, not a functional multitenant application. Ferrakit,
premium UI, capability adapters, domain modeling and NuLang Cloud execution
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

### Exact-commit handoff command

```sh
cd apps/cli
go run ./cmd/application-factory handoff /path/to/generation-receipt.json /path/to/trusted-local-checkout owner/repository FULL_COMMIT_SHA < ../../docs/examples/application-factory-go.json
```

This read-only command recomputes the pinned generation plan and receipt
without writing a new scaffold. It requires a bounded regular receipt file containing canonical JSON (the JSON
printed by the factory, optionally compacted), ignores its informational
workspace path, and verifies the full candidate commit at the checkout's
HEAD. The candidate must be the initial root commit, checked from its raw
commit header rather than shallow history. Actual Git object types and each
committed regular file SHA-256 must match; unexpected
paths, missing files, symlinks, executable files, non-blob objects, later
commits, and changed HEAD fail closed.
The caller must supply a trusted local checkout and repository identity; this
does not prove remote repository ownership, cleanliness, or authorization.
The verifier must independently check its own exact clean checkout.

The result is a versioned handoff envelope containing the plan/content
digests, exact candidate SHA, changed paths, and the existing
`repoprotocol.WorkItem`. The deterministic work item starts in **draft** state,
with a high risk classification and explicit fast, full, independent_review,
and human_approval gates. Its base SHA is the initial generated commit. The
command does not persist, claim, schedule, or approve that work item. The
existing scheduler rejects drafts; a separately authorized admission path
must validate repository identity, current head, ownership, resources, and
idempotency before promoting it. It must not upsert a draft over an existing
claimed or completed item. No verifier evidence is manufactured.

External provider integrations must be separately authorized and pinned.
Private or premium code must remain in the entitled checkout or private
artifact store; a public registry may expose only approved public metadata.
The handoff currently covers the embedded Go scaffold, not arbitrary external
provider content or deployed applications.


### Public Syntyr adapter

```sh
cd apps/cli
go run ./cmd/application-factory generate /path/to/trusted-parent < ../../docs/examples/application-factory-syntyr.json
```

The Go backend provider 1.0.0 remains byte-compatible for headless plans.
A Syntyr plan selects Go provider 1.1.0 and the public Syntyr CSS
0.3.0-alpha.5 provider. The exact public MIT export and its license are
vendored without substitution, with repository commit/tree/blob and SHA-256
provenance recorded in the generated web/SYNTYR-PROVENANCE.json. The
application embeds the page and stylesheet, with no CDN or remote runtime
dependency. The landing page shows actual foundation status and disabled
form examples, not working CRUD, identity, or database functionality.
Only the two explicit UI routes and health endpoint are served; no file
server exposes the checkout. The receipt and exact-commit handoff cover
these files as part of the original root commit.

Use the authenticated GitHub CLI to recheck the reviewed source pins with
`bash scripts/verify-factory-syntyr-source.sh` from the repository root.
The check is read-only, refuses private or non-MIT sources, and compares
the fixed public commit, tree, export, license and package metadata with
the vendored content. It never downloads private or premium source.
Changing the pinned revision requires explicit review and a new provider
version. This is not a general external provider resolver or entitlement
service.

### Private Ferrakit scaffold source resolution (operator-only)

```sh
cd apps/cli
go run ./cmd/application-factory resolve-private-source /path/to/private-policy.json <approved-policy-sha256> /path/to/signed-grant.json /path/to/private-parent
```

The operator supplies a trusted local policy outside the application manifest.
The exact policy bytes must match a SHA-256 pin obtained through an
independently reviewed operator channel, not recomputed from an untrusted
request. The old unpinned invocation is rejected. The private acquisition
receipt includes this exact-byte digest. A signed grant is now mandatory in addition to the policy digest.
On Linux the sole trusted Ed25519 public key is lowercase hex (32 raw bytes)
in root-owned /etc/dev-plane/source-authority.pub, with non-writable
root-controlled ancestors; there are no CLI or environment key overrides.
No key is installed by the factory. Sign the canonical grant JSON prefixed
with the UTF-8 domain dev-plane/private-source-grant/v1 followed by a NUL.
The envelope has grant and signature fields, with a lowercase hex signature;
the grant fields, in order, are version (1), purpose (private-source-read),
policy_sha256, issued_at and expires_at (RFC3339 timestamps). No future
issuance, expired grant or lifetime over fifteen minutes is accepted.
The exact policy digest is signed; receipt binds authority and grant digests
and expiration. The signed expiry caps the acquisition context and is
checked before publication. This is an operator-controlled local boundary;
agents with root, signing-key or unrestricted repository/filesystem access
are outside this protection. A second mandatory root-controlled file,
 /etc/dev-plane/source-revocations.json, contains canonical JSON with version
 (1), authority_sha256 and revoked_grants (a sorted, unique array of up to
 1024 canonical grant IDs, including an explicit empty array when none are
 revoked). Grant ID is SHA-256 of the compact canonical signed envelope;
 whitespace changes do not alter revocation identity. Raw grant digest remains
 in the receipt. Key rotation or revocation is checked before/after requests
 and before publication. Missing or invalid state denies acquisition.
 Use atomic operator-controlled file replacement. Revocation is observed at
 checkpoints; it cannot retract bytes already disclosed or interrupt a
 non-cooperative in-flight request. Grants may still be replayed within
 validity before revocation; trusted redemption/central revocation is not
 implemented. No trust or revocation files are provisioned by the factory.

Before enabling private-source acquisition, the independent privileged operator
must provision **both** mandatory control files. Existing installations with
only the public key fail closed; there is no automatic empty-list migration.
Preflight the current authority identity, canonical revocation inventory and
root-controlled regular files and every actual ancestor of each path. Publish
control-file updates atomically and retain authenticated custody of the current
revocation state outside the acquisition worker. Do not restore an older
revocation inventory merely because it is valid JSON or root-owned: this
implementation does not independently anchor revocation generations or prevent
rollback after a trusted-state restore. On uncertain custody, suspend issuance
and acquisition until an independently authorized current state is established;
rotate/reissue under the operator's reviewed recovery procedure where required.
Grants are bounded by their signed lifetime but are not single-use. Central
redemption, independently anchored high-water state, signer provisioning and
revocation of non-cooperative in-flight requests remain admission gates. Tests
use synthetic grants and fixture-owned paths; no real trust file is written.

It is a **local source-read authorization**, not a Syntyr Pro entitlement,
a central revocation service, or a production admission token. Keep the policy
outside public repositories. Use canonical JSON in this field order:

```json
{
  "version": 1,
  "provider": "ferrakit",
  "repository": "owner/private-foundation",
  "repository_id": 123,
  "principal": "authorized-operator",
  "principal_id": 456,
  "commit": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "tree": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "license": "MIT",
  "entitlement": "private-source-read",
  "files": [
    {
      "path": "scaffolds/example/resource.rs",
      "blob": "cccccccccccccccccccccccccccccccccccccccc",
      "sha256": "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
    }
  ]
}
```

Replace every illustrative identity and hash with an explicitly approved
immutable pin. The resolver uses the existing authenticated GitHub CLI
session on github.com, verifies the principal and numeric repository
identity, read permission, private visibility, and MIT license classification,
then verifies the exact commit/tree and each allowlisted regular file's Git
blob ID and SHA-256. License classification is not a substitute for license
review. It refuses truncated trees, unsafe paths, premium policies, duplicate
pins, nonregular files, and oversized responses. Each blob is at most 256 KiB,
with a 1 MiB aggregate cap and at most sixteen files. The operator selects a
trusted, nonsymlink 0700 parent on Linux (other platforms fail closed) outside ordinary Git worktrees. Use a local
filesystem controlled by the operator, not a shared or attacker-writable
ancestor. No private code is stored in the public registry. Output is a private
workspace containing 0600 files and a local provenance receipt, with only the
workspace path printed. Do not commit or distribute that private output.
The resolver never executes or compiles acquired code. Private source
acquisition is not provider qualification. Ferrakit generation and premium
entitlement validation remain separate, unimplemented boundaries.

### Public native design-token exports

From `apps/cli`, run `go run ./cmd/application-factory native-tokens json`,
`native-tokens typescript`, or `native-tokens license` to write the exact
pinned public export to stdout. Preserve the MIT license alongside copied
assets. Both native assets come from the same immutable upstream revision
as the public web CSS. The existing provenance verification script verifies
their Git blob identities and SHA-256 hashes against upstream.
The exports are logical-point tokens for native clients, not a native
application template or device qualification. They do not change provider
pins, generation receipts, or authorization to generate/deploy native apps.

#### Private Go SaaS scaffold acquisition

A second explicitly selected policy provider, `go-saas`, accepts only
`Apache-2.0` with the existing `private-source-read` entitlement.
The same authenticated principal, numeric repository, private visibility,
read permission, detected license, commit/tree, file mode, blob and SHA-256
checks apply. The allowlist is restricted to `kit/scaffold/*.go`,
`LICENSE` and `NOTICE`; a complete canonical Apache-2.0 license pin,
a notice pin and at least one scaffold file pin are mandatory. The accepted
license text digest is the standard Apache-2.0 text shipped as a public
test fixture. Other text variants require explicit review, not an override.
All existing size, file-count and private filesystem bounds remain unchanged.
This resolves selected source bytes only: it does not fetch dependencies,
build the Go kernel, qualify an application, grant redistribution rights,
enable generation or authorize production access. A repository with unknown
license classification remains denied.


### Exact source approval selection (internal qualification only)

The agent runner's existing approval compare-and-swap now has an internal
source-specific selector requiring an exact approval ID, run, operation,
resource, revision and finite approval expiry. It never substitutes a sibling
approval, even one with identical authority metadata. The ordinary capability
lookup cannot consume private-source-read approvals. Existing consumption and
late-expiry burn semantics remain unchanged.

This primitive is not a source redemption endpoint or proof of a signed
caller. The v1 signed source envelope does not bind an approval ID or run.
Before operational use, a separately reviewed broker must authenticate the
caller and tenant/run ownership, verify a signed approval/run/policy/grant
binding, enforce issuer custody, revocation and the signed deadline through
redemption and acquisition, and prevent fallback to unbrokered acquisition.
No trust provisioning or new operational source authority is enabled here.

See [advisory intelligence capability planning](application-factory-intelligence.md).

See [advisory application foundation capabilities](application-factory-foundation.md) for resource, import, reliability and application maintenance planning.

## Advisory stack selection

See [Application Factory stack advisor](application-factory-stack-advisor.md) for the offline stack-options and JSON/TOML stack-advise interfaces and their planned API, MCP, interactive UI and Dev Plan handoff. Discovery is not provider admission.

See [advisory resource contracts](application-factory-resource-contract.md) for the language-neutral resource and module validator.
