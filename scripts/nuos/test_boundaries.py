import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from benchmark import run

class BoundaryTests(unittest.TestCase):
    def test_legacy_preload_rejected(self):
        p = subprocess.run([sys.executable, str(Path(__file__).with_name("benchmark.py")),
                            "--cc", "nonexistent", "--preload", "/tmp/untrusted.so"],
                           capture_output=True, text=True, timeout=10)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("use dispatch.py", p.stderr)

    def test_run_rejects_stderr_and_nonzero(self):
        self.assertEqual(run([sys.executable, "-c", "print('ok')"]), "ok\n")
        with self.assertRaises(RuntimeError):
            run([sys.executable, "-c", "import sys; print('bad', file=sys.stderr)"])
        with self.assertRaises(subprocess.CalledProcessError):
            run([sys.executable, "-c", "raise SystemExit(7)"])

    @unittest.skipUnless(os.name == "posix" and Path("/proc").exists(), "Linux process group test")
    def test_timeout_terminates_inherited_pipe_descendant(self):
        with tempfile.TemporaryDirectory() as tmp:
            pidfile = Path(tmp) / "pid"
            code = ("import subprocess,sys,time,pathlib; "
                    "p=subprocess.Popen([sys.executable,'-c','import time; time.sleep(60)']); "
                    "pathlib.Path(sys.argv[1]).write_text(str(p.pid)); time.sleep(60)")
            with self.assertRaises(subprocess.TimeoutExpired):
                run([sys.executable, "-c", code, str(pidfile)], timeout=1)
            pid = int(pidfile.read_text())
            stat = Path(f"/proc/{pid}/stat")
            if stat.exists():
                try:
                    state = stat.read_text().split(") ", 1)[1].split()[0]
                except FileNotFoundError:
                    state = "Z"
                self.assertIn(state, ("Z", "X"), "descendant not terminated")

if __name__ == "__main__":
    unittest.main()
