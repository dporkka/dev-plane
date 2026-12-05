# Checkpoint transaction-end deadline candidate

HIGH risk; validation only. Preserve exact #447 (including the actual
expired-lease COMMIT RED and original fault evidence), exact #439/#436,
and all predecessor ancestry. #444/#448 retain independent runtime and
retirement provenance, but lack independent approval. Do not converge
them into this repair until reviewed. No protected verification-plan
changes, migration application to production, production grants or
execution authorization.

## Proposed linearization point (not independently approved)

For the dedicated registry-backed verifier, the authorization deadline
is the minimum of the locked run lease, immutable client registration
expiry, admitted issuer expiry and authenticated TLS leaf NotAfter.
The existing tenant mapping, ownership, run, client, admission, issuer
and artifact row locks remain held until transaction end. A committed
mutation must have passed a deferred PostgreSQL constraint check against
clock_timestamp() while those locks are held. A replay must pass the
same check even though it inserts no evidence.

This defines a proposed **transaction-end authorization check**, not
a guarantee of WAL flush, replication acknowledgement, visibility or
commit durability before the exact deadline. The time between deferred
trigger execution and durable commit is not bounded by this mechanism.
If policy requires physical durability by the deadline, this candidate
does not satisfy that policy. Independent review of the semantics,
lock order, ownership and provisioning is mandatory before activation.

## Implementation

Apply the explicit checkpoint_commit_deadline.sql provisioning candidate
only after the existing role, service, lease and client registry scripts.
No automatic migration or production provisioning. The SECURITY DEFINER
arm_client function delegates to the existing lock_client function and
locks the exact issuer/admission. It clamps the returned expiry to the
earliest applicable deadline and inserts a private row keyed by the
current transaction ID. The initially deferred constraint trigger checks
that ID and clock_timestamp() and deletes the row before commit; an
expired fence raises SQLSTATE 23514 and rolls back the whole transaction.
There is no durable success marker from this auxiliary table. There
is additional WAL and dead-tuple overhead; vacuum/throughput qualification
remains necessary.

The dedicated registry-backed handler supplies the authenticated leaf
NotAfter, never a client JSON field. Its startup check requires access
to the arm function, not just the old lock. Existing static-pin handler
and legacy internal worker fixture paths are NOT upgraded by this
candidate; do not deploy them as alternatives. No new issuance,
admission, epoch or execution-grant authority is introduced.

The verifier login remains a trusted application credential. PostgreSQL
allows SET CONSTRAINTS IMMEDIATE, and this mechanism is not a defense
against arbitrary SQL from that credential or a privileged owner.
Direct matching-scope evidence INSERT remains a known trust limitation;
no database-native signature authentication is claimed. The trusted
application path never issues SET CONSTRAINTS after arming. Full
credential isolation, owner/trigger integrity, role auditing, earliest
deadline semantics and the still-unbound independent admission digest
remain release gates.

## Qualification

First convert the #447 characterization into a strict rejection
assertion and retain the actual RED log (HTTP 200, one row). Then apply
the proposed SQL and rerun the existing protected recovery harness
locally, unchanged. The actual frontend relay waits for PostgreSQL's
clock to cross each deadline after the application has issued COMMIT,
then forwards that COMMIT. The strict tests require HTTP 409 and no
fresh evidence for lease, registration, issuer and TLS leaf expiry,
and exactly one preexisting record on an expired replay. The private
table must have no durable residue; the restricted verifier cannot read
or delete its rows. The prior unforwarded COMMIT rollback, lost backend
COMMIT response, exact replay, CA-signed mTLS, SIGKILL, WAL recovery,
revocation contention and credential replacement assertions remain.

All database fixtures are disposable and loopback-only; the prior
PostgreSQL 16 image and migrations through 038 are reused. No production
migration or new login. The #436 protected verification-plan resolution
blocker remains in force; do not dispatch a stacked hosted run to waive
it. Independent exact #447 and #444 review requests remain outstanding.
