# Checkpoint service identity boundary — HIGH risk, validation only

Exact #418 and #419 were merged in that order; the resulting merge and
exact #420 were then merged in that order. All predecessor histories,
including #417, #416 and #415, are retained. The #418 hosted advisory
qualification completed successfully, including identity reconfirmation.

The original #418 worker capability could INSERT fabricated evidence
directly. A real PostgreSQL fixture reproduced this. The explicit
checkpoint_service_roles.sql provisioning candidate, applied after
checkpoint_roles.sql, revokes worker evidence INSERT and introduces a
separate NOLOGIN verifier capability. It also enables RLS on four
checkpoint tables. An owner-managed mapping pins login name and OID
to an organization. Fixed-search-path SECURITY DEFINER functions
derive visibility via authenticated session_user, existing run/task/
project/repository ownership and the immutable admission record. User-set
session variables cannot choose the tenant. No login, membership or
mapping is automatically provisioned. No production change.

The verifier remains a trusted SQL client: database-native Ed25519
verification is not provided and direct SQL with its INSERT grant could
still bypass the Go verifier. Do not expose its credentials to workers,
sandbox code or arbitrary SQL callers. Existing Go receipt authentication
and lease/issuer locking must be the only application write path before
activation. No live verifier connection, independent admission writer,
or trusted RPC transport is wired here. Run-row permissions are unchanged.
The RLS helper owner, service role memberships, existing grants, schema
ownership and tenant mapping lifecycle require independent review.
Privileged owners and superusers bypass RLS; the test does not certify
tenant separation for all existing Dev Plane tables.

In a disposable PostgreSQL cluster, migrate and seed using
TestWorkerCheckpointLeasePostgres, then run checkpoint_roles.sql and
checkpoint_roles_test.sql before checkpoint_service_roles.sql and
checkpoint_service_test.sql. The service fixture creates disposable
login roles and connects over TCP as the tenant worker, foreign tenant
worker and trusted verifier. Cross-tenant read and session-variable
spoofing are denied; the worker cannot insert evidence or assign its own
tenant; the verifier retains FOR SHARE compatibility and cannot self-admit.
Use only a disposable cluster; the fixture contains test-only credentials.

Exact #420 reuses the same database clock for lease acquisition, renewal
and sweeping, and retains the existing lease manager. Strict commit-time
deadline semantics still are not guaranteed. Exact #419 preserves the
private-source approval selection repair, not an independent checkpoint
admission writer. Neither supplies independent checkpoint approval.

Both requested independent Codex reviews failed before reviewing due to
an unavailable configured credential. No security approval is claimed.
Native OS, packaging, bootstrap, runtime adapter and benchmark work remains
separate. No production mutation, paid commitment or automatic merge.

## Exact admitted evidence scope

The successor independently reproduced a write-policy gap using the actual
TCP verifier login: an unknown effect within the correct tenant could be
inserted. The amended RLS WITH CHECK requires one visible immutable admission
matching the evidence's effect ID, run ID, lease digest and issuer digest.
Existing evidence retains its tenant read predicate. No existing row is
changed, and the provisioning candidate is still explicit and validation-only.

After the preceding service fixture, run checkpoint_evidence_scope_test.sql
as checkpoint_fixture_verifier over TCP in the same disposable cluster.
It rejects unknown effect, wrong lease, wrong issuer and a different visible
run in the same organization, then accepts matching scope and rolls back.
This does not verify a signature, receipt payload, current lease, issuer
revocation, actual custody, or activation epoch. The trusted Go verifier
remains mandatory. Tenant ownership/mapping changes during transactions and
the verifier's live run-row privileges require separate qualification.
The original #421 policy RED and corrected policy GREEN are retained.

## Independent #420 review repair

CodeRabbit's exact-head review requested changes for two issues. Both
were reproduced as failing regression tests on this successor. A database
error during acquisition could trigger scheduler admission release despite
unconfirmed ownership; Execute now preserves the original error and
classifies every unsuccessful or ambiguous acquisition as lease unavailable.
The existing subscriber guard thus avoids releasing another worker's claim.
Ordinary post-acquisition execution failure retains its existing handling.
The final clock check now reads the actual persisted expiry within the
same locked transaction before sampling the clock, avoiding comparison
against an unstored nanosecond deadline. No strict commit-instant guarantee.
The focused race-enabled lease and checkpoint regression suite passed.
