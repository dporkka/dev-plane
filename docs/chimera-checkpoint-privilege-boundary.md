# Checkpoint privilege boundary — validation-only, HIGH risk

Exact #417 is retained as direct parent, with exact #416, #415 and their
convergence and previous manifests. No production database, roles, login,
credentials or deployment is changed by this candidate.

## Explicit PostgreSQL provisioning

After migration 037, the reviewed migration owner may explicitly install
packages/db/qualification/checkpoint_roles.sql. This is deliberately not
a portable Goose migration or application-startup action. Role creation is
transactional and fails if any named role already exists. Production
installation requires a separate role/ownership/membership audit, backup,
admission and independent review. Do not use this script as an automatic
recovery or remediation action.

Four NOLOGIN capability roles have no automatic membership:
admission inserts intent records; issuer inserts keys and performs one-way
revocation; custody inserts artifact bytes; the checkpoint writer selects
trust rows and inserts evidence. PostgreSQL row-locking SELECT needs an
UPDATE privilege on at least one column; the worker has only identity-column
UPDATE on the locked registry tables and append-only triggers deny these
writes. Issuer updates can only set a previously unset revocation timestamp,
which is replaced with the database clock. Triggers also deny DELETE and
TRUNCATE on the protected tables, including evidence. No existing lease
table permissions are changed. No roles or memberships are installed by
application code. Superusers and owners able to disable triggers are
outside this boundary.

This is a table-level capability separation, not tenant-level RLS.
The checkpoint writer is a trusted service, not arbitrary untrusted SQL:
its INSERT privilege alone does not prove a signed receipt. The existing
worker transaction must authenticate receipts before insertion. Do not
assign it to a build sandbox. Existing broad role memberships, ownership,
schema privileges and grants must be audited before wiring real service
credentials. The application resolver and admission provisioner are still
unwired. A production admission service must derive canonical intent and
lease binding from existing independent authority; the SQL fixture uses
synthetic values, not an independent authorization.

## Reproduce

In a fresh disposable PostgreSQL cluster, create the database
worker_checkpoint_test, run TestWorkerCheckpointLeasePostgres with the
existing loopback fixture environment variable, then execute both SQL files
with psql -v ON_ERROR_STOP=1 in order. Never use an existing production or
shared cluster: role names are cluster-wide. The test explicitly rejects
other database names. The SQL fixture verifies distinct role attributes,
no automatic membership, expected insert/revoke/lock operations, denied
cross-role operations, trigger denial of worker identity mutations,
one-way revocation and owner-side append-only trigger behavior. It is
not proof of actual application login role wiring.

Existing #417 changes cover guarded migration entrypoints and checkpoint
database-clock/lock deadline checks. The subsequent lease-clock candidate removes caller-clock arguments from
live acquisition, renewal and sweep; strict commit-time fencing is still not guaranteed.
No new clock authority or production execution provider is introduced.

Hosted advisory runs 47567567059 (#415) and 47567669555 (#416) succeeded,
including exact identity reconfirmation. Independent review of #416 failed
before starting (reviewer credential unavailable); no approval is claimed.
No paid commitments, production mutation, protected-branch change or merge.
