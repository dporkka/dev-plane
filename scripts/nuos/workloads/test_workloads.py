"""Local deterministic functional contract; native language tools are required."""
import os
from pathlib import Path
import re
import subprocess
import unittest

BATCH = 128
ROUNDS = 64
def expected(workers):
    return sum((i + r + worker) % 256 + (i * 13 + r * 7 + worker) % 64
               for worker in range(workers) for r in range(ROUNDS) for i in range(BATCH))

class Workloads(unittest.TestCase):
    def test_matrix(self):
        for language in ("go", "rust"):
            for workers in (1, 2, 4):
                with self.subTest(language=language, workers=workers):
                    path = Path(__file__).with_name("probe-" + language)
                    result = subprocess.run([str(path), str(workers)], capture_output=True,
                                            text=True, check=True, timeout=15)
                    self.assertEqual(result.stderr, "")
                    match = re.fullmatch(r"records=([0-9]+) checksum=([0-9]+) elapsed_ns=([0-9]+)\n", result.stdout)
                    self.assertIsNotNone(match)
                    records, checksum, elapsed = map(int, match.groups())
                    self.assertEqual(records, BATCH * ROUNDS * workers)
                    self.assertEqual(checksum, expected(workers))
                    self.assertGreater(elapsed, 0)
    def test_invalid_worker_counts(self):
        for language in ("go", "rust"):
            for bad in ("0", "5", "-1", "oops"):
                with self.subTest(language=language, bad=bad):
                    p = subprocess.run([str(Path(__file__).with_name("probe-" + language)), bad],
                                       capture_output=True, text=True, timeout=5)
                    self.assertNotEqual(p.returncode, 0)
                    self.assertEqual(p.stdout, "")

if __name__ == "__main__":
    unittest.main()
