# Checkpoint verifier transport — HIGH risk, validation-only

Preserves exact #421 and its ordered convergence ancestry. Existing
lease/intent/issuer/custody transaction is the sole evidence writer.
The opt-in handler is not registered on any live server. No new
authority, scheduler, execution endpoint or production deployment.

The dedicated verifier accepts canonical bounded JSON at
POST /internal/checkpoint/v1/verify. TLS 1.3 verified client certificate
chains and a server-owned leaf SHA256-to-exact-run mapping are required.
No identity from a forwarded header or request tenant ID is trusted.
The run in the receipt and request must match the pinned run. The body
is capped at 96 KiB, token at 256 bytes, signature at 64 bytes. Unknown,
duplicate or noncanonical JSON is denied through exact canonical
roundtrip comparison. A five-second context bounds the commit after
body receipt. Failures expose only a generic status; successful response
returns replay status. Raw token and receipt are not logged by the handler.
The dedicated hosting process must enforce mTLS, connection/concurrency
and read/write timeouts, avoid request-body logging, and provision/run
rotate certificate pins through the existing trusted authority.
No actual hosting config, production credentials or routing is installed.

checkpoint_verifier_lock.sql is an explicit provisioning candidate after
the two existing privilege scripts. A fixed-search-path SECURITY DEFINER
function allows only the verifier to lock the exact running lease under
the existing tenant visibility predicate and token; expiry and recovery
state are checked. No broad agent_runs SELECT/UPDATE is granted. The
existing checkpoint transaction is reused with this narrow lock function,
retaining registry shared locks and database-clock checks. All previous
worker fixtures use the original lock path. Production function ownership,
grants, mapping lifecycle and certificate revocation must be reviewed.
The verifier credential remains trusted and could INSERT directly; this
does not supply database-native signature verification. Never place the
credential in a build environment. Production admission writer and issuer
provisioning remain unwired. Strict commit-time expiry is not proven.

Reproduce using a fresh disposable PostgreSQL 16 cluster, loopback-only
worker_checkpoint_test database and existing fixture DSN environment
variable. Run TestWorkerCheckpointLeasePostgres first (all migrations
through 037); then run TestCheckpointVerifierPostgres separately on that
same disposable DB. The second test creates test-only roles, an additional
synthetic admitted intent and artifact, provisions the explicit SQL
scripts, and performs actual TLS 1.3 connections to an ephemeral
httptest server with a real non-superuser verifier login. It checks
missing and unpinned certificate, wrong token/signature, foreign-tenant
lock/INSERT denial, worker lock denial, no broad run access, canceled
row-lock acquisition, fresh commit, idempotent replay and revocation.
No real user data, paid commitments or production mutations.

Hosted #421 run 47569274288 completed successfully with exact identity
reconfirmation. Independent review remains required. Existing native OS,
Bubblewrap, packaging, bootstrap, licensing and benchmark lanes remain
separate. Capacity metadata exceeds 95% of currently allocated Btrfs
metadata; avoid large VM provisioning without explicit admission.

## #422/#423 convergence and concurrent ownership qualification

This validation-only union preserves #423 then #422 as ordered merge parents.
The #423 exact admission RLS write constraint and both #420 review repairs
remain unchanged. Hosted advisory run 47570653838 qualified exact #422;
#423's requested independent review was rate-limited. No approval is implied.

The original verifier lock allowed a concurrent owner to change the
authenticated login's organization mapping while a verifier held the run
lock. The actual non-superuser PostgreSQL 18.7 fixture reproduced this.
The existing SECURITY DEFINER function now locks the visible login mapping,
project, task and repository rows FOR SHARE after locking the run, and
rechecks database time after these locks. A serializable transaction fails
rather than authorizing a concurrently changed row. Four actual competing
updates timed out while the verifier held its scope, and a committed
mapping transfer denied the old tenant in a new transaction. A competing
issuer revocation also timed out while the existing registry resolver held
its shared lock; committed revocation denied subsequent HTTP replay.
The actual mTLS commit/replay fixture passed on PostgreSQL 18.7.

No new authority, migration, external dependency, broad verifier grant or
production wiring is introduced. Role catalog changes, certificate pin
rotation/revocation, tenant transfer semantics for historical evidence,
independent admission/epoch issuance, lock ordering across all operational
writers and strict commit-instant deadline guarantees require further
review. Database ownership and DDL remain privileged. The SQL provisioning
candidate is for fresh isolated qualification; it is not an in-place
production upgrade script. Failed/aborted transactions must be retried only
through existing authorized semantics, not by automatic external execution.
