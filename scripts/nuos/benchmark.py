"""Advisory, local-only native benchmark; does not issue execution authority."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import statistics
import subprocess
import tempfile

OPS = 200000
CHECKSUM = sum(i % 256 for i in range(OPS))

def summarize(samples):
    if not samples or any(type(x) is not int or x <= 0 for x in samples):
        raise ValueError("expected positive integer timings")
    return {"samples_ns": list(samples), "median_ns": statistics.median(samples),
            "min_ns": min(samples), "max_ns": max(samples)}

def parse_probe(output, operations, checksum):
    match = re.fullmatch(r"operations=([0-9]+) checksum=([0-9]+) elapsed_ns=([0-9]+)\n?", output)
    if not match:
        raise ValueError("invalid probe output")
    count, actual, elapsed = map(int, match.groups())
    if count != operations or actual != checksum or elapsed <= 0:
        raise ValueError("probe work mismatch")
    return elapsed

def run(argv, env=None, timeout=30):
    """Bound a trusted local command and its ordinary process group on POSIX."""
    with subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True, env=env, start_new_session=True) as process:
        try:
            stdout, stderr = process.communicate(timeout=timeout)
        except subprocess.TimeoutExpired:
            try:
                os.killpg(process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            try:
                process.communicate(timeout=2)
            except subprocess.TimeoutExpired:
                # Escaped descendants are outside this advisory boundary.
                process.stdout.close()
                process.stderr.close()
                process.wait(timeout=2)
            raise
        if process.returncode:
            raise subprocess.CalledProcessError(process.returncode, argv, stdout, stderr)
        if stderr:
            raise RuntimeError(stderr)
        return stdout


def common_cpu_flags(text, allowed):
    """Linux procfs snapshot; an advisory intersection, never execution admission."""
    if not allowed:
        return []
    found = {}
    for block in text.strip().split("\n\n"):
        fields = {}
        for line in block.splitlines():
            key, sep, value = line.partition(":")
            if not sep:
                continue
            key = key.strip()
            if key in ("processor", "flags"):
                if key in fields:
                    return []
                fields[key] = value.strip()
        try:
            cpu = int(fields["processor"])
        except (KeyError, ValueError):
            return []
        if cpu in found:
            return []
        found[cpu] = set(fields.get("flags", "").split())
    if not allowed.issubset(found) or any(not found[cpu] for cpu in allowed):
        return []
    return sorted(set.intersection(*(found[cpu] for cpu in allowed)))

def host_profile():
    profile = {"machine": platform.machine(), "kernel": platform.release(),
               "libc_hint": list(platform.libc_ver()), "advisory_only": True,
               "allowed_cpu_ids": [], "common_cpu_flags": []}
    try:
        profile["os_release"] = platform.freedesktop_os_release().get("PRETTY_NAME")
    except OSError:
        profile["os_release"] = None
    if platform.system() == "Linux" and hasattr(os, "sched_getaffinity"):
        try:
            allowed = os.sched_getaffinity(0)
            profile["allowed_cpu_ids"] = sorted(allowed)
            profile["common_cpu_flags"] = common_cpu_flags(Path("/proc/cpuinfo").read_text(), allowed)
        except OSError:
            pass
    profile["profile_state"] = ("observed" if profile["common_cpu_flags"] and profile["libc_hint"][0]
                                else "incomplete")
    return profile

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cc", default="cc")
    parser.add_argument("--samples", type=int, default=7, choices=range(3, 16))
    parser.add_argument("--preload", type=Path, help="explicit locally trusted allocator shared library")
    parser.add_argument("--thinlto", action="store_true")
    args = parser.parse_args()
    if args.preload:
        parser.error("unverified legacy preload removed; use dispatch.py")
    compiler = shutil.which(args.cc)
    if not compiler:
        parser.error("compiler not available")
    source = Path(__file__).with_name("allocator.c")
    env = {"PATH": os.environ.get("PATH", os.defpath), "LC_ALL": "C"}
    flags = ["-std=c11", "-O2", "-Wall", "-Wextra", "-Werror"]
    if args.thinlto:
        flags += ["-flto=thin", "-fuse-ld=lld"]
    with tempfile.TemporaryDirectory(prefix="nuos-probe-") as tmp:
        snapshot = Path(tmp) / "allocator.c"
        shutil.copyfile(source, snapshot)
        source = snapshot
        source_sha256 = hashlib.sha256(source.read_bytes()).hexdigest()
        executable = Path(tmp) / "probe"
        run([compiler, *flags, str(source), "-o", str(executable)], env)
        artifact = hashlib.sha256(executable.read_bytes()).hexdigest()
        allocator = {"path": "default (unverified)", "sha256": None}
        run([str(executable)], env)  # warmup, not measured
        values = [parse_probe(run([str(executable)], env), OPS, CHECKSUM) for _ in range(args.samples)]
        result = {"schema": 1, "scope": "advisory microbenchmark", "kernel": platform.release(),
                  "machine": platform.machine(), "system": platform.system(), "host_profile": host_profile(),
                  "compiler": run([compiler, "--version"], {k:v for k,v in env.items() if k != "LD_PRELOAD"}).splitlines()[0],
                  "flags": flags, "allocator": allocator, "source_sha256": source_sha256,
                  "artifact_sha256": artifact, "operations": OPS, "checksum": CHECKSUM, **summarize(values)}
        print(json.dumps(result, sort_keys=True))

if __name__ == "__main__":
    main()
