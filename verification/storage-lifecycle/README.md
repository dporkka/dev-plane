# Scoped artifact registry qualification candidate

This successor preserves #271 and #273. It is a verification-only PostgreSQL contract, not an installed migration or a runtime cleanup executor.

The registry binds a resource to the current worker generation, run ID, organization and repository. Each operation locks the current worker-generation row, then the run row, then checks the canonical task/project/repository/organization hierarchy and locks its rows against changes. Registry resource identities cannot be reused across generations. Soft-deleted entities fail closed. Expired run leases never authorize cleanup. A claim alone is not authority to delete.

## Qualification

- PostgreSQL 18.6, 35 assertion groups passed under the ThinkPad guarded-build admission.
- Predecessor #273 passed 22 assertion groups on actual PostgreSQL 18.6.
- Independent disposable Podman fixture passed reference refusal, non-force removal after the fixture container was removed, and unique identity checks. This does not establish atomic DB/Podman integration.
- Registry SQL SHA256 e9936804cd8943fc08d7198896ec9400495e6aa6f71f7cb7305ca26dada5a2eb.
- RED SHA256 cb8526bf39b4dc075ed50607892d6eb01d5bcb957b7a3860d7667a60e97cf20a; GREEN SHA256 72d332be56b09d47a448cffe959ddcc9ad725528689f188541d67a9706b6b763.
- Fixture includes Up portions of migrations 001–007 and 025, not the full migration chain. Initial SQL formatting failure and transient PostgreSQL initialization failure were retained separately; corrected launcher requires final TCP readiness.
- No production data, credentials, migrations, or existing volumes were modified.

## Remaining gates

1. Trusted authority must provision and authenticate the worker generation; the caller-provided value is not authentication. Introduce a least-privilege dedicated role and enforce immutable identity/ownership and verified evidence at the runtime boundary. A digest by itself is not verification.
2. Integrate existing RunLeaseManager and scheduler allocation with an atomic durable resource claim and host maintenance lock. Fencing must hold across real Podman allocation/deletion, evidence verification, generation rotation and crash recovery. A registry claim must not permit deletion until that invariant is proven.
3. Resolve pending migration lineage, full schema parity/SQLite strategy, transaction deadlocks and concurrent tenant reassignment; only then assign a migration number.
4. Wire existing hostbudget preflight to atomic per-filesystem and per-cache reservations. Implement evidence archive/restore and trust-scoped cache deduplication under those claims.
5. Independent review and full worker suite remain required. Do not deploy, merge or enable collection.
