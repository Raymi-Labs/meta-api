"""No production access: final audit gates, query scoping and private diagnostics."""
import contextlib
import copy
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("mysql_final_audit", Path(__file__).with_name("mysql-final-audit.py"))
final = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(final)
SOURCE = "11111111-1111-1111-1111-111111111111"
TARGET = "22222222-2222-2222-2222-222222222222"
B = {"file": "binlog.000003", "position": 123}
STOP = {"file": "binlog.000004", "position": 456}


def evidence():
    tables = {name: {"kind": "BASE TABLE", "count": 2, "schema_sha256": "e" * 64, "data_sha256": "data"}
              for name in ["logs", "users", *[f"t{index}" for index in range(74)]]}
    audit = {"database": "new-api", "database_settings": ["utf8mb4", "utf8mb4_unicode_ci"], "tables": tables, "objects": {}}
    ref = {"status": "success", "verification": "independent-snapshot-comparison", "source_uuid": SOURCE,
           "database": "new-api", "differences": [], "reference_audit": audit, "incremental_audit": copy.deepcopy(audit),
           "chain": {"stop": B}, "replay_window": {"after": {"logs": {"max_id": 10}}}, "backup_b_manifest_sha256": "a" * 64}
    receipt = {"status": "seed-verified", "format_version": 1, "source_uuid": SOURCE, "target_uuid": TARGET,
               "database": "new-api", "manifest_sha256": "a" * 64, "anchor": B, "table_count": 76,
               "audit_sha256": hashlib.sha256(final.audit.canonical(audit)).hexdigest()}
    chain = {"status": "scope-verified", "format_version": 1, "database": "new-api", "start": B,
             "stop": STOP, "server_ids": [0, 1], "files": [{"file": "binlog.000003"}]}
    return ref, receipt, chain


class Transport:
    def __init__(self):
        self.calls, self.guards = [], 0

    def guard(self):
        self.guards += 1

    def query(self, sql):
        self.calls.append(sql)
        if "COLUMN_NAME,DATA_TYPE" in sql:
            return [["id", "bigint"]]
        if "INDEX_NAME='PRIMARY'" in sql:
            return [["id"]]
        if "IS_VISIBLE='YES'" in sql:
            return [["idx_created_at_id"]]
        if "MAX(`id`)" in sql:
            return [[12]]
        if "COUNT(*)" in sql and "FORCE INDEX" in sql:
            return [[2 if " WHERE " in sql else 4]]
        if "COUNT(*)" in sql:
            return [[2]]
        return []

    def lines(self, sql):
        self.calls.append(sql)
        return iter((b"a" * 64 + b"\n", b"b" * 64 + b"\n"))


class FinalAuditTests(unittest.TestCase):
    def test_parallel_tasks_prioritize_large_tables_preserve_order_and_propagate_errors(self):
        rows = [["small", "BASE TABLE"], ["second", "BASE TABLE"], ["first", "BASE TABLE"]]
        schedule = final.frozen_table_map(2, {"first": 30, "second": 20})
        started = []
        barrier = threading.Barrier(2, timeout=5)

        def task(row):
            started.append(row[0])
            if row[0] != "small":
                barrier.wait()
            return tuple(row)

        self.assertEqual(schedule(task, rows), list(map(tuple, rows)))
        self.assertEqual(set(started[:2]), {"first", "second"})

        def failed(row):
            if row[0] == "second":
                raise final.seed.MigrationError("reader failed")
            return tuple(row)

        with self.assertRaisesRegex(final.seed.MigrationError, "reader failed"):
            schedule(failed, rows)

    def test_parallel_collection_still_requires_both_guards_and_valid_worker_bound(self):
        binding = final.bind_evidence(*evidence(), SOURCE, STOP)
        for workers in (0, 9, True, "2"):
            with self.assertRaises(final.seed.MigrationError):
                final.collect(Transport(), binding, STOP, workers=workers)
        with patch.object(final.audit, "audit_database", return_value=evidence()[0]["reference_audit"]) as audit:
            for call in (0, 1):
                tr = Transport()
                with patch.object(tr, "guard", side_effect=[None] * call + [final.seed.MigrationError("drift")]):
                    with self.assertRaisesRegex(final.seed.MigrationError, "drift"):
                        final.collect(tr, binding, STOP, workers=2)
                self.assertEqual(audit.call_count, call)

    def test_upgrade_rehearsal_preserves_original_seed_and_matches_only_reviewed_schema(self):
        ref, receipt, chain = evidence()
        for baseline in (ref["reference_audit"], ref["incremental_audit"]):
            for name in ["channels", *[f"extra{i}" for i in range(61)]]:
                baseline["tables"][name] = dict(baseline["tables"]["users"])
        receipt["table_count"] = 138
        prior = final.table_scope(ref["reference_audit"]["tables"])
        expected = dict(prior, admin_roles="1" * 64, user_admin_roles="2" * 64, channels="3" * 64)
        images = ["ghcr.io/raymi-labs/meta-api@sha256:" + x * 64 for x in ("4", "5")]
        mysql_id = "sha256:" + "6" * 64
        statements = ["7" * 64, "8" * 64, "9" * 64]
        chain["business_ddl_sha256"] = list(statements)
        report = {"result": "passed", "deploy_mode": "blue-green", "schema_source": "provided-schema-only",
                  "mysql": "8.0.46", "mysql_image": "mysql@" + mysql_id, "preflight_passes": 2,
                  "image": images[-1], "schema_transition": {"images": images, "after_scope": expected,
                  "before_sha256": hashlib.sha256(final.audit.canonical(prior)).hexdigest(),
                  "business_ddl_sha256": statements}}

        def bind(proof=report, source_chain=chain, seed=receipt):
            return final.bind_evidence(ref, seed, source_chain, SOURCE, STOP, transition=proof,
                                       app_image=images[-1], mysql_id=mysql_id)

        self.assertEqual(bind(None)["table_scope"], prior)
        self.assertEqual(bind()["table_scope"], expected)
        after = copy.deepcopy(ref["reference_audit"])
        for name, digest in expected.items():
            after["tables"][name] = dict(after["tables"]["users"], schema_sha256=digest)
        with patch.object(final.audit, "audit_database", return_value=after):
            with self.assertRaises(final.seed.MigrationError):
                final.collect(Transport(), bind(None), STOP)
            self.assertEqual(len(final.collect(Transport(), bind(), STOP)["audit"]["tables"]), 140)
            after["tables"]["channels"]["schema_sha256"] = "0" * 64
            with self.assertRaises(final.seed.MigrationError):
                final.collect(Transport(), bind(), STOP)
        with self.assertRaises(final.seed.MigrationError):
            bind(seed=dict(receipt, table_count=140))
        for value in (None, [], list(reversed(statements)), statements + statements[:1]):
            with self.assertRaises(final.seed.MigrationError):
                bind(source_chain=dict(chain, business_ddl_sha256=value))
        for change in ({"result": "failed"}, {"image": images[0]}, {"mysql_image": "mysql:latest"},
                       {"preflight_passes": 1}, {"deploy_mode": "single"}):
            with self.assertRaises(final.seed.MigrationError):
                bind(dict(report, **change))
        for change in ({"images": ["latest", images[-1]]}, {"before_sha256": "a" * 64},
                       {"after_scope": dict(expected, logs="0" * 64)}, {"after_scope": dict(expected, users="c" * 64)},
                       {"after_scope": dict(expected, extra="0" * 64)}, {"after_scope": dict(expected, channels="x")},
                       {"after_scope": {k: v for k, v in expected.items() if k != "users"}}):
            with self.assertRaises(final.seed.MigrationError):
                bind(dict(report, schema_transition=dict(report["schema_transition"], **change)))

    def test_expanded_schema_binds_exact_table_set_and_normalized_ddl(self):
        ref, receipt, chain = evidence()
        for baseline in (ref["reference_audit"], ref["incremental_audit"]):
            for i in range(62):
                baseline["tables"][f"extra{i}"] = dict(baseline["tables"]["users"])
        with self.assertRaises(final.seed.MigrationError):
            final.bind_evidence(ref, receipt, chain, SOURCE, STOP)
        receipt["table_count"] = 138
        binding = final.bind_evidence(ref, receipt, chain, SOURCE, STOP)
        self.assertEqual(len(binding["table_scope"]), 138)
        with patch.object(final.audit, "audit_database", return_value=ref["reference_audit"]):
            self.assertEqual(len(final.collect(Transport(), binding, STOP)["audit"]["tables"]), 138)
        for kind in ("rename", "schema", "missing", "view"):
            result = copy.deepcopy(ref["reference_audit"])
            tables = result["tables"]
            if kind == "rename":
                tables["replacement"] = tables.pop("extra0")
            elif kind == "schema":
                tables["extra0"]["schema_sha256"] = "1" * 64
            elif kind == "missing":
                del tables["extra0"]
            else:
                tables["extra0"]["kind"] = "VIEW"
            with self.subTest(kind=kind), patch.object(final.audit, "audit_database", return_value=result):
                with self.assertRaises(final.seed.MigrationError):
                    final.collect(Transport(), binding, STOP)

    def test_baseline_seed_and_range_evidence_must_bind_exactly(self):
        ref, receipt, chain = evidence()
        binding = final.bind_evidence(ref, receipt, chain, SOURCE, STOP)
        self.assertEqual(binding["logs_after_id"], 10)
        self.assertEqual(binding["source_server_id"], 1)
        receipt["audit_sha256"] = "d" * 64
        binding = final.bind_evidence(ref, receipt, chain, SOURCE, STOP)
        self.assertEqual(binding["seed_audit_sha256"], "d" * 64)
        self.assertNotEqual(binding["seed_audit_sha256"], binding["baseline_audit_sha256"])
        for index, field, value in ((0, "differences", ["users:data_sha256"]), (1, "audit_sha256", "wrong"),
                                    (1, "target_uuid", SOURCE), (2, "start", STOP), (2, "server_ids", [1, 2])):
            values = list(evidence())
            values[index][field] = value
            with self.subTest(field=field), self.assertRaises(final.seed.MigrationError):
                final.bind_evidence(*values, SOURCE, STOP)

    def test_logs_predicate_is_before_order_and_group_and_does_not_touch_other_tables(self):
        scoped = final.LogsSuffix(Transport(), 10)
        fingerprint = "SELECT SHA2(CAST(JSON_ARRAY(HEX(CAST(`id` AS BINARY))) AS BINARY),256) AS row_hash FROM `new-api`.`logs` ORDER BY `id`"
        self.assertIn(" WHERE `id`>10 ORDER BY `id`", scoped.rewrite(fingerprint))
        self.assertEqual(scoped.rewrite("SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs`"),
                         "SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs` WHERE `id`>10")
        financial = "SELECT JSON_ARRAY(`type`,COUNT(*),SUM(`quota`)) FROM `new-api`.`logs` GROUP BY `type` ORDER BY `type`"
        self.assertIn(" WHERE `id`>10 GROUP BY `type` ORDER BY `type`", scoped.rewrite(financial))
        for sql in ("SHOW CREATE TABLE `new-api`.`logs`", fingerprint.replace("`.`logs`", "`.`users`")):
            self.assertEqual(scoped.rewrite(sql), sql)

    def test_unexpected_logs_query_shapes_fail_closed(self):
        scoped = final.LogsSuffix(Transport(), 10)
        for sql in ("SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs` WHERE id>0",
                    "SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs`; DROP TABLE users",
                    "SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs` JOIN users ON 1=1",
                    "SELECT * FROM `new-api`.`logs`"):
            with self.subTest(sql=sql), self.assertRaises(final.seed.MigrationError):
                scoped.rewrite(sql)

    def test_collection_scopes_suffix_only_and_counts_old_prefix_by_covering_index(self):
        ref, receipt, chain = evidence()
        binding = final.bind_evidence(ref, receipt, chain, SOURCE, STOP)
        transport = Transport()

        def fake_audit(query, lines, database):
            query("SELECT JSON_ARRAY(COUNT(*)) FROM `new-api`.`logs`")
            query("SELECT JSON_ARRAY(`type`,COUNT(*),SUM(`quota`)) FROM `new-api`.`logs` GROUP BY `type` ORDER BY `type`")
            list(lines("SELECT SHA2(value,256) AS row_hash FROM `new-api`.`logs` ORDER BY `id`"))
            list(lines("SELECT SHA2(value,256) AS row_hash FROM `new-api`.`users` ORDER BY `id`"))
            return copy.deepcopy(ref["reference_audit"])

        with patch.object(final.audit, "audit_database", side_effect=fake_audit):
            report = final.collect(transport, binding, STOP)
        self.assertEqual(transport.guards, 2)
        self.assertEqual(report["logs_coverage"]["old_prefix_count"], 2)
        self.assertEqual(report["logs_coverage"]["suffix_rows_hashed"], 2)
        self.assertFalse(report["logs_coverage"]["old_prefix_rehashed"])
        self.assertIn("UPDATE", report["limitations"][0])
        hashes = [sql for sql in transport.calls if " AS row_hash" in sql]
        self.assertIn(" WHERE `id`>10 ORDER BY", hashes[0])
        self.assertNotIn(" WHERE ", hashes[1])
        counts = [sql for sql in transport.calls if "FORCE INDEX" in sql]
        self.assertEqual(len(counts), 2)
        self.assertTrue(all("`idx_created_at_id`" in sql for sql in counts))
        self.assertIn(" WHERE `id`<=10", counts[1])

    def make_guard(self, role="source", override=None):
        db = final.FrozenDatabase(role, SOURCE if role == "source" else TARGET, SOURCE,
                                  "newapi-mysql", "a" * 64, "sha256:" + "b" * 64, STOP, 1)
        row = ["8.0.46", SOURCE if role == "source" else TARGET, 1 if role == "source" else 9,
               "OFF", "ROW", 1, 1, 1, 1]
        def query(sql):
            if "@@version" in sql:
                return [row]
            if "SCHEMATA" in sql:
                return [["new-api"]]
            return [[(override or {}).get("writers" if "innodb_trx" in sql else "replication", 0)]]
        db.query = query
        db.sql = lambda sql: b"binlog.000004\t456\t\t\t\n"
        status = {"Source_UUID": SOURCE, "Source_Server_Id": "1", "Replica_IO_Running": "No", "Replica_SQL_Running": "No",
                  "Last_IO_Errno": "0", "Last_SQL_Errno": "0", "Relay_Source_Log_File": "binlog.000004", "Exec_Source_Log_Pos": "456",
                  "Auto_Position": "0", "Replicate_Do_DB": "new-api"}
        db.replica_status = lambda: status
        return db, row, status

    def test_source_server_id_one_is_valid_but_uuid_readonly_and_writer_gates_are_required(self):
        db, row, _ = self.make_guard()
        db.guard()
        for position, value in ((1, TARGET), (5, 0), (6, 0), (7, 0), (8, 0)):
            db, row, _ = self.make_guard()
            row[position] = value
            with self.subTest(position=position), self.assertRaises(final.seed.MigrationError):
                db.guard()
        for change in ({"writers": 1}, {"replication": 1}):
            db, _, _ = self.make_guard(override=change)
            with self.assertRaises(final.seed.MigrationError):
                db.guard()

    def test_target_requires_stopped_threads_exact_execution_coordinate_and_scope(self):
        db, _, _ = self.make_guard("target")
        db.guard()
        for key, value in (("Source_UUID", TARGET), ("Exec_Source_Log_Pos", "455"), ("Replica_SQL_Running", "Yes"),
                           ("Last_SQL_Errno", "1062"), ("Replicate_Ignore_Table", "new-api.logs")):
            db, _, status = self.make_guard("target")
            status[key] = value
            with self.subTest(key=key), self.assertRaises(final.seed.MigrationError):
                db.guard()

    def test_compare_output_contains_only_table_names_and_reasons(self):
        ref, receipt, chain = evidence()
        shared = {"format_version": 1, "source_uuid": SOURCE, "final_coordinate": STOP,
                  "binding": {}, "evidence": {}, "scope": "bounded", "audit": ref["reference_audit"], "logs_coverage": {}}
        left = dict(copy.deepcopy(shared), role="source")
        right = dict(copy.deepcopy(shared), role="target")
        right["audit"]["tables"]["users"]["financial"] = {"private_balance": "999999-secret-private-value"}
        with tempfile.TemporaryDirectory() as directory:
            source, target = Path(directory) / "source.json", Path(directory) / "target.json"
            final.seed.write_json(source, left)
            final.seed.write_json(target, right)
            out, err = io.StringIO(), io.StringIO()
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = final.main(["compare", "--source", str(source), "--target", str(target)])
            self.assertEqual(code, 1)
            self.assertEqual(json.loads(out.getvalue())["differences"], ["users:financial"])
            self.assertNotIn("999999-secret-private-value", out.getvalue() + err.getvalue())

    def test_private_evidence_hash_and_permissions_are_checked(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "evidence.json"
            path.write_text('{"private":"never-print-this"}')
            path.chmod(0o600)
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            self.assertEqual(final.read_bound(path, digest)["private"], "never-print-this")
            with self.assertRaises(final.seed.MigrationError):
                final.read_bound(path, "f" * 64)
            path.chmod(0o644)
            with self.assertRaises(final.seed.MigrationError):
                final.read_bound(path, digest)


@unittest.skipUnless(os.environ.get("NEWAPI_FINAL_AUDIT_MYSQL_IMAGE"), "opt-in isolated MySQL 8.0.46 exercise")
class RealFinalAuditTests(unittest.TestCase):
    def test_real_138_table_source_audit_and_logs_suffix_semantics(self):
        # IsolatedMySQL checks the exact tools image label, owns a unique volume
        # and container, and enforces network none with no ports or host binds.
        with final.seed.restore.IsolatedMySQL(os.environ["NEWAPI_FINAL_AUDIT_MYSQL_IMAGE"], binlog=True) as server:
            ddl = ["CREATE DATABASE `new-api` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;",
                   "CREATE TABLE `new-api`.logs(id BIGINT PRIMARY KEY,created_at BIGINT,type INT,quota INT,content TEXT, KEY idx_created_at_id(id,created_at)) ENGINE=InnoDB;",
                   "CREATE TABLE `new-api`.users(id BIGINT PRIMARY KEY,quota BIGINT) ENGINE=InnoDB;",
                   "INSERT INTO `new-api`.logs VALUES(2,1,2,900,'old-prefix-private'),(10,2,2,800,'at-boundary-private'),(11,3,2,20,'suffix-private'),(12,4,6,5,'refund-private');",
                   "INSERT INTO `new-api`.users VALUES(1,100),(2,200);"]
            ddl += [f"CREATE TABLE `new-api`.t{index}(id BIGINT PRIMARY KEY) ENGINE=InnoDB;" for index in range(136)]
            ddl += ["SET GLOBAL super_read_only=ON;"]
            server.exec(["mysql", "--user=root", "-e", "\n".join(ddl)])
            server_uuid, server_id = server.query("SELECT JSON_ARRAY(@@server_uuid,@@server_id)")[0]
            fields = server.exec(["mysql", "--user=root", "--batch", "--skip-column-names", "-e", "SHOW MASTER STATUS"]).decode().strip().split("\t")
            point = {"file": fields[0], "position": int(fields[1])}
            image_id = json.loads(server.run(["docker", "inspect", server.container_id]))[0]["Image"]
            transport = final.FrozenDatabase("source", server_uuid, server_uuid, "newapi-mysql", server.container_id, image_id, point, server_id)
            transport.assert_container = server.assert_owned
            baseline = final.audit.audit_database(transport.query, transport.lines, "new-api")
            result = final.collect(transport, {"logs_after_id": 10, "baseline_logs_count": 2,
                                              "table_scope": final.table_scope(baseline["tables"])}, point)
            parallel = final.collect(transport, {"logs_after_id": 10, "baseline_logs_count": 2,
                                                "table_scope": final.table_scope(baseline["tables"])}, point,
                                     workers=4, baseline_counts={"users": 10, "logs": 50})
            self.assertEqual(final.audit.canonical(result), final.audit.canonical(parallel))
            self.assertEqual(len(result["audit"]["tables"]), 138)
            self.assertEqual(result["logs_coverage"]["total_count"], 4)
            self.assertEqual(result["logs_coverage"]["old_prefix_count"], 2)
            self.assertEqual(result["logs_coverage"]["max_id"], 12)
            self.assertEqual(result["audit"]["tables"]["logs"]["count"], 2)
            self.assertEqual(result["audit"]["tables"]["logs"]["financial"]["rows"], [[2, 1, "20.000000000000"], [6, 1, "5.000000000000"]])
            self.assertEqual(result["audit"]["tables"]["users"]["financial"]["rows"], [[2, "300.000000000000"]])
            self.assertNotIn("private", json.dumps(result))
            # Exercise real batch/header parsing with one stopped channel;
            # never start its receiver or connect to any external endpoint.
            server.exec(["mysql", "--user=root", "-e",
                         "CHANGE REPLICATION SOURCE TO SOURCE_HOST='127.0.0.1',SOURCE_PORT=13306,SOURCE_USER='fixture',SOURCE_LOG_FILE='binlog.000001',SOURCE_LOG_POS=4;"])
            status = transport.replica_status()
            self.assertEqual(status["Source_Host"], "127.0.0.1")
            self.assertEqual(status["Replica_IO_Running"], "No")
            self.assertEqual(status["Replica_SQL_Running"], "No")
            self.assertEqual(status["Last_IO_Error"], "")
            print(json.dumps({"mysql": "8.0.46", "tables": len(result["audit"]["tables"]), "logs_full_count": 4,
                              "logs_prefix_count": 2, "logs_suffix_hashed": 2,
                              "source_guards_passed": True, "old_logs_prefix_rehashed": False}))


if __name__ == "__main__":
    unittest.main()
