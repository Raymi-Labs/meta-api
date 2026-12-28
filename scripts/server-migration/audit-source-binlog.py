#!/usr/bin/env python3
"""Read-only, bounded-memory CRC/transaction/DDL audit of a fixed filepos range.

The source UUID must be bound separately using a live MySQL read. This tool
never queries MySQL, changes its files, skips events, or emits SQL/row payloads.
"""
import argparse
from concurrent.futures import ProcessPoolExecutor
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import sys

sys.dont_write_bytecode = True
STORAGE = Path(__file__).resolve().parents[1] / "server-storage"
sys.path.insert(0, str(STORAGE))
import pitr_binlog
spec = importlib.util.spec_from_file_location("source_audit_restore", STORAGE / "mysql-pitr-restore.py")
restore = importlib.util.module_from_spec(spec)
spec.loader.exec_module(restore)


class AuditError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise AuditError(message)


def point(value):
    filename, separator, position = value.rpartition(":")
    require(separator and position.isascii() and position.isdigit(), "coordinate must be filename:position")
    return restore.coordinate({"file": filename, "position": int(position)})


def filenames(start, stop):
    a, first = start["file"].rsplit(".", 1)
    b, last = stop["file"].rsplit(".", 1)
    require(a == b and len(first) == len(last) and restore.position_key(start) <= restore.position_key(stop),
            "range is reversed or uses incompatible filenames")
    require(int(last) - int(first) <= 10000, "range contains too many files")
    return [a + "." + str(number).zfill(len(first)) for number in range(int(first), int(last) + 1)]


def read_exact(stream, count):
    data = stream.read(count)
    require(len(data) == count, "binlog ended before the fixed snapshot boundary")
    return data


def read_checkpoint(path, expected, start, stop):
    """Only reuse a separately pinned, private receipt from this parser."""
    require(pitr_binlog.SHA_RE.fullmatch(expected or ""), "missing checkpoint hash")
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        require(stat.S_ISREG(info.st_mode) and info.st_uid == os.geteuid() and not info.st_mode & 0o077
                and 0 < info.st_size <= 32 * 1024 * 1024, "invalid private checkpoint")
        raw = read_exact(stream, info.st_size)
    require(hashlib.sha256(raw).hexdigest() == expected, "checkpoint fingerprint differs")
    prior = json.loads(raw)
    require(isinstance(prior, dict), "invalid checkpoint")
    digest = prior.pop("evidence_sha256", None)
    require(digest == pitr_binlog.receipt_digest(prior) and prior["format_version"] == 1
            and prior["status"] == "scope-verified" and prior["database"] == "new-api"
            and prior["normalization"] == "fde-clear-in-use-v1"
            and prior["maximum_event_bytes"] == pitr_binlog.MAX_EVENT
            and prior["source_uuid_verified"] is False and prior["start"] == start,
            "checkpoint scope or anchor differs")
    through = restore.coordinate(prior["stop"])
    names = filenames(start, through)
    require(restore.position_key(through) <= restore.position_key(stop)
            and isinstance(prior["files"], list) and len(names) == len(prior["files"]),
            "invalid checkpoint interval")
    for i, (name, record) in enumerate(zip(names, prior["files"])):
        require(isinstance(record, dict) and "rotate_to" in record
                and record["file"] == name and record["range_start"] == (start["position"] if i == 0 else 0)
                and type(record["range_stop"]) is int and record["range_stop"] >= max(5, record["range_start"])
                and type(record["parsed_events"]) is int and record["parsed_events"] > 0
                and all(pitr_binlog.SHA_RE.fullmatch(record[k]) for k in
                        ("selected_range_sha256", "normalized_prefix_sha256"))
                and (record["rotate_to"] is None or pitr_binlog.follows(name, record["rotate_to"])
                     and (i + 1 == len(names) or record["rotate_to"] == names[i + 1])),
                "incomplete file sequence or unsupported checkpoint")
    require(all(type(prior[k]) is int for k in
                ("parsed_events", "selected_transactions", "selected_events", "selected_query_events"))
            and prior["files"][-1]["range_stop"] == through["position"]
            and prior["parsed_events"] == sum(item["parsed_events"] for item in prior["files"])
            and 0 <= prior["selected_transactions"] <= prior["selected_events"] <= prior["parsed_events"]
            and 0 <= prior["selected_query_events"] <= prior["selected_events"]
            and isinstance(prior["business_ddl_sha256"], list)
            and len(prior["business_ddl_sha256"]) <= min(4096, prior["selected_query_events"])
            and all(pitr_binlog.SHA_RE.fullmatch(x) for x in prior["business_ddl_sha256"])
            and isinstance(prior["server_ids"], list)
            and all(type(x) is int and 0 <= x < 2**32 for x in prior["server_ids"])
            and prior["server_ids"] == sorted(set(prior["server_ids"]))
            and len(set(prior["server_ids"]) - {0}) == 1, "invalid checkpoint totals or identity")
    return prior


def restore_overlap(stream, previous, limit, prefix_hash, selected_hash):
    """Rebuild both SHA states from bytes, never deserialize a hash/parser state."""
    end = previous["range_stop"]
    require(end <= limit, "overlap has been truncated")
    header = read_exact(stream, pitr_binlog.HEADER.size)
    _, kind, _, size, offset, _ = pitr_binlog.HEADER.unpack(header)
    require(kind == 15 and len(header) + 4 <= size <= pitr_binlog.MAX_EVENT
            and offset == size + 4 and offset <= end, "invalid overlapping format descriptor")
    first = pitr_binlog.MAGIC + header + read_exact(stream, size - len(header))
    parsed = pitr_binlog.parse_chunk(first, previous["file"], 0)
    prefix_hash.update(parsed["data"])
    selected_hash.update(parsed["data"][previous["range_start"]:])
    while offset < end:
        block = read_exact(stream, min(1024 * 1024, end - offset))
        prefix_hash.update(block)
        selected_hash.update(block[max(0, previous["range_start"] - offset):])
        offset += len(block)
    require(prefix_hash.hexdigest() == previous["normalized_prefix_sha256"]
            and selected_hash.hexdigest() == previous["selected_range_sha256"], "binlog overlap differs")
    # Successful audits end outside transactions, including pending GTIDs.
    state = parsed["state"]
    state["next_position"] = end
    if previous["rotate_to"] is not None:
        state["rotate_to"] = previous["rotate_to"]
    return state


def audit_file(job):
    directory, filename, next_file, start, stop, previous = job
    # A ROTATE must end outside any transaction. Validate the exact successor
    # explicitly because parallel workers cannot share parser state.
    state, server_ids, business_ddl = None, set(), []
    anchor_seen = filename != start["file"] or start["position"] == 4
    selected_events = selected_transactions = query_events = 0
    path = directory / filename
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb", buffering=1024 * 1024) as stream:
        before = os.fstat(stream.fileno())
        require(stat.S_ISREG(before.st_mode), "binlog is not a regular file")
        limit = stop["position"] if filename == stop["file"] else before.st_size
        require(4 < limit <= before.st_size, "snapshot boundary exceeds available bytes")
        prefix = read_exact(stream, 4)
        require(prefix == pitr_binlog.MAGIC, "binlog magic differs")
        offset, prefix_hash, selected_hash, file_events = 4, hashlib.sha256(), hashlib.sha256(), 0
        range_start = start["position"] if filename == start["file"] else 0
        final_safe = False
        if previous is not None:
            state = restore_overlap(stream, previous, limit, prefix_hash, selected_hash)
            offset, file_events = previous["range_stop"], previous["parsed_events"]
            anchor_seen = final_safe = True
        while offset < limit:
            require("rotate_to" not in (state or {}), "events after ROTATE")
            require(limit - offset >= pitr_binlog.HEADER.size, "snapshot boundary splits an event header")
            header = read_exact(stream, pitr_binlog.HEADER.size)
            _, kind, server_id, length, end, _ = pitr_binlog.HEADER.unpack(header)
            require(pitr_binlog.HEADER.size + 4 <= length <= pitr_binlog.MAX_EVENT,
                    "event length exceeds the bounded parser contract")
            require(offset + length <= limit, "snapshot boundary splits an event payload")
            body = read_exact(stream, length - pitr_binlog.HEADER.size)
            chunk_start = 0 if offset == 4 else offset
            chunk = prefix + header + body if offset == 4 else header + body
            parsed = pitr_binlog.parse_chunk(chunk, filename, chunk_start, state)
            restore.validate_query_scope(parsed["data"], filename, chunk_start, start, stop, "new-api",
                                         business_ddl=business_ddl)
            state = parsed["state"]
            prefix_hash.update(parsed["data"])
            # Prefix bytes are parsed to reconstruct trustworthy framing;
            # only the requested suffix contributes to the migration range.
            if end > range_start:
                relative = max(0, range_start - chunk_start)
                selected_hash.update(parsed["data"][relative:])
            server_ids.add(server_id)
            file_events += 1
            if end > range_start:
                selected_events += 1
                selected_transactions += len(parsed["boundaries"])
                query_events += int(kind == 2)
            if filename == start["file"] and end == start["position"]:
                require(end in parsed["safe_boundaries"], "backup anchor is inside a transaction")
                anchor_seen = True
            offset = end
            final_safe = end in parsed["safe_boundaries"]
        require(offset == limit and final_safe, "snapshot boundary is not a safe transaction boundary")
        after = os.fstat(stream.fileno())
        current = path.lstat()
        require((current.st_dev, current.st_ino) == (before.st_dev, before.st_ino)
                and after.st_size >= limit, "binlog was replaced or truncated while reading")
        if filename != stop["file"]:
            require(after.st_size == before.st_size, "closed binlog size changed while reading")
        record = {"file": filename, "range_start": range_start, "range_stop": limit,
                  "rotate_to": state.get("rotate_to"),
                  "parsed_events": file_events, "normalized_prefix_sha256": prefix_hash.hexdigest(),
                  "selected_range_sha256": selected_hash.hexdigest()}
    require(anchor_seen, "backup anchor is not an event boundary")
    require(state and not state["in_transaction"] and not state["pending_gtid"],
            "audit stopped inside an unfinished transaction")
    require(not next_file or state.get("rotate_to", next_file) == next_file,
            "ROTATE target does not match next file")
    return record, server_ids, selected_events, selected_transactions, query_events, business_ddl


def audit(directory, start, stop, *, workers=1, checkpoint=None, checkpoint_sha256=None):
    start, stop = restore.coordinate(start), restore.coordinate(stop)
    directory = Path(directory)
    require(directory.is_dir(), "binlog directory is absent")
    require(type(workers) is int and 1 <= workers <= 16, "invalid audit worker count")
    names = filenames(start, stop)
    prior = None
    if checkpoint is not None or checkpoint_sha256 is not None:
        require(checkpoint and checkpoint_sha256, "checkpoint and its pinned hash are both required")
        prior = read_checkpoint(checkpoint, checkpoint_sha256, start, stop)
        names = names[len(prior["files"]) - 1:]
    jobs = [(directory, name, following, start, stop, prior["files"][-1] if prior and i == 0 else None)
            for i, (name, following) in enumerate(zip(names, names[1:] + [None]))]
    if workers == 1:
        return collect(map(audit_file, jobs), start, stop, prior)
    with ProcessPoolExecutor(max_workers=min(workers, len(names))) as pool:
        return collect(pool.map(audit_file, jobs), start, stop, prior)


def collect(results, start, stop, prior):
    # map preserves the binlog sequence, including repeated identical DDL.
    files, server_ids, business_ddl = [], set(), []
    total_events = selected_events = selected_transactions = query_events = 0
    if prior:
        files = prior["files"][:-1]
        server_ids.update(prior["server_ids"])
        business_ddl.extend(prior["business_ddl_sha256"])
        total_events = sum(item["parsed_events"] for item in files)
        selected_events = prior["selected_events"]
        selected_transactions = prior["selected_transactions"]
        query_events = prior["selected_query_events"]
    for record, ids, events, transactions, queries, statements in results:
        files.append(record)
        server_ids.update(ids)
        total_events += record["parsed_events"]
        selected_events += events
        selected_transactions += transactions
        query_events += queries
        business_ddl.extend(statements)
        require(len(business_ddl) <= 4096, "too many business DDL events")
    if prior:
        require(len(server_ids - {0}) == 1, "server identity changed after checkpoint")
    result = {"format_version": 1, "status": "scope-verified", "database": "new-api",
              "start": start, "stop": stop, "files": files, "server_ids": sorted(server_ids),
              "parsed_events": total_events, "selected_events": selected_events,
              "selected_transactions": selected_transactions, "selected_query_events": query_events,
              "business_ddl_sha256": business_ddl,
              "maximum_event_bytes": pitr_binlog.MAX_EVENT,
              "normalization": "fde-clear-in-use-v1", "source_uuid_verified": False}
    result["evidence_sha256"] = hashlib.sha256(pitr_binlog.canonical_json(result)).hexdigest()
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", required=True)
    parser.add_argument("--start", required=True, type=point)
    parser.add_argument("--stop", required=True, type=point)
    parser.add_argument("--workers", type=int, default=1, help="independent file readers (1 to 16)")
    parser.add_argument("--checkpoint", help="private, previously verified B-to-preparation audit")
    parser.add_argument("--checkpoint-sha256", help="separately pinned SHA-256 of the complete checkpoint file")
    args = parser.parse_args()
    print(json.dumps(audit(args.directory, args.start, args.stop, workers=args.workers,
                           checkpoint=args.checkpoint, checkpoint_sha256=args.checkpoint_sha256), sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except (AuditError, restore.RestoreError, OSError, ValueError, KeyError, TypeError):
        print("Binlog audit failed: no verified scope receipt was produced; source files were not modified.", file=sys.stderr)
        sys.exit(1)
