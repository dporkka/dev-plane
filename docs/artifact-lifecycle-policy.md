# Artifact lifecycle: staged eligibility contract

This draft is a pure decision layer, not a garbage collector or deletion authorization. It reuses the existing run-lease semantics: expired leases require recovery review, never automatic reclamation.

## Integration gates
- Resolve ownership from a durable, immutable resource registration keyed by run, repository, worker, and resource identity. Labels and orphan status are hints, not authority. Unregistered or database volumes are preserved.
- Allocate CI volumes with explicit disposable provenance before use; only verified successful qualification with durable evidence permits candidacy. Hold the same atomic allocator/maintenance claim through identity/reference revalidation and final removal; use non-force deletion and durable idempotent outcomes. Failed and ambiguous operations retain recovery evidence.
- Bind per-filesystem reservations to the existing scheduler admission and run lease. Reserve archive scratch space as well as workload space. Unknown measurements or reservations deny admission. Configure independent Cargo, Podman and package cache budgets by worker rather than treating cache budgets as permission to delete.
- Archive completed workspaces only under a claim: verify git state, exact source tree, manifest hashes, logs and patches, archive digest, restore/readback, and durable receipt; preserve original until independent retention authorization. No cross-company deduplication. Cache reuse requires exact toolchain, lockfile, target, profile, flags and trust scope; publish immutable content-addressed objects, reference-count under an allocator claim.
- Test real PostgreSQL concurrency, crash after claim/removal/before receipt, concurrent allocation, expired ownership, recovery-required states, evidence tampering, symlink/path substitution and stale container references. Test actual Podman on disposable fixtures only. Never prune existing database volumes by age alone.

The initial policy helper has no runtime callers and performs no filesystem or database I/O. Full worker suite, integration wiring, resource registry, atomic claim, independent review and deployment authorization remain required.

## Archive receipt verification (staged)
The read-only scripts in scripts/artifact-archive verify the archive digest, the trusted source manifest digest, and the independently restored tree. They never extract an untrusted archive or remove source data. The worker-side receipt gate compares that result with controller-owned run/resource identity, expected digests and entry count, in addition to existing lease-aware eligibility. It is advisory and does not authorize deletion. A durable trusted registry, atomic claim, verified extraction, revalidation and independent retention authorization remain required. No receipt produced by an untrusted workload is authority.
