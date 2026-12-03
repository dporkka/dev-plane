import concurrent.futures, hashlib, os, subprocess
c=os.environ["FIXTURE_CONTAINER"]
def q(s,role=False):
 return subprocess.check_output(["podman","exec","-i",c,"psql","-X","-v","ON_ERROR_STOP=1","-U","postgres","-Atq"],input=("SET ROLE artifact_fixture_controller;\n" if role else "")+s,text=True).strip()
def pod(*a):return subprocess.check_output(["podman",*a],text=True,stderr=subprocess.STDOUT).strip()
def deny(name,s,role=False):
 try:q(s,role)
 except subprocess.CalledProcessError: print("PASS",name,flush=True);return
 raise AssertionError(name)
def check(name,s,want,role=True):
 got=q(s,role);assert got==want,(name,got,want);print("PASS",name,flush=True)
run="00000000-0000-0000-0000-000000000001"; org="00000000-0000-0000-0000-000000000020"; repo="00000000-0000-0000-0000-000000000022"
h="a"*64
suffix=c.split("-")[-1]
clean="dp-clean-"+suffix; blocked="dp-blocked-"+suffix
image="470ab4e66a1a915004339e9623d15dc4a727215d5c4e18366be1a4006bb4002b"
def reg(r,g=1):return f"SELECT artifact_register_dispatch_volume('worker',{g},'{r}','{run}','{org}','{repo}','lease');"
def qual(r):return f"SELECT artifact_qualify_dispatch_volume('worker',1,'{r}','{run}','{org}','{repo}','lease','{h}');"
def claim(r,t,g=3):return f"SELECT artifact_begin_maintenance('worker',{g},'{r}','{run}','{org}','{repo}','{h}','{t}');"
def finish(r,t,receipt):return f"SELECT artifact_record_maintenance('worker',3,'{r}','{t}',{receipt});"
deny("restricted role cannot write registry","UPDATE artifact_resource_registry SET state='removed';",True)
deny("restricted role cannot change generation","UPDATE worker_lifecycle_state SET generation=99;",True)
check("no dispatch reservation denies allocation",reg(clean),"f")
q(f"INSERT INTO worker_dispatch_reservations VALUES ('worker','{run}',1,1,1,9999999999999,'dispatched');")
check("stale generation denied",reg(clean,2),"f")
check("allocate clean resource",reg(clean),"t")
check("allocate referenced resource",reg(blocked),"t")
# Fresh names only; never use force, never touch prior resources.
for v in (clean,blocked):
 assert subprocess.run(["podman","volume","exists",v]).returncode==1
 pod("volume","create","--label","dev-plane.fixture="+suffix,v)
ctr="dp-reference-"+suffix
pod("create","--pull=never","--network","none","--name",ctr,"--volume",blocked+":/fixture",image,"true")
q(f"UPDATE agent_runs SET status='completed' WHERE id='{run}';")
check("qualify clean",qual(clean),"t")
check("qualify referenced",qual(blocked),"t")
check("ready mode cannot claim",claim(clean,"first",1),"f")
q(f"UPDATE agent_runs SET execution_lease_token=NULL,execution_lease_expires_at=NULL WHERE id='{run}'; UPDATE worker_lifecycle_state SET mode='draining',generation=2 WHERE worker_id='worker'; UPDATE worker_lifecycle_state SET mode='maintenance',generation=3 WHERE worker_id='worker';")
check("unresolved dispatch blocks maintenance claim",claim(clean,"first"),"f")
q(f"UPDATE worker_dispatch_reservations SET status='completed' WHERE worker_id='worker' AND reservation_id='{run}';")
check("stale maintenance generation denied",claim(clean,"first",2),"f")
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
 results=list(pool.map(lambda t:q(claim(clean,t),True),["first","second"]))
assert sorted(results)==["f","t"],results
winner="first" if results[0]=="t" else "second"
print("PASS concurrent claim exclusive",flush=True)
deny("unresolved claim blocks lifecycle transition","UPDATE worker_lifecycle_state SET mode='recovering',generation=4 WHERE worker_id='worker';")
check("claim survives disconnected client",claim(clean,"retry"),"f")
check("wrong receipt token rejected",finish(clean,"wrong","NULL"),"f")
removed=pod("volume","rm",clean)
assert removed==clean
assert subprocess.run(["podman","volume","exists",clean]).returncode==1
receipt=hashlib.sha256(("removed:"+clean).encode()).hexdigest()
check("non-force removal receipt",finish(clean,winner,"'"+receipt+"'"),"t")
check("receipt replay denied",finish(clean,winner,"'"+receipt+"'"),"f")
check("claim referenced resource",claim(blocked,"blocked"),"t")
assert subprocess.run(["podman","volume","rm",blocked],capture_output=True).returncode!=0
assert subprocess.run(["podman","volume","exists",blocked]).returncode==0
print("PASS actual referenced volume preserved",flush=True)
check("record uncertain outcome",finish(blocked,"blocked","NULL"),"t")
check("uncertain claim cannot retry",claim(blocked,"retry"),"f")
deny("uncertain blocks generation rotation","UPDATE worker_lifecycle_state SET mode='recovering',generation=4 WHERE worker_id='worker';")
# Test-owned fixture teardown only, not a registry-authorized retry.
pod("rm",ctr);pod("volume","rm",blocked)
print("PASS disposable fixture teardown",flush=True)
