"""Disposable PostgreSQL-only reservation characterization; no production connections."""
import concurrent.futures, os, re, subprocess, sys
name=os.environ["FACTORY_REPAIR_FIXTURE_CONTAINER"]
if not re.fullmatch(r"factory-repair-qualification-[A-Za-z0-9_-]{1,64}",name):
 raise SystemExit("invalid fixture container name")
label=subprocess.check_output(["podman","inspect","--format",'{{index .Config.Labels "io.devplane.fixture"}}',name],text=True).strip()
network=subprocess.check_output(["podman","inspect","--format","{{.HostConfig.NetworkMode}}",name],text=True).strip()
if label!="repair-reservation-v1" or network!="none":
 raise SystemExit("refusing non-disposable or networked container")
def sql(stmt,ok=True):
 p=subprocess.run(['podman','exec','-i',name,'psql','-X','-v','ON_ERROR_STOP=1','-U','postgres','-d','factory_repair_test','-Atq'],input=stmt,text=True,capture_output=True,timeout=15)
 if (p.returncode==0)!=ok:
  raise AssertionError(f'exit={p.returncode}, expected ok={ok}: {p.stdout} {p.stderr}')
 return p.stdout.strip() if ok else p.stderr.strip()
def reserve(tenant='tenant-a',repo='fixture/repo',work='work-1',head='a',generation=1,holder='holder-a',attempt='attempt-1',evidence='b',failure='tests_failed',ok=True):
 # All values are synthetic fixed fixture literals, not user inputs.
 return sql(f"SELECT * FROM repair_qualification.reserve('{tenant}','{repo}','{work}',repeat('{head}',40),{generation},'{holder}','pipeline-1','run-1','job-1','{attempt}',repeat('{evidence}',64),'{failure}');",ok)
def count(tenant='tenant-a',work='work-1'):
 return sql(f"SELECT count(*) FROM repair_qualification.reservations WHERE tenant='{tenant}' AND work_item='{work}';")
def check(label,condition):
 if not condition: raise AssertionError(label)
 print('PASS',label,flush=True)
if sys.argv[1]=='red':
 print(reserve(),flush=True)
elif sys.argv[1]=='green':
 with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
  outcomes=list(ex.map(lambda _: reserve(),range(8)))
 check('8 concurrent calls return one stable reservation',len({x.split('|')[0] for x in outcomes})==1 and sum(x.endswith('|t') for x in outcomes)==1 and sum(x.endswith('|f') for x in outcomes)==7)
 check('exactly one persisted row',count()=='1')
 check('same identity replays without new reservation',reserve().endswith('|f') and count()=='1')
 check('conflicting attempt rejected','reservation conflict' in reserve(attempt='attempt-2',ok=False))
 check('conflicting evidence rejected','reservation conflict' in reserve(evidence='c',ok=False))
 check('stale generation rejected','invalid or expired claim' in reserve(generation=2,ok=False))
 check('wrong head rejected','invalid or expired claim' in reserve(head='d',ok=False))
 check('wrong holder rejected','invalid or expired claim' in reserve(holder='wrong',ok=False))
 check('unknown tenant rejected','invalid or expired claim' in reserve(tenant='unknown',ok=False))
 check('foreign tenant cannot reuse holder','invalid or expired claim' in reserve(tenant='tenant-b',ok=False))
 check('separate tenant has its own reservation',reserve(tenant='tenant-b',holder='holder-b').endswith('|t') and count('tenant-b')=='1')
 for failure in ('passed','infrastructure_failed','canceled','security_failed','unknown'):
  check(f'{failure} rejected','invalid repair observation' in reserve(failure=failure,ok=False))
 check('expired claim rejected','invalid or expired claim' in reserve(work='work-expired',ok=False))
 check('inactive claim rejected','invalid or expired claim' in reserve(work='work-inactive',ok=False))
 check('zero spend and no execution authority',sql("SELECT bool_and(max_spend_microusd=0 AND NOT execution_authorized) FROM repair_qualification.reservations")=='t')
 check('bounded reservation deadline',sql("SELECT bool_and(expires_at <= created_at+interval '5 minutes') FROM repair_qualification.reservations")=='t')
elif sys.argv[1]=='restart':
 check('restart preserves both reservations',count()=='1' and count('tenant-b')=='1')
 check('restart exact replay is not fresh',reserve().endswith('|f'))
 check('restart conflicting attempt remains denied','reservation conflict' in reserve(attempt='attempt-2',ok=False))
 sql("UPDATE repair_qualification.claims SET active=false WHERE tenant='tenant-a' AND work_item='work-1';")
 check('revocation after restart denies replay','invalid or expired claim' in reserve(ok=False))
 check('revocation preserves original evidence',count()=='1')
else: raise SystemExit(2)
