"""Offline Go incident-to-regression proposals; never verification authority."""
import argparse
import hashlib
import json
import re
from pathlib import Path

MAX_MANIFEST = 64 * 1024
MAX_LOG = 4 * 1024 * 1024
TEST = r"Test[A-Za-z0-9_]+"
PACKAGE = r"[A-Za-z0-9_][A-Za-z0-9_./-]{0,255}"
GIT_SHA = r"[0-9a-f]{40}"
DIGEST = r"[0-9a-f]{64}"


def _sha(raw):
    return hashlib.sha256(raw).hexdigest()


def _unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate manifest key")
        result[key] = value
    return result


def _match(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def _identity(record):
    if not isinstance(record, dict) or any(
        not _match(GIT_SHA, record.get(k)) for k in ("commit", "tree")
    ):
        raise ValueError("invalid Git identity")
    return {k: record[k] for k in ("commit", "tree")}


def _log(raw, package, expected):
    """Accept a single, sequential, top-level Go verbose test invocation.

    Parallel/subtest output and infrastructure failures are intentionally
    unsupported. Such evidence requires a structured runner adapter.
    """
    if not isinstance(raw, bytes) or not 0 < len(raw) <= MAX_LOG:
        raise ValueError("invalid log size")
    try:
        lines = raw.decode("utf-8").splitlines()
    except UnicodeError as exc:
        raise ValueError("invalid log encoding") from exc
    current = None
    results = {}
    body = []
    summary = ["PASS", "ok  \t"+package] if expected == "PASS" else ["FAIL", "FAIL\t"+package, "FAIL"]
    # A complete invocation must finish with the exact package result.
    if len(lines) < len(summary):
        raise ValueError("missing invocation summary")
    end = lines[-len(summary):]
    if end[0] != summary[0] or not re.fullmatch(re.escape(summary[1])+r"\t[0-9]+(?:\.[0-9]+)?s", end[1]) or (len(summary)==3 and end[2]!="FAIL"):
        raise ValueError("incomplete or mismatched package result")
    for line in lines[:-len(summary)]:
        start = re.fullmatch(r"=== RUN   ("+TEST+r")", line)
        finish = re.fullmatch(r"--- (PASS|FAIL|SKIP): ("+TEST+r") \([0-9]+(?:\.[0-9]+)?s\)", line)
        if start:
            if current is not None or start[1] in results:
                raise ValueError("overlapping or repeated test")
            current = start[1]
            body = []
        elif finish:
            if current != finish[2]:
                raise ValueError("unmatched test result")
            if finish[1] == "SKIP" or (expected == "PASS" and finish[1] != "PASS"):
                raise ValueError("ineligible test result")
            results[current] = (finish[1], tuple(body))
            current = None
        elif current is not None and line.startswith((" ", "\t")):
            body.append(line)
        else:
            raise ValueError("unsupported or incomplete log")
    if current is not None or not results or not any(v[0] == expected for v in results.values()):
        raise ValueError("missing completed test result")
    return results


def propose(manifest, red, green, package, test):
    if not isinstance(manifest, bytes) or not 0 < len(manifest) <= MAX_MANIFEST:
        raise ValueError("invalid manifest size")
    if not _match(TEST, test) or not _match(PACKAGE, package):
        raise ValueError("invalid check selector")
    try:
        doc = json.loads(manifest, object_pairs_hook=_unique)
        if not isinstance(doc, dict) or doc.get("schema") != "factory-incident-receipt/v1":
            raise ValueError("unsupported manifest")
        repo = doc["repository"]
        if not _match(r"[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}", repo):
            raise ValueError("invalid repository")
        base, candidate = _identity(doc["baseline"]), _identity(doc["candidate"])
        if base["commit"] == candidate["commit"] or base["tree"] == candidate["tree"]:
            raise ValueError("identical baseline and candidate")
        for key, raw in (("red", red), ("green", green)):
            if not _match(DIGEST, doc[key]["sha256"]) or _sha(raw) != doc[key]["sha256"]:
                raise ValueError("log digest mismatch")
        marker = doc["red"]["expected_failure"]
        if not isinstance(marker, str) or not 0 < len(marker) <= 512 or any(ord(c)<32 for c in marker):
            raise ValueError("invalid failure marker")
        r, g = _log(red, package, "FAIL"), _log(green, package, "PASS")
        if test not in r or r[test][0] != "FAIL" or not any(marker in line for line in r[test][1]):
            raise ValueError("target failure not demonstrated")
        if test not in g or g[test][0] != "PASS":
            raise ValueError("target passing result not demonstrated")
        if type(doc["green"]["passing_records"]) is not int or doc["green"]["passing_records"] != len(g):
            raise ValueError("green count mismatch")
    except (KeyError, TypeError, UnicodeError, RecursionError) as exc:
        raise ValueError("malformed receipt") from exc
    result = {
        "schema":"factory-regression-proposal/v1",
        "status":"proposed",
        "repository":repo,
        "baseline":base,
        "candidate":candidate,
        "check":{"runner":"go-test","package":package,"test":test},
        "evidence":{"receiptSha256":_sha(manifest),"redSha256":_sha(red),"greenSha256":_sha(green)},
        "sourceIdentityVerified":False,
        "independentReview":False,
        "mergeAuthorized":False,
    }
    result["proposalId"] = _sha(json.dumps(result,sort_keys=True,separators=(",",":")).encode())
    return result


def _read(path, limit):
    with Path(path).open("rb") as f:
        raw = f.read(limit+1)
    if len(raw)>limit:
        raise ValueError("input too large")
    return raw


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--receipt", required=True)
    parser.add_argument("--red", required=True)
    parser.add_argument("--green", required=True)
    parser.add_argument("--package", required=True)
    parser.add_argument("--test", required=True)
    args = parser.parse_args()
    try:
        p = propose(_read(args.receipt,MAX_MANIFEST),_read(args.red,MAX_LOG),
                    _read(args.green,MAX_LOG),args.package,args.test)
    except (OSError, ValueError) as exc:
        parser.exit(2, f"incident proposal rejected: {exc}\n")
    print(json.dumps(p, sort_keys=True, indent=2))


if __name__ == "__main__":
    main()
