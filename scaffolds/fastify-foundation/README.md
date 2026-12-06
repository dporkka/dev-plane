# Fastify application foundation — candidate

An original TypeScript counterpart to a resource-driven SaaS kernel. This is a
small candidate scaffold, not an export, fork, or redistribution of any product
application. No product repository files or assets are incorporated. It is
intended for general business software, rich web applications and spatial
workflows; it has no vertical business domain dependencies.

## Local development

Node 24+, npm (lockfile included):

```sh
npm ci --ignore-scripts
npm test
npm start
```

The default server binds to loopback only, exposes GET /health, and denies
resource metadata access until a trusted server-side authentication adapter
is configured. There is no production identity adapter, database connection,
payment integration or external dependency running by default.

## Layers

- Core: Fastify modular monolith, typed resource descriptors, explicit permissions,
  schema-derived metadata, bounded grid query descriptors, minimal public health.
- PostgreSQL: opt-in tenant transaction helper and generic sample migration.
  Use a non-owner, non-superuser, non-BYPASSRLS runtime role; migrations use a
  separate role. Tenant identity must come from verified authentication and
  membership. Transaction-local settings alone cannot protect against a
  compromised runtime role or arbitrary SQL execution.
- Geo: standalone viewport validation and antimeridian splitting. PostGIS,
  geometry ingestion, map rendering and tiles are later adapters, not shipped
  production capabilities.
- Rich UI: metadata is an interface for independently generated grids/forms.
  React, Vite, TanStack Router/Query/Table/Virtual, Syntyr and MapLibre are
  candidate opt-in modules, not runtime dependencies of this starter.
- Commercial: integrate separately qualified identity, billing, entitlements,
  file storage, email, audit and background work adapters only when required.

The preferred baseline for a data-backed application is one Node process and
PostgreSQL. Use one managed or self-hosted PostgreSQL deployment; avoid Redis,
dedicated brokers, separate workflow engines, Kubernetes and microservices
until justified. Serve built static UI separately or from the application
process; no SSR server required for a rich SPA. Prefer PostgreSQL jobs and
transactional outbox before adding a separate queue.

## Security and qualification

Use exact pinned dependencies and independently review their licenses and
security. The checked-in code is original generic scaffolding. The wider
factory must reject the reference application's canonical repository ID and
name as scaffold donors. Source pinning is not authorization to copy
application code, domains, secrets, data, images, or business rules.
This denial covers the existing factory private-source policy; other agent
and repository tools need separate purpose-specific enforcement.

Run tests with the exact lockfile; the optional PostgreSQL integration
requires local disposable PostgreSQL executables. Run `npm run test:postgres` to exercise a fresh Unix-socket-only cluster with a non-owner runtime role. No live database is used. The candidate inherits the repository MIT license; dependency license admission still requires independent review.

## Next acceptance gates

1. Independently review source custody, license policy, dependency inventory,
   security and runtime boundaries. Admit only this standalone scaffold by
   exact content pin through the existing factory registry.
2. Generate a generic resource list/detail/edit flow from the metadata and
   an explicit store; validate request/response contracts, tenant/RBAC checks,
   migration safety, actual database tests and browser accessibility.
3. Add opt-in PostGIS spatial indexing, GeoJSON validation/import/export,
   antimeridian and radius queries, map source/layer contracts, and actual
   PostGIS fixture qualification.
4. Add accessible React/Syntyr workspace composition, virtualization,
   keyboard-editable grid, filtering, command palette, maps, dashboards and
   client-side cache invalidation. Test real browsers and performance budgets.
5. Add durable jobs/outbox, audit, auth, files, notification and billing
   adapters separately, with no required paid services or hidden deployment.
6. Qualify at least three unrelated generated applications (asset management,
   location directory and complex operational dashboard); compare size,
   dependencies, startup, maintenance and browser performance.

The scaffold is not yet admitted to the generator or exposed through API/MCP
or Dev Plan execution. The advisory Fastify option points to this candidate,
not any existing product source tree.

## Resource API and PostgreSQL reference store

Bind an explicit resource definition, distinct write permission and trusted
RecordStore in buildApp({crud: [...]}); no CRUD endpoints exist without a binding.
Read/write permissions are checked before storage, and writes require both.
The generated operations are GET/POST /api/v1/resources/<resource>/records
and GET/PUT/DELETE /api/v1/resources/<resource>/records/<uuid>.
PUT replaces the complete declared value object and requires its revision;
DELETE requires the revision query parameter. A stale or invisible mutation
returns 409 without disclosing another tenant's record. A read of an invisible
record returns 404. The generic PostgreSQL store uses a tenant/resource/id
primary key, FORCE RLS, explicit tenant predicates, bound values, bounded
pagination and revision-checked updates. It is a reference store, not a
substitute for application-specific relational constraints and indexes.
Run npm run test:postgres to exercise real tenant isolation and competing
updates on a disposable local database.

resourceDocument produces an offline OpenAPI 3.1 description from the same
binding specifications. It does not expose an unauthenticated documentation
route or declare that a provider is qualified. membershipAuthenticator composes
a trusted identity verifier and a trusted membership authority; only active,
exact issuer/subject/tenant membership supplies permissions. Provider signature
verification, database-backed membership lifecycle, session revocation and
browser administration still require separate implementation and qualification.
The default app remains deny-by-default. No sample authorization tokens are
enabled outside test fixtures.

## Membership, administration and spatial modules

The PostgreSQL membership adapter reads one role per tenant membership, with
exact issuer/subject/tenant matching and bounded role permissions. The request
runtime must receive SELECT only on membership tables. Provisioning members
and grants belongs to a separate authorized administrative authority. A revoked
membership is denied on the next lookup, not an atomic fence against an
already in-flight write. The identity selector supports explicitly configured
NuAuth, Clerk, Neon Auth and Supabase Auth verifier adapters. It does not
implement or certify their token verification or session lifecycle.

The generated admin view model derives list columns, details and typed edit
controls from the resource definition. The offline HTML preview escapes all
record values and does not submit edits. It is not an authenticated browser
application or a replacement for a React/Syntyr workspace. Its inputs must
come from the authorized resource API.

The optional PostGIS point store accepts a strict two-dimensional WGS84 Point
FeatureCollection subset (maximum 500 points). Geometry queries split crossing
antimeridian viewports, use bound values and a GiST index, and reject results
above the cap instead of silently truncating. Import is transactional, editing
checks the current revision, and RLS isolates tenants. Application authorization
is required before calling the store. Polygons, lines, radius search, MapLibre
and persistent import receipts are not implemented. Limit JSON document bytes
before parsing. Run the isolated PostGIS fixture only with a locally available,
verified image ID:
```sh
npm run build
FOUNDATION_POSTGIS_IMAGE=sha256:<verified-local-image-id> bash scripts/test-postgis.sh
```
