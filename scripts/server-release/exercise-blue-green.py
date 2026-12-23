#!/usr/bin/env python3
"""Exercise update and rollback through a private Nginx and disposable local Docker slots."""

import argparse
import http.client
import json
import os
import shlex
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, suppress
from pathlib import Path

HERE = Path(__file__).resolve().parent
FIXTURE = """import json, os, signal, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
slot = os.environ['SLOT']
stop = threading.Event()
pending = threading.Event()
switched = threading.Event()
class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers.get('Content-Length', '0')))
        if self.path == '/v1/messages':
            pending.set()
            # Stay headerless beyond cutover, even after the streams finish.
            # A premature SIGTERM closes the socket and yields a real 502.
            if not switched.wait(60) or stop.wait(3):
                return
            body = json.dumps({'slot': slot, 'complete': True}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        if self.path == '/fixture/ready':
            if not pending.wait(5):
                return self.send_error(408)
        elif self.path == '/fixture/switched':
            switched.set()
        else:
            return self.send_error(404)
        self.send_response(204)
        self.end_headers()

    def do_GET(self):
        if self.path == '/api/status':
            body = json.dumps({'success': True, 'slot': slot}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        elif self.path == '/stream':
            self.send_response(200)
            self.send_header('Content-Type', 'text/event-stream')
            self.end_headers()
            self.wfile.write(f'data: {slot}\\n\\n'.encode())
            self.wfile.flush()
            if switched.wait(60) and not stop.wait(.25):
                self.wfile.write(b'data: [DONE]\\n\\n')
                self.wfile.flush()
        else: self.send_error(404)
    def log_message(self, *args): pass
class Server(ThreadingHTTPServer):
    daemon_threads = False
server = Server(('0.0.0.0', 3000), Handler)
def drain(signum,frame):
    print('fixture received SIGTERM', flush=True)
    stop.set()
    switched.set()
    threading.Thread(target=server.shutdown).start()
signal.signal(signal.SIGTERM, drain)
with server: server.serve_forever(poll_interval=.05)
"""


def run(args, **kwargs):
    result = subprocess.run(args, check=False, text=True, capture_output=True, timeout=90, **kwargs)
    if result.returncode:
        raise RuntimeError(f"{args[0]} failed ({result.returncode}): {result.stdout}\n{result.stderr}")
    return result.stdout.strip()


def temporary_ports():
    with ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(3)]
        for sock in sockets:
            sock.bind(("127.0.0.1", 0))
        return [sock.getsockname()[1] for sock in sockets]


def request(port):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
    try:
        connection.request("GET", "/api/status")
        response = connection.getresponse()
        payload = json.loads(response.read())
        if response.status != 200 or payload.get("success") is not True:
            raise ValueError("unsuccessful fixture response")
        return payload["slot"]
    finally:
        connection.close()


def stream(port, source, opened):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=65)
    try:
        connection.request("GET", "/stream")
        response = connection.getresponse()
        if response.status != 200 or response.readline() != f"data: {source}\n".encode():
            raise ValueError("stream did not begin on the source slot")
        opened.set()
        if response.read() != b"\ndata: [DONE]\n\n":
            raise ValueError("in-flight stream incomplete")
    finally:
        connection.close()


def delayed_message(port, source):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=65)
    try:
        connection.request("POST", "/v1/messages", b"{}", {"Content-Type": "application/json"})
        response = connection.getresponse()
        if response.status != 200 or json.loads(response.read()) != {"slot": source, "complete": True}:
            raise ValueError(f"delayed POST did not complete on {source}: HTTP {response.status}")
    finally:
        connection.close()


def notify_source(port, event):
    # Control the original slot directly, independently of the new Nginx route.
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=7)
    try:
        connection.request("POST", "/fixture/" + event)
        if connection.getresponse().status != 204:
            raise ValueError(f"source did not confirm {event}")
    finally:
        connection.close()


def exercise_switch(invoke, gateway, source_port, source, target, command):
    stopped = threading.Event()
    seen = []
    errors = []

    def probe():
        switched = False
        while not stopped.is_set():
            try:
                seen.append(request(gateway))
                if seen[-1] == target and not switched:
                    switched = True
                    notify_source(source_port, "switched")
            except (OSError, http.client.HTTPException, ValueError, KeyError) as exc:
                errors.append(repr(exc))
            stopped.wait(0.03)

    with ThreadPoolExecutor(max_workers=5) as workers:
        opened = [threading.Event() for _ in range(3)]
        streams = [workers.submit(stream, gateway, source, ev) for ev in opened]
        message = workers.submit(delayed_message, gateway, source)
        monitor = workers.submit(probe)
        try:
            if not all(ev.wait(5) for ev in opened):
                raise RuntimeError("three SSE streams did not open before cutover")
            notify_source(source_port, "ready")
            result = invoke(*command)
            message.result(timeout=5)
            for future in streams:
                future.result(timeout=5)
            if "old slot drained:" not in result:
                raise AssertionError(f"old slot did not drain within the configured window: {result}")
            seen.append(request(gateway))
        finally:
            stopped.set()
            if not message.done() or any(not future.done() for future in streams):
                # A pre-cutover error must not leave the executor blocked on the fixture.
                with suppress(OSError, http.client.HTTPException, ValueError):
                    notify_source(source_port, "switched")
        monitor.result()
    if errors or {source, target} != set(seen):
        raise AssertionError(f"short request observations={set(seen)}, errors={errors[:5]}")
    print(
        f"{command[0]} {source} -> {target}: {len(seen)} successful short requests, "
        "0 failures, 3/3 SSE streams and 1/1 delayed POST completed before SIGTERM",
        flush=True,
    )


def exercise(fixture):
    docker = shutil.which("docker")
    if not docker:
        raise RuntimeError("local Docker executable unavailable")
    # Refuse remote contexts, even if the person running the exercise has one selected.
    endpoint = os.environ.get("DOCKER_HOST") or run(
        [docker, "context", "inspect", "--format", '{{(index .Endpoints "docker").Host}}']
    )
    if not endpoint.startswith("unix://"):
        raise RuntimeError("exercise requires a local Docker Unix socket")
    env = {
        k: v
        for k, v in os.environ.items()
        if not k.startswith(("NEWAPI_", "COMPOSE_", "DOCKER_CONTEXT", "DOCKER_HOST"))
    }
    env["DOCKER_HOST"] = endpoint

    def dc(*args):
        return run([docker, *args], env=env)

    image = dc("image", "inspect", "--format", "{{.Id}}", fixture)
    for cmd in ("nginx", "timeout", "flock", "curl", "sha256sum"):
        if not shutil.which(cmd):
            raise RuntimeError(f"missing local exercise prerequisite: {cmd}")
    dc("compose", "version")
    project = "newapi-bg-e2e-" + uuid.uuid4().hex[:12]
    network = project + "-net"
    refs = [f"{project}/fixture:sha-{tag}" for tag in ("aaaaaaa", "bbbbbbb")]
    services = {slot: f"{project}-{slot}" for slot in ("blue", "green")}
    blue, green, gateway = temporary_ports()
    with tempfile.TemporaryDirectory(prefix=project + "-") as directory, ExitStack() as cleanup:
        root = Path(directory).resolve()
        # Never inherit DOCKER_CONTEXT/overrides or share a production nginx PID.
        # The fixture itself has no need for root capabilities.
        fixture_path = root / "server.py"
        fixture_path.write_text(FIXTURE)
        fixture_path.chmod(0o644)
        dc("network", "create", network)
        cleanup.callback(dc, "network", "rm", network)
        # Two immutable image IDs from one local fixture. No registry build/pull.
        seed = dc("create", "--pull=never", "--network", "none", image, "true")
        cleanup.callback(dc, "rm", seed)
        for ref in refs:
            dc("commit", "--change", "LABEL fixture=" + ref, seed, ref)
            cleanup.callback(dc, "image", "rm", ref)
        compose = root / "docker-compose.yml"
        compose.write_text(
            "name: "
            + project
            + "\nservices:\n"
            + "".join(
                f"""
  {service}:
    image: {refs[0]}
    pull_policy: never
    container_name: {service}
    entrypoint: ["python3", "-u", "/fixture.py"]
    environment:
      SLOT: {slot}
    ports: ["127.0.0.1:{port}:3000"]
    volumes: ['{fixture_path}:/fixture.py:ro']
    restart: unless-stopped
    stop_grace_period: 15s
    read_only: true
    cap_drop: [ALL]
    security_opt: [no-new-privileges]
    user: '65534:65534'
    pids_limit: 128
    mem_limit: 128m
"""
                for (slot, service), port in zip(services.items(), (blue, green))
            )
            + f"networks:\n  default:\n    external: true\n    name: {network}\n"
        )

        # Only remove containers with this unique Compose project label.
        def remove_slots():
            ids = dc("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project).split()
            if ids:
                dc("rm", "-f", *ids)

        cleanup.callback(remove_slots)
        snippet = root / "upstream.conf"
        snippet.write_text(f"server 127.0.0.1:{blue} max_fails=0;\n")
        template = (HERE / "blue-green/newapi-blue-green.nginx.conf").read_text()
        template = template.replace("/etc/nginx/snippets/newapi-upstream-server.conf", str(snippet)).replace(
            "listen 127.0.0.1:3000;", f"listen 127.0.0.1:{gateway};"
        )
        private_paths = "\n".join(
            f'{kind}_temp_path "{root}/{kind}";'
            for kind in ("client_body", "proxy", "fastcgi", "uwsgi", "scgi")
        )
        config = root / "nginx.conf"
        config.write_text(
            f'pid "{root}/nginx.pid";\nerror_log "{root}/nginx.log";\nworker_processes 1;\n'
            f"worker_shutdown_timeout 90s;\nevents {{}}\nhttp {{ access_log off;\n{private_paths}\n{template}\n}}\n"
        )
        bins = root / "bin"
        bins.mkdir()
        nginx_args = [shutil.which("nginx"), "-p", str(root), "-c", str(config), "-e", "stderr"]
        nginx_wrapper = bins / "fixture-nginx"
        nginx_wrapper.write_text("#!/bin/sh\nexec " + shlex.join(nginx_args) + ' "$@"\n')
        nginx_wrapper.chmod(0o755)
        # Stubs are restricted to the synthetic database and the two already-local
        # image pulls. All app lifecycle commands and production sealing are real.
        db = project + "-synthetic-db"
        wrapper = bins / "docker"
        wrapper.write_text(f"""#!{sys.executable}
import os,sys
a=sys.argv[1:]; db={db!r}; refs={refs!r}
if a and a[0]=='pull':
    if a[1:] not in ([ref] for ref in refs): sys.exit(91)
    a=['image','inspect','-f','{{{{.Id}}}}',a[1]]
elif a == ['inspect', db]: sys.exit(0)
elif a and a[0]=='exec' and db in a:
    if 'mysqldump' in a[-1]: print('fixture-only dump')
    else: print('0')
    sys.exit(0)
os.execv({docker!r},[{docker!r},*a])
""")
        wrapper.chmod(0o755)
        env.update(
            PATH=str(bins) + os.pathsep + env["PATH"],
            NEWAPI_APP_DIR=str(root),
            NEWAPI_LOCK_FILE=str(root / "release.lock"),
            NEWAPI_RELEASE_CONFIG=str(root / "release.conf"),
            NEWAPI_BLUE_SERVICE=services["blue"],
            NEWAPI_GREEN_SERVICE=services["green"],
            NEWAPI_BLUE_CONTAINER=services["blue"],
            NEWAPI_GREEN_CONTAINER=services["green"],
            NEWAPI_NGINX_BIN=str(nginx_wrapper),
            NEWAPI_MYSQL_CONTAINER=db,
            NEWAPI_DOCKER_NETWORK=network,
            NEWAPI_HEALTH_URL=f"http://127.0.0.1:{gateway}/api/status",
            NEWAPI_MIN_FREE_KB="1",
            NEWAPI_HEALTH_TIMEOUT="15",
            ENGINE=str(HERE.parent / "newapi-release"),
        )
        (root / "release.conf").write_text(
            f"NEWAPI_IMAGE_REPOSITORY={project}/fixture\nNEWAPI_GITHUB_REPOSITORY=fixture/test\n"
            f"NEWAPI_DEPLOY_MODE=blue-green\nNEWAPI_BLUE_PORT={blue}\nNEWAPI_GREEN_PORT={green}\n"
            f"NEWAPI_NGINX_UPSTREAM_SNIPPET={snippet}\nNEWAPI_INFLIGHT_TIMEOUT=15\nNEWAPI_DRAIN_TIMEOUT=12\n"
        )
        driver = """source "$ENGINE"
# No application/SQL server in this transport fixture. Real schema and financial guards have separate tests.
preflight_target() { :; }
image_version() { docker image inspect -f '{{.Id}}' "$1"; }
# Permit non-root only within this private fixture and its synthetic DB.
id() { if [[ "$*" = -u ]]; then echo 0; else command id "$@"; fi; }
main "$@"
"""

        def invoke(*args):
            return run(["bash", "-c", driver, "blue-green-fixture", *args], env=env)

        dc("compose", "-f", str(compose), "up", "-d", "--no-deps", services["blue"])
        with (root / "nginx-stderr").open("w") as log:
            run([*nginx_args, "-t"])
            master = subprocess.Popen([*nginx_args, "-g", "daemon off;"], stdout=log, stderr=log)

            def stop_nginx():
                if master.poll() is None:
                    master.send_signal(signal.SIGQUIT)
                    try:
                        master.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        master.kill()
                        master.wait()

            cleanup.callback(stop_nginx)
            for _ in range(100):
                try:
                    if request(gateway) == "blue":
                        break
                except (OSError, ValueError):
                    pass
                time.sleep(0.1)
            else:
                raise RuntimeError("isolated gateway did not become ready")
            invoke("init")
            exercise_switch(invoke, gateway, blue, "blue", "green", ["update", refs[1]])
            exercise_switch(invoke, gateway, green, "green", "blue", ["rollback"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--execute",
        action="store_true",
        help="create and clean up an isolated network, fixture slots and private Nginx",
    )
    parser.add_argument(
        "--fixture-image", default="python:3.12-alpine", help="already-local image with python3, never pulled"
    )
    args = parser.parse_args()
    if not args.execute:
        parser.print_help()
        return

    # A normal termination must unwind the same cleanup stack as test failures.
    def terminate(signum, frame):
        raise KeyboardInterrupt(f"terminated by signal {signum}")

    signal.signal(signal.SIGTERM, terminate)
    signal.signal(signal.SIGHUP, terminate)
    try:
        exercise(args.fixture_image)
    except (RuntimeError, OSError, subprocess.TimeoutExpired) as exc:
        sys.exit(str(exc))


if __name__ == "__main__":
    main()
