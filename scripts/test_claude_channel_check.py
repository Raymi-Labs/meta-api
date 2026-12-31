"""Offline contract tests. All HTTP requests go to an ephemeral loopback server."""

import contextlib
import importlib.util
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("check", Path(__file__).with_name("claude-channel-check.py"))
check = importlib.util.module_from_spec(spec)
spec.loader.exec_module(check)

KEY = "sk-testonlytoken"
SIGNATURE = "synthetic-signature-do-not-store"
THOUGHT = "private synthetic thought"


def stream(msg):
    def event(kind, **data):
        payload = json.dumps(dict(data, type=kind))
        return f"event: {kind}\r\ndata: {payload}\r\n\r\n".encode()

    start = {**msg, "content": [], "stop_reason": None, "usage": {**msg["usage"], "output_tokens": 0}}
    result = b": keepalive\r\n\r\n" + event("message_start", message=start) + event("ping")
    for i, b in enumerate(msg["content"]):
        kind = b["type"]
        if kind == "tool_use":
            first = {**b, "input": {}}
            data = [("input_json_delta", "partial_json", s) for s in ('{"ci', 'ty":"Beijing"}')]
        elif kind == "thinking":
            first = {"type": kind, "thinking": ""}
            data = [("thinking_delta", "thinking", THOUGHT), ("signature_delta", "signature", SIGNATURE)]
        else:
            first = {"type": "text", "text": ""}
            data = [("text_delta", "text", b["text"])]
        result += event("content_block_start", index=i, content_block=first)
        for name, field, value in data:
            result += event("content_block_delta", index=i, delta={"type": name, field: value})
        result += event("content_block_stop", index=i)
    result += event("message_delta", delta={"stop_reason": msg["stop_reason"]}, usage={"output_tokens": 5})
    return result + event("message_stop")


class MockMessages(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send(self, code, obj, **extra):
        raw = isinstance(obj, bytes)
        body = obj if raw else json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "text/event-stream" if raw else "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("X-Oneapi-Request-Id", KEY if self.server.mode == "leak" else self.rid)
        self.send_header("X-New-Api-Version", "v1.0.0")
        for name, value in extra.items():
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(body)

    def error(self, code, message="invalid input"):
        kind = check.ERROR_TYPES[code]
        if self.server.mode == "wrong-error":
            kind = "other"
        self.send(code, {"type": "error", "error": {"type": kind, "message": message}})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        with self.server.lock:
            self.server.calls.append((self.path, dict(self.headers), body))
            self.rid = "rid" + str(len(self.server.calls))
        mode = self.server.mode
        if mode == "redirect":
            return self.send(302, {}, Location="/unsafe")
        key = self.headers.get("x-api-key", self.headers.get("Authorization", "").removeprefix("Bearer "))
        if mode == "auth" or key not in (KEY, KEY + "-1691"):
            return self.error(401, "error " + KEY)
        if self.path == "/v1/messages/count_tokens":
            if body.get("stream"):
                return self.error(400)
            if mode == "limit":
                self.server.mode = ""
                return self.send(429, {}, **{"Retry-After": "0"})
            return self.send(200, {"input_tokens": 8 if mode == "drift" else 7})
        if self.path != "/v1/messages" or "unknown" in body["model"]:
            return self.error(404)
        if not body.get("max_tokens") or body["max_tokens"] < 0:
            return self.error(400)

        hist = body["messages"]
        prompt = hist[-1]["content"]
        stop, blocks, text = "end_turn", [], "OK"
        if len(hist) > 1 and "thinking" in body:
            prior = hist[1]["content"]
            signed = [b for b in prior if b.get("type") == "thinking"]
            if signed and signed[0]["signature"] != SIGNATURE and mode != "stripped":
                return self.error(400, "Invalid signature" if mode != "generic" else "Invalid body")
            text = re.findall("[0-9a-f]{12}", json.dumps(prompt))[0]
        else:
            if "thinking" in body and mode != "unsigned":
                blocks.append({"type": "thinking", "thinking": THOUGHT, "signature": SIGNATURE})
            if body.get("tools"):
                stop = "tool_use"
                blocks.append(
                    {"type": "tool_use", "name": "get_weather", "id": "toolu_abc", "input": {"city": "Beijing"}}
                )
            elif isinstance(prompt, str):
                if "1000，不要省略" in prompt:
                    stop = "max_tokens"
                if "Output integers" in prompt:
                    text = " ".join(map(str, range(1, 65)))
                if "[MARK=" in prompt:
                    text = " ".join(re.findall(r"MARK=([a-f0-9]+)", prompt))
                if "只输出答案" in prompt:
                    q = prompt.split(" 只输出答案")[0]
                    text = dict(check.QUESTIONS).get(q)
                    if not text:
                        text = str(int(q.split()[0]) + 12)
        if stop != "tool_use":
            blocks.append({"type": "text", "text": text})
        read = write = 0
        if "cache_control" in json.dumps(body):
            prefix = body["system"][0]["text"]
            now = float(self.headers.get("X-Test-Time", "0"))
            with self.server.lock:
                prev, at = self.server.cache.get(prefix, (0, 0))
                read = prev if now - at < 300 and mode != "miss" else 0
                write = 7900 if not read else 20 if isinstance(prompt, list) else 0
                self.server.cache[prefix] = (read + write, now)
        msg = {
            "type": "message",
            "role": "assistant",
            "model": body["model"],
            "stop_reason": stop,
            "id": "msg_" + ("fixed" if mode == "duplicate" else self.rid),
            "content": blocks,
            "usage": dict(zip(check.USAGE, (7, 5, read, write), strict=True)),
        }
        if mode == "missing-usage":
            del msg["usage"]["cache_read_input_tokens"]
        data = stream(msg) if body.get("stream") else msg
        if mode == "truncated":
            data = data.split(b"event: message_stop")[0]
        self.send(200, data, **({"X-Frimodel-Backend": "do-not-store"} if mode == "headers" else {}))


class VirtualTime(threading.local):
    offset = 0

    def monotonic(self):
        return time.monotonic() + self.offset


class Acceptance(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), MockMessages)
        cls.server.lock = threading.Lock()
        cls.base = "http://127.0.0.1:" + str(cls.server.server_port)
        cls.worker = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.worker.start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.worker.join()
        cls.server.server_close()

    def setUp(self):
        self.server.calls, self.server.cache, self.server.mode = [], {}, ""
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def invoke(self, *args, mode="", code=0):
        self.server.mode = mode
        clock = VirtualTime()
        original = HTTPConnection.request

        def advance(runner, seconds):
            clock.offset += max(0, seconds)

        def send(conn, method, path, body, headers):
            original(conn, method, path, body, {**headers, "X-Test-Time": str(clock.offset)})

        with (
            patch.dict(os.environ, {"CLAUDE_CHECK_API_KEY": KEY}),
            patch.object(check, "time", clock),
            patch.object(check.Runner, "wait", advance),
            patch.object(HTTPConnection, "request", send),
            contextlib.redirect_stdout(io.StringIO()) as out,
        ):
            result = check.main(["--base-url", self.base + "/v1/", "--out", str(self.root), *args])
        self.assertEqual(result, code, out.getvalue()[-1500:])
        if "--run" in args:
            self.folder = next(
                p for p in self.root.iterdir() if not hasattr(self, "folders") or p not in self.folders
            )
            self.folders = set(self.root.iterdir())
            self.rows = [
                json.loads(line) for line in (self.folder / "measurements.jsonl").read_text().splitlines()
            ]
            self.summary = json.loads((self.folder / "summary.json").read_text())
            for value in (KEY, THOUGHT, SIGNATURE, "do-not-store"):
                self.assertNotIn(value, out.getvalue() + "".join(p.read_text() for p in self.folder.iterdir()))

    def test_full_profile_with_virtual_time(self):
        self.invoke("--run", "--channel", "1691", "--profile", "full", "--version-header", "v1.0.0")
        self.assertEqual(len(check.CASES), 26)
        self.assertEqual(self.summary["budget"], 235)
        self.assertEqual(len(self.rows), 231)
        self.assertEqual(self.summary["results"]["U-03"]["status"], "PENDING")
        for case in (set(check.CASES) - {"U-03"}) | set(check.EXTRA):
            self.assertEqual(self.summary["results"][case]["status"], "PASS", case)
        self.assertEqual(len([r for r in self.rows if r["case"] == "P-02"]), 18)
        self.assertEqual(len([r for r in self.rows if r["case"] == "C-05" and "-invalid" in r["step"]]), 10)
        self.assertTrue(any(r.get("idle_s") == 420 for r in self.rows))
        self.assertTrue(any(r.get("idle_s") == 240 and "-renew" in r["step"] for r in self.rows))
        self.assertEqual(self.server.calls[0][1]["x-api-key"], KEY + "-1691")
        self.assertEqual(self.summary["results"]["P-01:8000"]["counts"], {"PASS": 20})
        self.assertTrue(all("ttft_ms" in r for r in self.rows if r["case"].startswith("P-01")))

    def test_preview_budget_invalid_target_and_case(self):
        self.invoke("--profile", "full")
        for options in (
            ["--max-requests", "29"],
            ["--only", "typo"],
            ["--channel", "0"],
            ["--base-url", "http://test.invalid"],
            ["--base-url", "https://example.org?a=b"],
            ["--base-url", "https://a:b@example.org"],
            ["--base-url", "https://example.org#frag"],
        ):
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                self.invoke("--run", *options)
        self.assertFalse(self.server.calls)
        self.assertFalse(list(self.root.iterdir()))

    def test_quick_and_negative_signature(self):
        self.invoke("--run", "--bearer", mode="stripped", code=1)
        self.assertEqual(self.summary["budget"], 30)
        self.assertEqual(len(self.rows), 29)
        self.assertEqual(self.server.calls[0][1]["Authorization"], "Bearer " + KEY)
        self.assertEqual(self.summary["results"]["C-05"]["counts"], {"FAIL": 2, "PASS": 4, "INFO": 2})
        follow = [json.dumps(body) for _, _, body in self.server.calls if len(body["messages"]) == 3]
        self.assertEqual(len(follow), 6)
        for i in (0, 3):
            a, b = follow[i : i + 2]
            self.assertEqual(len(a), len(b))
            self.assertEqual(sum(x != y for x, y in zip(a, b, strict=True)), 1)
            self.assertNotIn("signature", follow[i + 2])

    def test_stops_on_auth_or_redirect(self):
        for mode in ("auth", "redirect"):
            self.invoke("--run", "--profile", "full", mode=mode, code=2)
            self.assertEqual(len(self.rows), 1)
            self.assertTrue(self.summary["interrupted"])
        self.assertEqual(len(self.server.calls), 2)

    def test_cli_direct_single_case(self):
        env = {**os.environ, "CLAUDE_CHECK_API_KEY": KEY, "CLAUDE_CHECK_BASE_URL": self.base}
        proc = subprocess.run(
            [
                sys.executable,
                "-B",
                check.__file__,
                "--only",
                "C-05",
                "--run",
                "--max-requests",
                "8",
                "--out",
                str(self.root),
            ],
            text=True,
            env=env,
            capture_output=True,
            timeout=10,
        )
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertEqual(len(self.server.calls), 8)
        self.assertEqual(self.server.calls[0][1]["x-api-key"], KEY)
        self.assertNotIn(KEY, proc.stdout + proc.stderr)
        report = next(self.root.glob("*/report.md")).read_text()
        self.assertIn("原签名续聊成功 2/2  错误签名被正确拒绝 2/2", report)
        self.assertNotIn(SIGNATURE, report)

    def test_reject_malformed_key_and_mask_echoed_id(self):
        with (
            patch.dict(os.environ, {"CLAUDE_CHECK_API_KEY": KEY + "-1327"}),
            self.assertRaises(SystemExit),
            contextlib.redirect_stderr(io.StringIO()),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            check.main(["--run", "--base-url", self.base, "--channel", "1691"])
        self.assertFalse(self.server.calls)
        self.invoke("--run", "--channel", "1691", "--only", "C-02", mode="leak")
        self.assertNotIn("request_id", self.rows[0])
        self.assertEqual(self.summary["results"]["HEADERS"]["status"], "WARN")

    def test_protocol_failures(self):
        for case, mode in (
            ("C-01-id", "duplicate"),
            ("C-02", "truncated"),
            ("C-01", "missing-usage"),
            ("C-03", "unsigned"),
            ("C-05", "generic"),
            ("C-07", "wrong-error"),
            ("CU-02", "drift"),
            ("CK-02#1", "miss"),
        ):
            with self.subTest(case=case):
                self.invoke("--run", "--only", case, mode=mode, code=1)
                self.assertEqual(self.summary["results"][case]["status"], "FAIL")

    def test_response_headers_and_retry(self):
        self.invoke("--run", "--only", "CU-02", mode="limit")
        self.assertEqual([r["http"] for r in self.rows], [200, 200, 429, 200])
        self.assertEqual(self.summary["results"]["CU-02"]["status"], "WARN")
        self.invoke("--run", "--only", "C-02", "--version-header", "hidden", mode="headers", code=1)
        self.assertEqual(self.summary["results"]["HEADERS"]["status"], "FAIL")
        self.assertEqual(self.rows[0]["proxy_headers"], ["x-frimodel-"])

    def test_malformed_sse(self):
        sample = stream({"content": [{"type": "text", "text": "yes"}], "usage": {}, "stop_reason": "end_turn"})
        for bad in (
            sample.replace(b'"index": 0', b'"index": 1'),
            sample.replace(b"text_delta", b"other"),
            sample.replace(b"message_stop", b"message_start"),
            sample + sample,
            sample.replace(b"event: message_delta", b"event: error"),
            sample[:-3],
        ):
            with self.assertRaises(check.Invalid):
                check.read_stream(io.BytesIO(bad), {}, time.monotonic())

    def test_usage_reconciliation_is_offline(self):
        self.invoke("--run", "--channel", "1691", "--only", "CU-02")
        folder = self.folder
        ledger = self.root / "ledger.json"
        rows = [
            {
                "request_id": r["request_id"],
                "channel": 1691,
                "prompt_tokens": 7,
                "completion_tokens": 5,
                "other": json.dumps(
                    {"cache_tokens": 0, "cache_creation_tokens": 0, "admin_info": {"use_channel": ["1691"]}}
                ),
                "quota": 5,
            }
            for r in self.rows
            if not r["count"]
        ]

        def audit(records, status, code):
            ledger.write_text(json.dumps({"data": {"items": records}}))
            self.invoke("--reconcile", str(folder), "--ledger", str(ledger), code=code)
            data = json.loads((folder / "reconciliation.json").read_text())
            self.assertEqual(data["U-03"], status)

        audit(rows, "PENDING", 0)
        for row in rows:
            row["expected_quota"] = 5
        audit(rows, "PASS", 0)
        for changes in (
            {"channel": 1686},
            {"prompt_tokens": 9},
            {"expected_quota": 3},
            {
                "other": {
                    "cache_tokens": 0,
                    "cache_creation_tokens": 0,
                    "admin_info": {"use_channel": ["1327", "1691"]},
                }
            },
        ):
            audit([{**rows[0], **changes}, rows[1]], "FAIL", 1)
        audit(rows[:1], "FAIL", 1)
        audit(rows + rows, "FAIL", 1)
        audit([*rows, {"request_id": self.rows[2]["request_id"]}], "FAIL", 1)
        self.assertEqual(len(self.server.calls), 3)


if __name__ == "__main__":
    unittest.main()
