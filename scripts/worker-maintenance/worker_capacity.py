#!/usr/bin/env python3
"""Read-only dual-volume capacity sampler; not an admission or workload attestation."""
import argparse
import json
import os
from pathlib import Path
import subprocess

MIB = 1024 * 1024

def mount_identity(path):
    result = subprocess.run(
        ["findmnt", "-n", "-o", "UUID,MAJ:MIN", "--mountpoint", path],
        check=True, text=True, capture_output=True, timeout=5,
    )
    fields = result.stdout.split()
    if len(fields) != 2 or not fields[0] or ":" not in fields[1]:
        raise ValueError("missing or ambiguous exact mount identity")
    major, minor = map(int, fields[1].split(":"))
    return fields[0], os.makedev(major, minor)

def sample_volume(path):
    if not os.path.isabs(path) or str(Path(path).resolve(strict=True)) != path:
        raise ValueError("mount path must be canonical")
    before = mount_identity(path)
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        dev = os.fstat(fd).st_dev
        stat = os.fstatvfs(fd)
        after = mount_identity(path)
        if before != after or dev != before[1] or os.stat(path).st_dev != dev:
            raise ValueError("mount changed during sampling")
        if stat.f_bavail < 0 or stat.f_frsize <= 0:
            raise ValueError("invalid filesystem capacity")
        return before[0], dev, stat.f_bavail * stat.f_frsize // MIB
    finally:
        os.close(fd)

def collect_volumes(primary_path, fast_path, primary_uuid, fast_uuid):
    if not primary_uuid or not fast_uuid or primary_uuid == fast_uuid or primary_path == fast_path:
        raise ValueError("two distinct enrolled filesystems required")
    primary = sample_volume(primary_path)
    fast = sample_volume(fast_path)
    if primary[0] != primary_uuid or fast[0] != fast_uuid or primary[1] == fast[1]:
        raise ValueError("filesystem enrollment mismatch")
    return {
        "primary": {"filesystem_uuid": primary[0], "available_mib": primary[2]},
        "fast": {"filesystem_uuid": fast[0], "available_mib": fast[2]},
    }

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--primary-path", default="/")
    parser.add_argument("--fast-path", default="/mnt/fast-storage")
    parser.add_argument("--primary-uuid", required=True)
    parser.add_argument("--fast-uuid", required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(collect_volumes(args.primary_path,args.fast_path,args.primary_uuid,args.fast_uuid),sort_keys=True))
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        parser.exit(2, f"capacity sample refused: {error}\n")

if __name__ == "__main__":
    main()
