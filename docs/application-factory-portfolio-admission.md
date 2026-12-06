# Portfolio capability admission and qualification (advisory)

This is a review checklist for extending the existing Application Factory, not
a second registry, execution engine, or release authority. No candidate is
admitted by this document. Keep exact private donor identities, license records,
source pins, benchmark logs and credentials in access-controlled evidence;
never include them in public catalogs. The existing digest-pinned generation
registry, scheduler, approval, evidence and resource gates remain authoritative.

## Candidate boundary

| Capability | Existing authority / proposed qualification |
| --- | --- |
| Output compaction | Worker execution gateway; opt-in presentation only, preserve complete original evidence, exit status, stderr and failures. Compare bytes, model-specific tokens and latency on representative successful and failing workloads. |
| Browser automation | Existing verifier and browser evidence contract; compare isolated local Chromium workflows against current Playwright execution. Require assertion, console/network and screenshot parity; no shared browser session. |
| CI inspection | Existing read-only WoodpeckerReader; evaluate external MCP only as diagnostic tooling, with credential scope and method-level deny-by-default verification. Observation is not signed release evidence. |
| CI repair | Existing worker and task lease primitives; landing verifies an attestation, but its live trust resolver is not wired and completion records an independently attested landing rather than merging code. Neither is authority to execute repairs. Keep repair advisory until a separately authorized execution and landing path, independent review and qualification are established. |
| SaaS patterns | Existing factoryspec capability DAG and digest-pinned provider registry; compare tenancy/RLS, billing, notifications, CRUD, audit and generated admin contracts. Never import an application wholesale. |
| Object storage | Provider-neutral upload/download/head/list/delete and signed-URL contracts; pin implementation and test tenant prefix isolation, expiration, pagination, integrity, error mapping and deletion. |
| Opportunity scoring | Existing advisory intelligence and commerce catalog; read-only snapshots with versioned scoring, provenance, uncertainty, tenant scope and no acquisition or purchase authority. |
| Agent evaluation | Offline synthetic tasks, immutable fixtures, isolated runner, weighted versioned scores and integrity checks; no paid models without separate budget admission. |
| Independent review | Existing reviewer and verifier evidence; bind reviewer identity, source/base/head, policy and report digest; reject self-approval, stale and conflicting evidence. |
| Mobile/desktop/extensions | Existing advisory shell and stack selections; independently prove target build, runtime, permission minimization, signed artifact custody and distribution eligibility. |
| Dependency graph | Existing factoryspec dependency ordering; reject missing prerequisites and cycles; deterministic ready ordering; do not introduce competing scheduler state. |
| SEO/distribution | Advisory profiles for canonical URLs, metadata, sitemap, structured data, accessibility and publication; separate marketplace credentials and activation approval. |
| Commercial feedback | Immutable, scoped, reconciled performance observations with currency/unit and period; separate measured outcomes from estimates and never infer financial authority. |

## Initial output compaction screening

An installed RTK 0.44.1 was compared with native Git on a real development
checkout, three repetitions per command. Median stdout+stderr bytes and
elapsed milliseconds:

| Command | Native bytes / ms | RTK bytes / ms |
| --- | ---: | ---: |
| git log -n 40 --oneline | 2421 / 6.7 | 2421 / 31.1 |
| git status --short --untracked-files=no | 167 / 7.5 | 166 / 28.9 |
| git diff --stat | 378 / 7.5 | 377 / 28.9 |
| git show --stat HEAD | 296 / 6.2 | 296 / 28.2 |

All sampled exit codes were zero. These are byte counts, not model token
counts; the machine was busy, this is not a controlled performance benchmark,
and the installed binary's source/build provenance is not yet established.
Do not turn on compaction globally based on this sample. Benchmark verbose
test/build/log workloads separately on an admitted host; include intentional
failures and compare raw evidence hashes before/after.

## Repair regression requirements before runtime implementation

Write failing tests first in the existing owning package. Required cases:

- Reject unknown, stale, successful, canceled, policy/security, ambiguous or
  infrastructure-only failures; never reinterpret them as successful gates.
- Accept only exact repository, tenant, head, pipeline/attempt and admitted
  source evidence; reject mismatched or expired identities.
- Default to zero write authority. An explicitly authorized repair creates a
  new isolated candidate; no direct mutation of protected refs, no approval
  bypass, no automatic deployment and no paid action.
- Bound attempts, wall time, concurrency and cost; duplicate observations
  cannot reserve another attempt. A changed head requires a fresh decision.
- Preserve immutable full logs, failure fingerprint, regression reproduction,
  patch, tests, and independent review. Stop on repeated failure, lease loss,
  unavailable evidence, exhausted budget or review rejection.
- Exercise concurrent reservation and restart/replay against the actual
  persistence boundary before enabling writes.

## Promotion

For every provider or donor, record upstream identity, immutable revision,
license file/blob and content digest, redistribution rights, dependency SBOM,
artifact/source provenance, security evaluation, compatible contract version,
tested targets and independent review. Unknown/custom licenses fail closed;
a README label, provider option or GitHub SPDX inference is not enough.
Keep third-party packages optional and private code out of public artifacts.
Use the existing registry and approval path; no new runtime integration or
activation is introduced here.

Run focused RED/GREEN regression and complete owning-suite qualification
before proposing behavior changes. Real browser, authenticated disposable CI,
database and recovery tests are distinct from unit or mocked tests. Retain
review and exact predecessor lineage. No merge without independent approval
and required checks.
