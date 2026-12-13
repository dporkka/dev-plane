"""Read-only exact-head duplicate discovery from a completed PR inventory.

The graph is evidence, not permission to close or merge a PR. Descendants may
revert or alter ancestor changes. No remote fetching or GitHub mutation.
"""
import argparse
import collections
import datetime
import json
import os
import pathlib
import subprocess

from pr_queue_inventory import SHA, validate_repo


def load_inventory(path, repo):
    validate_repo(repo)
    path = pathlib.Path(path)
    summary = json.loads((path / 'summary.json').read_text())
    timestamp = summary['timestamp']
    if datetime.datetime.fromisoformat(timestamp).tzinfo is None:
        raise ValueError('inventory timestamp requires timezone')
    rows = [r for r in summary['repositories'] if r['repo'].lower() == repo.lower()]
    if len(rows) != 1:
        raise ValueError('repository missing or ambiguous in completed inventory')
    row = rows[0]
    validate_repo(row['repo'])
    data = json.loads((path / (row['repo'].replace('/', '__') + '.json')).read_text())
    if data['summary'] != row or type(row['count']) is not int or row['count'] != len(data['nodes']):
        raise ValueError('incomplete or mismatched inventory')
    return data['nodes'], timestamp


def analyze(repo, nodes, checkout, *, max_heads=500, max_commits=250000):
    validate_repo(repo)
    if type(max_heads) is not int or type(max_commits) is not int or not (
            1 <= max_heads <= 2000 and 1 <= max_commits <= 1000000):
        raise ValueError('invalid graph limits')
    checkout = pathlib.Path(checkout).resolve(strict=True)
    env = {k:v for k,v in os.environ.items() if not k.startswith('GIT_')}
    env.update(GIT_NO_LAZY_FETCH='1', GIT_TERMINAL_PROMPT='0')
    def git(*args, input=None):
        try:
            return subprocess.check_output(
                ['git','--no-replace-objects','-C',str(checkout),*args],
                input=input, text=True, stderr=subprocess.PIPE, env=env, timeout=90).strip()
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired) as error:
            raise ValueError('local Git graph unavailable or incomplete') from error

    urls = git('config','--get-all','remote.origin.url').splitlines()
    expected = {prefix+repo.lower()+suffix for prefix in (
        'https://github.com/','git@github.com:','ssh://git@github.com/') for suffix in ('','.git')}
    if len(urls) != 1 or urls[0].lower() not in expected:
        raise ValueError('local repository origin mismatch')
    if git('rev-parse','--is-shallow-repository') != 'false':
        raise ValueError('shallow graph cannot prove complete ancestry')
    grafts = pathlib.Path(git('rev-parse','--git-path','info/grafts'))
    if not grafts.is_absolute():
        grafts = checkout / grafts
    if grafts.exists():
        raise ValueError('grafted graph is not admissible')

    if not isinstance(nodes,list) or len(nodes)>max_heads:
        raise ValueError('invalid inventory or head limit exceeded')
    groups = collections.defaultdict(list)
    by = {}
    for n in nodes:
        number = n.get('number')
        if type(number) is not int or number < 1 or number in by:
            raise ValueError('invalid or duplicate PR number')
        for key in ('head','base_sha'):
            if not isinstance(n.get(key),str) or not SHA.fullmatch(n[key]):
                raise ValueError('invalid exact SHA')
        for key in ('head_repo','base_repo'):
            validate_repo(n.get(key))
        if n['base_repo'].lower()!=repo.lower() or not all(
                isinstance(n.get(k),str) and n[k] for k in ('base','head_branch')):
            raise ValueError('invalid repository or ref identity')
        by[number] = n
        groups[n['head']].append(number)
    heads = sorted(groups)
    for ids in groups.values():
        ids.sort()
    bits = {h:1<<i for i,h in enumerate(heads)}
    seen = {}
    masks = dict(bits)
    if heads:
        # One bounded traversal; topological order guarantees each child is
        # visited before its parents, even for merges and equal timestamps.
        rows = git('rev-list','--topo-order','--parents',
                   '--max-count='+str(max_commits+1),'--stdin',
                   input='\n'.join(heads)+'\n').splitlines()
        if len(rows)>max_commits:
            raise ValueError('commit graph limit exceeded')
        for row in rows:
            commit,*parents = row.split()
            if commit in seen or not SHA.fullmatch(commit):
                raise ValueError('invalid Git graph')
            mask = masks.pop(commit,0)
            seen[commit] = True
            if commit in bits:
                bits[commit] = mask
            for p in parents:
                if p in seen or not SHA.fullmatch(p):
                    raise ValueError('invalid topological graph')
                masks[p] = masks.get(p,0)|mask
        if masks or not set(heads)<=seen.keys():
            raise ValueError('missing exact head or incomplete graph')

    contained=[]; proofs=[]; maximal=[]
    for i,h in enumerate(heads):
        descendant_heads=[d for j,d in enumerate(heads) if i!=j and bits[h]&(1<<j)]
        descendants=sorted(n for d in descendant_heads for n in groups[d])
        if not descendants:
            maximal.append(dict(head=h,numbers=groups[h]))
        for n in groups[h]:
            if descendants:
                contained.append(dict(number=n,head=h,descendants=descendants))
            for child in descendants:
                proofs.append(dict(repo=repo,parent=n,child=child,parent_sha=h,
                                   child_sha=by[child]['head'],verified_ancestor=True))
    return dict(repo=repo,observed_prs=len(nodes),unique_heads=len(heads),graph_commits=len(seen),
                same_head_groups=sorted([dict(head=h,numbers=ids) for h,ids in groups.items()
                                        if len(ids)>1],key=lambda x:x['numbers']),
                maximal_head_groups=sorted(maximal,key=lambda x:x['numbers']),
                contained_by=sorted(contained,key=lambda x:x['number']),
                proofs=sorted(proofs,key=lambda x:(x['parent'],x['child'])),
                mutation_authorized=False,
                policy='review candidates only; ancestry is not semantic equivalence; refresh exact refs, review, CI and admission before any mutation')


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--inventory',required=True)
    parser.add_argument('--repo',required=True)
    parser.add_argument('--checkout',required=True,help='complete local Git repository with exact head objects')
    parser.add_argument('--out',required=True,help='new report file; existing file is never overwritten')
    args=parser.parse_args()
    nodes,stamp=load_inventory(args.inventory,args.repo)
    result=dict(analyze(args.repo,nodes,args.checkout),capturedAt=stamp)
    with pathlib.Path(args.out).open('x') as f:
        json.dump(result,f,indent=2)
        f.write('\n')


if __name__=='__main__':
    main()
