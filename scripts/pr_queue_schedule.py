"""Read-only offline integration ordering; never authorizes a merge."""
import collections, datetime, heapq, json, pathlib, re, sys
def schedule(nodes, evidence):
    by={n['number']:n for n in nodes}
    if len(by)!=len(nodes):raise ValueError('duplicate node')
    edges={}
    for e in evidence:
        p,c=e['parent'],e['child']
        if p in by and c in by and e.get('parent_sha')==by[p]['head'] and e.get('child_sha')==by[c]['head'] and 'verified_ancestor' in e:
            edges[p,c]=e['verified_ancestor']
    parents={n: set(x['parents']) for n,x in by.items()}
    children=collections.defaultdict(set)
    for n,ps in parents.items():
        if not ps<=by.keys():raise ValueError('missing parent')
        for p in ps:children[p].add(n)
    indegree={n:len(ps) for n,ps in parents.items()}
    heap=[n for n,k in indegree.items() if k==0];heapq.heapify(heap)
    out=[];depth={};actions={}
    contained=collections.defaultdict(list)
    for (p,c),verified in edges.items():
        if verified is True and p not in parents[c] and by[p]['base']=='main' and by[c]['base']=='main':
            contained[p].append(c)
    while heap:
        n=heapq.heappop(heap);x=by[n];ps=parents[n]
        depth[n]=max((depth[p]+1 for p in ps),default=0)
        if len(ps)>1:action='resolve-ambiguous-parent'
        elif ps:
            p=next(iter(ps));status=edges.get((p,n))
            if status is False:action='reconcile-divergence'
            elif actions[p] in {'resolve-base','reconcile-divergence','resolve-ambiguous-parent','blocked-by-parent'}:action='blocked-by-parent'
            else:action='wait-parent' if status is True else 'verify-ancestry'
        elif x['base']!='main':action='resolve-base'
        elif contained[n]:action='review-convergence'
        else:action='qualify-draft' if x['draft'] else 'verify-release-gates'
        actions[n]=action
        out.append(dict(number=n,head=x['head'],base=x['base'],parents=sorted(ps),depth=depth[n],action=action,draft=x['draft'],contained_by=sorted(contained[n])))
        for c in children[n]:
            indegree[c]-=1
            if indegree[c]==0:heapq.heappush(heap,c)
    return dict(ordered=out,cycle_or_blocked=sorted(set(by)-depth.keys()))
def bind_source(repo,nodes,result,captured_at):
    # Never stamp an old inventory with the current wall clock.
    try:
        captured=datetime.datetime.fromisoformat(captured_at.replace('Z','+00:00'))
        if captured.tzinfo is None: raise ValueError('missing timezone')
    except (ValueError,AttributeError,TypeError) as error:
        raise ValueError('invalid inventory capture timestamp') from error
    by={n['number']:n for n in nodes}
    if len(by)!=len(nodes): raise ValueError('duplicate source PR')
    for n in nodes:
        if (not isinstance(n.get('base_repo'),str) or n['base_repo'].lower()!=repo.lower() or not re.fullmatch(r'[a-f0-9]{40}',n.get('base_sha') or '') or
            not re.fullmatch(r'[a-f0-9]{40}',n.get('head') or '') or
            not all(isinstance(n.get(k),str) and n[k] for k in ('base','head_repo','head_branch'))):
            raise ValueError('invalid source PR identity')
    ordered=[]
    for row in result['ordered']:
        n=by[row['number']]
        if row['head']!=n['head'] or row['base']!=n['base']: raise ValueError('plan/source identity mismatch')
        ordered.append(dict(row,baseSha=n['base_sha'],baseRepo=n['base_repo'],headRepo=n['head_repo'],headRef=n['head_branch']))
    return dict(result,ordered=ordered,generatedAt=captured_at)
def main(src,dest):
    src=pathlib.Path(src);dest=pathlib.Path(dest)
    evidence=json.loads((src/'priority-ancestry.json').read_text())
    summary=json.loads((src/'summary.json').read_text())
    totals=collections.Counter(); all_repos=[]
    for r in summary['repositories']:
        repo=r['repo']
        data=json.loads((src/(repo.replace('/','__')+'.json')).read_text())
        result=bind_source(repo,data['nodes'],schedule(data['nodes'],[e for e in evidence if e['repo']==repo]),summary['timestamp'])
        counts=collections.Counter(x['action'] for x in result['ordered'])
        counts['cycle-or-blocked']=len(result['cycle_or_blocked'])
        assert sum(counts.values())==len(data['nodes'])
        totals.update(counts)
        all_repos.append(dict(repo=repo,counts=dict(counts),**result))
        print(repo,dict(counts),flush=True)
    (dest/'integration-plan.json').write_text(json.dumps(dict(source=str(src),generatedAt=summary['timestamp'],policy='planning only; refresh refs, required CI, review, admission and deployment policy before any mutation',totals=dict(totals),repositories=all_repos),indent=2)+'\n')
    print('TOTAL',dict(totals),flush=True)
if __name__=='__main__':main(*sys.argv[1:])
