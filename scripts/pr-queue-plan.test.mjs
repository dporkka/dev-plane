import assert from 'node:assert/strict';
import test from 'node:test';
import { attachIntegrationPlan } from './pr-queue-report.mjs';
const head='a'.repeat(40);
const other='b'.repeat(40);
const item=(number,sha=head)=>({number,head:sha});
const report=(...priority)=>({reports:[{repo:'acme/a',priority}]});
const repo=(ordered,cycle_or_blocked=[])=>({repo:'acme/a',ordered,cycle_or_blocked});
const entry=(number,action,sha=head)=>({number,head:sha,action,parents:[],depth:0,contained_by:[]});
test('matches exact head and repository without changing original data',()=>{
 const input=report(item(1));
 const out=attachIntegrationPlan(input,{repositories:[repo([entry(1,'verify-ancestry')])]});
 assert.equal(out.reports[0].priority[0].integrationAction,'verify-ancestry');
 assert.equal(input.reports[0].priority[0].integrationAction,undefined);
});
test('stale head and missing node never imply ready',()=>{
 const out=attachIntegrationPlan(report(item(1),item(2)),{repositories:[repo([entry(1,'verify-release-gates',other)])]});
 assert.deepEqual(out.reports[0].priority.map(x=>x.integrationAction),['stale-plan-head','not-in-plan']);
});
test('cycle entries with no exact SHA are held for refresh',()=>{
 const out=attachIntegrationPlan(report(item(3)),{repositories:[repo([],[3])]});
 assert.equal(out.reports[0].priority[0].integrationAction,'cycle-plan-needs-refresh');
});
test('repository identity is scoped',()=>{
 const out=attachIntegrationPlan(report(item(1)),{repositories:[{...repo([entry(1,'verify-release-gates')]),repo:'acme/b'}]});
 assert.equal(out.reports[0].priority[0].integrationAction,'not-in-plan');
});
test('duplicate repositories and PR records are rejected',()=>{
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([]),repo([])]}),/duplicate/i);
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([entry(1,'wait-parent'),entry(1,'verify-ancestry')])]}),/duplicate/i);
});
test('invalid action and SHA are rejected',()=>{
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([entry(1,'merge-now')])]}),/invalid/i);
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([entry(1,'wait-parent','not-sha')])]}),/invalid/i);
});
test('cyclic and ordered overlap fails closed',()=>{
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([entry(1,'wait-parent')],[1])]}),/duplicate/i);
});

test('reports unique transitive blocked descendants for exact-head roots, without double counting diamond paths',()=>{
 const rows=[entry(1,'resolve-base'), {...entry(2,'blocked-by-parent'),parents:[1]}, {...entry(3,'blocked-by-parent'),parents:[1]}, {...entry(4,'blocked-by-parent'),parents:[2,3]}];
 const out=attachIntegrationPlan(report(item(1),item(2),item(3),item(4)),{repositories:[repo(rows)]});
 assert.deepEqual(out.reports[0].integrationRoots,[{number:1,head,action:'resolve-base',blockedDescendants:[2,3,4]}]);
});
test('stale and missing intermediate heads cannot inflate exact-head root attribution',()=>{
 const rows=[entry(1,'resolve-base'), {...entry(2,'blocked-by-parent'),parents:[1]}, {...entry(3,'blocked-by-parent'),parents:[2]}, {...entry(4,'blocked-by-parent'),parents:[1]}, {...entry(5,'blocked-by-parent'),parents:[4]}];
 const out=attachIntegrationPlan(report(item(1),item(2,other),item(3),item(5)),{repositories:[repo(rows)]});
 assert.deepEqual(out.reports[0].integrationRoots,[]);
});
test('cyclic or malformed parent edges fail closed rather than create a root recommendation',()=>{
 assert.throws(()=>attachIntegrationPlan(report(item(1),item(2)),{repositories:[repo([{...entry(1,'resolve-base'),parents:[2]},{...entry(2,'blocked-by-parent'),parents:[1]}])]}),/parent|cycle/i);
 assert.throws(()=>attachIntegrationPlan(report(item(1)),{repositories:[repo([{...entry(1,'resolve-base'),parents:[999]}])]}),/parent/i);
});
test('does not attribute through a nonblocked successor',()=>{
 const rows=[entry(1,'resolve-base'), {...entry(2,'verify-release-gates'),parents:[1]}, {...entry(3,'blocked-by-parent'),parents:[2]}];
 const out=attachIntegrationPlan(report(item(1),item(2),item(3)),{repositories:[repo(rows)]});
 assert.deepEqual(out.reports[0].integrationRoots,[]);
});

const stamp='2026-12-02T23:00:00.000Z';
const baseSha='c'.repeat(40);
const baseIdentity={base:'main',baseSha,baseRepo:'acme/a',headRepo:'acme/a',headRef:'topic',draft:false};
const bound=(number,action,parents=[])=>({...entry(number,action),...baseIdentity,parents});
const observed=(number,overrides={})=>({...item(number),...baseIdentity,...overrides});
const fresh=(rows)=>({generatedAt:stamp,reports:[{repo:'acme/a',priority:rows}]});
const planFor=(rows)=>({generatedAt:stamp,repositories:[repo(rows)]});
test('fresh base-bound roots require exact base and repository identities',()=>{
 const input=fresh([observed(1),observed(2)]);
 const plan=planFor([bound(1,'resolve-base'),bound(2,'blocked-by-parent',[1])]);
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1),observed(2,{baseRepo:'acme/b'})]),plan,{requireFresh:true,now:new Date(stamp)}),/identity/i);
 const out=attachIntegrationPlan(input,plan,{requireFresh:true,now:new Date(stamp)});
 assert.equal(out.reports[0].integrationRoots[0].blockedDescendants.length,1);
 for(const mutation of [{baseSha:other},{base:'another'},{headRepo:'acme/b'},{headRef:'other'}]){
  const mismatch=attachIntegrationPlan(fresh([observed(1),observed(2,mutation)]),plan,{requireFresh:true,now:new Date(stamp)});
  assert.equal(mismatch.reports[0].priority[1].integrationAction,'stale-plan-identity');
  assert.deepEqual(mismatch.reports[0].integrationRoots,[]);
 }
});
test('fresh mode rejects expired, future and legacy snapshots',()=>{
 const input=fresh([observed(1)]);
 const plan=planFor([bound(1,'resolve-base')]);
 assert.throws(()=>attachIntegrationPlan(input,plan,{requireFresh:true,now:new Date('2026-12-02T23:16:00Z')}),/fresh|timestamp/i);
 assert.throws(()=>attachIntegrationPlan(input,plan,{requireFresh:true,now:new Date('2026-12-02T22:59:00Z')}),/fresh|timestamp/i);
 assert.throws(()=>attachIntegrationPlan(input,{repositories:plan.repositories},{requireFresh:true,now:new Date(stamp)}),/fresh|timestamp/i);
});
test('fresh mode rejects missing or malformed base identity and duplicate observations',()=>{
 const plan=planFor([bound(1,'resolve-base')]);
 assert.throws(()=>attachIntegrationPlan(fresh([item(1)]),plan,{requireFresh:true,now:new Date(stamp)}),/identity/i);
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1),observed(1)]),plan,{requireFresh:true,now:new Date(stamp)}),/duplicate/i);
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1)]),planFor([{...bound(1,'resolve-base'),baseSha:'bad'}]),{requireFresh:true,now:new Date(stamp)}),/identity/i);
});

test('GitHub repository spelling is case-insensitive but git refs remain exact',()=>{
 const data={generatedAt:stamp,reports:[{repo:'ACME/A',priority:[observed(1,{baseRepo:'ACME/A',headRepo:'ACME/A'}),observed(2)]}]};
 const plan=planFor([bound(1,'resolve-base'),bound(2,'blocked-by-parent',[1])]);
 const opts={requireFresh:true,now:new Date(stamp)};
 const out=attachIntegrationPlan(data,plan,opts);
 assert.deepEqual(out.reports[0].integrationRoots[0].blockedDescendants,[2]);
 const changed={...data,reports:[{...data.reports[0],priority:[observed(1),observed(2,{headRef:'Topic'})]}]};
 assert.equal(attachIntegrationPlan(changed,plan,opts).reports[0].priority[1].integrationAction,'stale-plan-identity');
});
test('case-variant duplicate repository plans and inventories fail closed',()=>{
 const opts={requireFresh:true,now:new Date(stamp)};
 const p=planFor([bound(1,'resolve-base')]);
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1)]),{...p,repositories:[...p.repositories,{...p.repositories[0],repo:'ACME/A'}]},opts),/duplicate/i);
 const a=fresh([observed(1)]);
 assert.throws(()=>attachIntegrationPlan({...a,reports:[...a.reports,{...a.reports[0],repo:'ACME/A'}]},p,opts),/duplicate/i);
});

test('real scheduler emits identities consumed by the strict reporter', async ()=>{
 const {spawnSync}=await import('node:child_process');
 const {fileURLToPath}=await import('node:url');
 const cwd=fileURLToPath(new URL('.',import.meta.url));
 const n1={number:1,head,base:'not-main',base_sha:baseSha,base_repo:'acme/a',head_repo:'acme/a',head_branch:'topic',parents:[],draft:true};
 const n2={...n1,number:2,base:'topic',base_sha:head,head_branch:'child',parents:[1]};
 const input={nodes:[n1,n2],stamp};
 const r=spawnSync('python3',['-c','import json,sys; from pr_queue_schedule import schedule,bind_source; d=json.load(sys.stdin); n=d["nodes"]; print(json.dumps({"generatedAt":d["stamp"],"repositories":[dict(repo="acme/a",**bind_source("acme/a",n,schedule(n,[]),d["stamp"]))]}))'],{cwd,input:JSON.stringify(input),encoding:'utf8',env:{...process.env,PYTHONDONTWRITEBYTECODE:'1'}});
 assert.equal(r.status,0,r.stderr);
 const plan=JSON.parse(r.stdout);
 const data=fresh([observed(1,{base:'not-main',draft:true}),observed(2,{base:'topic',baseSha:head,headRef:'child',draft:true})]);
 const result=attachIntegrationPlan(data,plan,{requireFresh:true,now:new Date(stamp)});
 assert.deepEqual(result.reports[0].integrationRoots[0].blockedDescendants,[2]);
});

test('strict plans reject draft-state changes even when head and base identities are unchanged',()=>{
 const planned={...bound(1,'verify-release-gates'),draft:false};
 const plan=planFor([planned]);
 const options={requireFresh:true,now:new Date(stamp)};
 const ready=attachIntegrationPlan(fresh([observed(1,{draft:false})]),plan,options);
 assert.equal(ready.reports[0].priority[0].integrationAction,'verify-release-gates');
 const draft=attachIntegrationPlan(fresh([observed(1,{draft:true})]),plan,options);
 assert.equal(draft.reports[0].priority[0].integrationAction,'stale-plan-identity');
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1,{draft:undefined})]),plan,options),/identity/i);
 assert.throws(()=>attachIntegrationPlan(fresh([observed(1)]),planFor([{...planned,draft:undefined}]),options),/identity/i);
});
