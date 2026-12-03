"""Advisory placement for pre-authenticated worker observations.

This module does not authenticate a report, reserve resources, start a job,
or authorize maintenance. The scheduler must revalidate host admission under
the selected executor's canonical lease before launch.
"""
from collections import Counter
from math import isfinite
from policy import placement

def _metric(value):
    return type(value) in (int, float) and 0 <= value <= 2**53 and isfinite(value)

def rank(workers, cpu, ram, free, now, max_age):
    """Return deterministic eligible worker IDs, never an admission grant."""
    if not all(_metric(v) for v in (cpu, ram, free, now, max_age)) or max_age <= 0:
        return []
    if not isinstance(workers, (list, tuple)) or not all(isinstance(w, dict) for w in workers):
        return []
    def identity(w):
        name = w.get("name")
        return name if isinstance(name, str) and name and name == name.strip() else None
    counts = Counter(identity(w) for w in workers)
    candidates = []
    for w in workers:
        name = identity(w)
        if name is None or counts[name] != 1 or w.get("admitted") is not True:
            continue
        observed = w.get("observed_at")
        if not _metric(observed) or observed > now or now - observed > max_age:
            continue
        if not all(_metric(w.get(k)) for k in ("cpu", "ram", "free", "locality")):
            continue
        candidates.append(w)
    return placement(candidates, cpu, ram, free)
