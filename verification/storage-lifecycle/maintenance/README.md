# Worker lifecycle maintenance fence qualification

Stacked on #277. Verification-only SQL; not a migration, deployed controller, or production cleanup executor.

The fixture uses #269's proposed migration 026 exactly as its Up SQL, copied from eb9eb92556e78fa9ae7657d60351f7418a4e01e5. Run and tenant schema comes from #277's fixture. Worker lifecycle row is the shared serialization point. Registration binds an active run lease to a dispatched reservation in ready mode. The fixture assumes reservation_id equals run UUID; production callers must establish an explicit durable correlation instead of assuming that convention. A resource's immutable origin generation is distinct from the current maintenance generation. No worker transition or generation rotation is permitted while maintenance claims are pending or uncertain.

The NOLOGIN fixture controller has execute permission only on the proposed adapter functions; direct registry and worker state writes were denied. Functions run as the disposable database owner. Production requires dedicated non-superuser function ownership, authenticated per-worker authority, schema lockdown, tenant/worker authorization, and independent review. Receipt hashes identify evidence; they do not prove physical deletion or qualification by themselves.

## Qualification

Actual PostgreSQL 18.6 and disposable Podman fixture under the existing guarded build admission. 23 PASS assertion groups cover role permissions, dispatch and generation fences, concurrent claim exclusion, pending claim persistence across disconnected clients, lifecycle rotation denial, actual non-force removal and reference refusal, receipt replay and uncertain outcome. The RED harness failed before installation on missing role/function; it is not a regression against a previously functioning adapter. No existing volume, live database, production migration or worker lifecycle was modified. Fixture-only teardown after the uncertainty assertion is not a registry-authorized retry.

SQL SHA256: 2f95171a99600dba0a4b11192e40a7bc1abdb725b45e95eb9ab3a1b88dc5e648
Test SHA256: 8b5f95dda5093790bbe2b13ae87850b2825d48489070238e6b040cfa929d018d
026 Up SQL SHA256: 2d5931bfd8d0a5ac3a8a1d0d4cfa08cde241886c2420a8ef2718a516037433a0
RED: 8d828a148e64404dafa2907bdbb421363d8981e624263c874f5809fd4447e4af
GREEN: 8c268f5e1611d2103df23289510c53a4f2aadc220a09e2a256e976ed44c26844

## Remaining stop-ship gates

- Wire controller-owned run/reservation identity and physical volume identity, trusted receipt validation and resource kind into the existing scheduler, RunLeaseManager, and #269 worker lifecycle methods. Remove competing generation authority and ensure original #277 functions cannot bypass the maintenance path. Production role grants must be scoped to worker and organization, not broad controller execution.
- Hold canonical host maintenance/allocator exclusion through physical identity verification and deletion; test real concurrent allocation versus deletion and crash before/after physical side effects. This fixture tests simultaneous DB claims and sequential Podman operations, not an atomic cross-system transaction.
- Uncertain and pending states require an explicit independently reviewed reconciliation protocol; never automatically retry deletion. Current claim guard intentionally blocks worker recovery until reconciliation.
- Full PostgreSQL/SQLite migration lineage and schema parity remain outstanding; no migration number assigned.
- Integrate #272 host budget and #276 archive receipt gate rather than duplicate them. Cache budgets and trust-scoped deduplication remain outstanding.
- Independent approval and all required checks remain mandatory.
