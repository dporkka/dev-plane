# Build-worker inventory and maintenance integration (staged)

This adapter is stacked on the durable dispatch fence; it is **not** a deployed
admission controller. Reuse NuLang Cloud placement PRs #1419 (build-only worker
eligibility) and #1420 (exact inventory subject validation). Do not treat the
broker route as authentication: enrolled node principals must be restricted to
their own subject by broker ACLs.

## Capacity extension

The existing schema-v1 NodeInventoryReport carries aggregate disk GB. For a
dual-volume build worker, the authenticated publisher adds:

```json
{"dev_plane_storage":{"generation":7,"primary":{"filesystem_uuid":"enrolled-root","available_mib":26000},"fast":{"filesystem_uuid":"enrolled-fast","available_mib":40000}}}
```

The generation comes from the Dev Plane controller, not a host-generated
counter. The two filesystem UUIDs are controller-owned enrollment fields.
`worker_capacity.py` only samples exact mounted filesystem identities and
usable space; it does not sign, publish, claim worker readiness, assert workload
inventory completeness, or authorize maintenance. Execute it with the enrolled
UUIDs and exact mount paths. Missing/replaced/mismatched mounts fail closed.

## Required controller wiring (not activated)

1. Authenticate node identity and bind the exact NATS subject to the enrolled
   worker. Validate the build-only inventory and per-volume extension against
   the stored worker generation, enrolled volume identities, and durable
   monotonic report cursor. Commit cursor acceptance atomically with the
   lifecycle/dispatch transaction; the pure adapter only checks a supplied
   cursor and does not store one.
2. Build workload evidence independently of host health; count reservations,
   dispatched work, running commands and unmanaged processes. Never manufacture
   an empty inventory or a maintenance completion receipt from `healthy=true`.
3. Make the controller reserve both storage budgets before selecting the host.
   Redeem the reservation exactly once through an authenticated controller
   dispatch endpoint under the existing local exclusive maintenance lease.
   Bind redemption to the enrolled worker, reservation ID, generation, command
   ownership and expiry. Direct host wrappers must not get database credentials.
   A failure/timeout to redeem denies execution. A committed dispatch with
   uncertain process launch or completion stays outstanding until reconciled.
4. Do not replace Gertrude's current wrappers or weaken the existing
   20 GiB primary / 35 GiB secondary floors. Preserve the 45 GiB secondary
   recovery admission requirement where it applies. A 60 GiB per-volume
   operating target is not permission to bypass these fences.
5. Retention eviction must acquire the existing maintenance lease, reject active
   and untracked workloads, respect the approved cache allowlist and retention
   age, and preserve source, qualification receipts, shared Rust targets,
   tagged images, container/Buildah references and persistent volumes. Native
   image pruning cannot remove images referenced by Buildah. Never force image
   or volume deletion to meet a capacity target.

No live service, broker ACL, worker enrollment or wrapper is changed by this
draft. Independent security review, transactional cursor/identity binding,
authenticated dispatch redemption, actual worker reconciliation and staged
rollout are still required.
