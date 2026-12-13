"""Read-only GitHub PR inventory for pr_queue_schedule.py.

Adapted from the previously exercised portfolio inventory collector. Captures
complete paginated observations; branch matches are candidates, not ancestry
proofs. A new output directory is required, and summary.json is written last.
"""
import argparse
import collections
import concurrent.futures
import datetime
import json
import pathlib
import re
import subprocess

QUERY = """query($owner:String!,$name:String!,$endCursor:String){
 repository(owner:$owner,name:$name){nameWithOwner
 pullRequests(states:OPEN,first:100,after:$endCursor,
 orderBy:{field:CREATED_AT,direction:ASC}){
 totalCount pageInfo{hasNextPage endCursor}
 nodes{number title url isDraft headRefName headRefOid baseRefName baseRefOid
 headRepository{nameWithOwner} baseRepository{nameWithOwner}}}}}"""
REPO = re.compile(r'[A-Za-z0-9-]+/[A-Za-z0-9_.-]+')
SHA = re.compile(r'[a-f0-9]{40}')
IDENTITY_KEYS = ('head','head_repo','head_branch','base','base_sha','base_repo')

def validate_repo(repo):
    if not isinstance(repo,str) or not REPO.fullmatch(repo) or repo.split('/')[1] in ('.','..'):
        raise ValueError('invalid repository identity')

def fetch_pages(repo):
    validate_repo(repo)
    owner,name=repo.split('/')
    raw=subprocess.check_output(['gh','api','graphql','--paginate','--slurp',
        '-f','query='+QUERY,'-f','owner='+owner,'-f','name='+name],timeout=90)
    return json.loads(raw)

def parse_pages(repo,pages):
    validate_repo(repo)
    if not isinstance(pages,list) or not pages:
        raise ValueError('missing inventory pages')
    nodes=[]; counts=set(); seen=set(); cursors=set()
    try:
        for i,p in enumerate(pages):
            if p.get('errors'): raise ValueError('GraphQL errors')
            r=p['data']['repository']
            if r['nameWithOwner'].lower()!=repo.lower():
                raise ValueError('wrong repository')
            g=r['pullRequests']; count=g['totalCount']; info=g['pageInfo']
            if type(count) is not int or count<0 or type(info['hasNextPage']) is not bool:
                raise ValueError('invalid pagination')
            counts.add(count)
            more=i<len(pages)-1
            if info['hasNextPage']!=more: raise ValueError('incomplete pagination')
            if more:
                cursor=info['endCursor']
                if not isinstance(cursor,str) or not cursor or cursor in cursors or not g['nodes']:
                    raise ValueError('invalid pagination cursor')
                cursors.add(cursor)
            for n in g['nodes']:
                number=n['number']; head=n['headRefOid']; base=n['baseRefOid']
                hr=n['headRepository']['nameWithOwner']; br=n['baseRepository']['nameWithOwner']
                hf=n['headRefName']; bf=n['baseRefName']; draft=n['isDraft']
                validate_repo(hr); validate_repo(br)
                if (type(number) is not int or number<1 or number in seen or
                    not isinstance(head,str) or not SHA.fullmatch(head) or not isinstance(base,str) or not SHA.fullmatch(base) or
                    br.lower()!=repo.lower() or not isinstance(hf,str) or not hf or
                    not isinstance(bf,str) or not bf or type(draft) is not bool):
                    raise ValueError('invalid or duplicate PR identity')
                seen.add(number)
                nodes.append(dict(number=number,head=head,head_repo=hr,head_branch=hf,
                    base=bf,base_sha=base,base_repo=br,draft=draft,title=n['title'],url=n['url'],parents=[]))
    except (KeyError,TypeError,AttributeError) as error:
        raise ValueError('missing inventory identity or pagination fields') from error
    if len(counts)!=1 or len(nodes)!=next(iter(counts)):
        raise ValueError('inconsistent inventory total')
    bybranch=collections.defaultdict(list)
    for n in nodes: bybranch[n['head_repo'].lower(),n['head_branch']].append(n)
    for n in nodes:
        n['parents']=sorted(p['number'] for p in bybranch[n['base_repo'].lower(),n['base']] if p['number']!=n['number'])
    return nodes

def capture(repos,out,prior=None):
    repos=list(repos)
    for repo in repos: validate_repo(repo)
    names=[r.replace('/','__').lower() for r in repos]
    if not repos or len(names)!=len(set(names)): raise ValueError('empty or duplicate repository identities')
    out=pathlib.Path(out); out.mkdir(mode=0o700)
    start=datetime.datetime.now(datetime.timezone.utc).isoformat()
    def collect(repo):
        pages=fetch_pages(repo)
        return repo,parse_pages(repo,pages),len(pages)
    with concurrent.futures.ThreadPoolExecutor(max_workers=3) as ex:
        results=list(ex.map(collect,repos))
    rows=[]; proofs=[]
    if prior is not None:
        prior=pathlib.Path(prior)
        old_summary=json.loads((prior/'summary.json').read_text())
        old_repos={r['repo'].lower():r['repo'] for r in old_summary['repositories']}
        old_evidence=json.loads((prior/'priority-ancestry.json').read_text())
    for repo,nodes,pages in results:
        if prior is not None and repo.lower() in old_repos:
            old_repo=old_repos[repo.lower()]
            old={n['number']:n for n in json.loads((prior/(old_repo.replace('/','__')+'.json')).read_text())['nodes']}
            by={n['number']:n for n in nodes}
            def unchanged(n):
                return n in old and n in by and all(old[n][k]==by[n][k] for k in IDENTITY_KEYS)
            for e in old_evidence:
                if (e['repo'].lower()==repo.lower() and unchanged(e['parent']) and unchanged(e['child'])
                    and e.get('parent_sha')==by[e['parent']]['head'] and e.get('child_sha')==by[e['child']]['head']
                    and type(e.get('verified_ancestor')) is bool):
                    proofs.append(dict(e,repo=repo))
        row=dict(repo=repo,count=len(nodes),drafts=sum(n['draft'] for n in nodes),
            dependencies=sum(bool(n['parents']) for n in nodes),
            unresolved=sum(n['base']!='main' and not n['parents'] for n in nodes),pages=pages)
        rows.append(row)
        (out/(repo.replace('/','__')+'.json')).write_text(json.dumps(dict(summary=row,nodes=nodes),indent=2)+'\n')
    (out/'priority-ancestry.json').write_text(json.dumps(proofs,indent=2)+'\n')
    result=dict(timestamp=start,finishedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(),
        scope='complete open PR pagination, non-atomic capture; ancestry proofs carried only for unchanged identities',repositories=rows)
    (out/'summary.json').write_text(json.dumps(result,indent=2)+'\n')
    return result

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--repo',action='append',required=True,help='explicit owner/repository, repeatable')
    parser.add_argument('--out',required=True,help='new inventory directory')
    parser.add_argument('--prior',help='optional previous complete inventory with immutable ancestry proofs')
    args=parser.parse_args()
    result=capture(args.repo,args.out,args.prior)
    print(json.dumps(result,indent=2))

if __name__=='__main__': main()
