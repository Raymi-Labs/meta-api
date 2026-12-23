"""Pinned source ranges and actual isolated MySQL replay. Never use a live DB."""
import gzip
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location("comparison", Path(__file__).with_name("compare-local-snapshots.py"))
comparison = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(comparison)
from test_pitr_binlog import fixture, normalize


def seal(directory, data, uuid, count):
    directory.mkdir(mode=0o700)
    header = comparison.seed.pitr_anchor.Header()
    header.feed(data)
    payload = gzip.compress(data)
    dump = directory / "mysql.sql.gz"
    dump.write_bytes(payload)
    dump.chmod(0o600)
    manifest = {"run_id": directory.name, "scope": "database-only", "source": {
        "server_uuid": uuid, "mysql_version": "8.0.46", "database": "new-api",
        "database_scope": ["new-api"], "binlog_anchor": dict(header.finish(), server_uuid=uuid),
        "base_table_count": count},
        "dump": {"name": dump.name, "size": len(payload), "sha256": hashlib.sha256(payload).hexdigest()}}
    path = directory / "manifest.json"
    comparison.seed.write_json(path, manifest)
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    comparison.seed.write_json(directory / "SUCCESS.json", {
        "format_version": 1, "status": "success", "run_id": directory.name, "manifest_sha256": digest})
    return digest


def evidence(directory, uuid, server_id, start, data):
    name = start["file"]
    path = directory / name
    path.write_bytes(data)
    path.chmod(0o600)
    record = {"source_uuid": uuid, "server_id": server_id, "start": start,
              "through": {"file": name, "position": len(data)},
              "files": {name: {"size": len(data), "sha256": hashlib.sha256(data).hexdigest()}}}
    metadata = directory / "evidence.json"
    metadata.write_text(json.dumps(record))
    metadata.chmod(0o600)
    return hashlib.sha256(metadata.read_bytes()).hexdigest()


class CopiedRangeTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.directory = Path(temp.name)
        self.dest = self.directory / "out"
        self.dest.mkdir(mode=0o700)
        self.file = "binlog.000124"
        self.start = {"file": self.file, "position": len(fixture(1))}
        self.stop = {"file": self.file, "position": len(fixture(2))}
        self.data = bytearray(fixture(3))
        self.data[21] |= 1
        self.digest = evidence(self.directory, "source", 123, self.start, self.data)

    def copy(self, **kwargs):
        opts = dict(fingerprint=self.digest, source_uuid="source", server_id=123, start=self.start, stop=self.stop)
        opts.update(kwargs)
        return comparison.copy_range(self.directory, self.dest, **opts)

    def test_requires_private_sealed_snapshot_and_positive_table_count(self):
        data = (b"-- CHANGE MASTER TO MASTER_LOG_FILE='binlog.000124', MASTER_LOG_POS=123;\n"
                b"-- Current Database: `new-api`\n")
        for count in (0, -1, None, True):
            path = self.directory / str(count)
            digest = seal(path, data, "source", count)
            with self.assertRaises(comparison.seed.MigrationError):
                comparison.snapshot(path, "source", digest)
        path = self.directory / "sealed"
        digest = seal(path, data, "source", 138)
        self.assertEqual(comparison.snapshot(path, "source", digest)["base_table_count"], 138)
        path.chmod(0o755)
        with self.assertRaises(comparison.seed.MigrationError):
            comparison.snapshot(path, "source", digest)

    def test_normalizes_only_active_flag_and_stops_at_b(self):
        paths, chain = self.copy()
        self.assertEqual(chain["selected_transactions"], 1)
        self.assertEqual(paths[0].read_bytes(), normalize(self.data[:self.stop["position"]], 0))
        self.assertEqual((self.directory / self.file).read_bytes(), self.data)

    def test_wrong_source_proof_or_anchor_rejected(self):
        for args in (dict(fingerprint="0" * 64), dict(source_uuid="other"), dict(server_id=7),
                     dict(start=self.stop), dict(stop=self.start),
                     dict(stop={"file": self.file, "position": len(self.data) + 1})):
            with self.subTest(args=args), self.assertRaises(comparison.seed.MigrationError):
                self.copy(**args)

    def test_mutation_beyond_stop_is_still_detected(self):
        self.data[-1] ^= 1
        (self.directory / self.file).write_bytes(self.data)
        with self.assertRaises(comparison.seed.MigrationError):
            self.copy()

    def test_refuses_partial_transaction_and_wrong_event_server(self):
        with self.assertRaises(comparison.events.AuditError):
            self.copy(stop={"file": self.file, "position": self.stop["position"] - 1})
        (self.dest / self.file).unlink()
        digest = evidence(self.directory, "source", 7, self.start, self.data)
        with self.assertRaises(comparison.seed.MigrationError):
            self.copy(fingerprint=digest, server_id=7)


@unittest.skipUnless(os.getenv("NEWAPI_FINAL_AUDIT_MYSQL_IMAGE"), "opt-in isolated MySQL 8.0.46")
class RealComparisonTests(unittest.TestCase):
    def test_live_prefix_replay_adds_table_and_excludes_post_snapshot_writes(self):
        image = os.environ["NEWAPI_FINAL_AUDIT_MYSQL_IMAGE"]
        with tempfile.TemporaryDirectory() as root:
            root = Path(root)
            dest = root / "out"
            dest.mkdir(mode=0o700)
            with comparison.restore.IsolatedMySQL(image, binlog=True) as source:
                def sql(statement):
                    source.exec(["mysql", "--user=root", "-e", statement])

                def snapshot(label, count):
                    data = source.exec(["mysqldump", "--user=root", "--source-data=2", "--single-transaction",
                                        "--set-gtid-purged=OFF", "--no-tablespaces", "--databases", "new-api"])
                    digest = seal(root / label, data, uuid, count)
                    return comparison.snapshot(root / label, uuid, digest)

                uuid, server_id = source.query("SELECT JSON_ARRAY(@@server_uuid,@@server_id)")[0]
                sql("CREATE DATABASE `new-api`; USE `new-api`; CREATE TABLE logs(id BIGINT PRIMARY KEY, type INT, quota INT);"
                    " INSERT INTO logs VALUES(1,1,20);")
                a = snapshot("a", 1)
                sql("USE `new-api`; CREATE TABLE users(id BIGINT PRIMARY KEY, quota BIGINT);"
                    " INSERT INTO users VALUES(1,80); INSERT INTO logs VALUES(2,2,5);")
                b = snapshot("b", 2)
                sql("USE `new-api`; INSERT INTO logs VALUES(3,6,900);")
                data = source.exec(["cat", "/var/lib/mysql/" + a["anchor"]["file"]])
                proof = evidence(root, uuid, server_id, a["anchor"], data)
            paths, chain = comparison.copy_range(root, dest, proof, uuid, server_id, a["anchor"], b["anchor"])
            self.assertEqual(comparison.compare(a, b, paths, chain, image, root), 2)
            result = json.loads((root / "result.json").read_text())
            self.assertEqual(result["status"], "success")
            self.assertEqual(result["reference_audit"]["tables"]["logs"]["count"], 2)
            self.assertEqual(result["replay_window"]["new_rows"]["logs"]["consume"], 1)
            self.assertEqual(result["replay_window"]["new_rows"]["logs"]["refund"], 0)
