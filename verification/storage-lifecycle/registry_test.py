import concurrent.futures,os,subprocess
c=os.environ["FIXTURE_CONTAINER"]
def q(s):
 return subprocess.check_output(["podman","exec","-i",c,"psql","-X","-v","ON_ERROR_STOP=1","-U","postgres","-Atq"],input=s,text=True).strip()
a="00000000-0000-0000-0000-000000000001"
b="00000000-0000-0000-0000-000000000002"
h="a"*64
org="00000000-0000-0000-0000-000000000020"
repo="00000000-0000-0000-0000-000000000022"
other_org="00000000-0000-0000-0000-000000000030"
other_repo="00000000-0000-0000-0000-000000000032"
n=0
def check(name,s,want):
 global n
 got=q(s)
 assert got==want,(name,got,want)
 n+=1
 print("PASS",name,flush=True)
def reg(r,run=a,lease="lease",g="gen1",o=org,p=repo):return f"SELECT artifact_register_ci_volume('worker','{g}','{r}','{run}','{o}','{p}','{lease}');"
def qual(r,receipt=h,g="gen1",o=org,p=repo):return f"SELECT artifact_qualify_ci_volume('worker','{g}','{r}','{a}','{o}','{p}','lease','{receipt}');"
def claim(r,t="claim",receipt=h,g="gen1",o=org,p=repo):return f"SELECT artifact_claim_ci_volume('worker','{g}','{r}','{a}','{o}','{p}','{receipt}','{t}');"
def finish(r,t,removed,g="gen1",o=org,p=repo):return f"SELECT artifact_finish_ci_volume('worker','{g}','{r}','{a}','{o}','{p}','{t}',{removed});"
check("wrong lease",reg("volume",lease="bad"),"f")
check("stale generation rejected",reg("volume",g="old"),"f")
check("cross organization rejected",reg("volume",o=other_org),"f")
check("cross repository rejected",reg("volume",p=other_repo),"f")
check("register",reg("volume"),"t")
check("duplicate",reg("volume"),"f")
check("cross-run adoption",reg("volume",b,"other"),"f")
check("second registration",reg("second"),"t")
check("unqualified",claim("volume"),"f")
check("running cannot qualify",qual("volume"),"f")
q(f"UPDATE agent_runs SET status='completed' WHERE id='{a}';")
check("bad receipt",qual("volume","bad"),"f")
check("wrong generation qualification",qual("volume",g="old"),"f")
check("wrong scope qualification",qual("volume",o=other_org),"f")
check("qualify",qual("volume"),"t")
check("second qualify",qual("second"),"t")
check("active lease blocks claim",claim("volume"),"f")
q(f"UPDATE agent_runs SET execution_lease_token=NULL,execution_lease_expires_at=NULL,recovery_review_required_at=now() WHERE id='{a}';")
check("review fence",claim("volume"),"f")
q(f"UPDATE agent_runs SET recovery_review_required_at=NULL WHERE id='{a}';")
check("receipt mismatch",claim("volume",receipt="b"*64),"f")
check("wrong generation claim",claim("volume",g="old"),"f")
check("wrong repository claim",claim("volume",p=other_repo),"f")
q(f"UPDATE repositories SET deleted_at=now() WHERE id='{repo}';")
check("soft deleted repository blocks claim",claim("volume"),"f")
q(f"UPDATE repositories SET deleted_at=NULL WHERE id='{repo}';")
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as p:
 results=list(p.map(lambda t:q(claim("volume",t)),["one","two"]))
assert sorted(results)==["f","t"],results
n+=1
print("PASS concurrent claim",flush=True)
winner="one" if results[0]=="t" else "two"
check("no takeover",claim("volume","takeover"),"f")
check("wrong completion token",finish("volume","wrong","true"),"f")
check("wrong generation completion",finish("volume",winner,"false",g="old"),"f")
check("wrong tenant completion",finish("volume",winner,"false",o=other_org),"f")
check("uncertain outcome",finish("volume",winner,"false"),"t")
check("uncertain retry blocked",claim("volume","retry"),"f")
check("second claim",claim("second"),"t")
check("tombstone",finish("second","claim","true"),"t")
check("removed retry blocked",claim("second","retry"),"f")
check("removed adoption blocked",reg("second",b,"other"),"f")
q("UPDATE artifact_worker_generations SET generation='gen2' WHERE worker_id='worker';")
check("old generation fenced after rotation",reg("new-volume",run=b,lease="other"),"f")
check("new generation cannot adopt tombstone",reg("second",run=b,lease="other",g="gen2"),"f")
check("new generation registers new resource",reg("new-volume",run=b,lease="other",g="gen2"),"t")
print(n,"assertion groups passed",flush=True)
