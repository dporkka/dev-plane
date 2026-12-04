# Provider-neutral exact-ref observation pilot

This adds a read-only Git transport interface for configured GitHub, Gitea
and Nuggit instances. The scope includes a trusted provider, instance, tenant,
repository and credential-free HTTPS URL. It queries at most 128 explicitly
named refs, rejects unexpected or malformed advertisements, and compares only
identical scopes and requested sets. Missing means not advertised, never
proof of deletion. No forge API, ref mutation, PR creation or scheduling.

Transport tests use the existing fake CommandRunner. They establish request
and result semantics, not live provider interoperability. The default
ExecRunner buffers output before the parser limit; use a bounded, isolated
runner and trusted Git configuration/credentials before any exposed service.
The caller must bind the URL and credential visibility to the actual authority;
provider labels are not proof of identity. Full ref discovery, WAL backfill,
checkpoint reconciliation, persistent observations and dispatch are separate
follow-up tasks.

This successor also fixes the two exact #308 review findings (4802836211,
4802836244): explicit ignored deferred request-body close and equivalent
hexadecimal rune range check. The receipt rollback and VCS hexadecimal
check use the same lint-safe patterns. The original #308 and #309 commits
are preserved as ancestors.

Qualification: 61 gateway reported passes against PostgreSQL 18.6, 23 VCS
reported passes, zero skips, go vet for both. Gateway log SHA256
1d22f0ff01a6092fe9621a3ee29937789d4a1ef16fe9abc95f9357cfd01da20d;
VCS log SHA256 8803c318c619888b42ea3158466e5005859c43c71fab93e2b576018b6a778bf6.
Local full repository lint was not run (golangci-lint unavailable).
