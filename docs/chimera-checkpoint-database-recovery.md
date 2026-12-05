# Checkpoint database recovery — HIGH risk, validation only

Exact #430 and #431 are the ordered parents of convergence
2d49e5d9cded2f7700986aed4ece7f9b3fb3487a. #431 introduces migration 038,
tenant-scoped repository serialization of review revocation and terminal
planning retirement custody. It does not grant live execution or release
capacity. The second convergence retains local recovery 25f618477a5373be13e2cb9ad0c7b12741ce10df and exact #432 be8de6c6bbf9cf9122618502eee1cc346bb01d56, including its exact-preview retirement repair. Preserve #425/#427/#429/#433 independently.

Hosted #430 run 47572943516 failed with revive context-as-argument in
startCheckpointCrashChild. The context is now the first argument at the
definition and call. No analyzer or workflow suppression. The previous
#426 hosted lint failure and exact #428 cleanup remain in ancestry.

Run scripts/tests/chimera-checkpoint-restart.sh on an admitted Linux
worker with the exact cached PostgreSQL 16 image and rootless Podman.
It creates a unique disposable container and private volume, uses only
loopback and fixture credentials, limits CPU/memory/PIDs, and removes
its own resources. No network image pull is allowed. The API retirement,
checkpoint registry and lease-clock PostgreSQL tests run with the race
detector on fresh separate databases. The verifier test uses the actual
mTLS listener, a fixture CA and restricted login. After SIGKILL of the
verifier subprocess and observation of the committed evidence row, the
optional private marker directory coordinates the database restart.
Only the external test harness can control the disposable database.

The first experiment killed the whole isolated container (exit 137)
but restarting it failed due to the rootless pasta TCP forwarding port
remaining occupied. This failure is retained. The qualified harness
instead stops PostgreSQL via pg_ctl -m immediate while keeping its
container network and volume intact. It verifies the database is not
accepting connections, starts PostgreSQL on the same data directory,
and observes interruption/WAL redo/ready messages. A new connection
checks exact persisted receipt and signature bytes; a replacement
verifier replays the request and the fixture asserts exactly one row.
Existing revocation, expiry, tenant and credential replacement tests
continue after recovery. No production data or credentials are used.

This proves observed durable commit recovery after immediate database
shutdown and WAL replay. It does not prove a lost COMMIT response at the
driver boundary, recovery of an uncommitted transaction, physical media
loss, failover, or strict commit-instant deadlines. No approved CA
issuance or independent live execution authority has been established.
Planning retirement/approval/claim identities remain advisory; no
checkpoint provisioning from them is authorized. Keep all production
activation disabled pending independent review, role audit and genuine
execution grant integration.

Exact #430 Codex review was blocked by the configured missing credential.
Existing CodeRabbit review was explicitly requested; no approval is
claimed. No automatic HIGH-risk merge, production mutation or paid
commitment.

## Subsequent NuOS convergence provenance

The two-parent convergence 2d49e5d above is the historical #436
predecessor, not the current NuOS union. Its ancestry is retained in #436
a933f651b0eceebe647f281c119c113e3320671e. The later union
58643ede6233e36ac6b5ebccfcd06406c633f21a (tree
014d7899774ef01b59089cb6b5059613a4ffa989) has ordered parents
#437 3f0a9c2f42b5082cba02b4e4e23aea35d9cea583 and #436
a933f651b0eceebe647f281c119c113e3320671e. It also retains #435/#434
and #432/#431 without modifying their published refs.
PostgreSQL 18.7 retirement fixture evidence in the factory specification
is earlier qualification; the immediate-shutdown/WAL harness described
here was qualified on disposable PostgreSQL 16 by #436. The NuOS union
reran the offline full repository suite, not those external database
fixtures. Neither result authorizes live admission or production recovery.
