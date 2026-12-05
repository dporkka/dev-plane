#!/bin/sh
# Opt-in fixed, bounded local qualification. No persistent units or production jobs.
# Never takes an executable, cgroup path, or limit from untrusted input.
set -eu
test "$(uname -s)" = Linux
systemd-run --user --wait --pipe --collect -p CPUQuota=25% -p MemoryMax=64M -p TasksMax=16 -p RuntimeMaxSec=8s /usr/bin/python3 -c '
import pathlib,time
path=pathlib.Path("/sys/fs/cgroup"+pathlib.Path("/proc/self/cgroup").read_text().split("0::",1)[1].strip())
assert path.joinpath("cpu.max").read_text().strip()=="25000 100000"
assert path.joinpath("memory.max").read_text().strip()=="67108864"
assert path.joinpath("pids.max").read_text().strip()=="16"
def cpu():
 return dict(line.split() for line in path.joinpath("cpu.stat").read_text().splitlines())
before=cpu()
data=bytearray(8*1024*1024)
for i in range(0,len(data),4096): data[i]=1
deadline=time.monotonic()+1.2
while time.monotonic()<deadline: pass
after=cpu()
assert int(after["usage_usec"])>int(before["usage_usec"])
assert int(after["nr_throttled"])>int(before["nr_throttled"])
print("CPU",after)
for f in ("memory.current","memory.peak","pids.current"):
 v=int(path.joinpath(f).read_text());assert v>0;print(f,v)
print("CGROUP_LIMIT_READBACK_THROTTLE_ACCOUNTING_PASS")
'
# Verify a bounded transient service is stopped by the runtime deadline.
set +e
out=$(systemd-run --user --wait --pipe --collect -p RuntimeMaxSec=1s -p TimeoutStopSec=1s /usr/bin/sleep 10 2>&1)
code=$?
set -e
printf '%s\n' "$out"
test "$code" -ne 0
printf '%s\n' "$out" | grep -F 'timeout'
echo 'TRANSIENT_DEADLINE_PASS'
# Volatile workspace limit only; not a durable disk quota.
bwrap --unshare-all --die-with-parent --new-session --clearenv --setenv PATH /usr/bin \
 --ro-bind /usr /usr --symlink usr/bin /bin --symlink usr/lib64 /lib64 --symlink usr/lib /lib \
 --proc /proc --dev /dev --size 1048576 --tmpfs /work --remount-ro / /usr/bin/sh -eu -c '
 if dd if=/dev/zero of=/work/too-large bs=65536 count=32 2>/dev/null; then exit 1; fi
 test "$(stat -c %s /work/too-large)" -eq 1048576
 echo TMPFS_BOUND_PASS
 '
