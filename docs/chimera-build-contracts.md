# Chimera-inspired build contracts

Status: advisory contract candidate, not a scheduler or enabled provider.
This branch preserves the independent FreeBSD preflight and guarded factory
convergence histories. No upstream code has been copied.

## Audit

Cports offers package templates, dependency ordering, reusable build styles,
phase commands and local completion stamps; Cbuild uses a minimal build root
and Bubblewrap. References:
- https://github.com/chimera-linux/cports/blob/master/Packaging.md
- https://github.com/chimera-linux/cports/blob/master/Usage.md
- https://chimera-linux.org/about/
- https://chimera-linux.org/news/2026/10/the-case-for-cbuild.html

Dev Plane already has application-factory v1 deterministic capability plans,
immutable RunManifest digests, execution.Manifest exact grant delegation,
execution.Activation fencing, EffectIntent and receipt reconciliation,
runtime.Provider and the guarded NuLang/AgentVault paths. Preserve these;
do not add another scheduler, source authorization layer, or publisher.
Build dependency ordering is different from application capability ordering.

## Implemented foundation

The execution/buildrecipe package is the shared contract intended for the
Application Factory and execution planner. Version 1 accepts bounded strict
JSON with exact keys, pinned source, toolchain, dependency closure and policy
SHA256 identifiers, fixed target/style, and up to 256 named graph nodes.
All fields are required; packages with no prerequisites use an empty array.
Unknown fields, duplicate keys/nodes/edges, nulls, missing dependencies and
cycles fail closed. Lexicographically ordered ready nodes give stable plans.
The example has synthetic digest values and is never a verified source pin.

    cd packages/execution
    go run ./cmd/build-recipe < ../../docs/examples/build-recipe.json

The command emits a plan, not authority. The Go/Rust profiles are proposed
offline build invocations, requiring a sanitized environment, verified vendor
or registry cache, pinned tools and actual network isolation. A Go profile
uses vendor mode; Cargo requires a lock and pre-populated cache. No shell
hook, secret, arbitrary path, executable template, or publication operation
is accepted. Integrate the shared package into the existing CLI after review;
do not treat an independent diagnostic command as finished CLI integration.

PhaseAuthority delegates exact grants from an already admitted execution
manifest, using a closed phase operation allowlist. Only fetch permits a
network grant, and publication is outside this contract. This is a value
contract, not kernel enforcement, and does not establish source authority.

Checkpoint identity binds the recipe, phase, package, input and output
digests. Atomic no-overwrite publication uses a synced temporary file, hard
link, and directory sync in a private trusted local directory. Reads validate
canonical content and digest; concurrent identical writes are idempotent.
A checkpoint is only metadata, not proof of artifact existence, successful
execution, freshness, independent verification or authenticated provenance.
The production adapter must bind authenticated receipt, current fenced epoch,
artifact custody and verified dependency outputs; it must reject stale writers,
reverify output bytes and authorize retries via the existing execution system.
Do not use the prototype store in untrusted or shared writable directories.
Crash orphan cleanup and filesystem-specific fault injection remain required.

## Qualification matrix

- linux-amd64-glibc: native baseline; bwrap probe is experimental.
- linux-arm64-glibc, linux-amd64-musl, linux-arm64-musl: target vocabulary
  only; require actual runtime qualification and pinned sysroot/ABI evidence.
- freebsd-amd64: cross-compilation only; require real guest and #399 live
  preflight/jail tests. No execution provider is registered by this branch.
- Chimera: only in a dedicated verified-image VM; no production worker.

## Downstream work requiring separate review

* Nuggit: use existing artifact identity, signed canonical index and delegated
  publication authority; verify exact package bytes/size, expiration,
  rollback protection, key rotation/revocation, independent signature and
  repository consistency before ingestion. Never use a checkpoint as a
  signature or let build credentials publish. Coordinate with active storage
  convergence #15 and preserve #14.
* NuLang: seed compiler immutable provenance, stage-1 build, independent
  stage-2 rebuild, stage-3 fixed-point comparison, record target, toolchain,
  normalized outputs, source closure and actual native evidence. A matching
  compiler is not evidence against a compromised seed; consider diverse
  double compilation. Coordinate with compiler maintainers.
* NuOS: Chimerautils upstream LICENSE describes mostly BSD-2-Clause code,
  including custom glue; inspect individual imported files and dependency
  closure (libxo etc.). Dinit is Apache-2.0; libdinitctl is BSD-2-Clause.
  Pin source revisions and generate dependency-level SPDX including build,
  static/dynamic link and redistribution obligations before adoption.
  No upstream code or binaries adopted. References:
  https://github.com/chimera-linux/chimerautils/blob/master/LICENSE
  https://github.com/davmac314/dinit
  https://github.com/chimera-linux/libdinitctl
* Service manifests: versioned typed dependency graph with required/optional
  readiness, restart bounds, shutdown and resource ownership. Render with
  target-specific systemd/Dinit/rc.d adapters only after escaping and real
  supervisor tests; never accept arbitrary host shell.
* APKv3: use pinned upstream apk-tools, package metadata and index/signature
  checks in a disposable worker, not custom crypto or an ad-hoc package
  encoder. No publication until key policy and actual install verification.
* Benchmark: compare matched source and pinned toolchain with separate cold
  and warm caches, identical CPU/memory/storage limits, repeated trials,
  wall time, peak RSS, cache/storage growth, failures and cleanup. No
  performance superiority claim from one synthetic smoke build.
