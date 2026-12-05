#!/bin/sh
# Qualification only: fixed disposable probe, never a general execution adapter.
# Does not qualify CPU, memory, disk quota, process deadline or hostile-code isolation.
set -eu
test "$(uname -s)" = Linux
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$t/input" "$t/work"
printf 'fixture\n' > "$t/input/known"
printf 'host-only\n' > "$t/host-only"
outer=$(readlink /proc/self/ns/net)
inner=$(timeout 15s bwrap --unshare-all --die-with-parent --new-session \
    --clearenv --setenv PATH /usr/bin --setenv HOME /nonexistent \
    --ro-bind /usr /usr --symlink usr/bin /bin \
    --symlink usr/lib64 /lib64 --symlink usr/lib /lib \
    --proc /proc --dev /dev --tmpfs /tmp \
    --ro-bind "$t/input" /input --bind "$t/work" /work \
    --remount-ro / --chdir /work /usr/bin/sh -eu -c '
        test "$(cat /input/known)" = fixture
        if (printf changed > /input/known) 2>/dev/null; then exit 1; fi
        if (printf denied > /root-write-probe) 2>/dev/null; then exit 1; fi
        test ! -e /home
        test ! -e /etc
        test ! -e /host-only
        printf "success\n" > /work/output
        readlink /proc/self/ns/net
    ')
test -n "$inner"
test "$outer" != "$inner"
test "$(cat "$t/input/known")" = fixture
test "$(cat "$t/work/output")" = success
test "$(cat "$t/host-only")" = host-only
printf 'PRIVATE_MOUNT_NETWORK_NAMESPACE_PROBE_PASS\n'
