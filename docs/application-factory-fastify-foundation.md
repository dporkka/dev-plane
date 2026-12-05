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
