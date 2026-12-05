#!/bin/sh
# Run only in a disposable, non-system service-manager environment.
set -eu
. /etc/os-release
test "$ID" = chimera
# Never target the host's default control socket or service directory.
t=$(mktemp -d)
p=
cleanup() {
    if [ -n "$p" ]; then
        kill "$p" 2>/dev/null || :
        wait "$p" 2>/dev/null || :
    fi
    if [ -f "$t/log" ]; then cat "$t/log"; fi
    rm -rf "$t"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
mkdir "$t/services"
printf 'type = internal\n' > "$t/services/boot"
printf 'type = process\ncommand = /usr/bin/sleep 120\nrestart = false\n' > "$t/services/worker"
dinit --user --services-dir "$t/services" --socket-path "$t/control" boot > "$t/log" 2>&1 &
p=$!
for i in 1 2 3 4 5 6 7 8 9 10; do
    [ ! -S "$t/control" ] || break
    sleep 0.2
done
test -S "$t/control"
dinitctl -p "$t/control" start worker
dinitctl -p "$t/control" is-started worker
dinitctl -p "$t/control" stop worker
if dinitctl -p "$t/control" is-started worker; then exit 1; fi
if dinitctl -p "$t/control" start missing; then exit 1; fi
dinitctl -p "$t/control" shutdown
wait "$p"
p=
echo PRIVATE_DINIT_LIFECYCLE_PASS
