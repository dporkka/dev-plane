# Retention-gap baseline evidence pilot

Nuggit #2 fails closed on missing historical WAL. A current snapshot cannot
reconstruct lost events. This pilot stores a proposed direct-ref baseline
with prior cursor, retained floor, proposed snapshot sequence, manifest
SHA256, scope and canonical sorted direct-ref contents. SHA256 binds those
fields and the explicitly skipped interval (prior cursor, sequence].
Decimal strings preserve uint64 values in canonical JSON. Empty snapshots
are representable; duplicate refs, mixed OID widths, invalid refs and
oversized candidates are rejected. A competing candidate for the same
scope, prior cursor and sequence cannot replace the original.

A separate trusted database role can append an approval receipt for the
exact recorded digest with a nonempty reason. In the disposable fixture,
the writer cannot approve or delete evidence; the approver cannot change
the recorded approver identity or rewrite approvals. No cursor writes,
ref changes, invented historical receipts, routes or dispatch authority.

This is **not yet authoritative snapshot acquisition**: the trusted caller
must prove the snapshot corresponds to the manifest, complete credential
visibility, and a consistent direct-ref view. Symbolic HEAD is outside
this direct-ref baseline. This is a trusted multi-repository service
schema, not tenant RLS. Direct SQL writers are trusted; database privileges
alone do not prove provenance or enforce all canonical Go validation.
The fixture approval role is not a human identity or a production
approval policy. Before activation, add authenticated snapshot retrieval,
independent authorized approval, persisted reconciliation/application
transaction, exact old-cursor CAS and stale-approval rejection. Never
reset a production cursor using this pilot.

Qualification: actual disposable PostgreSQL 18.4 and preserved Rust HTTP
fixture, full gateway suite 67 reported passes, zero skips, Go vet passed.
RED SHA256 0e5840d89488c6053f93340920c4931818b0823f8827971a9bb12dd710fa4e9c
GREEN SHA256 91f2d09ddf2e131188fd73c953d67da53004a0c6795dd3f65c438dae73fefe33
No numbered migration, production installation or deployment.
