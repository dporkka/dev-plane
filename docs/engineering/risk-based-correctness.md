# Risk-based correctness and qualification standard

Status: proposed, documentation only. Extends the existing [portfolio integration loop](pr-integration-loop.md) and informs the repository-policy work in [Dev Plane #134](https://github.com/dporkka/dev-plane/pull/134). This is not a new verifier, scheduler, ledger, merge authorization, or production release gate. Apply existing stricter project contracts. Inspired by [TigerBeetle](https://github.com/tigerbeetle/tigerbeetle) and its TigerStyle and deterministic simulation approach; independently written, no upstream source copied.

## Authority and scope

- Identify the owning issue, exact base/head and concurrent owner before edits. Extend existing implementations; do not fork authority or overwrite active work.
- Preserve ADR-005 placement authority, canonical WASM and actor semantics, Dev Plane scheduling and repository authority, PostgreSQL control-plane authority, tenant isolation, and durable transaction ownership.
- Before worker builds, tests or benchmarks, verify both resource guards and an authenticated exclusive renewable reservation for the actual workload. Recheck at admission and during execution; honor expiry/fencing and stop on loss of authority. A local capacity check, synthetic lease or historical receipt is insufficient.
- Do not install tools, make paid calls, perform real charges, or deploy without authorization. Use synthetic fixtures and disposable state. Never include credentials or confidential external data in evidence.
- Provider-specific CI and review tooling is not itself proof. Use qualified equivalent evidence under the applicable project policy; do not bypass actual application correctness or production safeguards.

## Risk classification

| Class | Examples | Required evidence |
| --- | --- | --- |
| Low | Documentation, non-behavioral copy | Exact diff, links and scope checked; no behavior change |
| Medium | Ordinary application behavior and UI | Focused RED/GREEN regression, relevant integration tests, applicable repository checks |
| High | Money, tenant isolation, storage, durable actors, reservation, metering, migrations, authority or release controls | Explicit invariant and failure model, real disposable integration tests where relevant, focused RED/GREEN and affected suites, independent exact-head review, applicable release gates |
| Performance-sensitive | Runtime/ECS hot paths, batch execution, group commit | Relevant correctness class plus paired benchmark and resource bounds; no semantic weakening for speed |

Use the highest applicable class. A high-risk change cannot reclassify itself to waive its own gate. Unknown or incomplete evidence is not a pass.

## Transaction identity and outcomes

Use existing canonical authority. Scope operation identity to authenticated tenant and resource domain; bind it to a canonical request fingerprint and version. Same identity/same request returns the recorded outcome; same identity/different request rejects. Distinguish accepted, committed, rejected and uncertain outcomes; never infer non-commit from a lost acknowledgment or missing ephemeral job. Define terminal states, retention and reconciliation. Commit economic effects and authoritative receipts atomically or use the existing durable outbox with explicit uncertain custody. Compensation is an idempotent new effect, not a historical rewrite.

Money uses exact minor units with currency; tokens, CPU time, bytes and credits have explicit distinct units. Check conservation within each unit and tenant. Use one economic occurrence identity across provider event retries. Inventory retains interval and quantity semantics rather than treating heterogeneous faces as fungible balances.

## Deterministic simulation and protocol-aware invariants

Use production state transitions under injectable virtual clock, deterministic scheduler/PRNG and synthetic I/O boundaries where available. Keep the reference model simple and independent of production transition logic. Reuse existing replay and journal contracts. No alternate runtime or allocator.

Each scenario records fixture schema, initial state digest, seed, exact source revision, ordered external events, logical event index, canonical digest at committed barriers, and first failing invariant. Replay verifies the same first divergence; minimizing a failing trace must preserve the failure. Test safety on every transition and bounded liveness only under explicit recovery/fairness assumptions. A seed alone does not prove cross-version replay.

| Domain | Required invariant examples | Synthetic scenarios |
| --- | --- | --- |
| Reservation | Reserved + committed capacity within bound; unique current ownership; monotonic fence | Last-slot race, lost ACK, stale renewal/completion, restart, uncertain release |
| Durable storage | Acknowledged operations recover; checkpoint matches WAL history; no silent corruption | Interrupted append/sync, torn record, stale checkpoint, short write, bounded disk-full |
| Financial/credit | One economic effect, exact conservation, tenant isolation | Duplicate events, concurrent last credit, lost ACK, rollback, cancellation/reversal, fallback |
| Actor/ECS | Stable ordering; bounded mailbox/entity/snapshot state; no cross-world aliasing | Stale identity, capacity exhaustion, interrupted barrier, missed snapshot revision |

Use independent reference checks and production constraints as complementary evidence. Do not claim fixture success proves live worker admission, distributed consensus, or production durability.

## Bounded execution

Specify memory, queue, batch, retry, execution and storage budgets with units, ownership and exhaustion behavior. Admission must reject without partial mutation, or preserve an explicit recoverable pending outcome. Use checked arithmetic and bounded retention. Establish progress/backpressure policy; do not silently drop critical work. Optimize hot paths only after measured allocation/copy profiles. No universal ban on heap allocation in application code.

For group commit, define bounded batch size and maximum flush delay; acknowledge each operation only after the durable sync that covers it. Preserve per-operation outcomes and ordering; exercise interruption before and after durable flush. Benchmark throughput and tail latency together.

## Benchmark protocol: TigerBeetle, PostgreSQL, NuDB

Run only on admitted resources with already authorized/installed components. Record versions, source/tree revisions, configuration, hardware, storage/fsync settings, dataset size, concurrency, workload seed and initial state. Use synthetic accounts and transactions; verify correctness before measurement. Publish raw results and reproducible commands, not a single throughput claim.

- Common subset: fixed-width integer transfers, sufficient-funds constraint, unique operation identity, stable retry result, balanced final state. Same initial balances, operation schedule, contention distribution, rejection mix and batching policy. Verify final state against the reference model.
- Distinguish accepted requests, rejected requests, duplicates and durable committed transfers. Measure p50/p95/p99 end-to-end acknowledgment latency, throughput, CPU, peak resident memory, allocated bytes where measurable, disk bytes and restart recovery.
- Report warmup, sample duration, number of repetitions and dispersion; preserve all runs and separate deterministic operation counts from noisy timing thresholds.
- Compare single-node durable acknowledgment only if all candidates support equivalent documented semantics. Compare replicated quorum durability separately with equivalent failure assumptions. Do not compare an in-memory NuDB prototype, relaxed PostgreSQL commit, or single-node result against a replicated durable service as though equivalent. Unsupported workloads are N/A.
- Separately measure group commit batch-size/flush-delay tradeoffs and recovery after an acknowledged synthetic workload. Never claim a benchmark establishes production readiness.

## Qualification receipt

Record owning issue/PR, exact base/head/tree and source hashes, risk class, affected authorities, test commands and exit codes, RED and GREEN evidence, seed/scenario versions, first failing transition, toolchain and environment, resource-admission receipt and lease/fence reference (redacted), artifact digests, relevant suite results, independent reviewer evidence for high risk, unresolved limitations and disposition. Revalidate if head/base changes. Historical receipts retain historical scope.

## Existing work to extend

- NuLang [#2948](https://github.com/nulang-org/nulang/issues/2948), RFC 0017 replay, canonical runtime; NuDB [#2298](https://github.com/nulang-org/nulang/issues/2298), #1444/#1439/#1142 and compaction lineage.
- Dev Plane [#338](https://github.com/dporkka/dev-plane/issues/338) and #162; Cloud [#1500](https://github.com/dporkka/nulang-cloud/issues/1500) controller admission.
- Cloud [#1426](https://github.com/dporkka/nulang-cloud/issues/1426), #1395/#1425/#1431/#725/#1428, existing metering and receipts.
- Adacavo [#4872](https://github.com/dporkka/adacavo/issues/4872), [#6042](https://github.com/dporkka/adacavo/pull/6042), #1529/#2355.
- Websyt.dev [#267](https://github.com/dporkka/websyt.dev/issues/267), #327/#263/#312/#820, existing admission outbox.

Integrate this proposal through the existing policy lineage only after ownership and current-base reconciliation. No application implementation, test execution or release is asserted by this document.
