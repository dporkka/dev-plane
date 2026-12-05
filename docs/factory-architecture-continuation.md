# Factory architecture continuation: scoped evidence, not activation

Reviewed Dev Plane #400 (fcc8e79471b5b619b6d7e1001f5167b3d08a9a67), retaining #398 and #399 as ancestors; Cloud #1457 (dead89b1e65b4aa74de1db8559a89d0217b66ce7) remains independent. ADR-005 and ADR-006 define product authority. No production provider is enabled.

## Authority audit and proposed ratchet

| Concern | Existing owner / path | Required next qualification |
|---|---|---|
| Build commands | execution/buildrecipe | One recipe decoder and plan used by CLI, CI and remote adapters; bind actual runner provenance |
| Application composition | application-factory | Bind plan and existing provider pins to recipe/dependency closure; never create a second registry |
| Effects and epochs | packages/execution, worker run leases | Atomically persist the exact intent and current epoch; reconcile ambiguous external results before retry |
| Task admission | packages/scheduler and worker admission | Bound outstanding work; locality is only an eligible-worker tie-breaker |
| Upgrades | application-factory verified-lifecycle | Installed-state and rollback/migration evidence, no automatic removals |
| Runtime | packages/runtimes, Cloud and native backends | Private service lifecycle, limits, native isolation evidence |
| Provenance and policy | packages/verifier, securityscan, existing authorization | Exact artifact, signer, epoch, license and review binding |

Reject new parallel scheduling, authorization, registry or publication authorities in review. This is an audit baseline, not an automated complexity gate. Inventory each repository's build entrypoints before enforcing a ratchet; a count of files is not proof of semantic duplication.

## Checkpoint evidence

NewCheckpointIntent derives an existing execution.EffectIntent from the recipe, package, phase and input digest. The requested grant still needs PhaseAuthority and independent admission. VerifyCheckpointEvidence checks the supplied current activation, exact intent, output bytes and receipt output binding. It does not authenticate provider/reference, verify dependency bytes, persist receipts or atomically fence writers; callers must do so in their existing authorized transaction. A successful return is not permission to reuse or publish an artifact. Stable operation IDs survive epoch changes but stale intents are rejected. Uncertain external effects must be reconciled, not blindly retried.

## Native service-manager probe

The disposable Chimera probe runs Dinit as a user manager with a fresh private socket and service directory. It checks start, status, stop, unknown-service rejection and shutdown. It is not a production adapter or a VM boot test. Run only inside a disposable container with networking disabled, no host sockets, no extra capabilities and no production mounts. Dinit version 0.23.0-r0 was installed in the prior Cloud #1457 toolchain image; that inventory declares Apache-2.0 for Dinit, BSD-2-Clause for chimerautils, and unresolved custom declarations. No Dinit or upstream code is vendored; the Go changes add only standard-library imports and the existing local execution module. Full dependency license verification is still required for distributing any image.

## Remaining boundaries

Native FreeBSD and Linux ARM64 execution, production CLI integration, durable receipt persistence, supervised restart/backpressure, stateless bootstrap, independent review and actual allocator benchmarks remain separate gates. Cross-builds are not runtime qualification. Do not claim cbuild or APK publication support before signed package and installation tests.

## Advisory environment lock

`application-factory lock-environment <recipe-file> <raw-file-sha256>` accepts the existing v1 application manifest on stdin. It verifies the exact recipe file digest, decodes the existing shared recipe contract, checks name/backend match, and uses the existing renderPlan path to bind the plan, scaffold file-list digest and provider pins. It rejects unsupported providers before returning output. The recipe source, toolchain, dependency and policy digests are assertions from the pinned recipe, not verified contents. This does not change v1 manifests or generation receipts, install dependencies, fetch source, or grant authority. It is an incremental interface for a future common build runner; Woodpecker, Dagger and remote execution are not yet wired to it.

The execution module unit tests, race tests and vet passed on Fedora; FreeBSD amd64 and Linux ARM64 cross-builds passed. The isolated Dinit probe passed using the existing Cloud #1457 qualification image. No native FreeBSD or ARM64 run is claimed.
