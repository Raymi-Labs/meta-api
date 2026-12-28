import hashlib
import importlib.util
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile
import unittest
import zlib

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("source_audit", HERE / "audit-source-binlog.py")
audit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(audit)
from test_pitr_binlog import event, fixture, fde


def ddl(data, sql, database=b"new-api"):
    data += event(34, b"\0" * 42, len(data))
    payload = struct.pack("<IIBHH", 7, 0, len(database), 0, 0) + database + b"\0" + sql
    return data + event(2, payload, len(data))


class SourceBinlogAuditTests(unittest.TestCase):
    def checkpoint(self, directory, evidence):
        path = directory / "private.json"
        raw = (json.dumps(evidence, sort_keys=True) + "\n").encode()
        path.write_bytes(raw)
        path.chmod(0o600)
        return {"checkpoint": path, "checkpoint_sha256": hashlib.sha256(raw).hexdigest()}

    def test_resume_is_identical_to_full_across_rotations_restarts_and_repeated_ddl(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            first, second, last = [root / f"binlog.{n:06d}" for n in (186, 187, 188)]
            initial = fixture(2)
            statement = b"ALTER TABLE users ADD x INT"
            data = ddl(initial, statement)
            active = bytearray(data)
            active[21] |= 1
            first.write_bytes(active)
            start = {"file": first.name, "position": len(initial)}
            through = {"file": first.name, "position": len(data)}
            saved = audit.audit(root, start, through)
            checkpoint = self.checkpoint(root, saved)
            self.assertEqual(saved, audit.audit(root, start, through, **checkpoint))
            # The in-use flag clears when the file rotates. Recheck all
            # prefix bytes, including bytes before the original anchor.
            first.write_bytes(data + event(4, struct.pack("<Q", 4) + second.name.encode(), len(data)))
            data = ddl(fixture(1), statement)
            second.write_bytes(data)
            through = {"file": second.name, "position": len(data)}
            middle = audit.audit(root, start, through, **checkpoint)
            self.assertEqual(middle, audit.audit(root, start, through))
            self.assertEqual(len(middle["business_ddl_sha256"]), 2)
            second.write_bytes(data + event(4, struct.pack("<Q", 4) + last.name.encode(), len(data)))
            last.write_bytes(fixture(2) + b"future partial write")
            stop = {"file": last.name, "position": len(fixture(2))}
            full = audit.audit(root, start, stop)
            first.unlink()  # Earlier files already covered by the externally pinned receipt.
            cp = self.checkpoint(root, middle)
            self.assertEqual(full, audit.audit(root, start, stop, **cp))
            argv = [sys.executable, "-B", "-I", audit.__file__, "--directory", directory,
                    "--start", f"{first.name}:{start['position']}", "--stop", f"{last.name}:{stop['position']}",
                    "--workers", "2", "--checkpoint", str(cp["checkpoint"])]
            self.assertEqual(full, json.loads(subprocess.check_output(argv + ["--checkpoint-sha256", cp["checkpoint_sha256"]])))
            incomplete = subprocess.run(argv, capture_output=True)
            self.assertNotEqual(incomplete.returncode, 0)
            self.assertEqual(incomplete.stdout, b"")
            second.unlink()
            with self.assertRaises(OSError):
                audit.audit(root, start, stop, **cp)

    def test_checkpoint_rejects_mismatched_identity_anchor_hash_or_privacy(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / "binlog.000186"
            data = fixture(2)
            path.write_bytes(data)
            start = {"file": path.name, "position": 4}
            stop = {"file": path.name, "position": len(data)}
            saved = audit.audit(root, start, stop)
            cp = self.checkpoint(root, saved)
            for options in ({"checkpoint": cp["checkpoint"]}, {"checkpoint_sha256": cp["checkpoint_sha256"]},
                            dict(cp, checkpoint_sha256="0" * 64)):
                with self.assertRaises(audit.AuditError):
                    audit.audit(root, start, stop, **options)
            for a, b in ((dict(start, position=len(fixture(1))), stop), (start, dict(stop, position=len(data) - 1))):
                with self.assertRaises(audit.AuditError):
                    audit.audit(root, a, b, **cp)
            cp["checkpoint"].chmod(0o644)
            with self.assertRaises(audit.AuditError):
                audit.audit(root, start, stop, **cp)
            wrong = self.checkpoint(root, dict(saved, selected_transactions=1))
            with self.assertRaises(audit.AuditError):
                audit.audit(root, start, stop, **wrong)
            cp = self.checkpoint(root, saved)
            # Even an intact CRC in the new tail must not authorize a new server.
            tail = bytearray(event(3, b"", len(data)))
            struct.pack_into("<I", tail, 5, 456)
            struct.pack_into("<I", tail, len(tail) - 4, zlib.crc32(tail[:-4]))
            path.write_bytes(data + tail)
            with self.assertRaises(audit.AuditError):
                audit.audit(root, start, dict(stop, position=len(data) + len(tail)), **cp)
            data = bytearray(data)
            data[-10] ^= 1
            path.write_bytes(data)
            with self.assertRaises(audit.AuditError):
                audit.audit(root, start, stop, **cp)
            path.write_bytes(data[:-1])
            with self.assertRaises(audit.AuditError):
                audit.audit(root, start, stop, **cp)

    def test_even_pinned_legacy_or_inconsistent_receipts_are_not_checkpoints(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / "binlog.000186"
            path.write_bytes(fixture(1))
            start = {"file": path.name, "position": 4}
            stop = dict(start, position=path.stat().st_size)
            saved = audit.audit(root, start, stop)
            legacy = dict(saved["files"][0])
            del legacy["rotate_to"]
            for override in ({"files": [legacy]}, {"server_ids": [123, 123]}, {"server_ids": [0]},
                             {"selected_transactions": True}, {"parsed_events": 0},
                             {"files": [dict(saved["files"][0], rotate_to="binlog.000199")]}):
                invalid = dict(saved, **override)
                del invalid["evidence_sha256"]
                invalid["evidence_sha256"] = audit.pitr_binlog.receipt_digest(invalid)
                with self.subTest(override=override), self.assertRaises(audit.AuditError):
                    audit.audit(root, start, stop, **self.checkpoint(root, invalid))

    def test_resumed_tail_rejects_bad_crc_open_transaction_and_wrong_database(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / "binlog.000186"
            initial = fixture(1)
            path.write_bytes(initial)
            start = {"file": path.name, "position": 4}
            stop = dict(start, position=len(initial))
            cp = self.checkpoint(root, audit.audit(root, start, stop))
            bad = bytearray(ddl(initial, b"ALTER TABLE users ADD x INT"))
            bad[-1] ^= 1
            for value, error in ((bad, ValueError), (initial + event(34, b"\0" * 42, len(initial)), audit.AuditError),
                                 (ddl(initial, b"ALTER TABLE users ADD x INT", b"unexpected"), audit.restore.RestoreError)):
                path.write_bytes(value)
                with self.assertRaises(error):
                    audit.audit(root, start, dict(stop, position=len(value)), **cp)

    def run_audit(self, data, start, stop=None):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "binlog.000186"
            path.write_bytes(data)
            before = path.read_bytes()
            result = audit.audit(directory, {"file": path.name, "position": start},
                                 {"file": path.name, "position": len(data) if stop is None else stop})
            self.assertEqual(path.read_bytes(), before)
            self.assertEqual(list(Path(directory).iterdir()), [path])
            return result

    def test_active_file_stops_at_snapshot_and_ignores_future_partial_event(self):
        initial = fixture(1)
        value = ddl(initial, b"ALTER TABLE `users` ADD COLUMN x INT")
        result = self.run_audit(value + b"partial later write", len(initial), len(value))
        self.assertEqual(result["selected_transactions"], 1)
        self.assertEqual(result["selected_query_events"], 1)
        self.assertEqual(result["status"], "scope-verified")
        self.assertNotIn("ALTER", str(result))
        self.assertFalse(result["source_uuid_verified"])

    def test_no_default_account_and_preflight_ddl_are_allowed(self):
        initial = fixture(1)
        value = ddl(initial, b"CREATE USER 'fixture'@'%' IDENTIFIED BY 'not-real'", b"")
        value = ddl(value, b"CREATE DATABASE newapi_preflight_20261026000000_9", b"")
        value = ddl(value, b"CREATE TABLE `users` (id INT)", b"newapi_preflight_20261026000000_9")
        result = self.run_audit(value, len(initial))
        self.assertEqual(result["selected_transactions"], 3)
        self.assertEqual(result["business_ddl_sha256"], [])
        self.assertNotIn("fixture", str(result))

    def test_workers_bind_original_statement_bytes_in_file_order_and_reject_gaps(self):
        initial = ddl(fixture(1), b"ALTER TABLE users ADD ignored_before_anchor INT")
        one = b"ALTER TABLE users ADD x VARCHAR(32) DEFAULT 'Case'"
        two = one.replace(b"Case", b"case")
        first = ddl(initial, one)
        first += event(4, struct.pack("<Q", 4) + b"binlog.000187", len(first))
        second = ddl(ddl(fixture(1), two), one)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            (path / "binlog.000186").write_bytes(first)
            (path / "binlog.000187").write_bytes(second)
            argv = [sys.executable, "-I", "-B", audit.__file__, "--directory", directory,
                    "--start", f"binlog.000186:{len(initial)}", "--stop", f"binlog.000187:{len(second)}"]
            sequential = json.loads(subprocess.check_output(argv))
            parallel = json.loads(subprocess.check_output(argv + ["--workers", "2"]))
            self.assertEqual(sequential, parallel)
            self.assertEqual(parallel["business_ddl_sha256"],
                             [hashlib.sha256(stmt).hexdigest() for stmt in (one, two, one)])
            (path / "binlog.000187").unlink()
            for workers in ("0", "2", "17"):
                failed = subprocess.run(argv + ["--workers", workers], capture_output=True)
                self.assertNotEqual(failed.returncode, 0)
                self.assertEqual(failed.stdout, b"")
                self.assertNotIn(b"ALTER", failed.stderr)

    def test_business_default_account_and_cross_database_ddl_rejected(self):
        initial = fixture(1)
        for sql, database in ((b"CREATE USER 'fixture'@'%'", b"new-api"),
                              (b"ALTER TABLE `other`.`users` ADD x INT", b"new-api"),
                              (b"ALTER TABLE `new-api`.`users` ADD x INT", b"other")):
            with self.subTest(sql=sql), self.assertRaises(audit.restore.RestoreError):
                self.run_audit(ddl(initial, sql, database), len(initial))

    def test_bad_crc_anchor_and_snapshot_boundaries_fail_closed(self):
        initial = fixture(1)
        value = bytearray(ddl(initial, b"ALTER TABLE users ADD x INT"))
        value[-5] ^= 1
        with self.assertRaises(ValueError):
            self.run_audit(bytes(value), len(initial))
        value = ddl(initial, b"ALTER TABLE users ADD x INT")
        for start, stop in ((len(initial) - 1, len(value)), (len(initial), len(value) - 1),
                            (len(initial) - 31, len(value))):
            with self.subTest(start=start, stop=stop), self.assertRaises(audit.AuditError):
                self.run_audit(value, start, stop)

    def test_sequence_requires_all_files_and_matching_rotate(self):
        initial = fixture(1)
        first = initial + event(4, struct.pack("<Q", 4) + b"binlog.000187", len(initial))
        second = fixture(1)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            (path / "binlog.000186").write_bytes(first)
            start, stop = {"file": "binlog.000186", "position": len(initial)}, {"file": "binlog.000187", "position": len(second)}
            with self.assertRaises(OSError):
                audit.audit(path, start, stop)
            (path / "binlog.000187").write_bytes(second)
            result = audit.audit(path, start, stop)
            self.assertEqual(len(result["files"]), 2)
            self.assertEqual(result["selected_transactions"], 1)

    def test_huge_event_length_rejected_before_payload_read(self):
        initial = fixture(1)
        header = audit.pitr_binlog.HEADER.pack(1, 30, 1, audit.pitr_binlog.MAX_EVENT + 1, len(initial) + 19, 0)
        with self.assertRaises(audit.AuditError):
            self.run_audit(initial + header, len(initial))


if __name__ == "__main__":
    unittest.main()
