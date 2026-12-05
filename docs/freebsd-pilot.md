# FreeBSD native execution pilot

Status: **preflight only; not an enabled execution provider**.

Use the existing workspace runtime Provider contract, remote runner transport,
scheduler, and scoped receipt path. Do not introduce a second scheduler or alias
the existing local/remote backend as a jail. The initial worker is a dedicated
FreeBSD VM on an admitted Linux hypervisor, not a migration of Linux CI.

## Host profile

- Supported FreeBSD RELEASE, current security updates, amd64, ZFS root,
  4 vCPU / 8 GiB RAM / 100 GiB thin-provisioned guest disk.
- Private management networking only. No inbound public runner endpoint.
- Dedicated pool hierarchy: pool/factory/templates (verified release snapshots),
  pool/factory/workspaces (quota-limited clones), evidence and quarantine
  datasets separated from executable workspaces.
- Enable kern.racct.enable=1 in /boot/loader.conf and verify after reboot.
- Preserve synchronous writes; compression=lz4, atime=off for workspaces,
  dedup=off. Maintain pool utilization below 80%.
- Install Bastille, PF, and RCTL tooling on the pilot only after host review.
  Poudriere and bhyve qualification are later stages; no nested virtualization
  assumption. Use Woodpecker's existing Linux lanes until broker isolation
  passes live tests. No host-level local CI shell for untrusted jobs.

## Read-only preflight

From packages/runtimes on a development machine:

    GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o freebsd-preflight ./cmd/freebsd-preflight

Transfer the binary to a verified FreeBSD pilot and run:

    ./freebsd-preflight -workspace zroot/factory/workspaces -snapshot zroot/factory/templates/base@pinned

The tool checks native host status, RACCT, ZFS pool capacity, dataset available
bytes and readonly status, and exact sibling template snapshot existence. It
exits nonzero for unavailable or malformed telemetry, >=80% pool capacity,
<20 GiB available, or a failed prerequisite. The 20 GiB floor is a provisional
guest reserve; future admission must additionally reserve each job's quota and
account for concurrent reservations. This output never authorizes execution.
A snapshot name is not a signed identity or provenance proof.

Do not change an existing host's firewall, bootloader, storage layout, or
privilege policy just to satisfy preflight.

## Remaining gated implementation

1. Verify the release image and checksum through an authenticated distribution
   path; admit a disposable pilot VM against physical RAM/disk/metadata budgets.
2. Establish a separate privileged broker with fixed structured operations,
   authenticated callers, immutable job identifiers, fenced leases and durable
   resource ownership. No request-supplied host paths or arbitrary host shell.
3. Pin template content by verified manifest, clone into a broker-owned dataset
   with quota; apply RCTL/cpuset and restricted devfs before starting the jail.
   First pilot is trusted native build/test with networking disabled. Do not
   enable VNET/PF egress until negative tests pass. No host filesystem bind
   mounts or host device access.
4. Implement the complete runtimes.Provider lifecycle via the broker. Resolve
   files inside jail confinement, fence cancellation, preserve bounded logs,
   and verify teardown including ZFS clones, jail processes and credentials.
   Never fall back to local execution on failure.
5. Bind short-lived AgentVault grants and existing signed source admission to
   each session; keep credentials out of snapshots, logs, artifacts and caches.
   Use isolated VMs rather than shared-kernel jails for hostile code.
6. Require actual FreeBSD integration evidence: resource exhaustion, denied
   network/host-path/device access, timeouts, cancellation, restart recovery,
   concurrent reservations, stale leases, cleanup failures and quarantine.
   Compare native Go/Rust builds against Linux on identical inputs.
7. Register capabilities only after independent review, live test receipts
   and verified cleanup; leave provider disabled by default.

References:
- https://docs.freebsd.org/en/books/handbook/jails/
- https://docs.freebsd.org/en/books/handbook/zfs/
