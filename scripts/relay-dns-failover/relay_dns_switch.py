#!/usr/bin/env python3
"""Probe relay nodes directly and reconcile managed Cloudflare A records."""

from __future__ import annotations

import argparse
import concurrent.futures
import datetime as dt
import fcntl
import http.client
import ipaddress
import json
import math
import os
import re
import socket
import ssl
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from contextlib import contextmanager, nullcontext
from copy import deepcopy
from pathlib import Path
from typing import Any, Callable
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

DEFAULT_CONFIG = "/etc/relay-dns-switch/config.json"
DEFAULT_STATE = "/var/lib/relay-dns-switch/state.json"
DEFAULT_CF_API = "https://api.cloudflare.com/client/v4"
MAX_STATE_BYTES = 4 * 1024 * 1024
MAX_PROBE_BODY_BYTES = 1024 * 1024
MAX_API_BODY_BYTES = 2 * 1024 * 1024
CF_REQUEST_TIMEOUT_SECONDS = 3.0
DOMAIN_PATTERN = re.compile(
    r"(?=.{1,253}\Z)[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?"
    r"(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*\Z"
)


class ConfigurationError(ValueError):
    pass


class CloudflareAPIError(RuntimeError):
    pass


def _is_int(value: Any) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def _positive_int(raw: dict[str, Any], key: str, default: int) -> int:
    value = raw.get(key, default)
    if not _is_int(value) or value < 1:
        raise ConfigurationError(f"{key} must be a positive integer")
    return value


def load_config(path: str | os.PathLike[str]) -> dict[str, Any]:
    config_path = Path(path)
    try:
        raw = json.loads(config_path.read_text(encoding="utf-8"))
    except OSError as exc:
        raise ConfigurationError(f"cannot read config: {exc.strerror or exc}") from None
    except json.JSONDecodeError as exc:
        raise ConfigurationError(f"invalid config JSON at line {exc.lineno}, column {exc.colno}") from None
    if not isinstance(raw, dict):
        raise ConfigurationError("config root must be an object")

    timezone_name = raw.get("timezone", "Asia/Shanghai")
    if not isinstance(timezone_name, str):
        raise ConfigurationError("timezone must be an IANA timezone name")
    try:
        timezone = ZoneInfo(timezone_name)
    except (ZoneInfoNotFoundError, ValueError):
        raise ConfigurationError(f"unknown timezone: {timezone_name}") from None

    start = raw.get("peak_start_hour", 9)
    end = raw.get("peak_end_hour", 21)
    for key, value in (("peak_start_hour", start), ("peak_end_hour", end)):
        if not _is_int(value) or not 0 <= value <= 23:
            raise ConfigurationError(f"{key} must be an integer from 0 to 23")
    if start == end:
        raise ConfigurationError("peak_start_hour and peak_end_hour cannot be equal")

    nodes_raw = raw.get("nodes")
    if not isinstance(nodes_raw, dict):
        raise ConfigurationError("nodes must contain peak and offpeak objects")
    nodes: dict[str, dict[str, str]] = {}
    for name in ("peak", "offpeak"):
        node = nodes_raw.get(name)
        if not isinstance(node, dict) or not isinstance(node.get("ip"), str):
            raise ConfigurationError(f"nodes.{name}.ip is required")
        try:
            ip = str(ipaddress.IPv4Address(node["ip"]))
        except ipaddress.AddressValueError:
            raise ConfigurationError(f"nodes.{name}.ip must be an IPv4 address") from None
        nodes[name] = {"ip": ip}
    if nodes["peak"]["ip"] == nodes["offpeak"]["ip"]:
        raise ConfigurationError("peak and offpeak must use different IPv4 addresses")

    domains_raw = raw.get("domains")
    if not isinstance(domains_raw, list) or not domains_raw:
        raise ConfigurationError("domains must be a non-empty array")
    domains: list[dict[str, str]] = []
    seen_domains: set[str] = set()
    for index, item in enumerate(domains_raw):
        if not isinstance(item, dict):
            raise ConfigurationError(f"domains[{index}] must be an object")
        name = item.get("name")
        zone = item.get("zone")
        if not isinstance(name, str) or not DOMAIN_PATTERN.fullmatch(name):
            raise ConfigurationError(f"domains[{index}].name must be a valid DNS name")
        if name in seen_domains:
            raise ConfigurationError(f"duplicate managed domain: {name}")
        seen_domains.add(name)
        if not isinstance(zone, str) or not DOMAIN_PATTERN.fullmatch(zone):
            raise ConfigurationError(f"domains[{index}].zone must be a valid zone name")
        if name != zone and not name.endswith("." + zone):
            raise ConfigurationError(f"domains[{index}].name must belong to its configured zone")
        normalized = {"name": name, "zone": zone}
        zone_id = item.get("zone_id")
        if zone_id is not None:
            if not isinstance(zone_id, str) or not zone_id.strip():
                raise ConfigurationError(f"domains[{index}].zone_id must be a non-empty string")
            normalized["zone_id"] = zone_id.strip()
        domains.append(normalized)

    ttl = raw.get("ttl", 60)
    if not _is_int(ttl) or ttl < 60:
        raise ConfigurationError("ttl must be an integer of at least 60 seconds")
    probe_timeout = raw.get("probe_timeout_seconds", 5.0)
    if isinstance(probe_timeout, bool) or not isinstance(probe_timeout, (int, float)) or not math.isfinite(probe_timeout) or probe_timeout <= 0:
        raise ConfigurationError("probe_timeout_seconds must be a positive number")

    state_file = raw.get("state_file", DEFAULT_STATE)
    if not isinstance(state_file, str) or not state_file:
        raise ConfigurationError("state_file must be a non-empty path")
    lock_file = raw.get("lock_file", f"{state_file}.lock")
    if not isinstance(lock_file, str) or not lock_file:
        raise ConfigurationError("lock_file must be a non-empty path")

    return {
        "timezone_name": timezone_name,
        "timezone": timezone,
        "peak_start_hour": start,
        "peak_end_hour": end,
        "ttl": ttl,
        "fail_threshold": _positive_int(raw, "fail_threshold", 2),
        "recover_threshold": _positive_int(raw, "recover_threshold", 3),
        "schedule_healthy_threshold": _positive_int(raw, "schedule_healthy_threshold", 1),
        "probe_timeout_seconds": float(probe_timeout),
        "state_file": state_file,
        "lock_file": lock_file,
        "nodes": nodes,
        "domains": domains,
    }


def scheduled_node_at(moment: dt.datetime, timezone: ZoneInfo, peak_start_hour: int, peak_end_hour: int) -> str:
    local_hour = moment.astimezone(timezone).hour
    if peak_start_hour < peak_end_hour:
        peak_active = peak_start_hour <= local_hour < peak_end_hour
    else:
        peak_active = local_hour >= peak_start_hour or local_hour < peak_end_hour
    return "peak" if peak_active else "offpeak"


def _now_utc(moment: dt.datetime | None = None) -> dt.datetime:
    value = moment or dt.datetime.now(dt.timezone.utc)
    if value.tzinfo is None:
        raise ValueError("moment must be timezone-aware")
    return value.astimezone(dt.timezone.utc)


def _iso_utc(moment: dt.datetime | None = None) -> str:
    return _now_utc(moment).isoformat(timespec="seconds").replace("+00:00", "Z")


def empty_state() -> dict[str, Any]:
    return {
        "schema_version": 1,
        "nodes": {
            name: {
                "consecutive_failures": 0,
                "consecutive_successes": 0,
                "last_ok_ts": None,
                "last_error": None,
                "last_latency_ms": None,
                "last_probe_ts": None,
                "healthy": None,
                "recovery_pending": False,
                "domains": {},
            }
            for name in ("peak", "offpeak")
        },
        "active_node": None,
        "failover_active": False,
        "manual_override": None,
        "managed_records": {},
        "last_reconcile_ts": None,
        "last_action": None,
        "last_reason": None,
    }


def _nonnegative_int(value: Any, fallback: int = 0) -> int:
    return value if _is_int(value) and value >= 0 else fallback


def normalize_state(raw: Any) -> dict[str, Any]:
    state = empty_state()
    if not isinstance(raw, dict):
        return state
    nodes_raw = raw.get("nodes") if isinstance(raw.get("nodes"), dict) else {}
    for name in ("peak", "offpeak"):
        source = nodes_raw.get(name) if isinstance(nodes_raw.get(name), dict) else {}
        target = state["nodes"][name]
        target["consecutive_failures"] = _nonnegative_int(source.get("consecutive_failures"))
        target["consecutive_successes"] = _nonnegative_int(source.get("consecutive_successes"))
        for key in ("last_ok_ts", "last_probe_ts"):
            value = source.get(key)
            target[key] = value if isinstance(value, str) else None
        error = source.get("last_error")
        target["last_error"] = error[:2000] if isinstance(error, str) else None
        latency = source.get("last_latency_ms")
        target["last_latency_ms"] = float(latency) if isinstance(latency, (int, float)) and not isinstance(latency, bool) and math.isfinite(latency) and latency >= 0 else None
        target["healthy"] = source.get("healthy") if isinstance(source.get("healthy"), bool) else None
        target["recovery_pending"] = source.get("recovery_pending") is True
        domain_values = source.get("domains")
        if isinstance(domain_values, dict):
            for domain, item in domain_values.items():
                if not isinstance(domain, str) or not isinstance(item, dict):
                    continue
                item_latency = item.get("latency_ms")
                target["domains"][domain] = {
                    "healthy": item.get("healthy") is True,
                    "latency_ms": float(item_latency) if isinstance(item_latency, (int, float)) and not isinstance(item_latency, bool) and math.isfinite(item_latency) and item_latency >= 0 else None,
                    "error": item.get("error")[:2000] if isinstance(item.get("error"), str) else None,
                    "checked_at": item.get("checked_at") if isinstance(item.get("checked_at"), str) else None,
                }

    active_node = raw.get("active_node")
    state["active_node"] = active_node if active_node in ("peak", "offpeak") else None
    state["failover_active"] = raw.get("failover_active") is True
    override = raw.get("manual_override")
    if isinstance(override, dict) and override.get("node") in ("peak", "offpeak"):
        expiry = override.get("expires_at")
        created = override.get("created_at")
        state["manual_override"] = {
            "node": override["node"],
            "expires_at": expiry if isinstance(expiry, str) else None,
            "created_at": created if isinstance(created, str) else None,
        }
    records = raw.get("managed_records")
    if isinstance(records, dict):
        for name, item in records.items():
            if not isinstance(name, str) or not DOMAIN_PATTERN.fullmatch(name) or not isinstance(item, dict):
                continue
            content, ttl, proxied = item.get("content"), item.get("ttl"), item.get("proxied")
            if not isinstance(content, str) or not _is_int(ttl) or ttl < 1 or not isinstance(proxied, bool):
                continue
            try:
                ipaddress.IPv4Address(content)
            except ipaddress.AddressValueError:
                continue
            state["managed_records"][name] = {"content": content, "ttl": ttl, "proxied": proxied}
    for key in ("last_reconcile_ts", "last_action", "last_reason"):
        value = raw.get(key)
        state[key] = value if isinstance(value, str) else None
    return state


def read_state(path: str | os.PathLike[str]) -> tuple[dict[str, Any], str | None]:
    state_path = Path(path)
    try:
        if not state_path.exists():
            return empty_state(), None
        if state_path.stat().st_size > MAX_STATE_BYTES:
            return empty_state(), f"state file exceeds {MAX_STATE_BYTES} bytes"
        try:
            raw = json.loads(state_path.read_text(encoding="utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            return empty_state(), f"corrupt state JSON: {exc}"
        if not isinstance(raw, dict):
            return empty_state(), "corrupt state JSON: root must be an object"
        return normalize_state(raw), None
    except OSError as exc:
        return empty_state(), f"cannot read state file: {exc.strerror or exc}"


def write_state_atomic(path: str | os.PathLike[str], state: dict[str, Any]) -> None:
    state_path = Path(path)
    state_path.parent.mkdir(mode=0o750, parents=True, exist_ok=True)
    payload = (json.dumps(state, ensure_ascii=False, indent=2, sort_keys=True, allow_nan=False) + "\n").encode("utf-8")
    fd, temporary_name = tempfile.mkstemp(prefix=f".{state_path.name}.", suffix=".tmp", dir=state_path.parent)
    try:
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, "wb") as temporary:
            temporary.write(payload)
            temporary.flush()
            os.fsync(temporary.fileno())
        os.replace(temporary_name, state_path)
        directory_fd = os.open(state_path.parent, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
        try:
            os.fsync(directory_fd)
        finally:
            os.close(directory_fd)
    except BaseException:
        try:
            os.unlink(temporary_name)
        except FileNotFoundError:
            pass
        raise


@contextmanager
def state_lock(path: str | os.PathLike[str]):
    lock_path = Path(path)
    lock_path.parent.mkdir(mode=0o750, parents=True, exist_ok=True)
    fd = os.open(lock_path, os.O_CREAT | os.O_RDWR, 0o600)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX)
        yield
    finally:
        fcntl.flock(fd, fcntl.LOCK_UN)
        os.close(fd)


def update_probe_state(state: dict[str, Any], probes: dict[str, dict[str, dict[str, Any]]], moment: dt.datetime) -> dict[str, bool]:
    timestamp = _iso_utc(moment)
    health: dict[str, bool] = {}
    for node in ("peak", "offpeak"):
        domains = probes.get(node, {})
        node_healthy = bool(domains) and all(item.get("healthy") is True for item in domains.values())
        entry = state["nodes"][node]
        entry["healthy"] = node_healthy
        entry["last_probe_ts"] = timestamp
        entry["domains"] = {
            domain: {
                "healthy": result.get("healthy") is True,
                "latency_ms": result.get("latency_ms"),
                "error": result.get("error"),
                "checked_at": timestamp,
            }
            for domain, result in sorted(domains.items())
        }
        latencies = [
            result.get("latency_ms")
            for result in domains.values()
            if isinstance(result.get("latency_ms"), (int, float)) and not isinstance(result.get("latency_ms"), bool)
        ]
        entry["last_latency_ms"] = round(max(latencies), 3) if latencies else None
        if node_healthy:
            entry["consecutive_failures"] = 0
            entry["consecutive_successes"] = _nonnegative_int(entry.get("consecutive_successes")) + 1
            entry["last_ok_ts"] = timestamp
            entry["last_error"] = None
        else:
            entry["consecutive_successes"] = 0
            entry["consecutive_failures"] = _nonnegative_int(entry.get("consecutive_failures")) + 1
            entry["recovery_pending"] = True
            failures = [f"{domain}: {result.get('error') or 'unhealthy response'}" for domain, result in sorted(domains.items()) if result.get("healthy") is not True]
            entry["last_error"] = "; ".join(failures)[:2000] or "no probe results"
        health[node] = node_healthy
    return health


def _parse_expiry(value: str) -> dt.datetime | None:
    try:
        parsed = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    if parsed.tzinfo is None:
        return None
    return parsed.astimezone(dt.timezone.utc)


def set_manual_override(state: dict[str, Any], choice: str, duration_minutes: int | None, moment: dt.datetime) -> None:
    if choice == "auto":
        state["manual_override"] = None
        return
    expires = None
    if duration_minutes is not None:
        expires = _iso_utc(moment + dt.timedelta(minutes=duration_minutes))
    state["manual_override"] = {"node": choice, "expires_at": expires, "created_at": _iso_utc(moment)}


def _expire_override(state: dict[str, Any], moment: dt.datetime) -> None:
    override = state.get("manual_override")
    if not isinstance(override, dict) or override.get("expires_at") is None:
        return
    expiry = _parse_expiry(override["expires_at"])
    if expiry is None or _now_utc(moment) >= expiry:
        state["manual_override"] = None


def infer_active_node(records: dict[str, dict[str, Any]], state: dict[str, Any], config: dict[str, Any]) -> str | None:
    ip_to_node = {node["ip"]: name for name, node in config["nodes"].items()}
    counts: dict[str, int] = {name: 0 for name in config["nodes"]}
    for record in records.values():
        node = ip_to_node.get(record.get("content"))
        if node:
            counts[node] += 1
    if counts:
        winner = max(counts, key=counts.get)
        if counts[winner] > len(records) / 2:
            return winner
    previous = state.get("active_node")
    return previous if previous in config["nodes"] else None


def _plan_patches(records: dict[str, dict[str, Any]], target_node: str, config: dict[str, Any]) -> list[dict[str, Any]]:
    target_ip = config["nodes"][target_node]["ip"]
    plans: list[dict[str, Any]] = []
    for domain in config["domains"]:
        name = domain["name"]
        record = records[name]
        changes: dict[str, Any] = {}
        if record.get("content") != target_ip:
            changes["content"] = target_ip
        if record.get("ttl") != config["ttl"]:
            changes["ttl"] = config["ttl"]
        if record.get("proxied") is not False:
            changes["proxied"] = False
        if changes:
            plans.append({"domain": name, "zone_id": record["zone_id"], "record_id": record["id"], "changes": changes})
    return plans


def decide_action(
    state: dict[str, Any],
    health_by_node: dict[str, bool],
    scheduled_node: str,
    dns_records: dict[str, dict[str, Any]],
    config: dict[str, Any],
    moment: dt.datetime | None = None,
) -> dict[str, Any]:
    """Select one deterministic DNS target, applying hysteresis and safety holds."""
    now = _now_utc(moment)
    _expire_override(state, now)
    observed_active = infer_active_node(dns_records, state, config)
    current = observed_active
    reason: str
    action: str
    target: str | None

    override = state.get("manual_override")
    if isinstance(override, dict) and override.get("node") in config["nodes"]:
        target = override["node"]
        reason = "manual_override"
        action = "switch" if target != current else "noop"
    elif not any(health_by_node.get(node) is True for node in ("peak", "offpeak")):
        return {
            "action": "hold_dual_unhealthy",
            "reason": "neither relay is healthy on this tick",
            "target_node": current,
            "observed_active_node": observed_active,
            "patches": [],
        }
    else:
        target = None
        reason = "already_correct"
        action = "noop"
        if current is not None:
            standby = "offpeak" if current == "peak" else "peak"
            current_state = state["nodes"][current]
            if (
                health_by_node.get(current) is not True
                and current_state.get("consecutive_failures", 0) >= config["fail_threshold"]
                and health_by_node.get(standby) is True
            ):
                target = standby
                action = "switch"
                reason = "failover"
                state["failover_active"] = True

        if target is None:
            if current == scheduled_node:
                target = current
                current_state = state["nodes"][current]
                if state.get("failover_active") and current_state.get("consecutive_successes", 0) >= config["recover_threshold"]:
                    state["failover_active"] = False
            elif not health_by_node.get(scheduled_node, False):
                if current is not None and health_by_node.get(current) is True:
                    target = current
                else:
                    healthy_nodes = [node for node in ("peak", "offpeak") if health_by_node.get(node) is True]
                    target = healthy_nodes[0] if healthy_nodes else None
                action = "hold_scheduled_unhealthy"
                reason = "scheduled node is unhealthy"
            else:
                scheduled_state = state["nodes"][scheduled_node]
                # read_state returns a fresh state on loss or corruption. A clean standby may
                # be serving a prior failover, so remember the need for recovery on later ticks.
                if (
                    state.get("last_reconcile_ts") is None
                    and current is not None
                    and health_by_node.get(current) is True
                    and not _plan_patches(dns_records, current, config)
                ):
                    scheduled_state["recovery_pending"] = True
                recovering = state["failover_active"] or scheduled_state["recovery_pending"]
                required_successes = config["recover_threshold"] if recovering else config["schedule_healthy_threshold"]
                if scheduled_state.get("consecutive_successes", 0) < required_successes:
                    target = current if current is not None and health_by_node.get(current) is True else None
                    action = "hold_recovering" if recovering else "hold_schedule_hysteresis"
                    reason = "scheduled node has not met its healthy-tick threshold"
                else:
                    target = scheduled_node
                    action = "switch"
                    reason = "failback" if recovering else "schedule"
                    if recovering:
                        state["failover_active"] = False

    for node_name in ("peak", "offpeak"):
        if state["nodes"][node_name].get("consecutive_successes", 0) >= config["recover_threshold"]:
            state["nodes"][node_name]["recovery_pending"] = False
    patches = _plan_patches(dns_records, target, config) if target is not None else []
    if action == "hold_scheduled_unhealthy" and patches:
        reason = "drift_repair"
    elif action in ("hold_recovering", "hold_schedule_hysteresis") and patches:
        reason = "drift_repair"
    elif target is not None and target == current and patches:
        action = "repair"
        reason = "drift_repair"
    elif target is not None and not patches and action == "switch":
        action = "noop"

    return {
        "action": action,
        "reason": reason,
        "target_node": target,
        "observed_active_node": observed_active,
        "patches": patches,
    }


def _probe_one(node_ip: str, domain: str, timeout: float) -> dict[str, Any]:
    started = time.perf_counter()
    deadline = started + timeout
    sock: socket.socket | None = None
    tls_sock: ssl.SSLSocket | None = None

    def set_remaining_timeout(target: socket.socket) -> None:
        remaining = deadline - time.perf_counter()
        if remaining <= 0:
            raise TimeoutError("probe deadline exceeded")
        target.settimeout(remaining)

    try:
        context = ssl.create_default_context()
        sock = socket.create_connection((node_ip, 443), timeout=timeout)
        set_remaining_timeout(sock)
        tls_sock = context.wrap_socket(sock, server_hostname=domain)
        set_remaining_timeout(tls_sock)
        request = (
            f"GET /api/status HTTP/1.1\r\n"
            f"Host: {domain}\r\n"
            "Accept: application/json\r\n"
            "Connection: close\r\n"
            "User-Agent: relay-dns-switch/1.0\r\n\r\n"
        ).encode("ascii")
        set_remaining_timeout(tls_sock)
        tls_sock.sendall(request)
        response = http.client.HTTPResponse(tls_sock)
        set_remaining_timeout(tls_sock)
        response.begin()
        if response.status != 200:
            return {"healthy": False, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": f"HTTP status {response.status}"}
        set_remaining_timeout(tls_sock)
        body = response.read(MAX_PROBE_BODY_BYTES + 1)
        if len(body) > MAX_PROBE_BODY_BYTES:
            return {"healthy": False, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": "response body exceeds 1 MiB"}
        try:
            payload = json.loads(body.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            return {"healthy": False, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": f"invalid JSON: {exc}"}
        if not isinstance(payload, dict) or payload.get("success") is not True:
            return {"healthy": False, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": "JSON success field is not true"}
        return {"healthy": True, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": None}
    except (OSError, ssl.SSLError, http.client.HTTPException, ValueError) as exc:
        message = str(exc).strip() or exc.__class__.__name__
        return {"healthy": False, "latency_ms": round((time.perf_counter() - started) * 1000, 3), "error": f"{exc.__class__.__name__}: {message[:500]}"}
    finally:
        if tls_sock is not None:
            try:
                tls_sock.close()
            except OSError:
                pass
        elif sock is not None:
            try:
                sock.close()
            except OSError:
                pass


def probe_all_domains(config: dict[str, Any]) -> dict[str, dict[str, dict[str, Any]]]:
    jobs = [(node, config["nodes"][node]["ip"], domain["name"]) for node in ("peak", "offpeak") for domain in config["domains"]]
    results: dict[str, dict[str, dict[str, Any]]] = {"peak": {}, "offpeak": {}}
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(jobs), thread_name_prefix="relay-probe") as executor:
        future_map = {
            executor.submit(_probe_one, ip, domain, config["probe_timeout_seconds"]): (node, domain)
            for node, ip, domain in jobs
        }
        for future in concurrent.futures.as_completed(future_map):
            node, domain = future_map[future]
            try:
                results[node][domain] = future.result()
            except Exception as exc:  # Defensive: each probe already converts network errors to a result.
                results[node][domain] = {"healthy": False, "latency_ms": None, "error": f"{exc.__class__.__name__}: {str(exc)[:500]}"}
    return results


class NoRedirectHandler(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise urllib.error.HTTPError(req.full_url, code, msg, headers, fp)


class CloudflareClient:
    def __init__(self, token: str, opener: Callable[..., Any] | None = None):
        self._token = token
        self._opener = opener or urllib.request.build_opener(NoRedirectHandler()).open
        self._zone_cache: dict[str, str] = {}

    def _request(self, method: str, path: str, query: dict[str, Any] | None = None, body: dict[str, Any] | None = None) -> dict[str, Any]:
        url = DEFAULT_CF_API + path
        if query:
            url += "?" + urllib.parse.urlencode(query)
        data = json.dumps(body, separators=(",", ":")).encode("utf-8") if body is not None else None
        request = urllib.request.Request(
            url,
            data=data,
            headers={
                "Accept": "application/json",
                "Content-Type": "application/json",
                "User-Agent": "relay-dns-switch/1.0",
            },
            method=method,
        )
        request.add_unredirected_header("Authorization", f"Bearer {self._token}")
        try:
            response_context = self._opener(request, timeout=CF_REQUEST_TIMEOUT_SECONDS)
            with response_context as response:
                status = response.getcode()
                raw = response.read(MAX_API_BODY_BYTES + 1)
        except urllib.error.HTTPError as exc:
            exc.close()
            raise CloudflareAPIError(f"Cloudflare HTTP {exc.code}") from None
        except (urllib.error.URLError, TimeoutError, OSError) as exc:
            reason = getattr(exc, "reason", None) or exc
            raise CloudflareAPIError(f"Cloudflare request failed: {exc.__class__.__name__} ({reason.__class__.__name__})") from None
        except Exception as exc:
            # Never include arbitrary transport exception text: it may contain request headers.
            raise CloudflareAPIError(f"Cloudflare request failed: {exc.__class__.__name__}") from None
        if len(raw) > MAX_API_BODY_BYTES:
            raise CloudflareAPIError("Cloudflare response exceeds 2 MiB")
        if status < 200 or status >= 300:
            raise CloudflareAPIError(f"Cloudflare HTTP {status}")
        try:
            payload = json.loads(raw.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError):
            raise CloudflareAPIError("Cloudflare returned invalid JSON") from None
        if not isinstance(payload, dict):
            raise CloudflareAPIError("Cloudflare response root must be an object")
        if payload.get("success") is not True:
            errors = payload.get("errors")
            messages = []
            if isinstance(errors, list):
                for error in errors[:5]:
                    if isinstance(error, dict) and isinstance(error.get("message"), str):
                        messages.append(error["message"][:300])
            detail = "; ".join(messages).replace(self._token, "[redacted]")
            if "authorization" in detail.lower() or "bearer " in detail.lower():
                detail = "credential-related details redacted"
            raise CloudflareAPIError(f"Cloudflare API reported failure{': ' + detail if detail else ''}")
        return payload

    def resolve_zone_id(self, zone_name: str) -> str:
        if zone_name in self._zone_cache:
            return self._zone_cache[zone_name]
        payload = self._request("GET", "/zones", {"name": zone_name, "per_page": 50})
        result = payload.get("result")
        if not isinstance(result, list):
            raise CloudflareAPIError(f"invalid zone response for {zone_name}")
        matches = [item for item in result if isinstance(item, dict) and item.get("name") == zone_name and isinstance(item.get("id"), str)]
        if len(matches) != 1:
            raise CloudflareAPIError(f"expected one Cloudflare zone named {zone_name}, found {len(matches)}")
        self._zone_cache[zone_name] = matches[0]["id"]
        return matches[0]["id"]

    def _zone_id(self, domain: dict[str, str]) -> str:
        return domain.get("zone_id") or self.resolve_zone_id(domain["zone"])

    def read_managed_records(self, domains: list[dict[str, str]]) -> dict[str, dict[str, Any]]:
        records: dict[str, dict[str, Any]] = {}
        for domain in domains:
            name = domain["name"]
            zone_id = self._zone_id(domain)
            payload = self._request(
                "GET",
                f"/zones/{urllib.parse.quote(zone_id, safe='')}/dns_records",
                {"type": "A", "name": name, "per_page": 100},
            )
            result = payload.get("result")
            if not isinstance(result, list):
                raise CloudflareAPIError(f"invalid DNS record response for {name}")
            matches = [item for item in result if isinstance(item, dict) and item.get("type") == "A" and item.get("name") == name]
            if len(matches) != 1:
                raise CloudflareAPIError(f"expected exactly one A record for {name}, found {len(matches)}")
            record = matches[0]
            if not isinstance(record.get("id"), str) or not isinstance(record.get("content"), str):
                raise CloudflareAPIError(f"Cloudflare returned an incomplete A record for {name}")
            ttl = record.get("ttl")
            if not _is_int(ttl):
                raise CloudflareAPIError(f"Cloudflare returned an invalid TTL for {name}")
            proxied = record.get("proxied")
            if not isinstance(proxied, bool):
                raise CloudflareAPIError(f"Cloudflare returned an invalid proxied flag for {name}")
            records[name] = {
                "id": record["id"],
                "zone_id": zone_id,
                "content": record["content"],
                "ttl": ttl,
                "proxied": proxied,
            }
        return records

    def patch_record(self, zone_id: str, record_id: str, changes: dict[str, Any]) -> dict[str, Any]:
        if "proxied" in changes and changes["proxied"] is not False:
            raise ValueError("relay DNS records must never be proxied")
        if not changes:
            return {}
        payload = self._request(
            "PATCH",
            f"/zones/{urllib.parse.quote(zone_id, safe='')}/dns_records/{urllib.parse.quote(record_id, safe='')}",
            body=changes,
        )
        result = payload.get("result")
        return result if isinstance(result, dict) else {}


def run_reconcile(
    config: dict[str, Any],
    state: dict[str, Any],
    client: Any,
    *,
    moment: dt.datetime | None = None,
    dry_run: bool = False,
    probes: dict[str, dict[str, dict[str, Any]]] | None = None,
) -> dict[str, Any]:
    now = _now_utc(moment)
    if dry_run:
        state = deepcopy(state)
    probe_results = probes if probes is not None else probe_all_domains(config)
    health = update_probe_state(state, probe_results, now)
    dns_records = client.read_managed_records(config["domains"])
    scheduled = scheduled_node_at(now, config["timezone"], config["peak_start_hour"], config["peak_end_hour"])
    decision = decide_action(state, health, scheduled, dns_records, config, now)
    applied: list[dict[str, Any]] = []
    if not dry_run:
        for plan in decision["patches"]:
            client.patch_record(plan["zone_id"], plan["record_id"], plan["changes"])
            applied.append({"domain": plan["domain"], "changes": plan["changes"]})
            dns_records[plan["domain"]].update(plan["changes"])

        target = decision["target_node"] or decision["observed_active_node"]
        if target is not None:
            state["active_node"] = target
        state["managed_records"] = {
            name: {"content": record["content"], "ttl": record["ttl"], "proxied": record["proxied"]}
            for name, record in sorted(dns_records.items())
        }
        state["last_reconcile_ts"] = _iso_utc(now)
        state["last_action"] = decision["action"]
        state["last_reason"] = decision["reason"]
    return {
        "scheduled_node": scheduled,
        "health": health,
        "probes": probe_results,
        "decision": decision,
        "applied": applied,
        "dry_run": dry_run,
    }


def _read_token(token_file: str | None) -> str:
    if token_file:
        try:
            token = Path(token_file).read_text(encoding="utf-8").strip()
        except OSError as exc:
            raise ConfigurationError(f"cannot read token file: {exc.strerror or exc}") from None
    else:
        token = os.environ.get("CF_API_TOKEN", "").strip()
    if not token:
        raise ConfigurationError("Cloudflare token is missing; set CF_API_TOKEN or pass --token-file")
    return token


def _status_payload(state: dict[str, Any], state_error: str | None, state_file: str) -> dict[str, Any]:
    return {
        "state_file": state_file,
        "state_status": "corrupt_or_unreadable" if state_error else "ok",
        "state_error": state_error,
        "active_node": state["active_node"],
        "failover_active": state["failover_active"],
        "manual_override": state["manual_override"],
        "last_reconcile_ts": state["last_reconcile_ts"],
        "last_action": state["last_action"],
        "last_reason": state["last_reason"],
        "nodes": state["nodes"],
        "managed_records": state["managed_records"],
    }


def _parse_args(argv: list[str] | None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Probe relay servers and reconcile Cloudflare DNS A records.")
    parser.add_argument("--config", default=DEFAULT_CONFIG, help=f"configuration JSON (default: {DEFAULT_CONFIG})")
    parser.add_argument("--token-file", help="read the Cloudflare API token from a protected file")
    parser.add_argument("--dry-run", action="store_true", help="probe and read DNS, but do not patch DNS or write state")
    parser.add_argument("--status", action="store_true", help="print saved state without probing or contacting Cloudflare")
    parser.add_argument("--force", choices=("peak", "offpeak", "auto"), help="set a manual target or clear the override")
    parser.add_argument("--duration-minutes", type=int, help="expire a manual node override after this many minutes")
    parser.add_argument("--no-apply", action="store_true", help="persist --force without probing or applying DNS")
    args = parser.parse_args(argv)
    if args.duration_minutes is not None and (args.duration_minutes < 1 or args.force in (None, "auto")):
        parser.error("--duration-minutes requires --force peak|offpeak and must be positive")
    if args.status and (args.force is not None or args.dry_run or args.no_apply or args.duration_minutes is not None):
        parser.error("--status cannot be combined with --force, --dry-run, --duration-minutes, or --no-apply")
    if args.no_apply and args.force is None:
        parser.error("--no-apply requires --force")
    if args.no_apply and args.dry_run:
        parser.error("--no-apply and --dry-run are mutually exclusive")
    return args


def main(argv: list[str] | None = None) -> int:
    args = _parse_args(argv)
    try:
        config = load_config(args.config)
        lock = nullcontext() if args.dry_run or args.status else state_lock(config["lock_file"])
        with lock:
            state, state_error = read_state(config["state_file"])
            if args.status:
                print(json.dumps(_status_payload(state, state_error, config["state_file"]), ensure_ascii=False, indent=2, sort_keys=True))
                return 0

            now = dt.datetime.now(dt.timezone.utc)
            if args.force is not None:
                set_manual_override(state, args.force, args.duration_minutes, now)
                if args.no_apply:
                    state["last_action"] = "override_updated"
                    state["last_reason"] = "manual override updated without immediate reconcile"
                    write_state_atomic(config["state_file"], state)
                    print(json.dumps({"action": "override_updated", "manual_override": state["manual_override"], "state_file": config["state_file"]}, ensure_ascii=False, indent=2))
                    return 0

            token = _read_token(args.token_file)
            client = CloudflareClient(token)
            report = run_reconcile(config, state, client, moment=now, dry_run=args.dry_run)
            if not args.dry_run:
                write_state_atomic(config["state_file"], state)
            if state_error:
                report["state_recovery"] = state_error
            report["persisted"] = not args.dry_run
            print(json.dumps(report, ensure_ascii=False, indent=2, sort_keys=True))
            return 0
    except (ConfigurationError, CloudflareAPIError, OSError, ValueError) as exc:
        message = str(exc).replace(os.environ.get("CF_API_TOKEN", "\0"), "[redacted]")
        print(json.dumps({"error": message}, ensure_ascii=False), file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
