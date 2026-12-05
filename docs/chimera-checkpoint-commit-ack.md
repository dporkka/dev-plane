# PostgreSQL COMMIT acknowledgement fault qualification

HIGH risk; validation only. Preserve exact #436 and all predecessor
ancestry and prior evidence. Keep the independent NuOS workload,
service and benchmark candidates #425/#427/#429/#433/#434/#435/#437
separate. No production configuration, migration, issuance, authority
or protected verification-plan changes.

Hosted #436 run 47575271397 was blocked before testing: the trusted
PR resolver rejected scripts/tests/chimera-checkpoint-restart.sh as a
protected verification-plan path. This is an intentional gate, not a
lint/test failure. The script and existing history remain unchanged.
Independent approval of the protected-path change is required; do not
move, rename, rebase or suppress the check to obtain a green status.
Any incremental qualification of this successor cannot waive #436's gate.
The prior #426/#430 lint failures remain preserved.

The optional real PostgreSQL fixture now creates a second synthetic
admitted effect with its own immutable object and CA-signed certificate.
A test-only single-connection relay binds literal IPv4 loopback, accepts
only the existing disposable fixture DSN and restricted verifier login,
and uses bounded deadlines and backend frame lengths. It forwards client
traffic and complete PostgreSQL backend frames without recording packet
contents. It discards the first exact COMMIT CommandComplete message,
closing the connection before the PostgreSQL driver receives that
acknowledgement. The verifier must return failure, not report success.
A direct independent database connection verifies exact durable receipt
and signature bytes; a new mTLS request with the original certificate,
intent and signature returns idempotent replay, with exactly one row
for that effect. This tests the real database/sql/libpq commit error
path, not a mocked commit or a merely unread HTTP response.

The original effect separately exercises verifier SIGKILL, immediate
database shutdown, PostgreSQL WAL redo, exact receipt recovery and replay.
Existing expiry, issuer and certificate revocation, ownership locking,
role replacement and cancellation tests remain intact. No production
relay or client is added. All tests use the existing disposable
PostgreSQL fixture and qualification harness, without changing it.

This demonstrates lost acknowledgement AFTER server-side commit.
It does not cover the opposite outcome (COMMIT never reached server),
all transport faults, physical media loss or strict commit-instant
deadlines. Existing checkpoint authorization and database clock checks
remain unchanged. Production admission and approved CA integration
remain blocked: planning claims and retirement receipts are not live
execution grants. No independent approval is inferred from CodeRabbit
reporting that a review finished without formal review findings.

## Recovery/runtime union

Ordered merge parents #442 ea6f1d53e77db6d86d116bc89761c469457f6339
and #439 6731a6fbe0dad8878cd665ed4aa065be3a88aa2a preserve the
previous recovery, retirement, offline service and benchmark histories.
#443 documents a separately preserved inverse merge and provenance;
#440/#441 remain independent. The original #420 changes-requested review,
admission RED evidence and protected verification-plan rejection remain
intact. No blocked repair or hosted protection was retried or bypassed.
The actual PostgreSQL 18.7 disposable worker and verifier race fixtures
passed on merged source, including observation of the server COMMIT
CommandComplete, independent verification of exact durable bytes and
one-row authenticated replay. The existing PostgreSQL 16 external WAL
harness remains unchanged. Prior PostgreSQL 18.7 historical migration,
native Dinit and benchmark evidence is retained, not newly executed here.
No new execution authority or production provisioning. Independent
security approval, live admission/epoch binding, source authorization,
reviewed migration reconciliation and hosted qualification remain gates.
