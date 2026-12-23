#!/usr/bin/env python3
"""Compare two independently sealed dumps using a pinned live-source binlog copy.

Migration only. No source credentials, promotion, replication changes, or writes
to existing MySQL instances. This does not certify the remote PITR archive.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import signal
import stat
import sys

HERE = Path(__file__).resolve().parent


def module(name):
    spec = importlib.util.spec_from_file_location(name, HERE / (name + ".py"))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


seed = module("mysql-target-seed")
events = module("audit-source-binlog")
restore = seed.restore
require = seed.require


def private_directory(path):
    info = path.lstat()
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == os.geteuid()
            and not info.st_mode & 0o077, "directory is not private")


def interrupted(_signum, _frame):
    # Let the isolated server's context manager reclaim its own volume.
    raise seed.MigrationError("snapshot comparison interrupted")


def snapshot(directory, source_uuid, fingerprint):
    private_directory(directory)
    bundle = seed.validate_bundle(directory, source_uuid, fingerprint)
    raw = seed.private_file(directory / "manifest.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == fingerprint, "snapshot manifest changed")
    count = json.loads(raw)["source"]["base_table_count"]
    require(type(count) is int and count > 0, "invalid snapshot table count")
    return dict(bundle, base_table_count=count)


def copy_range(directory, destination, fingerprint, source_uuid, server_id, start, stop):
    """Authenticate whole source files, output only the required prefix of the last one."""
    private_directory(directory)
    private_directory(destination)
    raw = seed.private_file(directory / "evidence.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == fingerprint, "range evidence changed")
    evidence = json.loads(raw)
    require(evidence["source_uuid"] == source_uuid and evidence["server_id"] == server_id
            and server_id > 0 and evidence["start"] == start, "unexpected source or anchor")
    through = restore.coordinate(evidence["through"])
    require(restore.position_key(start) < restore.position_key(stop) <= restore.position_key(through),
            "range does not span both independent snapshots")
    require(set(evidence["files"]) == set(events.filenames(start, through)), "source file gap")
    paths = []
    for name in events.filenames(start, stop):
        expected = evidence["files"][name]
        size = expected["size"]
        limit = stop["position"] if name == stop["file"] else size
        require(type(size) is int and 4 < limit <= size, "invalid source file size")
        if name == through["file"]:
            require(size == through["position"], "source prefix length differs")
        path = seed.private_file(directory / name)
        require(path.stat().st_size == size, "copied source size changed")
        digest = hashlib.sha256()
        target = destination / name
        with path.open("rb") as reader, target.open("xb") as writer:
            offset = 0
            while block := reader.read(1024 * 1024):
                digest.update(block)
                if offset < limit:
                    writer.write(events.pitr_binlog.normalize(block[:limit - offset], offset))
                offset += len(block)
        require(offset == size and digest.hexdigest() == expected["sha256"], "source bytes changed")
        paths.append(target)
    chain = events.audit(destination, start, stop)
    require(set(chain["server_ids"]) - {0} == {server_id}, "mixed or unexpected server IDs")
    return paths, chain


def compare(a, b, paths, chain, image, work):
    require(a["source_uuid"] == b["source_uuid"] and a["manifest_sha256"] != b["manifest_sha256"]
            and a["anchor"] == chain["start"] and b["anchor"] == chain["stop"],
            "snapshot identities do not match the audited range")
    record = dict(format_version=1, status="running", source_uuid=a["source_uuid"], database=seed.DB,
                  backup_a_manifest_sha256=a["manifest_sha256"], backup_b_manifest_sha256=b["manifest_sha256"],
                  verification="independent-snapshot-comparison", chain=chain, binlog_source="live-source-copy",
                  started_at=restore.backup.timestamp())
    audit = seed.pitr_audit
    with restore.IsolatedMySQL(image) as server:
        print("restoring snapshot A", flush=True)
        server.load(a["path"])
        before = audit.window_snapshot(server.query, seed.DB)
        print("replaying verified transaction range", flush=True)
        server.replay(paths, a["anchor"], b["anchor"], seed.DB)
        after = audit.window_snapshot(server.query, seed.DB)
        record["replay_window"] = audit.window_changes(server.query, seed.DB, before, after)
        print("auditing replayed data", flush=True)
        record["incremental_audit"] = audit.audit_database(server.query, server.lines, seed.DB)
    with restore.IsolatedMySQL(image) as server:
        print("restoring independent snapshot B", flush=True)
        server.load(b["path"])
        print("auditing independent data", flush=True)
        record["reference_audit"] = audit.audit_database(server.query, server.lines, seed.DB)
    record["differences"] = audit.compare_audits(record["incremental_audit"], record["reference_audit"])
    tables = record["reference_audit"]["tables"]
    if sum(table["kind"] == "BASE TABLE" for table in tables.values()) != b["base_table_count"]:
        record["differences"].append("independent snapshot table count differs from manifest")
    record["status"] = "failed" if record["differences"] else "success"
    record["finished_at"] = restore.backup.timestamp()
    seed.write_json(work / "result.json", record)
    require(not record["differences"], "independent snapshots disagree")
    return len(record["reference_audit"]["tables"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ("source-uuid", "manifest-a", "manifest-b", "range-sha256", "image"):
        parser.add_argument("--" + option, required=True)
    parser.add_argument("--server-id", required=True, type=int)
    parser.add_argument("--input", required=True, type=Path, help="private directory containing a, b, range")
    parser.add_argument("--work", required=True, type=Path, help="new private work directory")
    args = parser.parse_args()
    os.umask(0o077)
    require(os.geteuid() == 0 and seed.UUID.fullmatch(args.source_uuid), "invalid owner or source")
    require(re.fullmatch(r"sha256:[0-9a-f]{64}", args.image), "pin the local PITR tools image by ID")
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    private_directory(args.input)
    args.work.mkdir(mode=0o700)
    dest = args.work / "binlogs"
    dest.mkdir(mode=0o700)
    print("validating both sealed snapshots", flush=True)
    a = snapshot(args.input / "a", args.source_uuid, args.manifest_a)
    b = snapshot(args.input / "b", args.source_uuid, args.manifest_b)
    print("verifying bounded binlog copy", flush=True)
    paths, chain = copy_range(args.input / "range", dest, args.range_sha256, args.source_uuid,
                              args.server_id, a["anchor"], b["anchor"])
    count = compare(a, b, paths, chain, args.image, args.work)
    print("verified tables:", count)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, IndexError, TypeError, EOFError, seed.MigrationError,
            seed.pitr_anchor.AnchorError, events.AuditError, events.restore.RestoreError,
            restore.RestoreError, restore.backup.BackupError):
        sys.exit("Snapshot comparison failed. No production changes or replica promotion were made.")
