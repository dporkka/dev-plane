# Scoped NuOS integration qualification (2026-12-05)

Validation only, independent review required. No live provider or merge approval.
Secondary Fedora (amd64), rootless isolation; retained evidence directory:
`/home/andressa/nuos-integration.qwsvhOjD/evidence`.
Original contention qualification manifest was independently rehashed:
0241f1699fed8efa9676ccf1bece39f36d0639203d3dc54bc7537bf8bf0636fd.
All entries passed sha256sum -c. Original workspace unchanged.
ThinkPad metadata 95.58% and Gertrude near storage floors: no new builds there.

## Executable evidence

- Focused RED (missing PlanNuOSWorker / NuOSWorkerPlan), GREEN, vet and race;
  complete runtimes go test ./... passed. Initial offline module test was
  blocked by uncached pinned dependencies; subsequent module test downloaded
  pinned modules through Go proxy/checksum verification.
- Focused tests cross-compiled to statically linked Linux AMD64 and ARM64
  ELF test binaries. Only AMD64 executed. Not a musl ABI or ARM64 native proof.
- Real Bubblewrap 0.12.0 namespace probe: initial root-write negative failed;
  after explicit --remount-ro /, read-only root and input, private mount
  visibility, writable workspace and separate network namespace passed.
  No credentials, host mounts or general execution provider. CPU/memory/disk
  controllers and deadline enforcement remain unqualified.
- Cloud #1457 exact Git blobs retrieved into a separate private source
  directory, each git hash-object verified. Native glibc rustc 1.99.1
  standalone tests: allocator 97/97 and ring buffer 114/114 passed.
  Retain independent #1457 Chimera musl 97/97 + 114/114 and LLVM hardening
  evidence; not a new full workspace result.
- Dinit 0.23.0-r0 installed only into a disposable rootless container on
  Chimera digest sha256:ef2b5165b3a43474a212caf7d3d9d1505bf9f7bc835d776d5ad687e3d12e3902.
  Existing private Dinit lifecycle fixture passed start, is-started, stop,
  missing-service denial and shutdown. No host service changed. Not a
  general manifest renderer or new signed image.

## Native performance smoke (not comparative qualification)

Rust optimized standalone exact Cloud source and original fixture
scripts/tests/nuos-cloud-native-bench.rs, separate timed processes.
Alloc: seven batches of 262144 64-byte reservations with reset between
batches, one or two threads on the same 32 MiB aligned arena, count check.
Ring: 64 batches of 16384 single-thread push/pop pairs with recipient ID
check, 1024-entry ring. No actual payload transfer, cross-process SPSC or
durability claim. RSS is process peak, not arena resident bytes. Latencies
are percentiles of batch-average operation time, not individual operation
percentiles. Concurrent test builds were running, so no speedup conclusion.

| Case | ops/pairs | ops/s | batch avg p50 ns | batch avg p95 ns | peak RSS KiB |
|---|---:|---:|---:|---:|---:|
| Arena, 1 thread | 1835008 | 9421395 | 73.03 | 298.29 | 20836 |
| Arena, 2 threads shared | 1835008 | 10192926 | 79.70 | 178.46 | 20776 |
| Ring, same-thread pair | 1048576 | 25628023 | 18.80 | 169.75 | 2284 |

Repeat under controlled CPU affinity, idle host and matched baseline; qualify
cross-process SPSC with safe ownership and actual payload. No license change,
no Cloud source or binaries committed. No benchmark-based adoption decision.

The full repository make test on #423 plus the scoped changes passed the
Go package loop (including runtimes, securityscan and verifier); the bounded
240-second run terminated while compiling apps/api. No full suite claim.
After adopting exact #424, complete runtime tests, vet, focused race and
the native sandbox probe passed again. Full make test then passed on the
#424-based staged source (Go packages and apps, CLI, SDK typecheck, SDK
4/4 tests; exit 0). Only documentation was updated afterward. Hosted and
independent review gates remain pending.

NUOS-INTEGRATION-SHA256SUMS (17 files): 50cb56438cd98cad2a653d244dd3e5c4f77569655135ec479696246735ae9646. Existing
security branches and independent review requirements remain unchanged.
