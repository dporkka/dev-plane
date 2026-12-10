# Product README standard

Status: proposed, opt-in documentation quality guidance. This is not a release gate, licensing determination or replacement for existing repository readiness checks.

## Reader-first structure

1. Canonical product title, one-sentence outcome and truthful maturity/status.
2. Verified website, docs, examples, releases and support links, where applicable.
3. Three to five user outcomes and an audience-specific first workflow.
4. Prerequisites, copyable safe quickstart, expected result and troubleshooting route. Prefer disposable local or synthetic demonstrations. State prerequisites, cost and side effects.
5. Verified integration and platform matrix (distinguish supported, experimental, planned and unavailable).
6. Architecture summary, trust boundaries, supported deployment modes and limitations.
7. License, contribution, support, commercial boundaries and related public projects.

For libraries and languages, lead with a minimal runnable example; for SaaS, lead with the customer outcome; for private/internal research, lead with custody, status and non-goals. Avoid decorative badge clutter and unsupported claims. Place operational details in dedicated documentation with stable links.

## Evidence and preservation

- Record canonical repository identity, base SHA and visibility; reconcile competing documentation changes before editing.
- Validate commands against actual manifests, scripts, code and release artifacts. Runtime verification is separate: record environment, exact commit and result. Never execute README commands automatically or against production.
- Preserve valuable existing documentation and generated sections. If relocating, verify the original blob and migrate inbound anchors and relative links; use a root-level reference when that preserves relative paths.
- Verify local links, external URLs and anchors; use exact source versions for screenshots and published artifacts. Never copy private URLs, commercial terms or code into public repositories.
- Match licensing statements to actual LICENSE/NOTICE and release boundaries; preserve upstream attribution. Distinguish self-hosted, hosted and paid offerings without inventing plan availability.
- Independent review and normal protected-branch checks still apply. Do not auto-merge from a documentation score.

## Optional initial validator

Run from the root of a checked-out repository with Node.js 22 and Git:

```sh
node --test scripts/readme-quality/check.test.mjs
node scripts/readme-quality/check.mjs "Dev Plane — AI Development Control Plane"
```

The second argument is the explicit canonical Markdown H1, not an inferred project name. The validator uses tracked Git paths and recognizes a deliberately limited subset of inline Markdown links and ATX H1 headings. It ignores fenced examples, indented code and HTML comments. Exit 1 reports findings, 2 reports missing title. It does not check anchor existence, reference-style or HTML links, URL encoding, external availability, shell commands, secrets, licensing, screenshots, actual feature availability or production readiness. Inspect its output manually and use repository-specific checks for those requirements. Never treat the absence of findings as proof of readiness.

This standalone tool is not automatically invoked by CI and does not change existing readiness scoring. Adopt into an existing documentation/readiness pipeline only after compatibility review and full repository tests.
