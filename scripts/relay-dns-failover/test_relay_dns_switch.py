from __future__ import annotations

import contextlib
import datetime as dt
import io
import json
import os
import tempfile
import threading
import unittest
import urllib.request
import urllib.response
from email.message import Message
from pathlib import Path
from unittest import mock
from zoneinfo import ZoneInfo

import relay_dns_switch as relay


SHANGHAI = ZoneInfo("Asia/Shanghai")
UTC = dt.timezone.utc
DOMAINS = ["meta-api.com", "meta-api.vip", "cn.meta-api.vip"]


def make_config(root: str | None = None) -> dict:
    root = root or "/tmp"
    return {
        "timezone_name": "Asia/Shanghai",
        "timezone": SHANGHAI,
        "peak_start_hour": 9,
        "peak_end_hour": 21,
        "ttl": 60,
        "fail_threshold": 2,
        "recover_threshold": 3,
        "schedule_healthy_threshold": 1,
        "probe_timeout_seconds": 5.0,
        "state_file": str(Path(root) / "state.json"),
        "lock_file": str(Path(root) / "state.json.lock"),
        "nodes": {
            "peak": {"ip": "68.166.252.187"},
            "offpeak": {"ip": "155.103.118.155"},
        },
        "domains": [{"name": domain, "zone": "meta-api.com" if domain == "meta-api.com" else "meta-api.vip"} for domain in DOMAINS],
    }


def write_cli_config(directory: str, config: dict) -> Path:
    path = Path(directory) / "config.json"
    raw = {key: config[key] for key in ("nodes", "domains", "state_file", "lock_file")}
    path.write_text(json.dumps(raw), encoding="utf-8")
    return path


def records(active: str = "peak", *, wrong_ip: str | None = None, wrong_ttl: str | None = None, proxied: str | None = None) -> dict:
    cfg = make_config()
    result = {}
    for index, domain in enumerate(DOMAINS):
        node_name = active
        content = cfg["nodes"][node_name]["ip"]
        ttl = 60
        proxy = False
        if domain == wrong_ip:
            content = "192.0.2.20"
        if domain == wrong_ttl:
            ttl = 300
        if domain == proxied:
            proxy = True
        result[domain] = {"id": f"record-{index}", "zone_id": f"zone-{index}", "content": content, "ttl": ttl, "proxied": proxy}
    return result


def probes(peak_ok: bool = True, offpeak_ok: bool = True) -> dict:
    result = {}
    for node, ok in (("peak", peak_ok), ("offpeak", offpeak_ok)):
        result[node] = {
            domain: {"healthy": ok, "latency_ms": 18.25 if ok else 5000.0, "error": None if ok else "timeout"}
            for domain in DOMAINS
        }
    return result


def utc_at(local_day: int, hour: int, minute: int = 0) -> dt.datetime:
    return dt.datetime(2026, 12, local_day, hour, minute, tzinfo=SHANGHAI).astimezone(UTC)


class FakeCloudflare:
    def __init__(self, dns_records: dict, *, fail_once_on: str | None = None):
        self.records = json.loads(json.dumps(dns_records))
        self.fail_once_on = fail_once_on
        self.patch_calls = []
        self.read_calls = []

    def read_managed_records(self, domains):
        self.read_calls.append([item["name"] for item in domains])
        return json.loads(json.dumps(self.records))

    def patch_record(self, zone_id, record_id, changes):
        self.patch_calls.append((zone_id, record_id, dict(changes)))
        if record_id == self.fail_once_on:
            self.fail_once_on = None
            raise relay.CloudflareAPIError("simulated Cloudflare PATCH failure")
        record = next(record for record in self.records.values() if record["id"] == record_id)
        record.update(changes)
        return dict(record)


@contextlib.contextmanager
def healthy_peak_ticks(client):
    with (
        mock.patch.object(relay, "CloudflareClient", return_value=client),
        mock.patch.object(relay, "probe_all_domains", return_value=probes()) as probe,
        mock.patch.object(relay, "scheduled_node_at", return_value="peak"),
        mock.patch.dict(os.environ, {"CF_API_TOKEN": "test-token"}),
    ):
        yield probe


class ScheduleTests(unittest.TestCase):
    def test_example_config_matches_requested_relay_domains(self):
        config = relay.load_config(Path(__file__).with_name("config.example.json"))
        self.assertEqual(config["nodes"]["peak"]["ip"], "68.166.252.187")
        self.assertEqual(config["nodes"]["offpeak"]["ip"], "155.103.118.155")
        self.assertEqual([item["name"] for item in config["domains"]], DOMAINS)
        self.assertEqual((config["peak_start_hour"], config["peak_end_hour"], config["ttl"]), (9, 21, 60))

    def test_peak_window_boundaries_in_asia_shanghai(self):
        cases = [(8, 59, "offpeak"), (9, 0, "peak"), (20, 59, "peak"), (21, 0, "offpeak")]
        for hour, minute, expected in cases:
            with self.subTest(hour=hour, minute=minute):
                moment = dt.datetime(2026, 12, 12, hour, minute, tzinfo=SHANGHAI)
                self.assertEqual(relay.scheduled_node_at(moment, SHANGHAI, 9, 21), expected)

    def test_wrap_around_peak_window(self):
        cases = [(21, "offpeak"), (22, "peak"), (5, "peak"), (6, "offpeak")]
        for hour, expected in cases:
            with self.subTest(hour=hour):
                moment = dt.datetime(2026, 12, 12, hour, 0, tzinfo=SHANGHAI)
                self.assertEqual(relay.scheduled_node_at(moment, SHANGHAI, 22, 6), expected)


class DecisionTests(unittest.TestCase):
    def setUp(self):
        self.config = make_config()
        self.state = relay.empty_state()
        self.state["active_node"] = "peak"
        self.state["last_reconcile_ts"] = relay._iso_utc(utc_at(12, 8, 59))
        self.state["nodes"]["peak"]["consecutive_successes"] = 5
        self.state["nodes"]["offpeak"]["consecutive_successes"] = 5

    def decide_tick(self, peak_ok, offpeak_ok, scheduled="peak", dns=None, moment=None):
        sample = probes(peak_ok, offpeak_ok)
        health = relay.update_probe_state(self.state, sample, moment or utc_at(12, 12))
        return relay.decide_action(self.state, health, scheduled, dns or records("peak"), self.config, moment or utc_at(12, 12))

    def test_one_failure_does_not_fail_over_but_two_do(self):
        first = self.decide_tick(False, True)
        self.assertNotEqual(first["reason"], "failover")
        self.assertEqual(self.state["nodes"]["peak"]["consecutive_failures"], 1)
        second = self.decide_tick(False, True)
        self.assertEqual(second["reason"], "failover")
        self.assertEqual(second["target_node"], "offpeak")
        self.assertTrue(self.state["failover_active"])

    def test_failback_waits_for_three_successes(self):
        self.state["active_node"] = "offpeak"
        self.state["failover_active"] = True
        self.state["nodes"]["peak"]["recovery_pending"] = True
        self.state["nodes"]["peak"]["consecutive_successes"] = 0
        for number in (1, 2):
            result = self.decide_tick(True, True, dns=records("offpeak"))
            self.assertNotEqual(result["reason"], "failback")
            self.assertEqual(result["target_node"], "offpeak")
            self.assertEqual(self.state["nodes"]["peak"]["consecutive_successes"], number)
        result = self.decide_tick(True, True, dns=records("offpeak"))
        self.assertEqual(result["reason"], "failback")
        self.assertEqual(result["target_node"], "peak")
        self.assertFalse(self.state["failover_active"])

    def test_prior_failure_requires_recovery_threshold_even_without_failover_flag(self):
        self.state["active_node"] = "offpeak"
        self.state["nodes"]["peak"]["recovery_pending"] = True
        self.state["nodes"]["peak"]["consecutive_successes"] = 0
        for _ in range(2):
            result = self.decide_tick(True, True, dns=records("offpeak"))
            self.assertEqual(result["action"], "hold_recovering")
        result = self.decide_tick(True, True, dns=records("offpeak"))
        self.assertEqual(result["reason"], "failback")
        self.assertEqual(result["target_node"], "peak")

    def test_scheduled_transitions_happen_on_first_healthy_tick(self):
        self.state["active_node"] = "offpeak"
        self.state["nodes"]["peak"]["consecutive_successes"] = 0
        result = self.decide_tick(True, True, scheduled="peak", dns=records("offpeak"), moment=utc_at(12, 9))
        self.assertEqual((result["reason"], result["target_node"]), ("schedule", "peak"))
        self.state["active_node"] = "peak"
        self.state["nodes"]["offpeak"]["consecutive_successes"] = 0
        result = self.decide_tick(True, True, scheduled="offpeak", dns=records("peak"), moment=utc_at(12, 21))
        self.assertEqual((result["reason"], result["target_node"]), ("schedule", "offpeak"))

    def test_scheduled_unhealthy_holds_current_healthy_node(self):
        self.state["active_node"] = "offpeak"
        result = self.decide_tick(False, True, scheduled="peak", dns=records("offpeak"))
        self.assertEqual(result["action"], "hold_scheduled_unhealthy")
        self.assertEqual(result["target_node"], "offpeak")
        self.assertEqual(result["patches"], [])

    def test_unknown_active_uses_healthy_standby_when_schedule_target_is_unhealthy(self):
        mixed = records("offpeak")
        mixed["meta-api.com"]["content"] = "192.0.2.1"
        mixed["meta-api.vip"]["content"] = "192.0.2.2"
        self.state["active_node"] = None
        result = self.decide_tick(False, True, scheduled="peak", dns=mixed)
        self.assertEqual(result["action"], "hold_scheduled_unhealthy")
        self.assertEqual(result["target_node"], "offpeak")
        self.assertEqual(len(result["patches"]), 2)

    def test_dual_down_holds_without_dns_writes(self):
        result = self.decide_tick(False, False, scheduled="peak")
        self.assertEqual(result["action"], "hold_dual_unhealthy")
        self.assertEqual(result["patches"], [])

    def test_manual_override_takes_precedence_when_both_nodes_are_unhealthy(self):
        relay.set_manual_override(self.state, "offpeak", 30, utc_at(12, 12))
        result = self.decide_tick(False, False, scheduled="peak", dns=records("peak"))
        self.assertEqual((result["reason"], result["target_node"]), ("manual_override", "offpeak"))
        self.assertEqual([patch["domain"] for patch in result["patches"]], DOMAINS)
        for patch in result["patches"]:
            self.assertEqual(patch["changes"], {"content": self.config["nodes"]["offpeak"]["ip"]})

    def test_wrong_ip_is_repaired_only_for_mismatching_record(self):
        result = self.decide_tick(True, True, scheduled="peak", dns=records("peak", wrong_ip="meta-api.vip"))
        self.assertEqual(result["reason"], "drift_repair")
        self.assertEqual(len(result["patches"]), 1)
        self.assertEqual(result["patches"][0]["domain"], "meta-api.vip")
        self.assertEqual(result["patches"][0]["changes"], {"content": "68.166.252.187"})

    def test_wrong_ttl_is_repaired_only_for_mismatching_record(self):
        result = self.decide_tick(True, True, scheduled="peak", dns=records("peak", wrong_ttl="cn.meta-api.vip"))
        self.assertEqual(result["reason"], "drift_repair")
        self.assertEqual(len(result["patches"]), 1)
        self.assertEqual(result["patches"][0]["changes"], {"ttl": 60})

    def test_proxied_true_is_repaired_without_ever_enabling_proxy(self):
        result = self.decide_tick(True, True, scheduled="peak", dns=records("peak", proxied="meta-api.com"))
        self.assertEqual(len(result["patches"]), 1)
        self.assertEqual(result["patches"][0]["changes"], {"proxied": False})

    def test_all_records_matching_target_is_idempotent_noop(self):
        result = self.decide_tick(True, True, scheduled="peak", dns=records("peak"))
        self.assertEqual(result["action"], "noop")
        self.assertEqual(result["patches"], [])

    def test_manual_override_expiry_and_auto_clear(self):
        now = utc_at(12, 10)
        relay.set_manual_override(self.state, "offpeak", 5, now)
        self.assertEqual(self.state["manual_override"]["node"], "offpeak")
        self.assertEqual(self.state["manual_override"]["expires_at"], relay._iso_utc(now + dt.timedelta(minutes=5)))
        result = self.decide_tick(True, True, scheduled="peak", dns=records("peak"), moment=now)
        self.assertEqual((result["reason"], result["target_node"]), ("manual_override", "offpeak"))
        self.decide_tick(True, True, scheduled="peak", dns=records("peak"), moment=now + dt.timedelta(minutes=5))
        self.assertIsNone(self.state["manual_override"])
        relay.set_manual_override(self.state, "peak", None, now)
        relay.set_manual_override(self.state, "auto", None, now)
        self.assertIsNone(self.state["manual_override"])


class ReconcileTests(unittest.TestCase):
    def test_reconcile_patches_only_one_record_for_partial_drift(self):
        config = make_config()
        state = relay.empty_state()
        state["active_node"] = "peak"
        client = FakeCloudflare(records("peak", wrong_ttl="meta-api.vip"))
        report = relay.run_reconcile(config, state, client, moment=utc_at(12, 13), probes=probes())
        self.assertEqual(len(client.patch_calls), 1)
        self.assertEqual(client.patch_calls[0][1], "record-1")
        self.assertEqual(client.patch_calls[0][2], {"ttl": 60})
        self.assertEqual(report["decision"]["reason"], "drift_repair")

    def test_corrupt_state_json_recovers_to_fresh_state(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "state.json"
            path.write_text("{ broken", encoding="utf-8")
            state, error = relay.read_state(path)
            self.assertIsNotNone(error)
            self.assertEqual(state["schema_version"], 1)
            self.assertEqual(state["nodes"]["peak"]["consecutive_failures"], 0)

    def test_read_state_keeps_only_well_formed_managed_record_snapshots(self):
        entry = {"content": "192.0.2.10", "ttl": 1, "proxied": True}
        malformed = {
            "invalid name": entry,
            "null.example": None,
            "missing.example": {},
            "ip.example": dict(entry, content="invalid"),
            "int.example": dict(entry, content=1),
            "ttl.example": dict(entry, ttl=True),
            "zero.example": dict(entry, ttl=0),
            "proxy.example": dict(entry, proxied="false"),
        }
        cases = [(None, {}), ([], {}), ({**malformed, "valid.example": dict(entry, extra=1)}, {"valid.example": entry})]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "state.json"
            for raw, expected in cases:
                with self.subTest(raw=raw):
                    path.write_text(json.dumps({"managed_records": raw}), encoding="utf-8")
                    state, error = relay.read_state(path)
                    self.assertIsNone(error)
                    self.assertEqual(state["managed_records"], expected)

    def test_cold_start_does_not_delay_repair_of_drifted_dns(self):
        config = make_config()
        for field in ("wrong_ip", "wrong_ttl", "proxied"):
            with self.subTest(field=field):
                client = FakeCloudflare(records("offpeak", **{field: DOMAINS[0]}))
                report = relay.run_reconcile(config, relay.empty_state(), client, moment=utc_at(12, 12), probes=probes())
                self.assertEqual(report["decision"]["target_node"], "peak")
                self.assertEqual(client.records, records("peak"))

    def test_dry_run_reads_and_probes_but_never_patches_or_persists(self):
        with tempfile.TemporaryDirectory() as tmp:
            config = make_config(tmp)
            config_path = write_cli_config(tmp, config)
            state_path = Path(config["state_file"])
            original_state = json.dumps(relay.empty_state(), sort_keys=True).encode()
            state_path.write_bytes(original_state)
            client = FakeCloudflare(records("offpeak"))
            with healthy_peak_ticks(client) as probe_mock:
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    result = relay.main(["--config", str(config_path), "--force", "peak", "--dry-run"])
            self.assertEqual(result, 0)
            probe_mock.assert_called_once()
            self.assertEqual(len(client.read_calls), 1)
            self.assertEqual(client.patch_calls, [])
            self.assertEqual(state_path.read_bytes(), original_state)
            self.assertFalse(Path(config["lock_file"]).exists())
            self.assertEqual(json.loads(stdout.getvalue())["decision"]["target_node"], "peak")

    def test_dry_run_leaves_missing_state_directory_absent(self):
        with tempfile.TemporaryDirectory() as tmp:
            state_directory = Path(tmp) / "new-state-dir"
            config = make_config(str(state_directory))
            config_path = write_cli_config(tmp, config)
            client = FakeCloudflare(records("offpeak"))
            with healthy_peak_ticks(client), contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(relay.main(["--config", str(config_path), "--dry-run"]), 0)
            self.assertFalse(state_directory.exists())
            self.assertEqual(client.patch_calls, [])

    def test_dry_run_does_not_advance_in_memory_recovery_streak(self):
        state = relay.empty_state()
        client = FakeCloudflare(records("offpeak"))
        report = relay.run_reconcile(make_config(), state, client, moment=utc_at(12, 12), dry_run=True, probes=probes())
        self.assertEqual(report["decision"]["action"], "hold_recovering")
        self.assertEqual(state, relay.empty_state())

    def test_probe_all_domains_runs_every_probe_concurrently(self):
        config = make_config()
        barrier = threading.Barrier(6)
        calls = []

        def fake_probe(ip, domain, timeout):
            calls.append((ip, domain, timeout))
            barrier.wait(timeout=2)
            return {"healthy": True, "latency_ms": 1.0, "error": None}

        with mock.patch.object(relay, "_probe_one", side_effect=fake_probe):
            results = relay.probe_all_domains(config)
        self.assertEqual(len(calls), 6)
        self.assertEqual(set(results), {"peak", "offpeak"})
        self.assertTrue(all(len(results[node]) == 3 for node in results))

    def test_cloudflare_error_exits_nonzero_without_overwriting_state(self):
        class FailingCloudflare:
            def read_managed_records(self, _domains):
                raise relay.CloudflareAPIError("simulated Cloudflare read error")

        with tempfile.TemporaryDirectory() as tmp:
            config = make_config(tmp)
            config_path = Path(tmp) / "config.json"
            config_path.write_text(json.dumps({
                "timezone": "Asia/Shanghai",
                "nodes": config["nodes"],
                "domains": config["domains"],
                "state_file": config["state_file"],
                "lock_file": config["lock_file"],
            }), encoding="utf-8")
            state_path = Path(config["state_file"])
            state_path.write_text('{"active_node":"offpeak","custom_marker":"preserve"}\n', encoding="utf-8")
            original = state_path.read_bytes()
            with mock.patch.object(relay, "CloudflareClient", return_value=FailingCloudflare()), mock.patch.object(relay, "probe_all_domains", return_value=probes()), mock.patch.dict(os.environ, {"CF_API_TOKEN": "another-secret"}):
                stderr = io.StringIO()
                with contextlib.redirect_stderr(stderr):
                    result = relay.main(["--config", str(config_path), "--force", "peak"])
            self.assertEqual(result, 2)
            self.assertEqual(state_path.read_bytes(), original)
            self.assertNotIn("another-secret", stderr.getvalue())

    def test_partial_patch_failure_rereads_and_repairs_only_remaining_records(self):
        with tempfile.TemporaryDirectory() as tmp:
            config = make_config(tmp)
            config_path = write_cli_config(tmp, config)
            args = ["--config", str(config_path)]
            state_path = Path(config["state_file"])
            state = relay.empty_state()
            state["active_node"] = "offpeak"
            state["last_reconcile_ts"] = relay._iso_utc(utc_at(12, 8, 59))
            relay.write_state_atomic(state_path, state)
            original = state_path.read_bytes()
            client = FakeCloudflare(records("offpeak"), fail_once_on="record-1")
            with healthy_peak_ticks(client):
                with contextlib.redirect_stderr(io.StringIO()):
                    self.assertEqual(relay.main(args), 2)
                self.assertEqual(state_path.read_bytes(), original)
                partial = records("offpeak")
                partial[DOMAINS[0]] = records("peak")[DOMAINS[0]]
                self.assertEqual(client.records, partial)
                self.assertEqual([call[1] for call in client.patch_calls], ["record-0", "record-1"])

                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    self.assertEqual(relay.main(args), 0)
            self.assertEqual(client.read_calls, [DOMAINS, DOMAINS])
            self.assertEqual([call[1] for call in client.patch_calls[2:]], ["record-1", "record-2"])
            self.assertEqual([item["domain"] for item in json.loads(stdout.getvalue())["applied"]], DOMAINS[1:])
            self.assertEqual(client.records, records("peak"))
            self.assertEqual(relay.read_state(state_path)[0]["active_node"], "peak")

    def test_force_no_apply_persists_and_clears_manual_override(self):
        with tempfile.TemporaryDirectory() as tmp:
            config = make_config(tmp)
            config_path = Path(tmp) / "config.json"
            config_path.write_text(json.dumps({
                "timezone": "Asia/Shanghai",
                "nodes": config["nodes"],
                "domains": config["domains"],
                "state_file": config["state_file"],
                "lock_file": config["lock_file"],
            }), encoding="utf-8")
            state_path = Path(config["state_file"])
            state_path.write_text(json.dumps(relay.empty_state()), encoding="utf-8")
            with contextlib.redirect_stdout(io.StringIO()):
                result = relay.main(["--config", str(config_path), "--force", "offpeak", "--duration-minutes", "30", "--no-apply"])
            self.assertEqual(result, 0)
            saved = json.loads(state_path.read_text(encoding="utf-8"))
            self.assertEqual(saved["manual_override"]["node"], "offpeak")
            self.assertIsNotNone(saved["manual_override"]["expires_at"])
            self.assertIsNone(saved["last_reconcile_ts"])
            with contextlib.redirect_stdout(io.StringIO()):
                result = relay.main(["--config", str(config_path), "--force", "auto", "--no-apply"])
            self.assertEqual(result, 0)
            saved = json.loads(state_path.read_text(encoding="utf-8"))
            self.assertIsNone(saved["manual_override"])

    def test_status_reads_state_without_probing_or_cloudflare(self):
        with tempfile.TemporaryDirectory() as tmp:
            config = make_config(tmp)
            config_path = Path(tmp) / "config.json"
            config_path.write_text(json.dumps({
                "timezone": "Asia/Shanghai",
                "nodes": config["nodes"],
                "domains": config["domains"],
                "state_file": config["state_file"],
                "lock_file": config["lock_file"],
            }), encoding="utf-8")
            Path(config["state_file"]).write_text(json.dumps(relay.empty_state()), encoding="utf-8")
            with mock.patch.object(relay, "probe_all_domains", side_effect=AssertionError("status must not probe")), mock.patch.object(relay, "CloudflareClient", side_effect=AssertionError("status must not contact Cloudflare")):
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    result = relay.main(["--config", str(config_path), "--status"])
            self.assertEqual(result, 0)
            self.assertEqual(json.loads(stdout.getvalue())["state_status"], "ok")
            self.assertFalse(Path(config["lock_file"]).exists())

    def test_missing_or_corrupt_state_waits_three_ticks_on_healthy_standby(self):
        for initial in ("missing", "corrupt"):
            with self.subTest(initial=initial), tempfile.TemporaryDirectory() as tmp:
                config = make_config(tmp)
                config_path = write_cli_config(tmp, config)
                state_path = Path(config["state_file"])
                if initial == "corrupt":
                    state_path.write_text("not-json", encoding="utf-8")
                client = FakeCloudflare(records("offpeak"))
                with healthy_peak_ticks(client):
                    for tick, target in enumerate(("offpeak", "offpeak", "peak"), 1):
                        stdout = io.StringIO()
                        with contextlib.redirect_stdout(stdout):
                            self.assertEqual(relay.main(["--config", str(config_path)]), 0)
                        report = json.loads(stdout.getvalue())
                        self.assertEqual("state_recovery" in report, initial == "corrupt" and tick == 1)
                        self.assertEqual(report["decision"]["action"], "hold_recovering" if tick < 3 else "switch")
                        self.assertEqual(client.records, records(target))
                        self.assertEqual(len(client.patch_calls), 0 if tick < 3 else len(DOMAINS))
                        saved, error = relay.read_state(state_path)
                        self.assertIsNone(error)
                        self.assertEqual(saved["active_node"], target)
                        self.assertEqual(saved["nodes"]["peak"]["consecutive_successes"], tick)


class CloudflareClientTests(unittest.TestCase):
    class FakeResponse:
        def __init__(self, payload, status=200):
            self.payload = json.dumps(payload).encode()
            self.status = status

        def __enter__(self):
            return self

        def __exit__(self, *_args):
            return False

        def getcode(self):
            return self.status

        def read(self, _size=-1):
            return self.payload

    def test_resolves_zones_reads_exact_a_record_and_patches_only_requested_fields(self):
        requests = []

        def opener(request, timeout):
            requests.append((request, timeout))
            if request.full_url.endswith("/zones?name=meta-api.vip&per_page=50"):
                return self.FakeResponse({"success": True, "result": [{"id": "zone-vip", "name": "meta-api.vip"}]})
            if "dns_records?" in request.full_url:
                return self.FakeResponse({"success": True, "result": [{"id": "record-vip", "name": "meta-api.vip", "type": "A", "content": "68.166.252.187", "ttl": 60, "proxied": False}]})
            return self.FakeResponse({"success": True, "result": {"id": "record-vip"}})

        client = relay.CloudflareClient("private-test-token", opener=opener)
        record_set = client.read_managed_records([{"name": "meta-api.vip", "zone": "meta-api.vip"}])
        self.assertEqual(record_set["meta-api.vip"]["zone_id"], "zone-vip")
        self.assertEqual(len(requests), 2)
        self.assertEqual(requests[1][0].get_method(), "GET")
        self.assertIn("type=A", requests[1][0].full_url)
        self.assertIn("name=meta-api.vip", requests[1][0].full_url)
        self.assertEqual(requests[0][0].get_header("Authorization"), "Bearer private-test-token")

        client.patch_record("zone-vip", "record-vip", {"ttl": 60})
        patch_request = requests[-1][0]
        self.assertEqual(patch_request.get_method(), "PATCH")
        self.assertEqual(json.loads(patch_request.data), {"ttl": 60})
        self.assertEqual(requests[-1][1], relay.CF_REQUEST_TIMEOUT_SECONDS)

    def test_patch_rejects_proxy_enablement(self):
        client = relay.CloudflareClient("private-test-token", opener=lambda *_args, **_kwargs: self.fail("must not issue request"))
        with self.assertRaises(ValueError):
            client.patch_record("zone", "record", {"proxied": True})

    def test_default_transport_rejects_redirect_without_forwarding_authorization(self):
        headers = Message()
        headers["Location"] = "https://redirect.invalid/target"
        redirect = urllib.response.addinfourl(io.BytesIO(), headers, relay.DEFAULT_CF_API, code=302)
        redirect.msg = "Found"
        # Exercise the real opener and HTTPErrorProcessor; replace only the network transport.
        with mock.patch.object(urllib.request.HTTPSHandler, "https_open", autospec=True, return_value=redirect) as transport:
            client = relay.CloudflareClient("test-token")
            with self.assertRaisesRegex(relay.CloudflareAPIError, r"^Cloudflare HTTP 302$"):
                client.resolve_zone_id("example.invalid")
        transport.assert_called_once()
        request = transport.call_args.args[1]
        self.assertEqual(request.full_url, relay.DEFAULT_CF_API + "/zones?name=example.invalid&per_page=50")
        self.assertEqual(request.get_header("Authorization"), "Bearer test-token")
        self.assertNotIn("Authorization", request.headers)


class ProbeTests(unittest.TestCase):
    class FakeSocket:
        def __init__(self, response_bytes):
            self.response_bytes = response_bytes
            self.request_bytes = b""
            self.timeouts = []
            self.closed = False

        def settimeout(self, value):
            self.timeouts.append(value)

        def sendall(self, data):
            self.request_bytes += data

        def makefile(self, mode):
            self.asserted_mode = mode
            return io.BytesIO(self.response_bytes)

        def close(self):
            self.closed = True

    class FakeTLSContext:
        def __init__(self, tls_socket):
            self.tls_socket = tls_socket
            self.server_hostname = None

        def wrap_socket(self, sock, server_hostname):
            self.server_hostname = server_hostname
            return self.tls_socket

    def run_probe(self, status, body):
        response_bytes = f"HTTP/1.1 {status} Test\r\nContent-Type: application/json\r\nContent-Length: {len(body)}\r\nConnection: close\r\n\r\n".encode() + body
        fake_socket = self.FakeSocket(response_bytes)
        fake_context = self.FakeTLSContext(fake_socket)
        with mock.patch.object(relay.socket, "create_connection", return_value=fake_socket) as connect, mock.patch.object(relay.ssl, "create_default_context", return_value=fake_context):
            result = relay._probe_one("68.166.252.187", "meta-api.com", 5.0)
        connect.assert_called_once_with(("68.166.252.187", 443), timeout=5.0)
        self.assertEqual(fake_context.server_hostname, "meta-api.com")
        self.assertIn(b"GET /api/status HTTP/1.1\r\n", fake_socket.request_bytes)
        self.assertIn(b"Host: meta-api.com\r\n", fake_socket.request_bytes)
        self.assertTrue(fake_socket.closed)
        return result

    def test_200_success_true_is_healthy(self):
        result = self.run_probe(200, b'{"success":true}')
        self.assertTrue(result["healthy"])
        self.assertIsNone(result["error"])
        self.assertIsInstance(result["latency_ms"], float)

    def test_200_success_false_is_unhealthy(self):
        result = self.run_probe(200, b'{"success":false}')
        self.assertFalse(result["healthy"])
        self.assertIn("success field", result["error"])

    def test_non_200_is_unhealthy(self):
        result = self.run_probe(503, b'{"success":true}')
        self.assertFalse(result["healthy"])
        self.assertEqual(result["error"], "HTTP status 503")

    def test_invalid_json_is_unhealthy(self):
        result = self.run_probe(200, b"{not-json")
        self.assertFalse(result["healthy"])
        self.assertIn("invalid JSON", result["error"])


if __name__ == "__main__":
    unittest.main()
