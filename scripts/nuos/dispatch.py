"""Linux-only advisory allocator dispatch measurement, not artifact admission."""
# SPDX-License-Identifier: MIT
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import struct
import tempfile
from benchmark import parse_probe, summarize, run, host_profile

def expected_work(threads):
    if type(threads) is not int or not 1 <= threads <= 4:
        raise ValueError("expected 1–4 threads")
    count = threads * 1024 * 128
    return count, count * 255 // 2

def parse_dispatch(output, threads):
    return parse_probe(output, *expected_work(threads))

def check_elf_header(raw, expected_machine):
    """Limited ELF64 little-endian header observation, never ABI authorization."""
    if len(raw) != 64 or raw[:7] != b"\x7fELF\x02\x01\x01":
        raise ValueError("not an ELF64 little-endian header")
    kind, machine, version = struct.unpack_from("<HHI", raw, 16)
    size = struct.unpack_from("<H", raw, 52)[0]
    if kind not in (2, 3) or machine != expected_machine or version != 1 or size != 64:
        raise ValueError("incompatible ELF header")
    return {"machine": machine, "class": 64, "byte_order": "little", "type": kind,
            "osabi": raw[7], "advisory_only": True}

def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()

def identify(path, machine):
    with path.open("rb") as f:
        header = check_elf_header(f.read(64), machine)
    return {"path": str(path), "sha256": digest(path), "elf": header}

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cc", default="clang")
    parser.add_argument("--default", required=True, type=Path, help="trusted installed libc")
    parser.add_argument("--jemalloc", required=True, type=Path)
    parser.add_argument("--mimalloc", required=True, type=Path)
    parser.add_argument("--samples", type=int, default=5, choices=range(3, 10))
    args = parser.parse_args()
    machine = {"x86_64": 62, "aarch64": 183}.get(platform.machine())
    compiler = shutil.which(args.cc)
    if platform.system() != "Linux" or machine is None or compiler is None:
        parser.error("supported Linux host and trusted compiler required")
    env = {"PATH": os.environ.get("PATH", os.defpath), "LC_ALL": "C"}
    paths = {k: getattr(args, k).resolve(strict=True) for k in ("default", "jemalloc", "mimalloc")}
    for path in paths.values():
        if not path.is_file() or ":" in str(path) or any(c.isspace() for c in str(path)):
            parser.error("invalid library path")
    identities = {k: identify(p, machine) for k, p in paths.items()}
    if len({v["sha256"] for v in identities.values()}) != 3:
        parser.error("allocator identities must be distinct")
    source = Path(__file__).with_name("allocator_dispatch.c")
    flags = ["-O2", "-pthread", "-Wall", "-Wextra", "-Werror"]
    with tempfile.TemporaryDirectory(prefix="nuos-dispatch-") as tmp:
        snapshot = Path(tmp) / "allocator_dispatch.c"
        shutil.copyfile(source, snapshot)
        source = snapshot
        source_sha256 = hashlib.sha256(source.read_bytes()).hexdigest()
        binary = Path(tmp) / "probe"
        run([compiler, *flags, str(source), "-ldl", "-o", str(binary)], env)
        evidence = {"scope": "advisory batch allocation; includes thread creation/join",
                    "source_sha256": source_sha256, "artifact": identify(binary, machine),
                    "compiler": run([compiler, "--version"], env).splitlines()[0],
                    "flags": flags, "host_profile": host_profile(), "allocators": identities,
                    "dispatch": {"default": "RTLD_DEFAULT verified", "jemalloc": "LD_PRELOAD verified",
                                 "mimalloc": "explicit mi_malloc/mi_free verified, not preload"},
                    "results": {}}
        for threads in (1, 2, 4):
            raw = {k: [] for k in paths}
            order = list(paths)
            for trial in range(args.samples + 1):
                for k in order[trial % len(order):] + order[:trial % len(order)]:
                    local_env = dict(env)
                    if k == "jemalloc":
                        local_env["LD_PRELOAD"] = str(paths[k])
                    sample = parse_dispatch(run([str(binary), str(threads), k, str(paths[k])], local_env), threads)
                    if trial:
                        raw[k].append(sample)
            evidence["results"][str(threads)] = {k: summarize(v) for k, v in raw.items()}
        if identities != {k: identify(p, machine) for k, p in paths.items()}:
            raise RuntimeError("allocator identity changed during run")
        print(json.dumps(evidence, sort_keys=True))

if __name__ == "__main__":
    main()
