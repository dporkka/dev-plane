#!/usr/bin/env python3
"""Resumable offline OSV schema assessment, NOT database authorization.

Requires optional jsonschema (MIT). Run on an admitted, exclusive, trusted
research workspace with an immutable input archive and an external CPU/memory
limit. Receipts are deterministic local evidence, not signatures. Do not use
receipts from an untrusted writer or promote a database based on this tool.
"""
import argparse
import concurrent.futures
import hashlib
import importlib.metadata
import json
import os
import re
import sys
import tempfile
import zipfile
from pathlib import Path

MAX_RECORDS = 500_000
MAX_MEMBER = 4 * 1024 * 1024
MAX_ARCHIVE = 512 * 1024 * 1024
MAX_EXPANSION = 2 * 1024 * 1024 * 1024
CATEGORIES = ("schema_valid", "schema_invalid", "invalid_json")


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=True, allow_nan=False).encode()


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def hash_value(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result


def bad_constant(value):
    raise ValueError(f"non-JSON constant {value}")


def strict_json(raw):
    return json.loads(raw.decode("utf-8", errors="strict"), object_pairs_hook=unique_object, parse_constant=bad_constant)


def schema_locations(schema, location=()):
    """Yield exact audited paths, including boolean schemas (not annotations)."""
    if type(schema) is bool:
        yield location, schema
        return
    if not isinstance(schema, dict):
        return
    yield location, schema
    for key in ("$defs", "properties", "patternProperties", "dependentSchemas"):
        for name, child in schema.get(key, {}).items():
            yield from schema_locations(child, location + (key, name))
    for key in ("allOf", "anyOf", "oneOf", "prefixItems"):
        for index, child in enumerate(schema.get(key, [])):
            yield from schema_locations(child, location + (key, str(index)))
    for key in ("not", "if", "then", "else", "items", "contains", "additionalProperties", "propertyNames", "unevaluatedItems", "unevaluatedProperties", "contentSchema"):
        if key in schema:
            yield from schema_locations(schema[key], location + (key,))


def schema_nodes(schema):
    return (node for _, node in schema_locations(schema) if isinstance(node, dict))


def check_refs(value):
    # Restrict this diagnostic profile to JSON Pointer references to audited
    # standard schema nodes. Reject embedded resources and alternate dialects.
    nodes = list(schema_nodes(value))
    audited = {location for location, _ in schema_locations(value)}
    from urllib.parse import unquote
    for node in nodes:
        if node is not value and ("$id" in node or "$schema" in node):
            raise ValueError("embedded schema resource unsupported")
        for key in ("$ref", "$dynamicRef", "$recursiveRef"):
            if key not in node:
                continue
            ref = node[key]
            if not isinstance(ref, str) or not ref.startswith("#"):
                raise ValueError("nonlocal schema reference")
            pointer = unquote(ref[1:], errors="strict")
            target = value
            location = []
            if pointer:
                if not pointer.startswith("/"):
                    raise ValueError("non-pointer schema reference unsupported")
                try:
                    for token in pointer[1:].split("/"):
                        if re.search(r"~(?![01])", token):
                            raise ValueError("invalid JSON Pointer escape")
                        token = token.replace("~1", "/").replace("~0", "~")
                        location.append(token)
                        if isinstance(target, list):
                            if not re.fullmatch(r"0|[1-9][0-9]*", token):
                                raise ValueError("invalid array index")
                            target = target[int(token)]
                        elif isinstance(target, dict):
                            target = target[token]
                        else:
                            raise ValueError("invalid JSON Pointer target")
                except (KeyError, IndexError, ValueError) as exc:
                    raise ValueError("unresolved schema reference") from exc
            if tuple(location) not in audited:
                raise ValueError("reference outside schema nodes")


def load_schema(path):
    from jsonschema import validators, FormatChecker
    from referencing import Registry
    if path.stat().st_size > MAX_MEMBER:
        raise ValueError("schema exceeds size bound")
    schema = strict_json(path.read_bytes())
    check_refs(schema)
    if schema.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
        raise ValueError("expected explicit Draft 2020-12 schema")
    cls = validators.validator_for(schema)
    cls.check_schema(schema)
    checker = FormatChecker()
    missing = sorted({node["format"] for node in schema_nodes(schema) if isinstance(node.get("format"), str)} - set(checker.checkers))
    if missing:
        raise ValueError("required format checker unavailable: " + ", ".join(missing))
    return cls(schema, format_checker=checker, registry=Registry())


def format_environment(validator):
    # Bind active format checks and the installed distributions, including
    # optional validators. This is a reproducibility fingerprint, not proof
    # that the interpreter or installed code is authentic.
    return {"python": sys.version, "formats": sorted(validator.format_checker.checkers), "distributions": sorted([d.metadata.get("Name", ""), d.version] for d in importlib.metadata.distributions())}


def archive_index(archive):
    if archive.stat().st_size > MAX_ARCHIVE:
        raise ValueError("archive size exceeds bound")
    with zipfile.ZipFile(archive) as z:
        entries = z.infolist()
        if not 0 < len(entries) <= MAX_RECORDS:
            raise ValueError("archive record count exceeds bound")
        seen = set()
        total = 0
        metadata = []
        for item in entries:
            if item.filename in seen or not item.filename.endswith(".json") or any(c in item.filename for c in ("/", "\\", "\x00", "\r", "\n")) or not 0 < item.file_size <= MAX_MEMBER:
                raise ValueError("invalid research member")
            seen.add(item.filename)
            total += item.file_size
            if total > MAX_EXPANSION:
                raise ValueError("archive expansion exceeds bound")
            metadata.append([item.filename, item.CRC, item.file_size, item.compress_size, item.header_offset])
        return metadata


def write_receipt(path, receipt):
    # Single trusted controller, private directory; atomic publication of a
    # completed shard only. Existing receipts are validated, never overwritten.
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".partial-", delete=False) as stream:
        tmp = Path(stream.name)
        try:
            stream.write(canonical(receipt) + b"\n")
            stream.flush()
            os.fsync(stream.fileno())
            os.link(tmp, path)
        finally:
            tmp.unlink(missing_ok=True)
    sync_directory(path.parent)


def sync_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def compute_shard(args):
    archive, schema, out, binding, start, end, members = args
    validator = load_schema(schema)
    if format_environment(validator) != binding["format_environment"]:
        raise ValueError("worker format environment changed")
    counts = dict.fromkeys(("records", *CATEGORIES), 0)
    errors = {}
    coverage = hashlib.sha256()
    with zipfile.ZipFile(archive) as z:
        entries = z.infolist()
        for index in range(start, end):
            item = entries[index]
            expected = members[index - start]
            if [item.filename, item.CRC, item.file_size, item.compress_size, item.header_offset] != expected:
                raise ValueError("archive index changed")
            with z.open(item) as stream:
                raw = stream.read(item.file_size + 1)
            if len(raw) != item.file_size:
                raise ValueError("member length mismatch")
            try:
                record = strict_json(raw)
            except (ValueError, RecursionError):
                category = "invalid_json"
            else:
                error = next(validator.iter_errors(record), None)
                category = "schema_valid" if error is None else "schema_invalid"
                if error is not None:
                    key = "/".join(map(str, error.absolute_schema_path))
                    errors[key] = errors.get(key, 0) + 1
            counts["records"] += 1
            counts[category] += 1
            coverage.update(canonical([index, item.filename, hashlib.sha256(raw).hexdigest(), category]) + b"\n")
    receipt = {"binding": binding, "start": start, "end": end, "index_sha256": hash_value(members), "counts": counts, "first_error_categories": errors, "coverage_sha256": coverage.hexdigest()}
    receipt["receipt_sha256"] = hash_value(receipt)
    return receipt


def validate_shard(args):
    receipt = compute_shard(args)
    out, start, end = args[2], args[4], args[5]
    write_receipt(out / f"shard-{start:06d}-{end:06d}.json", receipt)
    return start


def replay_shard(args):
    work, expected = args
    start, end = work[4:6]
    if compute_shard(work) != expected:
        raise ValueError(f"receipt replay mismatch: {start}-{end}")
    return start


def read_receipt(path, binding, start, end, members):
    if path.stat().st_size > MAX_MEMBER:
        raise ValueError("oversized receipt")
    receipt = strict_json(path.read_bytes())
    if not isinstance(receipt, dict) or set(receipt) != {"binding", "start", "end", "index_sha256", "counts", "first_error_categories", "coverage_sha256", "receipt_sha256"}:
        raise ValueError("invalid receipt fields")
    if not isinstance(receipt["coverage_sha256"], str) or not re.fullmatch(r"[0-9a-f]{64}", receipt["coverage_sha256"]):
        raise ValueError("invalid coverage digest")
    checksum = receipt.pop("receipt_sha256", None)
    counts = receipt.get("counts", {})
    hist = receipt["first_error_categories"]
    if not isinstance(counts, dict) or not isinstance(hist, dict) or any(type(v) is not int or v <= 0 for v in hist.values()) or sum(hist.values()) != counts.get("schema_invalid"):
        raise ValueError("invalid receipt diagnostic counts")
    if (type(receipt["start"]) is not int or type(receipt["end"]) is not int or checksum != hash_value(receipt) or receipt.get("binding") != binding or receipt.get("start") != start or receipt.get("end") != end or receipt.get("index_sha256") != hash_value(members) or set(counts) != {"records", *CATEGORIES} or any(type(v) is not int or v < 0 for v in counts.values()) or counts["records"] != end - start or sum(counts[k] for k in CATEGORIES) != end - start):
        raise ValueError(f"invalid receipt: {path.name}")
    receipt["receipt_sha256"] = checksum
    return receipt


def assess(archive, schema, archive_sha256, schema_sha256, out, *, shard_size=8192, workers=4, max_shards=None, replay=False):
    if not 1 <= shard_size <= 16384 or not 1 <= workers <= 6 or (max_shards is not None and max_shards <= 0):
        raise ValueError("invalid assessment bounds")
    if digest(archive) != archive_sha256 or digest(schema) != schema_sha256:
        raise ValueError("input digest mismatch")
    validator = load_schema(schema)
    index = archive_index(archive)
    binding = {"archive_sha256": archive_sha256, "schema_sha256": schema_sha256, "script_sha256": digest(Path(__file__)), "validator": importlib.metadata.version("jsonschema"), "referencing": importlib.metadata.version("referencing"), "format_checking": True, "format_environment": format_environment(validator), "shard_size": shard_size, "record_count": len(index), "index_sha256": hash_value(index)}
    out.mkdir(mode=0o700, exist_ok=True)
    if out.is_symlink() or out.stat().st_uid != os.geteuid() or out.stat().st_mode & 0o777 != 0o700:
        raise ValueError("private owner receipt directory required")
    sync_directory(out.parent)
    expected = [(start, min(start + shard_size, len(index))) for start in range(0, len(index), shard_size)]
    paths = {out / f"shard-{start:06d}-{end:06d}.json" for start, end in expected}
    if set(out.glob("shard-*.json")) - paths:
        raise ValueError("unexpected shard receipts")
    missing = []
    required = set()
    observed = {}
    for start, end in expected:
        path = out / f"shard-{start:06d}-{end:06d}.json"
        if path.exists():
            initial = read_receipt(path, binding, start, end, index[start:end])
            observed[(start, end)] = initial["receipt_sha256"]
            required.add((start, end))
        else:
            missing.append((archive, schema, out, binding, start, end, index[start:end]))
    if max_shards is not None:
        missing = missing[:max_shards]
    required.update((args[4], args[5]) for args in missing)
    if workers == 1:
        for args in missing:
            validate_shard(args)
    elif missing:
        with concurrent.futures.ProcessPoolExecutor(max_workers=workers) as pool:
            for _ in pool.map(validate_shard, missing):
                pass
    if digest(archive) != archive_sha256 or digest(schema) != schema_sha256:
        raise ValueError("input changed during assessment; quarantine receipts")
    counts = dict.fromkeys(("records", *CATEGORIES), 0)
    receipts = []
    work = []
    for start, end in expected:
        path = out / f"shard-{start:06d}-{end:06d}.json"
        if path.exists():
            receipt = read_receipt(path, binding, start, end, index[start:end])
            if (start, end) in observed and observed[(start, end)] != receipt["receipt_sha256"]:
                raise ValueError("receipt changed after initial validation")
            receipts.append(receipt["receipt_sha256"])
            if replay:
                work.append(((archive, schema, out, binding, start, end, index[start:end]), receipt))
            for key in counts:
                counts[key] += receipt["counts"][key]
        elif (start, end) in required:
            raise ValueError("required receipt disappeared before aggregation")
    if replay:
        if workers == 1:
            for item in work:
                replay_shard(item)
        else:
            with concurrent.futures.ProcessPoolExecutor(max_workers=workers) as pool:
                for _ in pool.map(replay_shard, work):
                    pass
        if digest(archive) != archive_sha256 or digest(schema) != schema_sha256:
            raise ValueError("input changed during replay; quarantine receipts")
    sync_directory(out)
    return {"replayed": replay, "binding": binding, "complete": len(receipts) == len(expected), "counts": counts, "completed_shards": len(receipts), "expected_shards": len(expected), "ordered_receipts_sha256": hash_value(receipts), "production_admitted": False}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("schema", type=Path)
    parser.add_argument("--archive-sha256", required=True)
    parser.add_argument("--schema-sha256", required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--shard-size", type=int, default=8192)
    parser.add_argument("--workers", type=int, default=4)
    parser.add_argument("--max-shards", type=int)
    parser.add_argument("--replay", action="store_true", help="recompute all retained receipt outcomes")
    args = parser.parse_args()
    print(json.dumps(assess(args.archive, args.schema, args.archive_sha256, args.schema_sha256, args.out, shard_size=args.shard_size, workers=args.workers, max_shards=args.max_shards, replay=args.replay), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
