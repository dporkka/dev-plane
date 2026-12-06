# Independent TypeScript application foundation

Decision: use Adacavo and Vertigo as architectural references only. No
Adacavo application source, templates, code copying, database schema, data,
domain logic, assets or deployment configuration is permitted. No generated
application may start by cloning that repository. The current private-source
policy rejects its canonical name (case-insensitive) and immutable repository
ID, including renames. This guard does not claim to detect copied code in
unrelated repositories; independent provenance and source-custody review
remain mandatory. It also does not prohibit ordinary authorized development
of Adacavo itself.

The original candidate lives in
[scaffolds/fastify-foundation](../scaffolds/fastify-foundation/README.md).
Do not add another provider resolver. Extend the current advisor and
digest-pinned generation registry only after independent qualification.

| Layer | Baseline | Optional capabilities |
|---|---|---|
| Runtime | TypeScript, Fastify modular monolith | Split workers only when needed |
| Resources | Explicit metadata, permission and store contracts | Generated admin CRUD, OpenAPI, SDK |
| Data | PostgreSQL, migrations, tenant RLS | PostGIS, other qualified DB adapters |
| Background | PostgreSQL jobs and outbox (planned) | BullMQ, NATS, Temporal, NuLang Cloud |
| UI | No mandatory rich client | React/Vite, Syntyr, HTMX/Datastar, TanStack |
| Maps | Pure viewport contract | PostGIS, MapLibre, geocoders, tiles, spatial exports |
| Rich UI | Metadata and bounded query descriptors | Virtualized data grid, scheduler, dashboards, drawing/editing |
| Identity | Explicit trusted server adapter | NuAuth, Clerk, Neon Auth, Supabase Auth |
| Operations | Health, reproducible lockfile and tests | OTel, deployment, backups, monitoring |

Use one source of truth for resource fields, validation, access policies and
public API contracts. Grid projections/sorts/filters must be allowlisted,
bounded and parameterized; UI visibility is not authorization. Spatial
queries must preserve tenant isolation, respect coordinate reference systems,
cap geometry complexity and query area, and use spatial indexes where
applicable. Geo capabilities must not require advertising-specific schemas.

A qualified factory primitive needs immutable source pins, license/provenance
records, dependency/SBOM evidence, supported versions, independent review,
actual database and browser acceptance evidence and a declared capability
contract. The Fastify stack-advisor choice remains unqualified; no
provisioning, source admission or deployment is authorized by this candidate.

## Resource contract continuation

The original standalone scaffold now has a bounded CRUD route generator,
schema-derived OpenAPI 3.1 document, trusted membership composition contract,
and a PostgreSQL reference record store. Read and write permissions are
distinct. Write mutations require the current revision; invalid input and
unauthorized requests do not reach storage. These capabilities do not
implement a production identity provider or a browser admin application.

The existing registry contains the independent TypeScript candidate at
version 0.1.0 with review-required readiness and exact file digests.
The existing manifest uses backend typescript; stack advice uses fastify.
Run application-factory verify-foundation <checkout> to verify the pins.
This is an integrity-only receipt, never authority to generate or deploy.
generate, handoff and verified-lifecycle share renderPlan and reject the
review-required candidate. Private source resolution retains the explicit
reference-only product repository denial. No general VCS/agent capability
is disabled for authorized ordinary product development; other source-copy
surfaces require independently governed provenance checks.

The PostgreSQL fixture uses the same resource engine for three unrelated
resource definitions (assets, locations, operational metrics), including
tenant denial and conflicting revisions. This is not a claim that three
complete generated applications have been delivered.

## Catalog convergence and membership continuation

The exact advisory planner and graph test from #451
(ed5eb44e4fab3f7c11a23c6c7845625532641934) are reused byte-for-byte in
packages/repoprotocol/factoryspec, and the existing CLI delegates to the
shared planner. All 101 capabilities remain plan-only. This is a scoped
source reconciliation of the advisory package, not a merge of #451's
execution/authority ancestors. Its separate exact history remains intact.

The previous 0.1.0 integrity candidate remains preserved in #452 at
provider SHA256 d15eb9ef1fc09c9136ecfde03b35d1db29ede93e4e8e6b9e8f9d9e9f06678397.
The new 0.2.0 candidate is review-required, never a generation grant.
The new version is not an in-place upgrade procedure. No release admission,
production identity provider, live admin mutation transport or production
database migration has been authorized.
