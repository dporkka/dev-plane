import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from dispatch import expected_work, parse_dispatch, check_elf_header

class DispatchTests(unittest.TestCase):
    def test_work(self):
        self.assertEqual(expected_work(1), (131072, 16711680))
        self.assertEqual(expected_work(4), (524288, 66846720))
        for bad in (0, 5, True):
            with self.assertRaises(ValueError):
                expected_work(bad)

    def test_strict_output(self):
        self.assertEqual(parse_dispatch("operations=131072 checksum=16711680 elapsed_ns=123\n", 1), 123)
        for bad in ("operations=131071 checksum=16711680 elapsed_ns=123",
                    "operations=131072 checksum=1 elapsed_ns=123",
                    "operations=131072 checksum=16711680 elapsed_ns=0",
                    "operations=131072 checksum=16711680 elapsed_ns=123\nextra"):
            with self.assertRaises(ValueError):
                parse_dispatch(bad, 1)

    def test_elf_reject_truncated_and_wrong_machine(self):
        path = Path("/proc/self/exe")
        raw = path.read_bytes()[:64]
        if os.uname().machine == "x86_64":
            self.assertEqual(check_elf_header(raw, 62)["machine"], 62)
            with self.assertRaises(ValueError):
                check_elf_header(raw, 183)
        with self.assertRaises(ValueError):
            check_elf_header(raw[:20], 62)
        with self.assertRaises(ValueError):
            check_elf_header(b"not ELF".ljust(64, b"\0"), 62)

    @unittest.skipUnless(shutil.which("clang") and os.uname().sysname == "Linux", "Linux Clang required")
    def test_native_reject_misattribution(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "probe"
            subprocess.run(["clang", "-O2", "-pthread", "-Wall", "-Wextra", "-Werror",
                            str(Path(__file__).with_name("allocator_dispatch.c")), "-ldl", "-o", str(out)],
                           check=True, timeout=30, capture_output=True)
            env = {"PATH": os.defpath, "LC_ALL": "C"}
            result = subprocess.run([str(out), "1", "default", str(out)], env=env, timeout=15, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, b"")

if __name__ == "__main__":
    unittest.main()
