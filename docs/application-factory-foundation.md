# Advisory application foundation capabilities

The existing version-1 factory manifest accepts 18 additional plan-only
capability IDs. They extend the same dependency graph; they are not provider
pins, a second registry, source licenses, or generation authority.

| Capability | Required contract / qualification before admission |
| --- | --- |
| resource-schema | Versioned language-neutral types, validation, scopes, read/write projections and stable IDs; no executable expressions or raw SQL. |
| module-composition | Deterministic dependency order, missing/cyclic/duplicate rejection, explicit composition root. |
| resource-generation | Typed models, permission declarations, migrations, tests and reviewable diffs; dry-run and collision rejection; no implicit overwrite. |
| resource-introspection | Deterministic, bounded, versioned metadata; omit credentials, provider configuration and hidden defaults. |
| generated-admin | Shared resource validation, object authorization and tenant-aware CRUD; authenticated browser tests. |
| operation-receipts | Scope and stable operation ID, canonical input fingerprint, live authorization on replay, atomic database mutation/receipt and changed-input conflict. |
| durable-import-preview | Bounded exact-byte validation, tenant/actor binding, schema and content digests, expiry, no raw-data retention by default. |
| durable-import-commit | Revalidate authorization and source, atomic commit/receipt, replay and rollback; real database and authenticated browser tests. |
| transactional-outbox | Atomic enqueue with domain mutation, bounded lease, retry, fencing, duplicate delivery and recovery tests. |
| job-scheduling | Durable schedule ownership, clock semantics, bounded concurrency, retries and restart recovery. |
| application-preflight | Read-only/offline configuration validation, stable diagnostics, no secrets; separate runtime and deployment checks. |
| migration-planning | Immutable applied history, checksum and lock checks; plan without applying, test divergent ledgers and restore. |
| contract-conformance | Versioned synthetic cross-language fixtures, expected results and mutation/negative tests; native adapters must pass. |
| application-upgrade | Exact source/target versions, compatibility, non-destructive preview and rollback/restore rehearsal. |
| deterministic-packaging | Explicit portable file allowlist, regular files only, digest/size/provenance/SBOM; no private files or credentials. |
| billing-conformance | Exact integer money, entitlement isolation, replay, rollback, authorized grants, immutable pricing and settlement; no payment authority. |
| server-rendered-profile | Generated admin and preflight; isolated build, test, browser and DB gates. |
| rich-client-profile | Typed API and schema metadata; independent client build, accessibility, authenticated browser and DB gates. |

The two UI profile capabilities describe optional compositions, not new
backend or UI provider selections. The existing provider resolver must
validate each actual stack (including database semantics and UI compatibility).
A plan is not proof of a supported combination. No new runtime, database,
browser, billing or publishing operation is performed by these descriptors.

Before pinning a donor, retain immutable revision/tree, license and provenance
digests, approved source scope, dependency SBOM and exact-head test evidence
in access-controlled custody. Do not expose private donor references or
implementation in this public catalog. No provider activation or distribution
until existing independent review, source admission, generation and release
gates pass.
