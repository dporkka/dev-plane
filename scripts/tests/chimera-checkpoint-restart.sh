#!/usr/bin/env bash
# Disposable local qualification only: a fresh rootless container and volume.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
test "$(podman info --format '{{.Host.Security.Rootless}}')" = true
image=a3c40a6a77a9a545ed6d766860c45f82ab8bc254148266e56c4139f91beec635
podman image exists "$image"
work=$(mktemp -d)
name=chimera-checkpoint-restart-${work##*.}
volume=$name-data
testpid=
container_created=false
volume_created=false
cleanup() {
 if [[ -n "$testpid" ]]; then kill "$testpid" 2>/dev/null || true; wait "$testpid" 2>/dev/null || true; fi
 if [[ "$container_created" == true ]]; then podman rm -f "$name" >/dev/null 2>&1 || true; fi
 if [[ "$volume_created" == true ]]; then podman volume rm "$volume" >/dev/null 2>&1 || true; fi
 rm -f "$work/committed" "$work/restarted"
 rmdir "$work"
}
trap cleanup EXIT
podman volume create "$volume" >/dev/null
volume_created=true
podman create --pull=never --name "$name" --memory=512m --cpus=1 --pids-limit=128 -v "$volume:/var/lib/postgresql/data" -e POSTGRES_USER=fixture -e POSTGRES_PASSWORD=fixture-only -e POSTGRES_DB=worker_checkpoint_test -p 127.0.0.1::5432 --entrypoint /bin/sh "$image" -c 'docker-entrypoint.sh postgres & child=$!; wait "$child" || true; exec sleep infinity' >/dev/null
container_created=true
podman start "$name" >/dev/null
ready() {
 for ((i=0;i<100;i++)); do
  if podman exec "$name" pg_isready -h 127.0.0.1 -U fixture -d worker_checkpoint_test >/dev/null 2>&1; then return 0; fi
  sleep .1
 done
 return 1
}
ready
port=$(podman port "$name" 5432/tcp | sed 's/.*://')
dsn="postgres://fixture:fixture-only@127.0.0.1:$port"
export WORKER_CHECKPOINT_TEST_POSTGRES_URL="$dsn/worker_checkpoint_test?sslmode=disable"
export WORKER_LEASE_CLOCK_TEST_POSTGRES_URL="$dsn/worker_lease_clock_test?sslmode=disable"
export FACTORY_RETIREMENT_TEST_POSTGRES_URL="$dsn/factory_retirement_test?sslmode=disable"
podman exec "$name" createdb -U fixture worker_lease_clock_test
podman exec "$name" createdb -U fixture factory_retirement_test
(cd "$root/apps/api"; go test -race ./internal/handlers -run '^TestFactoryRetirementPostgres$' -count=1 -v)
(cd "$root/apps/worker"; go test -race ./internal/handlers -run '^(TestWorkerCheckpointLeasePostgres|TestRunLeaseDatabaseClockPostgres)$' -count=1 -v)
export CHECKPOINT_DB_RESTART_FIXTURE_DIR="$work"
(cd "$root/apps/worker"; exec go test -race ./internal/handlers -run '^TestCheckpointVerifierPostgres$' -count=1 -v) &
testpid=$!
for ((i=0;i<500;i++)); do
 [[ -f "$work/committed" ]] && break
 kill -0 "$testpid" || break
 sleep .1
done
test -f "$work/committed"
# Immediate database shutdown simulates a crash without tearing down the
# isolated container's rootless TCP forwarding or its private data volume.
podman exec --user postgres "$name" pg_ctl -D /var/lib/postgresql/data -m immediate -w stop
if podman exec "$name" pg_isready -h 127.0.0.1 -U fixture -d worker_checkpoint_test; then
 echo 'database unexpectedly accepting connections' >&2; exit 1
fi
podman exec --user postgres "$name" pg_ctl -D /var/lib/postgresql/data -l /tmp/checkpoint-restart.log -w start
ready
test "$(podman port "$name" 5432/tcp | sed 's/.*://')" = "$port"
touch "$work/restarted"
wait "$testpid"
testpid=
podman exec "$name" cat /tmp/checkpoint-restart.log | grep -E 'database system was interrupted|redo starts at|database system is ready' | tail -8
echo 'Database restart qualification passed'
