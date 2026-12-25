"""Exercise protected migration CLI without a daemon or production data."""
import fcntl
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest

RELEASE = Path(__file__).resolve().parents[1] / "newapi-release"
CONTAINER = "a" * 64
IMAGE_ID = "sha256:" + "b" * 64
IMAGE = "ghcr.io/nanashiwang/new-api@sha256:" + "c" * 64
SCHEMA = "d" * 64

DOCKER = r'''
import json,os,sys,time
from pathlib import Path
root=Path(os.environ["NEWAPI_APP_DIR"])
path=root/"runtime.json"
data=json.loads(path.read_text())
def save_runtime():
    # Interruption tests poll concurrently, like Docker inspect. Publish a
    # complete state instead of exposing write_text's truncate/write window.
    temporary=path.with_suffix(".json.tmp")
    temporary.write_text(json.dumps(data))
    os.replace(temporary,path)
args=sys.argv[1:]
case=os.environ.get("CASE","")
with (root/"events").open("a") as out: out.write("docker:"+" ".join(args)+"\n")
if args[0]=="info": sys.exit(0)
if args[0]=="image":
    if case=="missing-image": sys.exit(1)
    print("sha256:"+"b"*64)
elif args[0]=="inspect":
    target=args[-1]
    if target=="test-mysql":
        print("mysql-id mysql-image running mysql-start" if case!="mysql-stopped" else "mysql-id mysql-image exited mysql-start")
        sys.exit(0)
    if data["status"]=="missing": sys.exit(1)
    if "-f" not in args: sys.exit(0)
    fields={".Id":data["id"],".Image":data["image"],".State.Status":data["status"],
            ".State.ExitCode":str(data.get("exit",0)),".State.OOMKilled":"false",
            ".HostConfig.RestartPolicy.Name":data.get("policy","always"),
            ".HostConfig.RestartPolicy.MaximumRetryCount":"0"}
    print(" ".join(fields[v.strip("{}")] for v in args[2].split()))
elif args[0]=="exec":
    command=args[-1]
    if "metadata_locks" in command: print(1 if case=="snapshot" else 0)
    elif "/proc/net/tcp" in command:
        assert args[1]==data["id"]
        if case=="unknown-connections": sys.exit(1)
        print(1 if case=="active-request" else 0)
    elif "MYSQL_DATABASE" in command: print("new-api")
    elif "SCHEMATA" in command:
        print({"empty-db":"1\n0\n0\n1\t1","multiple-db":"2\n76\n0\n1\t1",
               "non-innodb":"1\n76\n1\n1\t1","bad-readonly":"1\n76\n0\n0\t1"}.get(case,"1\n76\n0\n1\t1"))
    elif "information_schema.COLUMNS" in command: print("schema-data")
    else: raise AssertionError("unexpected mysql command")
elif args[0]=="compose":
    if "config" in args:
        print(json.dumps({"services":{"new-api":{"container_name":"test-app","image":os.environ["TEST_IMAGE"] if case!="compose-drift" else "latest", "environment":{"PASSWORD":"never-output-this-secret"}}}}))
    elif "up" in args:
        assert all(flag in args for flag in ("--no-start","--no-deps","--no-build","--no-recreate"))
        assert args[args.index("--pull")+1]=="never"
        if case=="create-error": sys.exit(1)
        data["status"]="running" if case=="unexpected-start" else "created"
        save_runtime()
        if case=="interrupt": time.sleep(20)
    else: raise AssertionError("unexpected compose action")
elif args[0]=="update":
    assert args==["update","--restart=no",data["id"]]
    if case=="policy-update-error": sys.exit(1)
    if case!="policy-not-disabled": data["policy"]="no"
    save_runtime()
    if case=="interrupt-policy": time.sleep(20)
elif args[0]=="stop":
    assert args[-1]==data["id"]
    if case=="stop-error": sys.exit(1)
    data.update(status="exited",exit=137 if case=="forced-stop" else 0)
    save_runtime()
    if case=="interrupt": time.sleep(20)
else: raise AssertionError("unexpected Docker mutation: "+str(args))
'''


class MigrationTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="newapi-migration-test-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.runtime = {"id": CONTAINER, "image": IMAGE_ID, "status": "running", "policy": "always"}
        self.save()
        (self.root / "docker-compose.yml").write_text("# synthetic compose\n")
        self.script("docker", DOCKER)
        self.script("id", 'print("0")')
        self.script("curl", 'raise AssertionError("migration must not send HTTP requests")')
        self.script("timeout", 'import os,sys\na=sys.argv[3:];os.execvp(a[0],a)')
        self.script("flock", 'import fcntl,sys\nfcntl.flock(int(sys.argv[-1]),fcntl.LOCK_EX|fcntl.LOCK_NB)')
        self.script("sha256sum", 'import os,sys\nsys.stdin.read();print(("e" if os.environ.get("CASE")=="schema-drift" else "d")*64+"  -")')
        self.config = self.root / "release.conf"
        self.config.write_text(
            "NEWAPI_IMAGE_REPOSITORY=ghcr.io/nanashiwang/new-api\n"
            "NEWAPI_GITHUB_REPOSITORY=nanashiwang/new-api\n"
            "NEWAPI_DEPLOY_MODE=single\n"
        )
        self.env = {**os.environ, "PATH": str(self.bin) + os.pathsep + os.environ["PATH"],
                    "NEWAPI_APP_DIR": str(self.root), "NEWAPI_CONTAINER_NAME": "test-app",
                    "NEWAPI_MYSQL_CONTAINER": "test-mysql", "TEST_IMAGE": IMAGE,
                    "NEWAPI_RELEASE_CONFIG": str(self.config),
                    "NEWAPI_LOCK_FILE": str(self.root / "release.lock"), "NEWAPI_RESTART_STOP_TIMEOUT": "2"}

    def script(self, name, body):
        path = self.bin / name
        path.write_text(f"#!{sys.executable}\n{body}\n")
        path.chmod(0o755)

    def save(self):
        (self.root / "runtime.json").write_text(json.dumps(self.runtime))

    def create_args(self):
        self.runtime["status"] = "missing"
        self.save()
        return ["migration-create", IMAGE, SCHEMA]

    def stop_args(self):
        return ["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"]

    def invoke(self, args, **env):
        result = subprocess.run(["bash", str(RELEASE), *args], env={**self.env, **env},
                                text=True, capture_output=True, timeout=12)
        self.assertNotIn("never-output-this-secret", result.stdout + result.stderr)
        self.assertFalse((self.root / ".release-manager/state.env").exists())
        return result

    def history(self):
        path = self.root / ".release-manager/history.tsv"
        return path.read_text() if path.exists() else ""

    def events(self):
        path = self.root / "events"
        return path.read_text() if path.exists() else ""

    def test_stop_only_expected_application_after_drain(self):
        result = self.invoke(self.stop_args())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads((self.root / "runtime.json").read_text())["status"], "exited")
        self.assertEqual(json.loads((self.root / "runtime.json").read_text())["policy"], "no")
        receipts = list((self.root / ".release-manager").glob("migration-stop.*"))
        self.assertEqual(len(receipts), 1)
        self.assertEqual(json.loads(receipts[0].read_text())["original_restart_policy"], {"Name": "always", "MaximumRetryCount": 0})
        self.assertEqual(receipts[0].stat().st_mode & 0o777, 0o600)
        self.assertIn("\tstarted\t", self.history())
        self.assertIn("\tsuccess\t", self.history())
        self.assertNotIn("docker:start", self.events())

    def test_stop_requires_explicit_frozen_ingress_and_exact_identity(self):
        for args in (self.stop_args()[:-1], ["migration-stop", "f" * 64, IMAGE_ID, "--ingress-frozen"],
                     ["migration-stop", CONTAINER, "sha256:" + "f" * 64, "--ingress-frozen"]):
            with self.subTest(args=args):
                self.assertNotEqual(self.invoke(args).returncode, 0)
                self.assertNotIn("docker:stop", self.events())

    def test_stop_refuses_connections_unknown_state_and_backup_guard(self):
        for case in ("active-request", "unknown-connections", "snapshot"):
            with self.subTest(case=case):
                self.assertNotEqual(self.invoke(self.stop_args(), CASE=case).returncode, 0)
                self.assertNotIn("docker:stop", self.events())

    def test_stop_failure_does_not_restart_or_report_success(self):
        for case in ("stop-error", "forced-stop"):
            with self.subTest(case=case):
                self.save()
                self.assertNotEqual(self.invoke(self.stop_args(), CASE=case).returncode, 0)
                self.assertNotIn("migration-stop\t" + CONTAINER + "\t" + IMAGE_ID + "\tsuccess\t", self.history())
                self.assertIn("\tfailed\t", self.history())
                self.assertNotIn("docker:start", self.events())

    def test_dry_runs_never_mutate(self):
        for args in (self.stop_args(),):
            self.assertEqual(self.invoke([*args, "--dry-run"]).returncode, 0)
        self.assertEqual(self.invoke([*self.create_args(), "--dry-run"]).returncode, 0)
        self.assertEqual(self.history(), "")
        self.assertNotIn("docker:stop", self.events())
        self.assertNotIn("docker:update", self.events())
        self.assertNotIn(" up ", self.events())

    def test_create_is_local_and_remains_created(self):
        result = self.invoke(self.create_args())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads((self.root / "runtime.json").read_text())["status"], "created")
        self.assertIn("\tsuccess\t", self.history())
        self.assertNotIn("docker:start", self.events())
        self.assertNotIn("docker:pull", self.events())

    def test_create_refuses_unsafe_image_schema_database_and_config(self):
        for case in ("missing-image", "compose-drift", "mysql-stopped", "snapshot", "empty-db", "multiple-db", "non-innodb", "bad-readonly", "schema-drift"):
            with self.subTest(case=case):
                self.assertNotEqual(self.invoke(self.create_args(), CASE=case).returncode, 0)
                self.assertNotIn(" up ", self.events())

    def test_create_rejects_existing_application_or_release_state(self):
        self.assertNotEqual(self.invoke(["migration-create", IMAGE, SCHEMA]).returncode, 0)
        args = self.create_args()
        state = self.root / ".release-manager/state.env"
        state.parent.mkdir()
        state.write_text("preserve=1\n")
        result = subprocess.run(["bash", str(RELEASE), *args], env=self.env, text=True, capture_output=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(state.read_text(), "preserve=1\n")
        self.assertNotIn(" up ", self.events())

    def test_create_failures_do_not_start_or_initialize(self):
        for case in ("create-error", "unexpected-start"):
            with self.subTest(case=case):
                self.assertNotEqual(self.invoke(self.create_args(), CASE=case).returncode, 0)
                self.assertIn("\tfailed\t", self.history())
                self.assertNotIn("\tsuccess\t", self.history())
                self.assertNotIn("docker:start", self.events())

    def test_mutable_or_foreign_image_rejected(self):
        for image in ("latest", IMAGE.replace("new-api", "other"), IMAGE + "extra"):
            args = self.create_args()
            args[1] = image
            self.assertNotEqual(self.invoke(args).returncode, 0)
            self.assertNotIn(" up ", self.events())

    def test_both_commands_share_deployment_lock(self):
        with (self.root / "release.lock").open("w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            for args in (self.stop_args(), self.create_args()):
                result = self.invoke(args)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("do not delete the lock file", result.stderr)
        self.assertNotIn(" up ", self.events())
        self.assertNotIn("docker:stop", self.events())

    def test_interrupt_preserves_started_evidence_and_never_auto_restarts(self):
        for command in ("stop", "create"):
            with self.subTest(command=command):
                self.runtime["status"] = "running"
                self.save()
                args = self.stop_args() if command == "stop" else self.create_args()
                process = subprocess.Popen(["bash", str(RELEASE), *args], env={**self.env, "CASE": "interrupt"},
                                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, start_new_session=True)
                try:
                    deadline = time.monotonic() + 8
                    while time.monotonic() < deadline:
                        status = json.loads((self.root / "runtime.json").read_text())["status"]
                        if status in ("exited", "created"):
                            break
                        time.sleep(0.05)
                    else:
                        self.fail("interruption fixture never reached mutation")
                    os.killpg(process.pid, signal.SIGTERM)
                    process.communicate(timeout=5)
                    self.assertNotEqual(process.returncode, 0)
                    self.assertIn("\tstarted\t", self.history())
                    self.assertNotIn("migration-stop\t" + CONTAINER + "\t" + IMAGE_ID + "\tsuccess\t", self.history())
                    self.assertNotIn("docker:start", self.events())
                finally:
                    if process.poll() is None:
                        os.killpg(process.pid, signal.SIGKILL)
                    process.communicate()

    def test_policy_update_failure_or_unverified_policy_prevents_stop(self):
        for case in ("policy-update-error", "policy-not-disabled"):
            with self.subTest(case=case):
                self.save()
                self.assertNotEqual(self.invoke(self.stop_args(), CASE=case).returncode, 0)
                self.assertNotIn("docker:stop", self.events())
                self.assertIn("migration-policy\t" + CONTAINER + "\t" + IMAGE_ID + "\tfailed\t", self.history())
                self.assertNotIn("docker:start", self.events())

    def test_interrupt_after_policy_update_keeps_writer_restart_disabled(self):
        process = subprocess.Popen(["bash", str(RELEASE), *self.stop_args()], env={**self.env, "CASE": "interrupt-policy"},
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, start_new_session=True)
        try:
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline:
                if json.loads((self.root / "runtime.json").read_text())["policy"] == "no":
                    break
                time.sleep(0.05)
            else:
                self.fail("policy fixture never reached update")
            os.killpg(process.pid, signal.SIGTERM)
            process.communicate(timeout=5)
            self.assertNotEqual(process.returncode, 0)
            self.assertEqual(json.loads((self.root / "runtime.json").read_text())["policy"], "no")
            self.assertNotIn("docker:stop", self.events())
            self.assertNotIn("docker:start", self.events())
            self.assertTrue(list((self.root / ".release-manager").glob("migration-stop.*")))
        finally:
            if process.poll() is None:
                os.killpg(process.pid, signal.SIGKILL)
            process.communicate()


BG_DOCKER = r'''
import json,os,sys
from pathlib import Path
root=Path(os.environ["NEWAPI_APP_DIR"])
path=root/"bg_runtime.json"
data=json.loads(path.read_text())
def save():
    tmp=path.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(data))
    os.replace(tmp,path)
args=sys.argv[1:]
case=os.environ.get("CASE","")
with (root/"events").open("a") as out: out.write("docker:"+" ".join(args)+"\n")
if args[0]=="info": sys.exit(0)
if args[0] in ("stop","restart") and "--help" in args:
    print(" --timeout int")
    sys.exit(0)
if args[0]=="image":
    if case=="missing-image": sys.exit(1)
    print(os.environ["TEST_IMAGE_ID"])
elif args[0]=="ps":
    for name, info in data["slots"].items():
        if info["status"] != "missing":
            print(name)
elif args[0]=="logs":
    if case=="http-timeout":
        print("[SYS] 2026/12/25 - 07:00:00 | HTTP shutdown exceeded grace period: context deadline exceeded")
    else:
        print("shutdown complete")
elif args[0]=="inspect":
    target=args[-1]
    if target=="test-mysql":
        print("mysql-id mysql-image running mysql-start")
        sys.exit(0)
    slot=None
    for name, info in data["slots"].items():
        if target in (name, info["id"]):
            slot=info
            break
    if slot is None or slot["status"]=="missing":
        sys.exit(1)
    if "-f" not in args:
        sys.exit(0)
    fields={".Id":slot["id"],".Image":slot["image"],".State.Status":slot["status"],
            ".State.ExitCode":str(slot.get("exit",0)),".State.OOMKilled":"false",
            ".HostConfig.RestartPolicy.Name":slot.get("policy","always"),
            ".HostConfig.RestartPolicy.MaximumRetryCount":"0"}
    print(" ".join(fields[v.strip("{}")] for v in args[2].split()))
elif args[0]=="exec":
    command=args[-1]
    if "metadata_locks" in command: print(0)
    elif "/proc/net/tcp" in command:
        print(1 if case=="active-request" else 0)
    elif "MYSQL_DATABASE" in command: print("new-api")
    elif "SCHEMATA" in command: print("1\n138\n0\n1\t1")
    elif "information_schema.COLUMNS" in command: print("schema-data")
    else: raise AssertionError("unexpected mysql command")
elif args[0]=="compose":
    if "config" in args:
        standby_img = "latest" if case=="standby-compose-drift" else os.environ["TEST_IMAGE"]
        print(json.dumps({"services":{
            "new-api-blue":{"container_name":"new-api-blue","image":os.environ["TEST_IMAGE"]},
            "new-api-green":{"container_name":"new-api-green","image":standby_img},
        }}))
    elif "ps" in args:
        service=args[-1]
        if case=="compose-id-mismatch" and service=="new-api-green":
            print("9"*64)
        else:
            slot=data["slots"].get(service)
            if slot and slot["status"]!="missing":
                print(slot["id"])
    elif "up" in args:
        assert all(flag in args for flag in ("--no-start","--no-deps","--no-build","--no-recreate"))
        assert args[args.index("--pull")+1]=="never"
        service=args[-1]
        data["slots"][service]["status"]="created"
        if case=="unexpected-standby-created":
            other="new-api-green" if service=="new-api-blue" else "new-api-blue"
            data["slots"][other]["status"]="created"
        save()
    else: raise AssertionError("unexpected compose action: "+str(args))
elif args[0]=="update":
    assert args[:2]==["update","--restart=no"]
    target=args[2]
    for name, info in data["slots"].items():
        if target in (name, info["id"]):
            if case=="standby-policy-error" and name=="new-api-blue":
                sys.exit(1)
            info["policy"]="no"
            save()
            sys.exit(0)
    sys.exit(1)
elif args[0]=="stop":
    target=args[-1]
    for name, info in data["slots"].items():
        if target in (name, info["id"]):
            info.update(status="exited", exit=0)
            if case=="standby-woke":
                data["slots"]["new-api-blue"]["status"]="running"
            save()
            sys.exit(0)
    sys.exit(1)
else: raise AssertionError("unexpected Docker mutation: "+str(args))
'''


class BlueGreenMigrationTests(unittest.TestCase):
    STANDBY_ID = "1" * 64

    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="newapi-bg-migration-test-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.snippet = self.root / "upstream.conf"
        self.snippet.write_text("server 127.0.0.1:3002 max_fails=0;\n")
        self.snippet.chmod(0o644)
        (self.root / "docker-compose.yml").write_text("# synthetic compose\n")
        self.runtime = {"slots": {
            "new-api-green": {"id": CONTAINER, "image": IMAGE_ID, "status": "running", "policy": "always"},
            "new-api-blue": {"id": self.STANDBY_ID, "image": IMAGE_ID, "status": "exited", "policy": "unless-stopped"},
        }}
        self.save()
        self.script("docker", BG_DOCKER)
        self.script("id", 'print("0")')
        self.script("curl", 'raise AssertionError("migration must not send HTTP requests")')
        self.script("timeout", 'import os,sys\na=sys.argv[3:];os.execvp(a[0],a)')
        self.script("flock", 'import fcntl,sys\nfcntl.flock(int(sys.argv[-1]),fcntl.LOCK_EX|fcntl.LOCK_NB)')
        self.script("sha256sum", 'import os,sys\nsys.stdin.read();print("d"*64+"  -")')
        self.config = self.root / "release.conf"
        self.config.write_text(
            "NEWAPI_IMAGE_REPOSITORY=ghcr.io/nanashiwang/new-api\n"
            "NEWAPI_GITHUB_REPOSITORY=nanashiwang/new-api\n"
            "NEWAPI_DEPLOY_MODE=blue-green\n"
            f"NEWAPI_NGINX_UPSTREAM_SNIPPET={self.snippet}\n"
            "NEWAPI_DRAIN_TIMEOUT=2\n"
        )
        self.env = {**os.environ, "PATH": str(self.bin) + os.pathsep + os.environ["PATH"],
                    "NEWAPI_APP_DIR": str(self.root), "NEWAPI_DEPLOY_MODE": "blue-green",
                    "NEWAPI_RELEASE_CONFIG": str(self.config),
                    "NEWAPI_NGINX_UPSTREAM_SNIPPET": str(self.snippet),
                    "NEWAPI_MYSQL_CONTAINER": "test-mysql", "TEST_IMAGE": IMAGE, "TEST_IMAGE_ID": IMAGE_ID,
                    "NEWAPI_LOCK_FILE": str(self.root / "release.lock"), "NEWAPI_DRAIN_TIMEOUT": "2"}

    def script(self, name, body):
        path = self.bin / name
        path.write_text(f"#!{sys.executable}\n{body}\n")
        path.chmod(0o755)

    def save(self):
        (self.root / "bg_runtime.json").write_text(json.dumps(self.runtime))

    def invoke(self, args, **env):
        return subprocess.run(["bash", str(RELEASE), *args], env={**self.env, **env},
                              text=True, capture_output=True, timeout=12)

    def events(self):
        p = self.root / "events"
        return p.read_text() if p.exists() else ""

    def test_bg_stop_disables_standby_and_active_restart_policies(self):
        r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"])
        self.assertEqual(r.returncode, 0, r.stderr)
        state = json.loads((self.root / "bg_runtime.json").read_text())["slots"]
        self.assertEqual(state["new-api-green"]["status"], "exited")
        self.assertEqual(state["new-api-green"]["policy"], "no")
        self.assertEqual(state["new-api-blue"]["status"], "exited")
        self.assertEqual(state["new-api-blue"]["policy"], "no")
        receipts = list((self.root / ".release-manager").glob("migration-stop.*"))
        self.assertEqual(len(receipts), 1)
        rec = json.loads(receipts[0].read_text())
        self.assertEqual(rec["deploy_mode"], "blue-green")
        self.assertEqual(rec["active_slot"], "green")
        self.assertEqual(rec["standby_slot"], "blue")
        self.assertEqual(rec["standby_original_restart_policy"], {"Name": "unless-stopped", "MaximumRetryCount": 0})
        self.assertEqual(rec["original_restart_policy"], {"Name": "always", "MaximumRetryCount": 0})

    def test_bg_stop_allows_missing_standby_and_dry_run_never_mutates(self):
        self.runtime["slots"]["new-api-blue"]["status"] = "missing"
        self.save()
        r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen", "--dry-run"])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertNotIn("docker:update", self.events())
        self.assertFalse(any(line.startswith("docker:stop ") and "--help" not in line for line in self.events().splitlines()))
        r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"])
        self.assertEqual(r.returncode, 0, r.stderr)
        rec = json.loads(next((self.root / ".release-manager").glob("migration-stop.*")).read_text())
        self.assertEqual(rec["standby_state"], "missing")
        self.assertNotIn("standby_container_id", rec)

    def test_bg_stop_refuses_dual_active_drifted_state_and_shutdown_timeout(self):
        for bad_state in ("running", "restarting"):
            with self.subTest(standby=bad_state):
                self.runtime["slots"]["new-api-blue"]["status"] = bad_state
                self.save()
                r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"])
                self.assertNotEqual(r.returncode, 0)
                self.assertIn("not idle", r.stderr)
                self.assertNotIn("docker:stop", self.events())
        self.runtime["slots"]["new-api-blue"]["status"] = "exited"
        self.save()
        state_dir = self.root / ".release-manager"
        state_dir.mkdir(exist_ok=True)
        (state_dir / "state.env").write_text("DEPLOY_MODE=blue-green\nACTIVE_SLOT=blue\nSTANDBY_SLOT=green\n")
        r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"])
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("differs from active blue-green slot", r.stderr)
        (state_dir / "state.env").unlink()
        for case in ("compose-id-mismatch", "standby-policy-error", "http-timeout", "standby-woke"):
            with self.subTest(case=case):
                self.runtime["slots"]["new-api-green"].update(status="running", policy="always")
                self.runtime["slots"]["new-api-blue"].update(status="exited", policy="unless-stopped")
                self.save()
                r = self.invoke(["migration-stop", CONTAINER, IMAGE_ID, "--ingress-frozen"], CASE=case)
                self.assertNotEqual(r.returncode, 0)
                self.assertNotIn("docker:start", self.events())

    def test_bg_create_creates_only_active_slot_and_rejects_drift_or_existing_standby(self):
        self.snippet.write_text("server 127.0.0.1:3001 max_fails=0;\n")
        self.runtime["slots"]["new-api-blue"]["status"] = "missing"
        self.runtime["slots"]["new-api-green"]["status"] = "missing"
        self.save()
        r = self.invoke(["migration-create", IMAGE, SCHEMA, "--dry-run"])
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertNotIn(" up ", self.events())
        for case in ("standby-compose-drift", "unexpected-standby-created"):
            with self.subTest(case=case):
                self.runtime["slots"]["new-api-blue"]["status"] = "missing"
                self.runtime["slots"]["new-api-green"]["status"] = "missing"
                self.save()
                r = self.invoke(["migration-create", IMAGE, SCHEMA], CASE=case)
                self.assertNotEqual(r.returncode, 0)
        self.runtime["slots"]["new-api-blue"]["status"] = "missing"
        self.runtime["slots"]["new-api-green"]["status"] = "exited"
        self.save()
        r = self.invoke(["migration-create", IMAGE, SCHEMA])
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("standby", r.stderr)
        self.runtime["slots"]["new-api-green"]["status"] = "missing"
        self.save()
        r = self.invoke(["migration-create", IMAGE, SCHEMA])
        self.assertEqual(r.returncode, 0, r.stderr)
        slots = json.loads((self.root / "bg_runtime.json").read_text())["slots"]
        self.assertEqual(slots["new-api-blue"]["status"], "created")
        self.assertEqual(slots["new-api-green"]["status"], "missing")
        self.assertFalse((self.root / ".release-manager/state.env").exists())


if __name__ == "__main__":
    unittest.main()
