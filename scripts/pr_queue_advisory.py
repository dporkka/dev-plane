"""Generate the existing queue plan alongside separate exact-graph advisories."""
import argparse
import hashlib
import json
import pathlib

from pr_queue_duplicates import analyze, load_inventory
from pr_queue_inventory import validate_repo
from pr_queue_schedule import main as schedule_main


def build_advisory_plan(inventory, checkouts, out):
    inventory=pathlib.Path(inventory).resolve(strict=True)
    out=pathlib.Path(out)
    summary_path=inventory/'summary.json'
    summary=json.loads(summary_path.read_text())
    rows=summary['repositories']
    repositories={}
    for row in rows:
        repo=row['repo']
        validate_repo(repo)
        if repo.lower() in repositories:
            raise ValueError('duplicate inventory repository')
        repositories[repo.lower()]=repo
    mapping={}
    for repo,path in checkouts:
        validate_repo(repo)
        key=repo.lower()
        if key in mapping or key not in repositories:
            raise ValueError('duplicate or unknown checkout mapping')
        mapping[key]=pathlib.Path(path).resolve(strict=True)
    if not repositories or mapping.keys()!=repositories.keys():
        raise ValueError('complete explicit checkout mapping required')
    inputs=[summary_path,inventory/'priority-ancestry.json']
    inputs += [inventory/(repo.replace('/','__')+'.json') for repo in repositories.values()]
    def digests():
        return {p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in inputs}
    before=digests()
    out.mkdir(mode=0o700)
    result=[]
    for key,repo in repositories.items():
        nodes,stamp=load_inventory(inventory,repo)
        if stamp!=summary['timestamp']:
            raise ValueError('inventory changed during advisory generation')
        report=analyze(repo,nodes,mapping[key],max_heads=2000)
        report.update(capturedAt=stamp)
        filename=repo.replace('/','__')+'.duplicates.json'
        path=out/filename
        with path.open('x') as f:
            json.dump(report,f,separators=(',',':'))
            f.write('\n')
        result.append(dict(repo=repo,observed_prs=report['observed_prs'],
                           contained=len(report['contained_by']),
                           same_head_groups=len(report['same_head_groups']),
                           proofs=len(report['proofs']),report=filename,
                           sha256=hashlib.sha256(path.read_bytes()).hexdigest()))
    if digests()!=before:
        raise ValueError('inventory changed during advisory generation')
    # Preserve the existing scheduler's input and policy. Discovered positive
    # proofs remain separate; they never replace a negative or stale plan edge.
    schedule_main(inventory,out)
    if digests()!=before:
        raise ValueError('inventory changed during schedule generation')
    plan=out/'integration-plan.json'
    value=dict(capturedAt=summary['timestamp'],mutation_authorized=False,
               policy='advisory only; existing schedule evidence and policy unchanged',
               inventory_sha256=before,
               plan_sha256=hashlib.sha256(plan.read_bytes()).hexdigest(),
               repositories=result)
    with (out/'advisory-summary.json').open('x') as f:
        json.dump(value,f,indent=2)
        f.write('\n')
    return value


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--inventory',required=True)
    p.add_argument('--checkout',action='append',required=True,metavar='OWNER/REPO=PATH')
    p.add_argument('--out',required=True,help='new output directory')
    args=p.parse_args()
    pairs=[]
    for mapping in args.checkout:
        repo,sep,path=mapping.partition('=')
        if not sep or not repo or not path:
            p.error('checkout must be OWNER/REPO=PATH')
        pairs.append((repo,path))
    print(json.dumps(build_advisory_plan(args.inventory,pairs,args.out),indent=2))


if __name__=='__main__':
    main()
