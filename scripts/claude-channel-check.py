#!/usr/bin/env python3
"""通过 Claude Messages 接口验收渠道。Python 3.10+，仅用标准库。"""

import argparse
import copy
import datetime as dt
import getpass
import http.client
import json
import math
import os
import random
import re
import secrets
import signal
import sys
import threading
import time
import warnings
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.parse import urlsplit

CASES = {
    "C-01": "非流式消息与用量",
    "C-01-id": "消息 ID 格式及唯一性",
    "C-02": "正文事件流",
    "C-03": "思考块和流式签名",
    "C-04": "工具参数拼接",
    "C-05": "签名回传与工具结果",
    "C-06": "输出上限",
    "C-07": "参数、鉴权及错误契约",
    "CU-01": "两种生成方式的用量",
    "CU-02": "输入计数与生成对照",
    **{
        f"CK-0{i}#{j}": f"{name} · 第 {j} 组"
        for i, name in enumerate(("相同请求", "仅换尾句", "递增多轮"), 1)
        for j in (1, 2)
    },
    "CK-04": "无断点对照",
    "CK-05": "缓存空闲、到期与续期",
    "U-03": "用量与账单核对",
    "A-01": "独立短输入计数",
    "A-02": "确定性短题",
    **{f"P-01:{n}": f"约 {n} 输入流式性能" for n in (1000, 8000, 32000)},
    "P-02": "逐分钟探测",
    "P-03": "长上下文三点召回",
}
EXTRA = {"HEADERS": "响应头观察", "BURST": "并发写入观察"}
USAGE = ("input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens")
MAX_BYTES = 4 * 1024 * 1024
ERROR_TYPES = {
    400: "invalid_request_error",
    401: "authentication_error",
    403: "permission_error",
    404: "not_found_error",
    429: "rate_limit_error",
}
TOOL = {
    "name": "get_weather",
    "description": "查询指定城市的实时天气和校验码",
    "input_schema": {
        "type": "object",
        "properties": {"city": {"type": "string"}},
        "required": ["city"],
        "additionalProperties": False,
    },
}
WEATHER = "请调用一次 get_weather 查询北京当前天气。city 填 Beijing。不要猜测天气。"
ADAPTIVE = {"type": "adaptive"}
BREAKPOINT = {"type": "ephemeral", "ttl": "5m"}


class Invalid(Exception):
    """Only fixed diagnostic messages can be stored in reports."""


class Cancelled(Exception):
    pass


def require(condition, reason):
    if not condition:
        raise Invalid(reason)


def natural(n):
    return type(n) is int and n >= 0


def nonce():
    return secrets.token_hex(6)


def timestamp():
    return dt.datetime.now().astimezone().isoformat(timespec="milliseconds")


def sse_events(stream):
    """Read complete SSE records without buffering the response (TTFT is live)."""
    size, event, lines = 0, "", []
    while True:
        raw = stream.readline(MAX_BYTES + 1)
        if not raw:
            require(not lines and not event, "SSE 事件截断")
            break
        size += len(raw)
        require(size <= MAX_BYTES, "响应超出大小限制")
        line = raw.rstrip(b"\r\n").decode()
        if not line:
            if lines:
                obj = json.loads("\n".join(lines))
                require(isinstance(obj, dict) and obj.get("type") == event, "SSE 事件与数据类型不符")
                yield event, obj
            event, lines = "", []
        elif not line.startswith(":"):
            key, _, value = line.partition(":")
            if key == "event":
                event = value.lstrip(" ")
            elif key == "data":
                lines.append(value.removeprefix(" "))
            else:
                require(key in ("retry", "id"), "混入非 SSE 数据")


def read_stream(stream, row, start):
    message = block = None
    final = done = False
    for kind, obj in sse_events(stream):
        require(not done, "结束后仍有事件")
        if kind == "ping":
            continue
        if kind == "error":
            raise Invalid("流内错误")
        if kind == "message_start":
            require(message is None, "重复 message_start")
            message = obj["message"]
            require(message["content"] == [] and isinstance(message.get("usage"), dict), "消息起始帧异常")
            continue
        require(message is not None, "缺少 message_start")
        blocks = message["content"]
        if kind == "message_stop":
            require(final, "缺少 message_delta")
            done = True
        elif kind == "message_delta":
            require(block is None and blocks and not final, "消息结束顺序错误")
            require(natural(obj["usage"]["output_tokens"]), "缺少最终输出用量")
            message["usage"].update(obj["usage"])
            message["stop_reason"] = obj["delta"]["stop_reason"]
            final = True
        else:
            require(
                not final and natural(obj.get("index")) and obj["index"] == len(blocks), "内容块索引或顺序错误"
            )
            if kind == "content_block_start":
                require(block is None, "上一个内容块未结束")
                block = obj["content_block"]
                parts = []
            elif kind == "content_block_delta":
                require(block is not None, "缺少内容块开始帧")
                delta = obj["delta"]
                field = {
                    ("text", "text_delta"): "text",
                    ("tool_use", "input_json_delta"): "partial_json",
                    ("thinking", "thinking_delta"): "thinking",
                    ("thinking", "signature_delta"): "signature",
                }.get((block["type"], delta["type"]))
                require(field and isinstance(delta.get(field), str), "增量与块类型不匹配")
                if field == "partial_json":
                    parts.append(delta[field])
                else:
                    if field == "text" and delta[field].strip():
                        row.setdefault("ttft_ms", round((time.monotonic() - start) * 1000))
                    if field == "signature" and delta[field]:
                        row["signature_delta"] = True
                    block[field] = block.get(field, "") + delta[field]
            elif kind == "content_block_stop":
                require(block is not None, "多余的内容块结束帧")
                if block["type"] == "tool_use":
                    require(parts, "工具缺少 input_json_delta")
                    block["input"] = json.loads("".join(parts))
                blocks.append(block)
                block = None
            else:
                raise Invalid("未知流式事件")
    require(done, "缺少 message_stop")
    return message


def content(msg):
    return "".join(b["text"] for b in msg["content"] if b["type"] == "text").strip()


def check_tool(msg):
    tools = [b for b in msg["content"] if b["type"] == "tool_use"]
    require(len(tools) == 1 and tools[0]["name"] == TOOL["name"], "工具调用数量或工具名错误")
    tool = tools[0]
    require(
        re.fullmatch(r"toolu_[\w-]+", tool["id"]) and tool["input"] == {"city": "Beijing"},
        "工具 ID 或城市参数错误",
    )
    return tool["id"]


def signed_block(msg):
    blocks = [b for b in msg["content"] if b["type"] == "thinking"]
    require(
        blocks and isinstance(blocks[0].get("signature"), str) and blocks[0]["signature"], "未取得带签名的思考块"
    )
    return blocks[0]


def check_message(msg, row, model, stop):
    usage = msg.get("usage", {})
    row["usage"] = {k: usage[k] for k in USAGE if natural(usage.get(k))}
    if msg.get("stop_reason") in ("end_turn", "tool_use", "max_tokens", "refusal", "stop_sequence"):
        row["stop"] = msg["stop_reason"]
    require(msg.get("type") == "message" and msg.get("role") == "assistant", "消息类型或角色异常")
    require(msg.get("model") == model, "返回模型不匹配")
    require(re.fullmatch(r"msg_[\w-]+", msg.get("id", "")), "消息 ID 格式异常")
    require(
        len(row["usage"]) == 4
        and usage["output_tokens"] > 0
        and sum(usage[k] for k in USAGE if k != "output_tokens") > 0,
        "四项用量缺失或异常",
    )
    require(msg.get("stop_reason") == stop, "停止原因不符合预期")
    require(isinstance(msg.get("content"), list) and msg["content"], "缺少内容块")
    if stop == "tool_use":
        check_tool(msg)
    else:
        require(content(msg), "正文为空")
        if row["stream"]:
            require("ttft_ms" in row, "缺少正文增量")


def check_error(msg, row, expected):
    kind = msg.get("error", {}).get("type")
    row["error_type"] = kind if kind in ERROR_TYPES.values() else "other"
    require(row["http"] in expected, "未按预期拒绝请求")
    require(
        msg.get("type") == "error"
        and kind == ERROR_TYPES[row["http"]]
        and isinstance(msg["error"].get("message"), str)
        and msg["error"]["message"].strip(),
        "Claude 错误格式不匹配",
    )


def text_block(text, cached=True):
    block = {"type": "text", "text": text}
    if cached:
        block["cache_control"] = BREAKPOINT
    return block


def request(prompt="只回复 OK", limit=64, **options):
    return {"messages": [{"role": "user", "content": prompt}], "max_tokens": limit, **options}


def compact(text):
    return re.sub(r"\s+", "", text).casefold()


def no_cache(msg):
    require(all(msg["usage"][k] == 0 for k in USAGE[2:]), "无断点样本出现缓存读写")


def numbers(msg):
    values = [int(v) for v in re.findall(r"\d+", content(msg))]
    require(values == list(range(1, 65)), "未完整输出 1 到 64")


class Runner:
    def __init__(self, args, key, out, budget):
        self.args, self.key, self.out = args, key, out
        self.target = urlsplit(args.base_url)
        self.rows = []
        self.lock = threading.Lock()
        self.slots = threading.BoundedSemaphore(args.parallel)
        self.cancel = threading.Event()
        self.remaining = budget
        self.ids = set()

    def wait(self, seconds):
        if self.cancel.wait(max(0, seconds)):
            raise Cancelled

    def exchange(self, payload, row, fake):
        url = self.target
        conn_type = http.client.HTTPSConnection if url.scheme == "https" else http.client.HTTPConnection
        conn = conn_type(url.hostname, url.port, timeout=self.args.timeout)
        key = "sk-" + secrets.token_hex(24) if fake else self.key
        path = url.path.rstrip("/")
        if not path.endswith("/v1"):
            path += "/v1"
        path += "/messages/count_tokens" if row["count"] else "/messages"
        headers = {
            "anthropic-version": "2023-06-01",
            "Content-Type": "application/json",
            "Accept": "text/event-stream" if row["stream"] else "application/json",
        }
        if self.args.bearer:
            headers["Authorization"] = "Bearer " + key
        else:
            headers["x-api-key"] = key
        start = time.monotonic()
        try:
            conn.request("POST", path, json.dumps(payload, ensure_ascii=False).encode(), headers)
            res = conn.getresponse()
            row["http"] = res.status
            h = res.headers
            for header in ("X-Oneapi-Request-Id", "request-id", "X-Request-Id"):
                rid = h.get(header, "")
                if (
                    re.fullmatch(r"[\w.:-]{1,128}", rid, re.ASCII)
                    and "sk-" not in rid.lower()
                    and self.key not in rid
                    and self.key.removeprefix("sk-").split("-")[0] not in rid
                ):
                    row["request_id"] = rid
                    break
            row["proxy_headers"] = [
                p
                for p in ("via", "x-frimodel-", "x-proxy-", "x-litellm-", "x-envoy-", "x-forwarded-")
                if any(n.lower() == p if p == "via" else n.lower().startswith(p) for n in h)
            ]
            version = h.get("X-New-Api-Version")
            row["version_header"] = version is not None
            policy = self.args.version_header
            row["version_ok"] = policy == "any" or (
                version is None if policy == "hidden" else h.get_all("X-New-Api-Version") == [policy]
            )
            if res.status == 429 and re.fullmatch(r"\d{1,6}", h.get("Retry-After", "")):
                row["retry_after"] = int(h["Retry-After"])
            require(not 300 <= res.status < 400, "拒绝跟随重定向")
            mime = h.get_content_type()
            if row["stream"] and res.status == 200 and not row["count"]:
                require(mime == "text/event-stream", "未返回 SSE")
                return read_stream(res, row, start)
            require(mime == "application/json", "未返回 JSON")
            raw = res.read(MAX_BYTES + 1)
            require(len(raw) <= MAX_BYTES, "响应超出大小限制")
            obj = json.loads(raw)
            require(isinstance(obj, dict), "响应必须是 JSON 对象")
            return obj
        finally:
            conn.close()
            row["elapsed_ms"] = round((time.monotonic() - start) * 1000)

    def post(
        self,
        case,
        step,
        body,
        *,
        count=False,
        fake=False,
        errors=(),
        stop="end_turn",
        verify=None,
        control=False,
        retry=False,
        idle=None,
        scheduled=None,
    ):
        with self.slots:
            with self.lock:
                if self.cancel.is_set():
                    raise Cancelled
                if self.remaining <= 0:
                    raise RuntimeError("请求数超出计划")
                self.remaining -= 1
            row = {
                "case": case,
                "step": step,
                "at": timestamp(),
                "http": 0,
                "stream": body.get("stream", False),
                "count": count,
                "status": "FAIL",
            }
            if scheduled is not None:
                row["delay_s"] = round(max(0, time.monotonic() - scheduled), 2)
            if idle is not None:
                row["idle_s"] = round(time.monotonic() - idle, 2)
            msg = {}
            try:
                msg = self.exchange({"model": self.args.model, **body}, row, fake)
                if errors:
                    if row["http"] == 200 and not count:
                        check_message(msg, row, self.args.model, stop)
                    if case == "C-05" and row["http"] == 200:
                        raise Invalid("错误签名仍返回成功")
                    check_error(msg, row, errors)
                elif control and row["http"] == 400:
                    check_error(msg, row, (400,))
                else:
                    require(row["http"] == 200, "接口调用失败")
                    if count:
                        require(
                            natural(msg.get("input_tokens")) and set(msg) == {"input_tokens"}, "计数响应不符合约定"
                        )
                        row["estimate"] = msg["input_tokens"]
                    else:
                        check_message(msg, row, self.args.model, stop)
                        with self.lock:
                            require(msg["id"] not in self.ids, "消息 ID 重复")
                            self.ids.add(msg["id"])
                if verify:
                    verify(msg, row)
                row["status"] = "INFO" if control else "PASS"
                if row.get("delay_s", 0) > 15:
                    row.update(status="WARN", reason="实际启动延迟超过 15 秒")
                if errors and row["http"] == 403:
                    row.update(status="WARN", reason="权限先行拒绝，未知模型未验证")
            except Invalid as exc:
                row["reason"] = str(exc)
            except (KeyError, IndexError, TypeError, AttributeError, ValueError, RecursionError):
                row["reason"] = "JSON 或协议字段异常"
            except (OSError, http.client.HTTPException) as exc:
                row["reason"] = type(exc).__name__
            if retry and row["http"] == 429 and row.get("retry_after", 2) <= 30:
                row.update(status="WARN", reason="计数限流，将重试一次")
            if (not errors and row["http"] in (401, 403)) or 300 <= row["http"] < 400:
                self.cancel.set()
            with self.lock:
                self.rows.append(row)
                self.out.write(json.dumps(row, ensure_ascii=False) + "\n")
                self.out.flush()
                print(f"{case} {step}  HTTP {row['http']}  {row['status']} {row.get('reason', '')}", flush=True)
        if retry and row["status"] == "WARN":
            self.wait(row.get("retry_after", 2))
            return self.post(case, step + "-retry", body, count=True, verify=verify)
        return msg if row["status"] == "PASS" else None

    def basic(self, case):
        if case == "C-01":
            first = self.post(case, "first", request())
            if not first and self.rows[-1]["http"] != 200:
                self.cancel.set()
                return

            def unique(msg, row):
                require(first, "首个消息 ID 不可用")

            self.post("C-01-id", "second", request(), verify=unique)
        elif case == "C-02":
            self.post(case, "stream", request(stream=True))
        elif case == "C-03":

            def thinking(msg, row):
                signed_block(msg)
                require(row.get("signature_delta"), "缺少思考签名增量")

            self.post(
                case,
                "thinking",
                request("请仔细计算 (3817 × 97) - (243 × 17)，给出结果。", 1536, stream=True, thinking=ADAPTIVE),
                verify=thinking,
            )
        elif case == "C-04":
            self.post(case, "tool", request(WEATHER, 512, stream=True, tools=[TOOL]), stop="tool_use")
        elif case == "C-06":

            def truncated(msg, row):
                require(1 <= msg["usage"]["output_tokens"] <= 64, "输出超过 64")

            self.post(
                case,
                "limit",
                request("从 1 逐个写到 1000，不要省略任何数字。"),
                stop="max_tokens",
                verify=truncated,
            )
        elif case == "C-07":
            body = request()
            del body["max_tokens"]
            for step, extra in (
                ("missing", {}),
                ("null", {"max_tokens": None}),
                ("zero", {"max_tokens": 0}),
                ("negative", {"max_tokens": -1}),
                ("upper", {"MAX_TOKENS": 64}),
            ):
                self.post(case, step, {**body, **extra}, errors=(400,))
            self.post(case, "invalid-key", request(), fake=True, errors=(401,))
            self.post(case, "unknown", request(model="claude-unknown-" + nonce()), errors=(400, 403, 404))
            self.post(case, "count-stream", {**body, "stream": True}, count=True, errors=(400,))
            self.post(case, "count-invalid-key", body, count=True, fake=True, errors=(401,))

    def signatures(self, rounds):
        """Replay only synthetic, in-memory conversations. Never log a signature."""
        start = time.monotonic()
        for i in range(rounds):
            if i and self.args.profile == "full":
                self.wait(start + 120 * i - time.monotonic())
            self.signature_round(i, start + 120 * i if self.args.profile == "full" else None)

    def signature_round(self, i, scheduled):
        tool = i % 3 != 1
        label = ("tool" if tool else "text") + str(i + 1)
        prompt = WEATHER if tool else "请仔细计算 7831 × 267 - 893 × 91 并给出答案。"
        body = request(prompt + " 测试编号 " + nonce(), 1536, thinking=ADAPTIVE)
        if tool:
            body["tools"] = [TOOL]
        first = self.post(
            "C-05",
            label + "-start",
            body,
            stop="tool_use" if tool else "end_turn",
            verify=lambda msg, row: signed_block(msg),
            scheduled=scheduled,
        )
        if not first:
            return
        code = nonce()
        reply = "只回复校验码 " + code
        if tool:
            reply = [
                {"type": "tool_result", "tool_use_id": check_tool(first), "content": "晴，校验码 " + code},
                text_block("只回复天气工具给出的校验码。", False),
            ]

        def follow(blocks):
            history = [{"role": "assistant", "content": blocks}, {"role": "user", "content": reply}]
            return {**body, "messages": body["messages"] + history}

        def correct(msg, row):
            require(compact(content(msg)) == code, "续聊未正确读回校验码")

        def rejected(msg, row):
            require(re.search("signature|签名", msg["error"]["message"], re.I), "拒绝原因未指明签名")

        original = first["content"]
        changed = copy.deepcopy(original)
        block = signed_block({"content": changed})
        value = block["signature"]
        pos = len(value) // 2
        block["signature"] = value[:pos] + ("B" if value[pos] == "A" else "A") + value[pos + 1 :]
        variants = [("valid", original, (), correct), ("invalid", changed, (400,), rejected)]
        for kind, blocks, errors, verify in reversed(variants) if i % 2 else variants:
            self.post("C-05", label + "-" + kind, follow(blocks), errors=errors, verify=verify)
        stripped = [b for b in original if b["type"] not in ("thinking", "redacted_thinking")]
        self.post("C-05", label + "-control", follow(stripped), control=True)

    def usage(self, case, size):
        prompt = (
            "写出 19 加 4 的结果，只写数字。"
            if case == "A-01"
            else nonce() + " data" * max(0, size - 36) + "\nReply only OK."
        )
        body = request(prompt)
        label = str(size) if size else "short"
        first = self.post(case, f"{label}-json", body, verify=lambda m, r: no_cache(m))

        def compare(msg, row):
            value = msg["input_tokens"] if row["count"] else msg["usage"]["input_tokens"]
            if not row["count"]:
                no_cache(msg)
            require(first, "缺少非流式基准")
            row["difference"] = value - first["usage"]["input_tokens"]
            require(row["difference"] == 0, "输入 token 数不一致")

        if case == "CU-01":
            self.post(case, f"{label}-sse", {**body, "stream": True}, verify=compare)
        self.post(
            "CU-02" if case == "CU-01" else case,
            f"{label}-count",
            {"messages": body["messages"]},
            count=True,
            verify=compare,
            retry=True,
        )

    def cache_series(self, case, n):
        system = [text_block(nonce() + " data" * 7900, case.startswith(("CK-01", "CK-02")))]
        body = request(system=system)
        multi = case.startswith("CK-03")
        previous = 0
        last = None
        for i in range(n):
            prompt = f"第 {i + 1} 轮。仅回复 OK。"
            if case.startswith("CK-02"):
                body = request(prompt, system=system)
            if multi:
                if i:
                    body["messages"][-1]["content"][0].pop("cache_control")
                    body["messages"].append({"role": "assistant", "content": last["content"]})
                    body["messages"].append({"role": "user", "content": [text_block(prompt)]})
                else:
                    body = request([text_block(prompt)], system=system)

            def verify(msg, row, previous=previous):
                if case == "CK-04":
                    no_cache(msg)
                else:
                    cache_check(msg, previous, multi)

            last = self.post(case, f"turn-{i + 1}", body, verify=verify)
            if not last:
                break
            previous = sum(last["usage"][k] for k in USAGE[2:])

    def idle_cache(self, label, minutes, mode):
        prefix = [text_block(nonce() + " data" * 7900)]
        initial = request(system=prefix)
        changed = request("第二问，只回复 OK。", system=prefix)

        def sample(step, body, expected, wait=0):
            since = time.monotonic()
            if wait:
                self.wait(wait)

            def verify(msg, row):
                if wait:
                    require(abs(row["idle_s"] - wait) < 15, "等待超出测量窗口")
                cache_check(msg, expected)

            return self.post("CK-05", label + "-" + step, body, idle=since if wait else None, verify=verify)

        first = sample("write", initial, 0)
        if not first:
            return
        tokens = first["usage"][USAGE[3]]
        if not sample("warm", initial, tokens, 30):
            return
        body = initial if mode == "same" else changed
        sample("idle", body, 0 if minutes > 5 else tokens, minutes * 60)
        if mode == "renew":
            sample("renew", request("第三问，只回复 OK。", system=prefix), tokens, 240)
        else:
            sample("recheck", body, tokens, 6)

    def burst(self):
        body = request(stream=True, system=[text_block(nonce() + " data" * 7900)])

        def sample(i):
            def verify(msg, row):
                read, write = (msg["usage"][k] for k in USAGE[2:])
                require(read + write > 0 if i < 4 else read > 0 and write == 0, "并发批次缓存异常")

            self.post("BURST", f"batch-{i // 4 + 1}-{i % 4 + 1}", body, verify=verify)

        with ThreadPoolExecutor(self.args.parallel) as pool:
            for offset in (0, 4):
                list(pool.map(sample, range(offset, offset + 4)))

    def performance(self, size, n):
        def sample(i):
            prompt = (
                nonce()
                + " data" * (size - 48)
                + "\nOutput integers 1 to 64, all in order. Spaces only. No explanation."
            )
            self.post(
                f"P-01:{size}", str(i + 1), request(prompt, 512, stream=True), verify=lambda msg, row: numbers(msg)
            )

        with ThreadPoolExecutor(1 if size == 1000 else self.args.parallel) as pool:
            list(pool.map(sample, range(n)))

    def question(self, case, label, prompt, expected, scheduled=None):
        def verify(msg, row):
            require(compact(content(msg)) == compact(expected), "答案不匹配")

        self.post(
            case, label, request(prompt + " 只输出答案，不要标点或解释。", 128), verify=verify, scheduled=scheduled
        )

    def availability(self):
        start = time.monotonic()
        for i in range(18):
            self.wait(start + 60 * i - time.monotonic())
            self.question("P-02", str(i + 1), f"{i + 7} + 12 = ?", str(i + 19), scheduled=start + 60 * i)

    def long_context(self):
        rng = random.Random(52)
        words = [
            "apple",
            "violet",
            "summer",
            "cat",
            "blue",
            "walnut",
            "harbor",
            "pencil",
            "lantern",
            "sail",
            "willow",
            "winter",
            "water",
        ]
        markers = [nonce() for _ in range(3)]
        fill = [" ".join(rng.choices(words, k=64000)) for _ in range(2)]
        text = f"[MARK={markers[0]}] {fill[0]} [MARK={markers[1]}] {fill[1]} [MARK={markers[2]}]"

        def recall(msg, row):
            require(re.findall("[0-9a-f]{12}", content(msg).lower()) == markers, "首中尾标记未全部按序召回")

        self.post(
            "P-03", "128000-words", request(text + "\n依次输出三处 MARK 的值，空格分隔。", 256), verify=recall
        )


def cache_check(msg, previous, incremental=False):
    read, write = (msg["usage"][k] for k in USAGE[2:])
    if not previous:
        require(write >= 4096 and not read, "长前缀未完整写入")
    else:
        require(read == previous, "未完整读回前缀")
        require(0 < write < previous if incremental else write == 0, "缓存增量或重复写入异常")


QUESTIONS = [
    ("17 × 23", "391"),
    ("101 - 38", "63"),
    ("19 的平方", "361"),
    ("2 的 10 次方", "1024"),
    ("144 / 12", "12"),
    ("三角形内角和是多少度，用数字表示", "180"),
    ("十进制 13 转二进制", "1101"),
    ("12 和 18 的最大公约数", "6"),
    ("0.25 等于几分之几，用 a/b", "1/4"),
    ("下一个质数 after 29", "31"),
    ("Reverse CLOUD", "DUOLC"),
    ("Fourth letter of NOTEBOOK", "E"),
    ("Count letters in BANANA", "6"),
    ("How many R in STRAWBERRY", "3"),
    ("Opposite of north in English", "south"),
    ("周三后两天是周几，格式为周X", "周五"),
    ("甲比乙高，乙比丙高，谁最矮", "丙"),
    ("一打铅笔有几支，用数字表示", "12"),
    ("Next number in 1 1 2 3 5 8", "13"),
    ("All A are B. No B are C. Can an A be C? Yes or no", "no"),
]


def plan(args):
    """(case, maximum requests, timed worker, method, args). Shared baselines run together."""
    full = args.profile == "full"
    only = set(args.only.split(",")) if args.only else set()
    quick = {c for c in CASES if c.startswith("C-")} | {"CU-01", "CU-02", "CK-02#1"}

    def wanted(case):
        if not only:
            return full or case in quick
        return any(case == p or case.startswith((p + "#", p + ":")) for p in only)

    for case in ("C-01", "C-02", "C-03", "C-04", "C-05", "C-06", "C-07"):
        if not wanted(case) and not (case == "C-01" and wanted("C-01-id")):
            continue
        if case == "C-05":
            rounds = 10 if full else 2
            yield case, rounds * 4, full, "signatures", (rounds,)
        else:
            yield case, {"C-01": 2, "C-07": 9}.get(case, 1), False, "basic", (case,)
    if wanted("CU-01") or wanted("CU-02"):
        for size in (0, 1000, 8000) if full else (0,):
            yield "CU-01", 4, False, "usage", ("CU-01", size)
    for case in CASES:
        if not wanted(case):
            continue
        if case.startswith(("CK-01", "CK-02", "CK-03", "CK-04")):
            n = 2 if case == "CK-04" else 6 if case.startswith("CK-03") else 5 if full else 3
            yield case, n, False, "cache_series", (case, n)
        elif case == "CK-05":
            waits = [(m, "changed") for m in (1, 2, 3, 3, 4, 4, 4, 7)] + [(4, "same")] * 2 + [(4, "renew")]
            for i, (minutes, mode) in enumerate(waits):
                yield case, 4, True, "idle_cache", (f"{minutes}m-{mode}-{i + 1}", minutes, mode)
        elif case == "A-01":
            yield case, 3, False, "usage", (case, 0)
        elif case == "A-02":
            for i, (q, a) in enumerate(QUESTIONS):
                yield case, 1, False, "question", (case, str(i + 1), q, a)
        elif case.startswith("P-01:"):
            size = int(case.split(":")[1])
            n = 20 if size == 8000 else 10
            yield case, n, False, "performance", (size, n)
        elif case == "P-02":
            yield case, 18, True, "availability", ()
        elif case == "P-03":
            yield case, 1, False, "long_context", ()
    if wanted("BURST"):
        yield "BURST", 8, False, "burst", ()


def run_jobs(runner, jobs):
    def execute(job):
        _, _, _, name, params = job
        if not runner.cancel.is_set():
            getattr(runner, name)(*params)

    # Authentication and endpoint preflight precedes paid concurrent work.
    if jobs[0][0] == "C-01":
        execute(jobs[0])
    # Each timed series needs its own clock. Runner.slots bounds network concurrency.
    with ThreadPoolExecutor(max(1, sum(job[2] for job in jobs))) as timers:
        try:
            futures = [timers.submit(execute, job) for job in jobs if job[2]]
            for job in jobs:
                if not job[2] and job[0] != "C-01":
                    execute(job)
            for future in futures:
                future.result()
        except BaseException:
            runner.cancel.set()
            raise


def quantiles(rows, field):
    values = sorted(r[field] for r in rows if r["status"] == "PASS" and field in r)
    return [values[math.ceil(len(values) * p) - 1] for p in (0.5, 0.9)] if values else []


def summarize(rows, config):
    results = {}
    for case, name in {**CASES, **EXTRA}.items():
        group = [r for r in rows if r["case"] == case]
        states = Counter(r["status"] for r in group)
        status = next((s for s in ("FAIL", "WARN", "PASS") if states[s]), "SKIP")
        detail = ""
        metrics = {}
        if case == "U-03":
            status, detail = "PENDING", "需离线日志及独立账单"
        elif case == "HEADERS" and rows:
            bad = sum(not r.get("version_ok", True) for r in rows)
            proxies = sum(bool(r.get("proxy_headers")) for r in rows)
            shown = sum(bool(r.get("version_header")) for r in rows)
            count = sum("version_ok" in r for r in rows)
            missing = sum("version_ok" in r and "request_id" not in r for r in rows)
            status = "FAIL" if bad else "WARN" if proxies or missing else "PASS" if count else "SKIP"
            detail = (
                f"收到响应头 {count}，缺少请求 ID {missing}，版本头 {shown}，策略不符 {bad}，代理特征 {proxies}"
            )
        elif group and case == "C-05":
            for key, label in (("valid", "原签名续聊成功"), ("invalid", "错误签名被正确拒绝")):
                samples = [r for r in group if r["step"].endswith("-" + key)]
                detail += f"{label} {sum(r['status'] == 'PASS' for r in samples)}/{len(samples)}  "
        elif group and case == "BURST":
            writes = sum(r.get("usage", {}).get(USAGE[3], 0) > 0 for r in group if "batch-1" in r["step"])
            detail = f"首批写入 {writes} 次，并发上限 {config['parallel']}"
            if status == "PASS" and (writes > 1 or config["parallel"] < 4):
                status = "WARN"
        elif group and case.startswith("P-01"):
            metrics = {key: quantiles(group, key) for key in ("ttft_ms", "elapsed_ms")}
            detail = f"首段 p50/p90 {metrics['ttft_ms']} ms，全程 {metrics['elapsed_ms']} ms"
        results[case] = {"name": name, "status": status, "counts": dict(states), "detail": detail.strip()}
        if metrics:
            results[case]["p50_p90"] = metrics
    return results


def save_report(folder, config, rows, interrupted):
    results = summarize(rows, config)
    totals = {k: sum(r.get("usage", {}).get(k, 0) for r in rows) for k in USAGE}
    failed = any(v["status"] == "FAIL" for v in results.values())
    state = "中止，结果不完整" if interrupted else "存在失败" if failed else "已执行项无失败，仍需核对警告和账单"
    summary = dict(
        config, finished=timestamp(), interrupted=interrupted, requests=len(rows), results=results, totals=totals
    )
    (folder / "summary.json").write_text(
        json.dumps(summary, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )
    route = f"申请渠道 #{config['channel']}" if config["channel"] else "未指定渠道"
    lines = [
        "# Claude 渠道验收",
        "",
        f"**{state}**。{config['profile']}，{config['model']}，{route}。",
        f"目标 {config['host']}，共 {len(rows)} 次请求，实际渠道待消费日志核实。接口行为无法证明模型来源。",
        f"开始于 {config['started']}，结束于 {summary['finished']}。",
        "",
        "已解析的输入、输出、缓存读、缓存写 token 合计为 "
        + " / ".join(map(str, totals.values()))
        + "。不代表实扣。",
        "",
        "| 编号 | 观测项 | 结果 | 通过 / 失败 / 警告 / 对照 | 说明 |",
        "|---|---|---|---|---|",
    ]
    for case, item in results.items():
        counts = " / ".join(str(item["counts"].get(k, 0)) for k in ("PASS", "FAIL", "WARN", "INFO"))
        lines.append(f"| {case} | {item['name']} | {item['status']} | {counts} | {item['detail']} |")
    lines += [
        "",
        "## 异常和对照样本",
        "",
        "输入 / 输出 / 读 / 写均为 token。逐请求数据见 measurements.jsonl。",
        "",
        "| 编号 | 步骤 | HTTP | 用量 | 请求 ID | 说明 |",
        "|---|---|---|---|---|---|",
    ]
    for r in rows:
        notes = [r.get("reason", "")]
        if "version_ok" in r and not r.get("request_id"):
            notes.append("缺少请求 ID")
        if r.get("proxy_headers"):
            notes.append(", ".join(r["proxy_headers"]))
        if not r.get("version_ok", True):
            notes.append("版本头不符合策略")
        if any(notes) or r["case"] in ("C-05", "CK-05", "CU-02", "A-01"):
            usage = "/".join(str(r["usage"][k]) for k in USAGE if k in r.get("usage", {}))
            if "estimate" in r:
                usage = f"预估 {r['estimate']}，差值 {r.get('difference', '未知')}"
            lines.append(
                f"| {r['case']} | {r['step']} | {r['http']} | {usage} | "
                f"{r.get('request_id', '—')} | {' '.join(notes)} |"
            )
    (folder / "report.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    for status in ("FAIL", "WARN"):
        labels = [case for case, item in results.items() if item["status"] == status]
        if labels:
            print(status, ", ".join(labels))
    print(f"{state}。报告 {folder / 'report.md'}")
    return 2 if interrupted else int(failed)


def ledger_entries(path):
    raw = path.read_text(encoding="utf-8")
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        data = [json.loads(line) for line in raw.splitlines() if line.strip()]
    if isinstance(data, dict):
        data = data.get("data", data)
    if isinstance(data, dict):
        data = data.get("items", [data])
    if not isinstance(data, list) or not data or not all(isinstance(r, dict) and "request_id" in r for r in data):
        raise ValueError
    return data


def reconcile(folder, path):
    """Read only exported consume logs. Never send management credentials."""
    summary = json.loads((folder / "summary.json").read_text(encoding="utf-8"))
    expected = summary["channel"]
    lines = (folder / "measurements.jsonl").read_text(encoding="utf-8").splitlines()
    rows = [json.loads(line) for line in lines]
    entries = defaultdict(list)
    for item in ledger_entries(path):
        if item.get("type", 2) == 2:
            entries[item["request_id"]].append(item)
    seen = Counter(r.get("request_id") for r in rows)
    issues, routes = [], Counter()
    compared = billed = total = 0
    retry_lines = []
    for i, row in enumerate(rows, 1):
        rid = row.get("request_id")
        logs = entries.get(rid, [])
        reason = ""
        if row["count"] or row["http"] != 200:
            if rid and logs:
                reason = "计数或失败请求出现消费记录"
        else:
            total += 1
            if not rid or not logs:
                reason = "缺少 ID 或消费记录"
            elif seen[rid] != 1 or len(logs) != 1:
                reason = "请求 ID 或消费记录重复"
            else:
                log = logs[0]
                channel = log.get("channel", log.get("channel_id"))
                other = log.get("other", log)
                if isinstance(other, str):
                    other = json.loads(other)
                admin = other.get("admin_info") or {}
                attempts = admin.get("use_channel") or []
                upstream = admin.get("upstream_request_ids") or []
                if len(attempts) > 1 or len(upstream) > 1:
                    retry_lines.append(i)
                values = (
                    log.get("prompt_tokens"),
                    log.get("completion_tokens"),
                    other.get("cache_tokens"),
                    other.get("cache_creation_tokens"),
                )
                if natural(channel) and channel > 0:
                    routes[channel] += 1
                if not natural(channel) or not channel:
                    reason = "缺少实际渠道"
                elif expected and (
                    expected != channel
                    or any(str(n) != str(expected) for n in attempts)
                    or any(u.get("channel_id") != expected for u in upstream)
                ):
                    reason = "实际渠道或重试路径不符"
                elif not all(natural(n) for n in values) or dict(zip(USAGE, values, strict=True)) != row.get(
                    "usage"
                ):
                    reason = "用量缺失或不一致"
                else:
                    compared += 1
                    if "expected_quota" in log:
                        if (
                            natural(log.get("quota"))
                            and natural(log["expected_quota"])
                            and log["quota"] == log["expected_quota"]
                        ):
                            billed += 1
                        else:
                            reason = "扣款与独立预期不符"
        if reason:
            issues.append({"line": i, "reason": reason})
    incomplete = summary["interrupted"] or len(rows) != summary["requests"] or not total
    status = "FAIL" if issues else "PENDING" if incomplete or billed != total else "PASS"
    report = {
        "U-03": status,
        "generations": total,
        "matched": compared,
        "quota_matched": billed,
        "channels": dict(routes),
        "multiple_attempt_lines": retry_lines,
        "issues": issues,
    }
    path = folder / "reconciliation.json"
    path.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(
        f"U-03 {status}，渠道和用量匹配 {compared}/{total}，扣款匹配 {billed}/{total}，"
        f"多次尝试 {len(retry_lines)}，实际渠道 {dict(routes)}。结果 {path}"
    )
    return 1 if issues else 2 if incomplete else 0


def check_target(base):
    url = urlsplit(base)
    if (
        not url.hostname
        or url.username is not None
        or url.query
        or url.fragment
        or "\\" in base
        or url.path.rstrip("/").endswith(("/messages", "/count_tokens"))
        or any(c.isspace() for c in base)
        or url.port == 0
        or not (
            url.scheme == "https" or (url.scheme == "http" and url.hostname in ("127.0.0.1", "localhost", "::1"))
        )
    ):
        raise ValueError
    base.encode("ascii")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--base-url", default=os.getenv("CLAUDE_CHECK_BASE_URL"), help="目标根地址，可含 /v1")
    parser.add_argument("--channel", type=int, help="仅本站网关使用，指定正整数渠道 ID")
    parser.add_argument("--model", default="claude-fable-5-2")
    parser.add_argument("--profile", choices=("quick", "full"), default="quick")
    parser.add_argument("--only", help="逗号分隔用例编号，如 C-05,CK-02,CU-02")
    parser.add_argument("--parallel", type=int, choices=range(1, 5), default=4, help="全局并发上限")
    parser.add_argument("--timeout", type=int, default=120, help="单次网络读写超时秒数")
    parser.add_argument("--max-requests", type=int, help="低于计划上限则不发送任何请求")
    parser.add_argument("--version-header", default="any", help="any、hidden 或预期的版本值")
    parser.add_argument("--bearer", action="store_true", help="改用 Authorization Bearer")
    parser.add_argument("--out", type=Path, help="结果父目录，默认 output/claude-channel-check")
    parser.add_argument("--run", action="store_true", help="正式发送请求，会消耗额度")
    parser.add_argument("--reconcile", type=Path, help="离线核对已完成的结果目录")
    parser.add_argument("--ledger", type=Path, help="导出的消费日志 JSON 或 JSONL")
    args = parser.parse_args(argv)
    if args.reconcile or args.ledger:
        if not args.reconcile or not args.ledger or args.run:
            parser.error("离线核对需要同时传 --reconcile 和 --ledger，不能与 --run 同用")
        try:
            return reconcile(args.reconcile, args.ledger)
        except (OSError, TypeError, KeyError, AttributeError, ValueError):
            parser.error("无法读取结果或消费日志，请检查文件格式与权限")
    if (args.channel is not None and args.channel < 1) or args.timeout < 1:
        parser.error("渠道 ID 和超时须为正整数")
    if not re.fullmatch(r"[a-zA-Z0-9._/:-]{1,128}", args.model):
        parser.error("模型名格式无效")
    if args.only is not None:
        valid = (set(CASES) - {"U-03"}) | {"CK-01", "CK-02", "CK-03", "P-01", "BURST"}
        if not set(args.only.split(",")) <= valid:
            parser.error("编号无效，可选 " + " ".join(sorted(valid)))
    if args.base_url:
        try:
            check_target(args.base_url)
        except ValueError:
            parser.error("请使用不含凭据、查询参数或 /messages 的 HTTPS 根地址，仅本机支持 HTTP")
    jobs = list(plan(args))
    budget = sum(job[1] for job in jobs)
    labels = list(dict.fromkeys(job[0] for job in jobs))
    print(f"{args.profile} · {args.model} · 最多 {budget} 次请求 · 并发上限 {args.parallel}")
    print("任务组 " + ", ".join(labels) + "。消息 ID 和计数随对应基准一起测。")
    if args.channel:
        print(f"申请渠道 #{args.channel}，实际路由需按请求 ID 核实。")
    windows = {"C-05": 18, "P-02": 17, "CK-05": 8.5}
    minutes = max((windows[job[0]] for job in jobs if job[2]), default=0)
    if minutes:
        print(f"含定时任务，最长观察窗口约 {minutes} 分钟，另加接口耗时。")
    if "P-03" in labels or "P-01:32000" in labels:
        print("含长上下文，可能产生较高费用。")
    if args.max_requests is not None and budget > args.max_requests:
        parser.error("计划超过 --max-requests 预算，未执行")
    if not args.run:
        print("仅预览，未联网。加 --run 后会真实计费。")
        return 0
    if not args.base_url:
        parser.error("执行需要 --base-url 或 CLAUDE_CHECK_BASE_URL")
    key = os.getenv("CLAUDE_CHECK_API_KEY", "").strip()
    if not key and sys.stdin.isatty():
        with warnings.catch_warnings():
            warnings.simplefilter("error", getpass.GetPassWarning)
            try:
                key = getpass.getpass("请输入测试 Key（不回显） ").strip()
            except (getpass.GetPassWarning, EOFError):
                parser.error("当前终端无法隐藏输入，请设置 CLAUDE_CHECK_API_KEY")
    if not re.fullmatch(r"[!-~]+", key):
        parser.error("需要有效的 CLAUDE_CHECK_API_KEY 或交互输入")
    if args.channel:
        if not re.fullmatch(r"sk-[a-zA-Z0-9_]+", key):
            parser.error("指定渠道请使用未附加渠道后缀的网关 sk- 令牌")
        key += f"-{args.channel}"
    parent = args.out or Path("output/claude-channel-check")
    stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
    folder = parent / f"{stamp}-{args.channel or 'endpoint'}-{nonce()[:6]}"
    config = {
        "started": timestamp(),
        "channel": args.channel,
        "model": args.model,
        "profile": args.profile,
        "parallel": args.parallel,
        "only": args.only,
        "budget": budget,
        "host": urlsplit(args.base_url).hostname,
    }
    folder.mkdir(parents=True, mode=0o700)
    print("记录目录", folder)
    with (folder / "measurements.jsonl").open("x", encoding="utf-8") as output:
        runner = Runner(args, key, output, budget)
        previous_handler = signal.getsignal(signal.SIGINT)
        signal.signal(signal.SIGINT, lambda signum, frame: runner.cancel.set())
        try:
            run_jobs(runner, jobs)
        except (Cancelled, KeyboardInterrupt):
            runner.cancel.set()
        finally:
            signal.signal(signal.SIGINT, previous_handler)
    return save_report(folder, config, runner.rows, runner.cancel.is_set())


if __name__ == "__main__":
    sys.exit(main())
