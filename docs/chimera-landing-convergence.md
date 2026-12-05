# Fenced landing and canonical lock convergence — validation only

This candidate retains exact #411 and #410 as ordered merge parents. #410
retains #409 and #411 retains #404/#405/#406/#408. The original #409
workspace, alternative local histories and FOLLOWUP-SHA256SUMS are unchanged.
The three overlapping files were reconciled additively: both CLI commands
and module replacements remain; the budget fixture no longer shadows max.

## Migration 027 custody

The original AgentVault 027 and current 030 have identical SHA256
1ecbf77d7ddc5aedd73d8fdedaeef6fe106fb612a778bb322b24a18f4f4a720b.
The new 027 draft migration has different SQL and purpose. An applied old 027
does not imply the factory draft tables exist. The shared DB migration wrapper
now preflights ledger and table existence before up or down; API startup
uses the same wrapper. It fails closed on the known missing-table conflict
without rewriting a ledger, deleting a row or applying a new migration.

SQLite and disposable PostgreSQL reconstructed historical 027 from the exact
preserved outbox SQL, inserted a synthetic outbox row, rejected both up/down
and verified the row and ledger were intact. Existing fresh migrations and
the separate 29→30→29→30 staged rollback fixture passed. The latter fixture
intentionally drops synthetic outbox rows on down, not a safe production
rollback procedure. Raw Goose commands (including the existing Makefile
migration target) bypass the wrapper. Do not use them for historical custody
reconciliation. Exclusive migration admission, backup/restore, reviewed
original ledger/file provenance and schema/constraint reconciliation are
required before any operator repair. Table existence is not provenance.
No actual deployment database was accessed; no historical versions changed.

## Receipt and authority qualification

Reviewed #408's signature-before-custody contract and #409's canonical
byte comparison: neither is an external-effect grant. #411 binds internal
planning claim generations to logical activation epochs and provides only a
synthetic digest persistence path and signed landing verification. This
candidate expands that existing synthetic fixture with four concurrent
callers, requiring exactly one fresh commit and subsequent identical
replays (PostgreSQL serialization failures may be retried). The SQLite and
actual PostgreSQL 18.7 race-detector fixture passed. Actual separate PG
landing, approval CAS and legacy migration fixtures passed as well.

No general checkpoint persistence, live signer, resolver, agent dispatch
or provider activation is introduced. Caller-supplied fixture time is not
an authoritative execution clock: a live effect commit must also recheck
lease expiry and revocation after lock acquisition, bind trusted custody
and the exact admitted intent, and reconcile ambiguous commits. Neither a
planning generation nor a signed landing is a runnable worker lease.
All high-risk independent review gates remain; CodeRabbit was previously
rate-limited or skipped. No production mutation or paid commitment.

## Hosted lint diagnostics

Resolved the six reported source diagnostics from #410/#411, including
explicit handling of read-only close/temporary cleanup, directory sync/close
errors, and explicit cancellation before FreeBSD preflight exit. No lint
suppression, migration renumbering or changes to hosted workflow protections.
The existing local DB module is reused; no new third-party dependency is
added. Standalone offline API module resolution remains unqualified due to
missing pre-existing sums/cache entries; workspace tests are the acceptance
scope. Native OS runtime qualification remains separate.
