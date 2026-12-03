"""Read-only candidate planning. Never deletes files or grants admission."""
from math import isfinite
def metric(n):
    return type(n) in (int,float) and isfinite(n) and n>=0
def placement(workers,cpu,ram,free):
    if not all(metric(x) for x in (cpu,ram,free)): return []
    candidates=[]
    for w in workers:
        if w.get("admitted") is not True: continue
        if not isinstance(w.get("name"),str) or not w["name"]: continue
        if not all(metric(w.get(k)) for k in ("cpu","ram","free","locality")): continue
        if w["cpu"]<cpu or w["ram"]<ram or w["free"]<free: continue
        candidates.append(w)
    return [w["name"] for w in sorted(candidates,key=lambda w:(-w["locality"],-w["ram"],-w["cpu"],-w["free"],w["name"]))]
def retention(items,budget):
    if not metric(budget) or not all(metric(x.get("bytes")) for x in items): return []
    total=sum(x["bytes"] for x in items)
    candidates=[]
    for x in items:
        if x.get("verified") is not True or x.get("active") is not False or x.get("protected") is not False: continue
        if x.get("kind") not in {"cargo-incremental","pnpm-dlx","isolated-container-cache"}: continue
        if not metric(x.get("age_days")) or x["age_days"]<14: continue
        if not isinstance(x.get("id"),str) or not x["id"]: continue
        candidates.append(x)
    ids=[x.get("id") for x in items]
    if len(ids)!=len(set(ids)): return []
    result=[]
    for x in sorted(candidates,key=lambda x:(-x["age_days"],-x["bytes"],x["id"])):
        if total<=budget: break
        result.append(x["id"]);total-=x["bytes"]
    return result
