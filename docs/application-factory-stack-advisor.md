# Application Factory stack advisor (advisory v1)

This extends the existing Application Factory. It is **not** a second provider
resolver and cannot provision resources, register domains, spend money, create
credentials, start execution, or generate a source tree. The digest-pinned
generation registry remains authoritative. An option being discoverable does
not imply compatibility, adapter implementation, license admission or approval.

## Current interface

```sh
application-factory stack-options
application-factory stack-advise json < stack.json
application-factory stack-advise toml < stack.toml
```

The offline library is `apps/cli/stackadvisor`. The catalog contains stable
category and option IDs, readiness, cardinality, and question prompts. The
selection schema (v1) accepts a slug, optional goal, and selected option IDs
only. An omitted category is an unanswered question; `none` is explicit and
cannot be combined with a different selection. No secret, custom URL, arbitrary
command, source path, or user-defined provider is accepted. Multi-select
hosting requires later explicit frontend/API/worker role assignment.

Equivalent examples:

```json
{
  "version": 1,
  "name": "operator-portal",
  "goal": "vertical-saas",
  "choices": {
    "backend": ["vertigo"],
    "database": ["neon"],
    "styling": ["syntyr"],
    "email": ["resend"],
    "storage": ["cloudflare-r2"],
    "hosting": ["google-cloud-run"],
    "dns": ["cloudflare"]
  }
}
```

```toml
version = 1
name = "operator-portal"
goal = "vertical-saas"

[choices]
backend = ["vertigo"]
database = ["neon"]
styling = ["syntyr"]
email = ["resend"]
storage = ["cloudflare-r2"]
hosting = ["google-cloud-run"]
dns = ["cloudflare"]
```

Responses include accepted selection, next questions, advisory recommendations,
compatibility warnings, and `activation_authorized: false`. Presets are
transparent starting points, never measured rankings or implicit user consent.
An explicit conflicting selection suppresses the whole preset. The only allowed
goals are vertical-saas, interactive-saas, static-site, digital-product,
local-first, and edge-app. No goal produces a product-goal question instead.
This is deliberately a constrained first version, not a general conversational
agent or complete compatibility solver.

## Provider coverage and compatibility

The catalog covers backend, database, identity, email, object storage, hosting,
LLMs, frontend, SSG, styling, registrar, DNS, caching, durable workflow, mobile
and desktop, CRM, forms, analytics, search console/audit, and commercial
capabilities. Names are candidates, not available accounts or working adapters.

- Fastify (independent foundation candidate; Adacavo architecture reference only), Go (Vertigo resource-based SaaS), Rust
  (Ferrakit), NuLang, and no backend (Hugo, Astro, Eleventy, Zola as separate
  SSG selection).
- Neon, Supabase, self-hosted PostgreSQL, Turso Cloud, Turso self-hosted,
  SQLite, D1, and NuDB; do not equate SQL dialect, isolation or replication.
- Clerk, Neon Auth, Supabase Auth, NuAuth; require provider-specific tenant,
  session, claim, passkey, recovery and webhook tests.
- Resend, SES, Brevo, Mailgun and SMTP; email deliverability and authorization
  are separate from provider discovery.
- AWS S3, R2, SeaweedFS, RustFS and custom S3. SeaweedFS and RustFS upstream
  describe Apache-2.0 licensing; confirm the exact pinned release, dependencies,
  SBOM, protocol behavior and security before admission.
- Vercel, Cloud Run, NuLang Cloud, Cloudflare Workers and Pages, Fly.io,
  Railway, Render, local and self-hosted; qualify each deployment role.
- OpenAI, Anthropic (Claude), DeepSeek, OpenRouter, NuLang Router (Bifrost),
  Cloudflare AI and custom router. Custom URLs require separate endpoint
  admission, SSRF controls, secret references and budget policy.
- React, HTMX, Datastar, NuLang Web, vanilla; Syntyr, DaisyUI, Tailwind,
  shadcn/ui and vanilla CSS. Distinguish CSS utilities from component libraries
  and validate build/runtime dependencies.
- Cloudflare, Namecheap, Porkbun or existing domain; separate DNS ownership
  (Cloudflare recommended where compatible), Route 53 or custom DNS.
- NuLang Fabric, Upstash Redis, self-hosted Valkey or none; PostgreSQL jobs,
  NuLang Cloud, Vercel Workflow, Temporal Cloud/self-hosted and Restate.
- React Native, Expo, Flutter, Wails, Tauri, Swift, Kotlin, Compose, Capacitor
  and NuLang Mobile. Desktop/mobile support is not interchangeable. Require
  real device/target build, signing and distribution qualification.
- Adacavo, HubSpot, Salesforce, Zoho CRM; Tally, Adacavo Forms or native forms;
  Websyt, Plausible, Umami, Google Analytics and PostHog; Bing Webmaster,
  Google Search Console and Websyt.dev site audits. Verification, consent and
  connector permissions are separate from plan construction.

## Reference primitive sources

Do not copy an entire reference application. Extract versioned resource and
capability contracts behind the existing registry; ensure redistribution
rights, exact source custody and independent tests.

- Vertigo: candidate Go kernel for resource metadata, tenant-RLS CRUD, REST and
  generated administration, jobs/outbox, audit, permission and billing
  interfaces. PostgreSQL is a baseline constraint. Use the existing preflight
  and resource-introspection contracts; do not make direct access to its data
  an integration default.
- DapoDigitalProducts: candidate commercial lifecycle for product discovery,
  creation, packaging, validation, distribution and analytics. Keep this
  capability private unless the authorized source policy and exact license
  admission permit redistribution. No private source is bundled here.
- Adacavo: architectural reference only; no source copying or scaffold acquisition; Websyt.dev:
  pricing, credits, affiliate and QA reference; Ferrakit: Rust foundation;
  Syntyr: CSS and UI primitives. Existing private discovery and generation
  gates remain the source of actual readiness.

## Next: one conversational experience, multiple transports

Use the same bounded advisory service for each interface, not separate logic:

| Interface | Planned contract |
|---|---|
| HTTP API | GET /api/v1/application-factory/stack-options; POST /api/v1/application-factory/stack-advice |
| MCP | list_stack_options and advise_stack, read-only tools with bounded JSON schemas |
| CLI | existing stdin/stdout commands; later interactive guided mode |
| Web | Syntyr chat-style guided architect, with accessible choice cards and editable stack |
| Dev Plan | explicit approved brief handoff with requirements, choices, unresolved constraints and evidence references |

HTTP and MCP routes are not implemented by this patch. Integrate them in the
canonical authenticated Dev Plane API and its existing tool authority after
reviewing concurrent execution and identity changes. Use schema parity,
tenant access controls, bounded request bodies, no credentials in logs,
and rejection of unknown options. Never wire an advisory call directly to a
provisioning or execution route.

Suggested conversation:
1. Ask what product, audience, platforms, revenue model and workflow are needed.
2. Clarify budget, expected load, tenant isolation, regions, offline support,
   operations skill and existing accounts. Ask only questions that affect choices.
3. Explain a coherent recommended stack, alternatives, tradeoffs and unknowns.
4. Allow per-layer overrides and recompute constraints, not just dropdown values.
5. Present a confirmation with an editable stack.json / stack.toml and explicit
   unresolved adapter checks. Do not assume the suggestion is accepted.
6. Verify exact provider versions, capability contracts, compatibility, license,
   security and cost receipts; then resolve via the existing factory registry.
7. Create an approved Dev Plan brief with dependency DAG and acceptance tests
   via the existing handoff. Generate only through the already-qualified
   provider path. Use separate, scoped approval for infrastructure effects.

Next work: provider capability facts and versioned compatibility matrix;
advisory HTTP/MCP transport tests; interactive UX and follow-up questions;
qualified Vertigo and commercial primitive extraction; adapter qualification;
approved Dev Plan handoff. Preserve the private registry and concurrent
release/retirement/checkpoint authority histories.

## Acceptance boundary

The catalog is informational. Actual generation is still constrained by the
existing manifest parser and provider registry. An advisory document must not
be accepted as a generation manifest, nor may its output provide a grant.
No registration, billing, publishing, deployment or external write is
authorized by this interface.

See [Independent TypeScript application foundation](application-factory-fastify-foundation.md) for the explicit source boundary and standalone scaffold.
