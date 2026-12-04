# Nuggit PostgreSQL receipt pilot

This is an offline gateway increment stacked on #308. It introduces no HTTP
route, worker dispatch, permission to merge, production migration or runtime
deployment. The embedded SQL is a disposable schema for qualification, not
a numbered Dev Plane migration.

The trusted receiver must configure the forge instance, repository, tenant and
secret out of band. IngestNuggitBatch verifies the signed batch before opening
a database transaction; checks the persisted instance/repository tenant binding;
and inserts immutable observations. The key includes instance, repository,
numeric WAL sequence and ref. An identical replay succeeds without another
insert. A changed payload under the same key rolls back the entire transaction.
A commit error is not an acknowledgement; retry the original signed batch.

The fixture uses a distinct runtime login with SELECT on bindings and SELECT/
INSERT on receipts, no UPDATE or DELETE. The composite foreign key prevents
new receipts under stale bindings and prevents rebinding a repository with
retained receipts. No FOR SHARE privilege escalation is required. This is a
trusted multi-repository ingestion service, NOT database-enforced per-tenant
read isolation: do not expose its credentials or make arbitrary queries
available to tenants. A later production migration must define the actual
authority boundary, RLS/roles, retention, reconciliation and authenticated
configuration lifecycle. No cursor or ordering guarantee is inferred from
receipt rows; WAL gaps and snapshots still need reconciliation. Receipt
persistence is the only effect; dispatch/outbox integration remains separate.

To qualify against a new isolated PostgreSQL instance, create a private
Unix socket in a temporary directory named nuggit-pg.XXXXXXXX/socket,
disable TCP, create database nuggit_ciqual, and run as the fixture owner:

    NUGGIT_PG_TEST_SOCKET=/absolute/path/to/nuggit-pg.XXXXXXXX/socket GOWORK=off go test -p=1 -count=1 -v ./...
    GOWORK=off go vet ./...

The test creates the schema and role in a fresh disposable database; never
point it at a real database. Stop the temporary server on completion.

Evidence from the exact #308 successor:
- original parser 22 focused and 54 gateway passes retained
- initial missing implementation RED SHA256 4d4c451d496c42c2b79eb2e978e5446554cac07852cc2a4cd1ff2d73adca0cc9
- actual non-owner login RED (SQLSTATE 42501) SHA256 32232415095b69e5c3f8ca1ae024b0671cde18a33e4327e8c23fc3f5c46d3a64
- PostgreSQL 18.6 restricted-login GREEN: 61 reported passes, zero skips,
  SHA256 c6b0f33e7cb864c6d975fc6dfd48371aba23b37b87a19be5c5799f6709bfbaf3
- go vet passed; independent review required
