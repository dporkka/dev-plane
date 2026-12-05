# Proposed ADR: three-layer NuOS / Nulang / Nulang Cloud integration

Status: proposed, validation only. No production activation or merge authority.
Extends, does not supersede, Cloud ADR-005 (one runtime, one control plane)
and ADR-006 (shared platform contracts, not shared product framework).

## Ownership and dependency direction

* NuOS: boot/recovery, kernel-enforced local isolation and resource accounting,
  native process supervision, package installation and host lifecycle. Boot and
  emergency recovery must not require Nulang, Fabric, NuDB or Cloud connectivity.
* Nulang: portable computation semantics, actor scheduling/supervision, effects
  and capabilities, durable transitions, replay, Fabric/NUL0, tenant persistence,
  compiler and language package manager. No hosted placement authority.
* Nulang Cloud: sole authoritative hosted placement, generations, reservations,
  leases, tenant authorization, deployment, workload identity and quotas.
  Existing nlc-placement and host-agent remain the authorities.
* Dev Plane: factory planning, approval, admission and build evidence, existing
  Provider lifecycle, signed receipts, custody and execution fences. Do not
  register an alternative scheduler, source broker, or independent lease store.
* PostgreSQL stays authoritative for Cloud business/control state; artifacts use
  existing object storage. Existing NATS and storage remain until replacements
  satisfy independent security/recovery/conformance gates.

Shared wire formats require ADR-006's two-consumer extraction test. Prefer
existing platform/spec/v1 request context, audit, usage and execution events,
with local adapters. A schema or capability declaration is not a grant.
No shared product framework, implicit privilege, or new network service.

## Local offline worker plan

The existing runtimes.ResourceLimits and RuntimeCapabilities inputs are
projected by PlanNuOSWorker into an advisory Compute/Build plan. CPU millis
maps to a cgroup v2 cpu.max quota (100000 microsecond period), memory and disk
MiB become checked bytes. Explicit positive limits are required. Network and
secret grants, unknown profile/target and unrepresentable limits fail closed.
Linux AMD64/ARM64 glibc/musl target labels are vocabulary, not native
qualification. No provider is registered and no shell or command is accepted.

A future admitted broker must independently verify artifact identity, scope,
lease and runtime authorization, enforce cgroup CPU/memory limits, disk quota
(on owned filesystem/dataset), wall deadline, isolated networking and private
mounts, deny credential injection, verify cleanup and emit existing signed
receipt format. Unsupported kernel controls deny execution, never fall back
to local host execution. Host telemetry is an observation, not inventory
reservation authority. CPU time, RSS, memory-time and disk accounting must
retain explicit units; no double counting or fabricated usage.

The fixed Bubblewrap probe is a disposable native test of mount and network
namespace behavior only. It proves no hostile-code isolation, syscall policy,
egress firewall behavior, CPU/memory quota or wall-time enforcement. Actual
microVM broker implementation remains a separate high-risk review.

## Service manifest and image profiles

Use a versioned typed dependency graph with required/optional readiness,
restart limits, shutdown deadline and resource ownership. Reuse native Dinit
service lifecycle probes; don't replace PID 1 with actors or render arbitrary
host-shell strings. Need real Dinit/systemd adapter escaping and negative
tests (cycle, missing dependency, readiness timeout, stale generation,
restart storm, shutdown ordering). The advisory RenderNuOSDinit renderer
produces restricted process descriptions and has an opt-in native lifecycle
fixture. Fresh direct loading is bounded to 32 services on any dependency
path; no dependency preload or production activation authority is inferred.

Compute: pinned minimal guest runtime, explicit CPU/memory/disk and no network
by default. Build: same baseline plus pinned compiler/cache and offline recipe
phase, segregated build and publication authority. These names designate
prospective profiles, not signed images or provisionable offerings. Require
authenticated inputs, build closure, dependency-level SPDX, verified
reproducibility and independent signer before image publication. No new
production image, package, VM or host policy is installed by this change.

Extend existing buildrecipe: seed compiler provenance, independently built
stage 1/2/3, normalize only documented nondeterminism, compare same-target
outputs, retain raw toolchain and artifact hashes and consider diverse double
compilation. Do not turn same compiler outputs into a trust proof.

## Cloud crate licensing audit

Inspected Cloud #1457 head dead89b1e65b4aa74de1db8559a89d0217b66ce7,
tree 2c5157f8d31412f139f361bb2b5fe9191f873b68. Root LICENSE is All Rights
Reserved; workspace metadata LicenseRef-Proprietary. host-agent,
wasmtime-actor-pool and nlc-observability inherit it. The inspected
bump-allocator, spsc-ring-buffer, seccomp-sandbox, supervisor-fix, host-bridge,
nlc-circuit-breaker, nlc-secrets, unikernel-guest and ephemeral-compiler
manifests do not declare independent licenses. Silence is not permission.

* Candidate for separately authorized extraction: allocator, ring buffer,
  circuit breaker, narrowly generic supervision logic. Verify individual
  copyright and dependencies, and obtain explicit license decision first.
* Interfaces only pending review: host-agent, host-bridge, isolation,
  observability, ephemeral compiler and Wasmtime actor pool.
* Keep secrets coordination and hosted policy proprietary/resource-owned.
  No use of #1462 as live JWT, credential, or workload authority.
* Unikernel guest remains research only; no NuOS dependency or release claim.

No Cloud source copied into Dev Plane, no license change, no redistribution.
Native test source was fetched into a separate private qualification directory
with exact Git blob checks. The upstream image package license inventory
is not an SPDX completeness or redistribution certificate.

## Staged gates and evidence

1. Reuse exact retained Chimera #1457 allocator/ring and hardening evidence;
   compare native glibc tests against the same source blobs. Distinguish
   compiler/ABI smoke, cross-compile and native execution; no native FreeBSD
   or ARM64 claims. Reproducible full compiler and signed images pending.
2. Measure same-host allocator/ring throughput, latency and RSS under controlled
   conditions and correct payload semantics. Contention and cross-process SPSC
   need independently reviewed safe test harnesses. No speedup claim.
3. Implement read-only health monitoring in an unprivileged Nulang process
   after capability and runtime conformance. Existing native supervisor owns
   process lifecycle.
4. Use existing host-agent lifecycle interface for disposable microVM tests,
   including interrupted snapshot, stale lease, recovery and verified cleanup;
   don't change production host or credential broker.
5. Fabric local event pilot must qualify bounded backpressure, ACK, replay,
   retention and existing NATS fallback. NuDB pilot must use managed registry/
   journal, test power/crash and clean-room restore; retain original state store.
   #2908 is not a release approval. No system boot dependency.
6. WASM pilot must enforce Wasmtime host-import allowlist, fuel/deadline, resource
   bounds, negative effects and no network/secret grants. Nulang native/bytecode
   parity is not assumed.
7. Durable update workflow needs interruption after each step, independently
   executable installer/rollback, verified recovery image and signed state.
   No privileged system-service or update mutation in this slice.

## Ancestry custody

Dev Plane #422 bcca03d006b5f9407160bb5cdbd1882cb0896e6a /
b0f485267730a8721c793ab97f07f5ac13eda10b and #423
7b7fa5e8c4b40c8337702fca4505842cb814134f /
dc9cee20b279cc18120298cdc9a470cee93059e2 are siblings on #421
0b86bcb2f740aa49822ef0d21d3404d47b56edef. During final audit #424 e1561793cc3125fa29861e60a3878809c8c1a72d /
bba2f8e4e043dba6d550beaef1d3e88656a88a62 was published with exact ordered
parents #423 then #422. This candidate adopts #424 directly, not a new
security convergence. #424 is HIGH risk, validation only. #425
ba0da35064513c7bdfcf0944eb798b0aa6317e8f /
b20e6e7e148650e53deee4e970f8646038f1c7c3 independently qualifies allocator
dispatch and remains separate; this Cloud-specific fixture is not its
replacement or a matched allocator comparison.
Cloud #1457, #1462 (da7d8ff1cb42133beca53b4623e6379076cb8fa9),
#1463 (53751dd2606f98c2c19a1a05988843188533e9f0) and Nulang
#2907 (6fdb76512c16c540c4e444b5bfc9ede9a68c109a), #2908
(afb7becee8e552271c6c9c22de61de53bb42f150) remain independent. Final audit also found Cloud #1464
c7a72d362c40f8e9b2c882a43f82486613ba7fd7 (independent freshness witness,
not live credential authority), Nulang #2909 9483454412de9ad2b6e2afa7ca9d998b159085a7
and #2910 d427142d8efa24dc1dbddc301a1a2b39f51e04ae (managed recovery,
checked receipts; no runtime cutover), and #2911
7d7bc57738583512735b90d3fee957a10f984047 (web formatting). Preserve independently.
No merge, production changes, paid commitment, licensing or authority changes.
