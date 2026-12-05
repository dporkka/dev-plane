"""Advisory source provenance regression, with synthetic compiler boundaries."""
import contextlib
import hashlib
import io
import json
from pathlib import Path
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
import benchmark
import dispatch

HERE = Path(__file__).resolve().parent
ORIGINAL = b"/* first fixture source */\n"
CHANGED = b"/* later fixture source */\n"

class SourceSnapshotTests(unittest.TestCase):
    def test_benchmark_reports_compiled_source_not_later_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "allocator.c"
            source.write_bytes(ORIGINAL)
            def fake_run(args, env, *unused, **kwargs):
                if "-o" in args:
                    self.assertEqual(Path(args[args.index("-o")-1]).read_bytes(), ORIGINAL)
                    Path(args[args.index("-o")+1]).write_bytes(b"fixture executable")
                    source.write_bytes(CHANGED)
                    return ""
                if "--version" in args:
                    return "fixture compiler\n"
                return "operations=200000 checksum=25493856 elapsed_ns=123\n"
            out = io.StringIO()
            with patch.object(benchmark, "__file__", str(directory/"benchmark.py")), patch.object(benchmark.shutil, "which", return_value="fixture-cc"), patch.object(benchmark,"run",side_effect=fake_run), patch.object(benchmark,"host_profile",return_value={}), patch.object(sys,"argv",["benchmark.py","--samples","3"]), contextlib.redirect_stdout(out):
                benchmark.main()
            self.assertEqual(json.loads(out.getvalue())["source_sha256"],hashlib.sha256(ORIGINAL).hexdigest())

    def test_dispatch_reports_compiled_source_not_later_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory/"allocator_dispatch.c"
            source.write_bytes(ORIGINAL)
            libs = []
            for name in ("default","jemalloc","mimalloc"):
                p=directory/name
                p.write_bytes(name.encode())
                libs.append(p)
            def identify(p, machine):
                return {"path":str(p),"sha256":hashlib.sha256(p.read_bytes()).hexdigest(),"elf":{}}
            def fake_run(args, env, *unused, **kwargs):
                if "-o" in args:
                    self.assertEqual(Path(args[args.index("-ldl")-1]).read_bytes(), ORIGINAL)
                    Path(args[args.index("-o")+1]).write_bytes(b"fixture executable")
                    source.write_bytes(CHANGED)
                    return ""
                if "--version" in args:
                    return "fixture compiler\n"
                n, checksum=dispatch.expected_work(int(args[1]))
                return f"operations={n} checksum={checksum} elapsed_ns=123\n"
            argv=["dispatch.py","--samples","3"]
            for p in libs:
                argv.extend(["--"+p.name,str(p)])
            out=io.StringIO()
            with patch.object(dispatch,"__file__",str(directory/"dispatch.py")), patch.object(dispatch.platform,"system",return_value="Linux"), patch.object(dispatch.platform,"machine",return_value="x86_64"), patch.object(dispatch.shutil,"which",return_value="fixture-cc"), patch.object(dispatch,"identify",side_effect=identify), patch.object(dispatch,"host_profile",return_value={}), patch.object(dispatch,"run",side_effect=fake_run), patch.object(sys,"argv",argv), contextlib.redirect_stdout(out):
                dispatch.main()
            self.assertEqual(json.loads(out.getvalue())["source_sha256"],hashlib.sha256(ORIGINAL).hexdigest())

    def test_shell_variants_share_one_snapshot(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory=Path(tmp)
            shutil.copyfile(HERE/"compiler_probe.sh",directory/"compiler_probe.sh")
            source=directory/"allocator.c"
            source.write_bytes(ORIGINAL)
            log=directory/"compiled.txt"
            clang=directory/"clang"
            clang.write_text("""#!/bin/sh
set -eu
if [ "$1" = "--version" ]; then echo fixture-clang; exit 0; fi
while [ "$1" != "-o" ]; do
 case "$1" in *.c) sha256sum "$1" | cut -d ' ' -f 1 >> "$FIXTURE_LOG";; esac
 shift
done
shift
printf '%s\\n' '/* later fixture source */' > "$FIXTURE_SOURCE"
cat > "$1" <<'PROBE'
#!/bin/sh
if [ -n "${LLVM_PROFILE_FILE:-}" ]; then printf profile > "$LLVM_PROFILE_FILE"; fi
echo 'operations=200000 checksum=25493856 elapsed_ns=123'
PROBE
chmod 700 "$1"
""")
            clang.chmod(0o700)
            prof=directory/"llvm-profdata"
            prof.write_text("""#!/bin/sh
set -eu
for value in "$@"; do case "$value" in -output=*) printf merged > "${value#-output=}";; esac; done
""")
            prof.chmod(0o700)
            env={"PATH":str(directory)+":"+os.defpath,"LC_ALL":"C","FIXTURE_LOG":str(log),"FIXTURE_SOURCE":str(source)}
            result=subprocess.run(["sh",str(directory/"compiler_probe.sh")],env=env,capture_output=True,text=True,timeout=15)
            self.assertEqual(result.returncode,0,result.stderr)
            self.assertEqual(log.read_text().splitlines(),[hashlib.sha256(ORIGINAL).hexdigest()]*4)

if __name__ == "__main__":
    unittest.main()
