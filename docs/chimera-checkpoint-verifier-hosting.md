# Dedicated checkpoint verifier — HIGH risk, validation only

Exact #422 and #423 are ordered parents of the convergence commit
05a10cc51bc44da3c1d0687bc6052e5da8f754cb. All predecessors and evidence
manifests remain intact. The second ordered convergence retains the local
hosting candidate and exact #424 e1561793cc3125fa29861e60a3878809c8c1a72d.
#424 fences the existing tenant mapping and ownership chain in the narrow
run-lock function; the new client lock delegates to it rather than repeating
that authorization query. #423 retains the independently reviewed lease
boundary repairs and exact-admission RLS insertion policy. The #422
hosted stacked qualification completed successfully (47570653838).
An exact-head Codex review was blocked by its unavailable credential;
the existing CodeRabbit free public-repository review command was
rate-limited. Neither is independent approval.

## Host and transport

The optional apps/worker/cmd/checkpoint-verifier binary is a dedicated
process; the ordinary worker registers no listener. It requires a
literal loopback TCP address (default 127.0.0.1:9443) and explicitly
provided CHECKPOINT_VERIFIER_DATABASE_URL, CHECKPOINT_VERIFIER_TLS_CERT,
CHECKPOINT_VERIFIER_TLS_KEY, CHECKPOINT_VERIFIER_CLIENT_CA settings.
Do not share its DB credentials with workers or sandbox code. Do not
publish a plaintext reverse proxy. No production config, credentials,
routing, service unit or process is installed.

The startup preflight requires PostgreSQL, the dedicated verifier
capability, no superuser or RLS bypass, no admission/issuer/custody/
worker capability, and no broad agent_runs read or write access. It
rejects owner and worker logins in the integration fixture. This is
not a comprehensive privilege/ownership audit. The binary uses an
eight-connection DB pool, four idle connections and five-minute
connection lifetime. The host permits 16 accepted TCP connections;
backlog is OS-managed. TLS 1.3 and verified client certificates are
mandatory, TLS tickets and HTTP keepalive are disabled, and HTTP/1
only prevents multiplexing. Header/body read bounds are two/four
seconds, write timeout ten seconds, 8192-byte header configuration,
and the existing 96 KiB body and five-second commit bounds remain.
Shutdown drains active requests for up to ten seconds, then closes.
A failing regression demonstrated early shutdown before the fix.
These controls do not establish comprehensive DoS resistance.

## Admission-bound client registration

Apply checkpoint_client_registry.sql only after the previously reviewed
explicit role and verifier lock scripts, in an admitted disposable
cluster. No automatic migration is added. The trusted provisioning
owner registers a certificate fingerprint against one existing
immutable admission effect; it is not possible for the worker or
verifier to self-register. The existing independent admission service
must supply the admitted intent and lease. Certificates are issued by
an independently approved external CA; no private key generation,
issuance service or production enrollment authority is added here.
Rotation registers a new fingerprint against the same effect and
irreversibly revokes the old fingerprint. Registration expiry and
the peer certificate NotAfter constrain the existing lease deadline.
The dedicated host uses the registry instead of a static run pin map.

The narrow fixed-search-path SECURITY DEFINER lock function reuses the
existing run lease lock and locks the tenant mapping, project, task,
repository, certificate and exact admission rows. It compares the
actual lease token digest to the admitted digest. The existing registry
transaction checks signed receipt, current issuer, artifact digest and
database-clock deadline before persistence. Revocations of a mapping or
registration contend with a held transaction. Disabling the verifier
login denies subsequent requests on an existing pooled connection.
Role changes and privileged owner actions are not all transaction-fenced.
The verifier remains a trusted SQL client; matching admitted scope alone
does not authenticate a receipt. Strict commit-instant fencing is not
proven. The prior static handler remains a validation fixture, not a
second deployed endpoint.

## Qualification

In a fresh loopback-only disposable PostgreSQL 16 cluster, run
TestWorkerCheckpointLeasePostgres first, then TestCheckpointVerifierPostgres
with the existing WORKER_CHECKPOINT_TEST_POSTGRES_URL fixture variable.
The latter provisions all explicit role/registry scripts, connects as a
real non-superuser verifier, runs the actual TLS listener, commits a
signed checkpoint and intentionally discards its response after observing
the durable row from another connection. It stops and restarts hosting
and verifies the exact replay, with exactly one row. This tests lost
acknowledgement and service restart, not SIGKILL, storage failure,
database restart or every ambiguous database commit. It also tests
registration rotation/revocation, revocation lock contention, mapping
removal and restoration, NOLOGIN denial on pooled connections, cross-
tenant writes, worker lock denial and cancellation. No real credentials,
production mutation or paid commitments. Focused race tests, vet and
the full suite are separate gates.

The actual worker lease and existing RLS checks are reused. No independent
production admission writer, CA issuance workflow, credential lifecycle
controller, or production service activation is provided. Remaining OS,
runtime provider, packaging, licensing and benchmark tasks are separate
lanes. Keep HIGH risk and draft until independent review.

## Hosted diagnostic repair and PostgreSQL 18.7 requalification

Hosted advisory run 47572100760 checked exact #426 and failed on
gocritic exitAfterDefer in the verifier command. The resource-owning run
function now returns errors; main exits only after its defers unwind.
Loopback-only admission, generic credential errors, TLS configuration,
database preflight and existing handler authority remain unchanged.
Regression tests cover non-loopback and hostname denial, missing DB
configuration, unexpected arguments, help, and an actual occupied port
with temporary TLS material. No connection to an operational database.

Actual PostgreSQL 18.7 independently passed the migrated worker checkpoint
and hosted mTLS verifier race fixtures, including certificate rotation,
revocation, tenant mapping contention, pooled NOLOGIN and lost-response
restart replay. Earlier #424 evidence and #420 review history are retained.

A separate local RED regression reproduced direct admission insertion with
an arbitrary lease digest by the existing non-superuser admission login.
That defect is unresolved: the proposed provisioning change was blocked
by the remote tool safety check and was not applied. Preserve its patch
and log outside this qualified checkout. No independent approval-to-epoch
issuance or signed source broker is claimed. This candidate contains no
privilege, migration, credential or production changes. #425 and #427
remain separately reviewable. Independent exact-head review and hosted
requalification remain required; HIGH risk, validation only.
