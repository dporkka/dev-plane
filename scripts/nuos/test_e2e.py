"""End-to-end local qualification; native dependencies are explicit opt-in."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent

def clean_env(**extra):
    return {"PATH": os.environ.get("PATH", os.defpath), "LC_ALL": "C",
            "TMPDIR": os.environ.get("TMPDIR", "/tmp"), "PYTHONDONTWRITEBYTECODE": "1", **extra}

class CompilerBoundaryTests(unittest.TestCase):
    def test_shell_matrix_and_stderr_rejection(self):
        # Synthetic compiler exercises shell control flow, not native compilation.
        with tempfile.TemporaryDirectory() as tmp:
            tools = Path(tmp)
            clang = tools / "clang"
            clang.write_text("""#!/bin/sh
set -eu
if [ "$1" = "--version" ]; then printf '%s\\n' 'fixture clang'; exit 0; fi
while [ "$1" != "-o" ]; do shift; done
shift
cat > "$1" <<'PROBE'
#!/bin/sh
if [ -n "${LLVM_PROFILE_FILE:-}" ]; then printf 'profile' > "$LLVM_PROFILE_FILE"; fi
if [ "${NUOS_TEST_BAD_STDERR:-0}" = 1 ]; then echo warning >&2; fi
echo 'operations=200000 checksum=25493856 elapsed_ns=123'
PROBE
chmod +x "$1"
""")
            profdata = tools / "llvm-profdata"
            profdata.write_text("""#!/bin/sh
set -eu
for value in "$@"; do case "$value" in -output=*) printf 'merged' > "${value#-output=}";; *.profraw) test -s "$value";; esac; done
""")
            clang.chmod(0o700)
            profdata.chmod(0o700)
            env = clean_env(PATH=str(tools) + ":" + os.defpath)
            command = ["sh", str(HERE / "compiler_probe.sh")]
            good = subprocess.run(command, env=env, capture_output=True, text=True, timeout=15)
            self.assertEqual(good.returncode, 0, good.stderr)
            self.assertEqual(good.stdout.count("operations=200000 checksum=25493856 elapsed_ns=123"), 21)
            self.assertEqual(good.stderr, "")
            bad = subprocess.run(command, env={**env, "NUOS_TEST_BAD_STDERR": "1"},
                                 capture_output=True, text=True, timeout=15)
            self.assertNotEqual(bad.returncode, 0)
            self.assertNotIn("operations=200000", bad.stdout)

    @unittest.skipUnless(shutil.which("clang") and os.name == "posix", "Clang required")
    def test_default_native_success(self):
        p = subprocess.run([sys.executable, str(HERE / "benchmark.py"), "--cc", "clang", "--samples", "3"],
                           env=clean_env(), capture_output=True, text=True, timeout=30, check=True)
        report = json.loads(p.stdout)
        self.assertEqual(report["operations"], 200000)
        self.assertEqual(report["checksum"], 25493856)
        self.assertEqual(len(report["samples_ns"]), 3)

    @unittest.skipUnless(all(os.environ.get(k) for k in ("NUOS_TEST_LIBC", "NUOS_TEST_JEMALLOC", "NUOS_TEST_MIMALLOC")),
                         "explicit trusted native allocator paths required")
    def test_native_dispatch_matrix(self):
        cmd = [sys.executable, str(HERE / "dispatch.py"), "--samples", "3",
               "--default", os.environ["NUOS_TEST_LIBC"], "--jemalloc", os.environ["NUOS_TEST_JEMALLOC"],
               "--mimalloc", os.environ["NUOS_TEST_MIMALLOC"]]
        p = subprocess.run(cmd, env=clean_env(), capture_output=True, text=True, timeout=45, check=True)
        report = json.loads(p.stdout)
        self.assertEqual(set(report["results"]), {"1", "2", "4"})
        self.assertEqual(report["dispatch"]["mimalloc"], "explicit mi_malloc/mi_free verified, not preload")
        for row in report["results"].values():
            self.assertEqual(set(row), {"default", "jemalloc", "mimalloc"})
            for measurements in row.values():
                self.assertEqual(len(measurements["samples_ns"]), 3)
                self.assertTrue(all(n > 0 for n in measurements["samples_ns"]))

if __name__ == "__main__":
    unittest.main()
