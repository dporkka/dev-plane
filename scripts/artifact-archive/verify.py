"""Verify an existing archive and independently compare a restored tree.
Read-only. Never extracts untrusted archives, deletes or moves source data.
The two expected SHA-256 digests must originate from a trusted receipt.
"""
import argparse,hashlib,json,pathlib,re,subprocess,sys
def digest(p):
 with p.open("rb") as f:return hashlib.file_digest(f,"sha256").hexdigest()
def verify(archive,receipt,restored,archive_sha,manifest_sha):
 for expected in (archive_sha,manifest_sha):
  if not re.fullmatch("[a-f0-9]{64}",expected):raise ValueError("invalid expected digest")
 for p in (archive,receipt):
  if p.is_symlink() or not p.is_file():raise ValueError("invalid evidence file")
 if restored.is_symlink() or not restored.is_dir():raise ValueError("invalid restored tree")
 if digest(archive)!=archive_sha:raise ValueError("archive hash mismatch")
 if digest(receipt)!=manifest_sha:raise ValueError("manifest hash mismatch")
 current=subprocess.check_output([sys.executable,str(pathlib.Path(__file__).with_name("manifest.py")),str(restored)])
 if hashlib.sha256(current).hexdigest()!=manifest_sha:raise ValueError("restored tree manifest mismatch")
 return dict(archive_sha256=archive_sha,manifest_sha256=manifest_sha,members=len(current.splitlines()),verified=True,source_removed=False)
if __name__=="__main__":
 p=argparse.ArgumentParser(description=__doc__)
 for k in ("archive","receipt","restored"):p.add_argument(k,type=pathlib.Path)
 p.add_argument("archive_sha");p.add_argument("manifest_sha")
 a=p.parse_args()
 try: print(json.dumps(verify(a.archive,a.receipt,a.restored,a.archive_sha,a.manifest_sha),sort_keys=True))
 except (ValueError,OSError,subprocess.SubprocessError) as e:sys.exit(str(e))
