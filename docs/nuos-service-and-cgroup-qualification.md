# NuOS service and cgroup qualification continuation

HIGH inherited risk; validation only. No production mutation or execution
authority. ADR-005/006 boundaries remain unchanged.

## History

Exact #427 head 6481de106f0b6c14de7842d96ec9601143c6015c /
5ffccd044fdf2792863c378fbf5368084c0bc06b, direct #424 and ordered #423/#422
ancestry. Exact #429 head 0d002a3c63fcb756eb38799c5f64577eca161a30 /
9e8eaca5dff652c283688bfd1d78d7ffbdb773f2 already converges #426 then #425.
Local validation union 745cfe45bffa365b188765c7f53d2a202b14713c /
f4a4c42855cee6ea5b076c19afdd5d6eb985b1b7 has ordered #427 then #429
parents. No security conflict resolutions or branch rewrite. Preserve
concurrent #428/#430/#431 independently; #430 includes the cleanup and
SIGKILL recovery work, #431 is retirement custody. Active separate receipt
convergence workspace observed; do not duplicate its security integration.
Cloud #1457/#1462–1468 and Nulang #2907–2911 remain independent.
Original NUOS-INTEGRATION-SHA256SUMS
50cb56438cd98cad2a653d244dd3e5c4f77569655135ec479696246735ae9646
verified 17/17. Existing benchmark and security evidence retained.

## Service description

Version 1 typed local manifests resolve program IDs through a separately
trusted catalog, with restricted tokens and normalized absolute executable
paths. Required dependencies map to depends-on, optional dependencies to
waits-for. Reject duplicates, unknown dependencies/programs, cycles, unsafe
tokens, reserved boot name, and shutdown bounds. Deterministic topological
order and description bytes, restart disabled. This renderer never executes,
writes service files, registers a provider or issues authorization. The
catalog must be independently admitted and artifact-bound before use;
no shell provided by manifest. Process-started readiness only; no health
readiness or automatic restart, no general systemd adapter or activation.

Actual Dinit 0.23.0-r0 disposable rootless Chimera pinned image
sha256:ef2b5165b3a43474a212caf7d3d9d1505bf9f7bc835d776d5ad687e3d12e3902:
generated descriptions started both required and optional dependencies,
started worker, stopped it, rejected nonexistent service and shut down on
private control socket. No host system service changed. dinitcheck was not
present in the package; actual supervisor was used instead.

## Cgroup observations and native limit probe

New parser returns CPU cumulative microseconds and throttled periods,
memory current and peak bytes, tasks (pids.current). Reject missing,
duplicate, malformed, overflow and inconsistent gauges. These are raw
non-atomic observations, not metering deltas or evidence of scope. A
trusted collector must bind identity, monotonic sample time, generation,
and lifecycle before any receipt or cost calculation. No telemetry source
or canonical usage ledger change.

Actual disposable systemd user transient service on secondary Fedora:
cpu.max 25000 100000, memory.max 67108864 and pids.max 16 verified, actual
CPU throttling observed (15 periods), usage increased, memory gauge and
peak nonzero. RuntimeMaxSec=1s terminated separate sleep process with
timeout; no persistent unit. Separate Bubblewrap volatile tmpfs 1 MiB
rejected 2 MiB write, exact 1 MiB file observed. Previous mount and netns
probe retained. No claim of persistent storage quota, actual OOM or fork
exhaustion, hostile-code safety or one unified admitted workload.

## Remaining authority / execution gates

Existing Dev Plane NulangCloudProvider CreateWorkspace forwards workspace
ID, whole vCPU count and memory MB only; CPU millis round up (cap 8 vCPU),
disk is fixed at 10240 MiB, network/secret grants denied. It cannot convey
the exact local CPU quota, profile or wall deadline and does not return
authenticated enforcement evidence. Do not silently forward NuOS plans or
enable fallback to host execution. Extend existing host-agent and placement
contracts under review to bind approved profile/artifact, scope and lease,
report actual enforcement, and deny unsupported requirements before mutation.
No separate provider registration or local authority.

Cloud #1466 witness is not workload authorization; #1467 correlation is
not trace authority; #1468 explicitly rejects invalid usage evidence. Keep
identity/secret/telemetry integration behind their canonical owners. No
live credentials, production host, paid provider or new billing authority.
#430 recovery evidence is verifier process, not microVM snapshot recovery.

No native ARM64 host, full compiler reproducibility or signed image
qualification established. Existing #429 repairs PGO profile export and
qualifies 21 actual Chimera LLVM samples; #425 native allocator and #427
Cloud-specific benchmark evidence remain distinct, not comparative
cross-process SPSC qualification. Need controlled dedicated host, reviewed
payload and memory ownership harness, reproducible signed builds, source
closure and isolated test image before further promotion.

## Final successor adoption and tests

Final audit discovered #433/#434/#435; exact #435
0f5a57a4eb8d94f5476b094887a75c057e5ac1fa /
213a615b40ee348b4eeaf69ba2c631ad87dbaf63, direct #434
c5a46f1a480b5797540cd14c2a70a85b0eae024b /
b178afbbcba724ad90c1f2f12ef556cc394e2d4e, is the final parent.
It preserves exact #427/#425/#426/#429/#430 and predecessor ancestry.
Local earlier union is retained independently; no duplicate security
convergence published. #436 and retirement histories remain separate.
No overlapping paths between our staged files and the successor delta.

Full make test passed on initial union, and again on exact #435-based
staged source (exit 0, including Go, CLI, SDK typecheck and 4/4 SDK tests).
Fresh uncached complete runtimes tests and focused race, vet, Dinit
native and kernel fixtures passed; native fixtures used unchanged source
on the earlier union. Independent Codex patch-only review of #427 and
our staged source: no concrete correctness/security defects identified,
validation-only draft disposition; no independent inherited security
approval. Two earlier bounded review attempts timed out. Final
documentation-only updates after tests. No hosted approval claimed.

Evidence: /home/andressa/nuos-integration.qwsvhOjD/continuation.B7X6mAgw/evidence
SERVICE-CGROUP-SHA256SUMS (22 entries): 10e86b91efb414b1b6a9a30fc2f1e3dc7dff42728c1497ed15e3d24ef17948dc.

### Advisory resource-bounded composition

`PlanNuOSSystem` combines the existing offline worker plan and typed Dinit
manifest under a versioned profile with an explicit maximum service count.
The worker's CPU, memory, disk and deadline limits apply to the whole worker,
not individually to every service. Both the existing worker planner and
service renderer must succeed; invalid profiles return no partial plan.
This remains a data-only advisory projection: it does not establish catalog
trust, parse an external policy, enforce cgroups, install services, or authorize
execution. The trusted controller retains those responsibilities.

### Advisory generation transition contract

PlanNuOSGenerationTransition projects a caller-supplied snapshot into a proposed
next state: stage an immutable SHA-256 manifest identity, observe provisional
boot, confirm only the exact pending identity after a health observation, or
discard the pending generation and retain the confirmed recovery identity.
Each transition increments the expected revision; stale revisions, malformed
identities, duplicate observations, conflicting candidates and unconfirmed
health are rejected without partial state. The result never authorizes execution.

This is not an installer, durable state store, authenticated health receipt,
anti-downgrade mechanism, boot selector, or transactional filesystem update.
The existing trusted installer/controller must independently verify artifacts,
health, recovery compatibility and freshness, and atomically compare and
persist state before any boot change. Native interruption and power-loss
qualification of that installer remains outstanding.

### Disposable installer contract fixture (Linux test code only)

The installer fixture invokes the existing generation planner under an
exclusive file lock, with a signed synthetic receipt bound to a random
fixture identity, candidate, action, revision and version. The fixture
uses a strictly increasing confirmed-version policy; it verifies the
pending version and never accepts the planner's output as execution authority.
The receipt signature is checked against an ephemeral test public key, not a
production signer. State is written to a private temporary file, synced,
atomically renamed and followed by directory sync.

Tests cover tampering, forged signatures, cross-fixture replay, stale revisions,
downgrade rejection, simultaneous stage requests and actual child-process
termination before and after rename. Recovery reads the old or new complete
state and exercises rollback or replay rejection respectively. This proves
process interruption behavior on the tested filesystem, not power-loss
durability, signed image verification, trusted health measurement, privileged
boot selection or production installer authority. The fixture is compiled
only into Linux test binaries. No persistent host state outside private
test directories is changed.
