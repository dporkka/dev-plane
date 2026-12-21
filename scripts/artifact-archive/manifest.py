import hashlib,json,os,pathlib,stat,sys
root=pathlib.Path(sys.argv[1])
def visit(p):
 s=p.lstat()
 rel=str(p.relative_to(root))
 r={"path":rel,"mode":stat.S_IMODE(s.st_mode)}
 if stat.S_ISDIR(s.st_mode):
  r["type"]="dir"
 elif stat.S_ISREG(s.st_mode):
  r["type"]="file";r["bytes"]=s.st_size
  with p.open("rb") as f:r["sha256"]=hashlib.file_digest(f,"sha256").hexdigest()
 elif stat.S_ISLNK(s.st_mode):r["type"]="symlink";r["target"]=os.readlink(p)
 else:raise ValueError("unexpected file type")
 print(json.dumps(r,sort_keys=True,ensure_ascii=True))
 if r["type"]=="dir":
  for child in sorted(p.iterdir(),key=lambda x:x.name):visit(child)
visit(root)
