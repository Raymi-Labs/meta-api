"""Run the installed blue-green state machine against disposable command doubles."""

import os
import re
import shlex
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
ENGINE = HERE.parent / "newapi-release"
EXAMPLE = HERE / "blue-green"
REPO = "ghcr.io/example/test"
OLD, NEW, THIRD = [REPO + ":sha-" + c * 7 for c in "abc"]
CONFIG = f"NEWAPI_IMAGE_REPOSITORY={REPO}\nNEWAPI_GITHUB_REPOSITORY=example/test\n"
# MySQL migrations have their own real-engine and failure tests. Exercise the
# actual config parser, locking, backup, image rewrite, health probes, cutover,
# stopped-container handling, signal traps and offline manifest here.
HARNESS = r"""
source "$ENGINE"
event() { echo "$*" >> "$APP_DIR/events"; }
id() { echo 0; }
flock() { :; } # lock inode validation still runs; fcntl contention is in test_lock.py
sleep() { command sleep 0.02; }
timeout() { shift 2; "$@"; }
image_id() { echo "img-${1##*:}"; }
image_version() { echo "v-${1##*:}"; }
preflight_target() { event preflight; [[ "$FAIL" != preflight ]]; }
nginx() {
  local port; port="$(read_nginx_upstream_port)" || return 1
  event "nginx:$*:$port"
  if [ "$1" = -T ]; then
    [[ "$FAIL" != nginx-dump ]] || return 1
    printf '# worker_shutdown_timeout 1s;\npid /test.pid; worker_shutdown_timeout %s;\n' "${WORKER_TIMEOUT:-40m}"
  fi
  case "$FAIL:$1:$port" in initial-test:-t:3001|test:-t:3002|reload:-s:3002|restore:-s:3001) return 99 ;; esac
  if [ "$1" = -s ]; then
    if [[ "$FAIL" != stale-peer || "$port" != 3002 ]]; then echo "$port" > "$APP_DIR/gateway"; fi
    if [[ "$FAIL" == before-* && "$port" = 3002 ]]; then kill -"${FAIL#before-}" "$$"; fi
  fi
  return 0
}
curl() {
  local url="${!#}" port gateway=0 response=true code=200
  case "$url" in
    *:3000/*) port="$(cat "$APP_DIR/gateway")"; gateway=1 ;;
    *:3001/*) port=3001 ;; *:3002/*) port=3002 ;; *) return 9 ;;
  esac
  local name=new-api-blue; [[ "$port" != 3002 ]] || name=new-api-green
  [ -f "$APP_DIR/slots/$name" ] && grep -q ' running ' "$APP_DIR/slots/$name" || return 22
  case "$FAIL:$gateway:$port" in health:0:3002|gateway:1:3002|restore:1:3002) response=false ;; http201:0:3002) code=201 ;; esac
  if [[ "$FAIL:$gateway:$port" = late-gateway:1:3002 ]] && grep -q '^stop:new-api-blue' "$APP_DIR/events"; then response=false; fi
  if [[ " $* " == *' -sSi '* ]]; then
    printf 'HTTP/1.1 %s ok\r\n' "$code"
    if [ "$gateway" = 1 ]; then printf 'X-Newapi-Upstream: 127.0.0.1:%s\r\n' "$port"; fi
    printf '\r\n'
  fi
  printf '{"success" : %s}\n' "$response"
}
docker() {
  local op="$1" name="" id ref state policy exitcode fmt template file service n
  shift
  if [[ "$*" = --help && ( "$op" = stop || "$op" = restart ) ]]; then
    if [[ "$FAIL" = older-cli ]]; then echo ' -t, --time int'; else echo ' -t, --timeout int'; fi
    return 0
  fi
  case "$op" in
    info) echo fixture ;;
    ps) (cd "$APP_DIR/slots" && ls) ;;
    inspect|logs|start|restart|stop|update)
      name="${!#}"; [[ "$name" != fixture-db ]] || return 0
      name="${name#id-}"; file="$APP_DIR/slots/$name"
      [ -f "$file" ] || { printf '\n'; return 1; }
      read -r id ref state policy exitcode < "$file"
      case "$op" in
        inspect)
          [[ "$1" = -f ]] || return 0
          fmt="$2"; fmt="${fmt//\{\{.Id\}\}/$id}"; fmt="${fmt//\{\{.Config.Image\}\}/$ref}"
          fmt="${fmt//\{\{.Image\}\}/$(image_id "$ref")}"; fmt="${fmt//\{\{.State.Status\}\}/$state}"
          fmt="${fmt//\{\{.State.StartedAt\}\}/fixture-start}"; fmt="${fmt//\{\{.State.ExitCode\}\}/$exitcode}"
          fmt="${fmt//\{\{.State.OOMKilled\}\}/false}"; fmt="${fmt//\{\{.HostConfig.RestartPolicy.Name\}\}/$policy}"
          n=0; [[ "$FAIL:$name" != restarts:new-api-green ]] || n=2
          if [[ "$FAIL:$name" = late-restart:new-api-green ]] && grep -q '^stop:new-api-blue' "$APP_DIR/events"; then n=1; fi
          fmt="${fmt//\{\{.RestartCount\}\}/$n}"; n=false; [[ "$state" != running ]] || n=true
          echo "${fmt//\{\{.State.Running\}\}/$n}" ;;
        logs) case "$FAIL:$name" in
                fatal:new-api-green) echo '[FATAL] startup' ;;
                http-timeout:new-api-blue) echo '[SYS] 2026/12/23 - 19:03:40 | HTTP shutdown exceeded grace period: context deadline exceeded' ;;
                *) echo "logs:$name" ;;
              esac ;;
        *) event "$op:$name";
           case "$op" in
             start|restart) state=running ;;
             update) [[ "$1" = --restart=no ]] || return 28; policy=no ;;
             stop)
               if [[ "$FAIL" = older-cli ]]; then [[ "$1 $2" = '-t 3' ]] || return 29; else [[ "$1 $2" = '--timeout 3' ]] || return 29; fi
               if [[ "$name" = new-api-blue && ! -e "$APP_DIR/fault-fired" ]]; then
                 case "$FAIL" in drain) touch "$APP_DIR/fault-fired"; return 124 ;;
                   after-*) touch "$APP_DIR/fault-fired"; kill -"${FAIL#after-}" "$$" ;; esac
               fi
               state=exited; exitcode=0; if [[ "$FAIL:$name" = killed:new-api-blue ]]; then exitcode=137; fi ;;
           esac
           echo "$id $ref $state $policy $exitcode" > "$file" ;;
      esac ;;
    exec) case "$*" in *'/proc/net/tcp6'*)
            [[ "$FAIL" != probe ]] || return 12
            [[ "$FAIL" != malformed ]] || { echo '?'; return; }
            if ! grep -q " running no " "$APP_DIR/slots/${1#id-}"; then echo 0; return; fi
            n="$(grep -c "^inbound:$1:" "$APP_DIR/events" || :)"
            local count=0
            case "$FAIL:$n" in
              fluctuating:0|interrupted:0) count=10 ;;
              fluctuating:2|interrupted:2|busy:*) count=1 ;;
              fluctuating:4) count=unknown ;;
            esac
            event "inbound:$1:$count"
            if [[ "$FAIL:$n" = interrupted:0 ]]; then kill -TERM "$$"; fi
            [[ "$count" != unknown ]] || return 12
            echo "$count" ;;
          *mysqldump*) event dump; [[ "$FAIL" != backup ]] || return 42; echo 'fixture sql';;
                          *CAPABILITY_DB*) [[ "$FAIL" != incompatible ]] || return 43; echo 0 ;; *) echo 0 ;; esac ;;
    pull) event "pull:$1" ;;
    compose)
      if [[ "$1" = version ]]; then echo fixture; return; fi
      [[ "$1" = -f ]] || return 44; template="$2"; shift 2; service="${!#}"
      case "$1" in
        config) cat "$template" ;;
        ps) if [ -f "$APP_DIR/slots/$service" ]; then awk '{print $1}' "$APP_DIR/slots/$service"; fi ;;
        up) [[ "$*" = "up -d --no-deps --force-recreate $service" ]] || return 45
            ref="$(awk -v s="$service" '$0=="  "s":" {inside=1;next} inside && /image:/ {print $2;exit}' "$template")"
            echo "id-$service $ref running always 0" > "$APP_DIR/slots/$service"; event "up:$service:$ref"
            [[ "$FAIL" != up ]] ;;
        *) return 46 ;; esac ;;
    *) echo "unexpected docker: $op" >&2; return 88 ;;
  esac
}
main "$@"
"""


class BlueGreenTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="newapi-bg-unit-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.compose = self.root / "docker-compose.yml"
        self.snippet = self.root / "peer.conf"
        self.config = self.root / "release.conf"
        self.slots = self.root / "slots"
        self.slots.mkdir()
        self.state = self.root / ".release-manager/state.env"
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("NEWAPI_")}
        self.env.update(
            ENGINE=str(ENGINE),
            NEWAPI_APP_DIR=str(self.root),
            NEWAPI_RELEASE_CONFIG=str(self.config),
            NEWAPI_LOCK_FILE=str(self.root / "release.lock"),
            NEWAPI_HEALTH_TIMEOUT="2",
            NEWAPI_DRAIN_TIMEOUT="3",
            NEWAPI_MIN_FREE_KB="1",
            NEWAPI_MYSQL_CONTAINER="fixture-db",
        )
        self.initial = "# preserved operator comment\nserver 127.0.0.1:3001; # blue\n"
        self.config.write_text(
            CONFIG
            + "NEWAPI_DEPLOY_MODE=blue-green\nNEWAPI_NGINX_UPSTREAM_SNIPPET="
            + str(self.snippet)
            + "\n"
        )
        self.reset()

    def reset(self):
        for f in self.slots.iterdir():
            f.unlink()
        (self.slots / "new-api-blue").write_text(f"id-new-api-blue {OLD} running always 0\n")
        self.snippet.write_text(self.initial)
        (self.root / "gateway").write_text("3001\n")
        self.compose.write_text(
            "services:\n" + "".join(f"  new-api-{slot}:\n    image: {OLD}\n" for slot in ("blue", "green"))
        )
        self.invoke("init")
        (self.root / "events").write_text("")

    def shell(self, code, *args, fail="", **env):
        return subprocess.run(
            ["bash", "-c", code, "bg-fixture", *args],
            check=False,
            env={**self.env, "FAIL": fail, **env},
            text=True,
            capture_output=True,
            timeout=20,
        )

    def invoke(self, *args, fail="", expected=0):
        r = self.shell(HARNESS, *args, fail=fail)
        if expected is None:
            self.assertNotEqual(r.returncode, 0, r.stdout)
        else:
            self.assertEqual(r.returncode, expected, r.stdout + r.stderr)
        return r

    def events(self):
        return (self.root / "events").read_text().splitlines()

    def test_example_image_lines_are_retention_compatible(self):
        refs = []
        for line in (EXAMPLE / "docker-compose.blue-green.example.yml").read_text().splitlines():
            match = re.match(r"\s*image:\s*(.+?)\s*$", line)
            if match:
                fields = shlex.split(match[1], comments=True)
                self.assertEqual(len(fields), 1)
                self.assertNotIn("$", fields[0])
                self.assertRegex(fields[0], r":sha-[0-9a-f]{7,40}$|@sha256:[0-9a-f]{64}$")
                refs.extend(fields)
        self.assertEqual(len(refs), 2)

    def test_config_validation_and_safe_overrides(self):
        original = self.config.read_text()
        read = (
            'source "$ENGINE"; load_source_config; echo "$DEPLOY_MODE $BLUE_PORT $GREEN_PORT $DRAIN_TIMEOUT"'
        )
        self.assertEqual(self.shell(read, NEWAPI_BLUE_PORT="3010").stdout.strip(), "blue-green 3010 3002 3")
        for name, value in [
            ("DEPLOY_MODE", "other"),
            ("BLUE_PORT", "1023"),
            ("BLUE_PORT", "65536"),
            ("GREEN_PORT", "3001"),
            ("BLUE_PORT", "3000"),
            ("DRAIN_TIMEOUT", "0"),
            ("DRAIN_TIMEOUT", "3661"),
            ("INFLIGHT_TIMEOUT", "0"),
            ("INFLIGHT_TIMEOUT", "3601"),
            ("NGINX_UPSTREAM_SNIPPET", "/tmp/../x.conf"),
            ("NGINX_UPSTREAM_SNIPPET", "relative.conf"),
        ]:
            with self.subTest(name=name, value=value):
                self.assertNotEqual(self.shell(read, **{"NEWAPI_" + name: value}).returncode, 0)
        for extra in (
            "NEWAPI_NGINX_BIN=no",
            "NEWAPI_BLUE_SERVICE=no",
            "NEWAPI_BLUE_CONTAINER=no",
            "NEWAPI_DEPLOY_MODE=single",
        ):
            self.config.write_text(original + extra + "\n")
            self.assertNotEqual(self.shell(read).returncode, 0)
        self.config.write_text(CONFIG)
        self.assertEqual(self.shell(read).stdout.strip(), "single 3001 3002 3")

    def test_secure_snippet_permissions_and_parser(self):
        code = 'source "$ENGINE"; load_source_config; umask 077; write_nginx_upstream_snippet "$GREEN_PORT"; read_nginx_upstream_port'
        self.assertEqual(self.shell(code).stdout.strip(), "3002")
        self.assertEqual(stat.S_IMODE(self.snippet.stat().st_mode), 0o644)
        check = 'source "$ENGINE"; load_source_config; read_nginx_upstream_port'
        for data in (
            "server 127.0.0.1:3001; server 127.0.0.1:3002;",
            "server 127.0.0.1:3001 down;",
            "server 127.0.0.1:3001; include other.conf;",
            "# server 127.0.0.1:3001;",
        ):
            self.snippet.write_text(data)
            self.assertNotEqual(self.shell(check).returncode, 0)
        external = self.root / "external"
        external.write_text(self.initial)
        self.snippet.unlink()
        self.snippet.symlink_to(external)
        for op in (code, check):
            self.assertNotEqual(self.shell(op).returncode, 0)
        self.snippet.unlink()
        os.link(external, self.snippet)
        self.assertNotEqual(self.shell(code).returncode, 0)
        self.snippet.unlink()
        self.snippet.write_text(self.initial)
        self.snippet.chmod(0o664)
        self.assertNotEqual(self.shell(code).returncode, 0)
        d = self.root / "snippets"
        d.mkdir()
        alias = self.root / "alias"
        alias.symlink_to(d)
        nested = d / "peer.conf"
        nested.write_text(self.initial)
        self.assertNotEqual(
            self.shell(code, NEWAPI_NGINX_UPSTREAM_SNIPPET=str(alias / "peer.conf")).returncode, 0
        )
        d.chmod(0o770)
        self.assertNotEqual(self.shell(code, NEWAPI_NGINX_UPSTREAM_SNIPPET=str(nested)).returncode, 0)
        self.assertEqual(external.read_text(), self.initial)

    def test_updates_alternate_and_seal(self):
        for image, source, target in ((NEW, "blue", "green"), (THIRD, "green", "blue")):
            self.invoke("update", image)
            status = dict(l.split("=", 1) for l in self.invoke("status").stdout.splitlines() if "=" in l)
            self.assertEqual(
                (status["running_image"], status["active_slot"], status["release_state"]),
                (image, target, "synchronized"),
            )
            self.assertEqual(status["standby_state"], "exited")
            self.assertEqual(status["standby_slot"], source)
            self.assertEqual(status["active_port"], status["nginx_upstream_port"])
            self.assertEqual(status["active_container"], "new-api-" + target)
            self.assertIn("exited no", (self.slots / ("new-api-" + source)).read_text())
            backup = Path(status["last_backup"])
            self.invoke("verify-backup", str(backup))
            self.assertIn("SOURCE_SLOT=" + source, (backup / "recovery-metadata.env").read_text())
            self.assertIn("TARGET_SLOT=" + target, (backup / "recovery-metadata.env").read_text())
            self.assertEqual((backup / "nginx-upstream-after.conf").read_bytes(), self.snippet.read_bytes())
            self.assertIn("logs:new-api-" + target, (backup / "deploy-success.log").read_text())
            self.assertIn("nginx-upstream-before.conf", (backup / "SHA256SUMS").read_text())

    def test_worker_deadline_checked_before_backup_and_on_dry_run(self):
        # 2s health + 1800s wait + 3s stop + 30s margin.
        for duration in ("310s", "1834999ms", "30m34s"):
            for args in ([], ["--dry-run"]):
                result = self.shell(HARNESS, "update", NEW, *args, WORKER_TIMEOUT=duration)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("worker_shutdown_timeout", result.stderr)
                self.assertNotIn("dump", self.events())
        for duration in ("1835", "30m35s", "0", "1h"):
            result = self.shell(HARNESS, "update", NEW, "--dry-run", WORKER_TIMEOUT=duration)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_inflight_requires_two_consecutive_idle_samples(self):
        for action, slot, args in (("update", "blue", [NEW]), ("rollback", "green", [])):
            self.invoke(action, *args, fail="fluctuating")
            events = self.events()
            start = events.index(f"update:new-api-{slot}")
            stop = events.index(f"stop:new-api-{slot}")
            self.assertEqual(events[start + 1:stop], [
                f"inbound:id-new-api-{slot}:{n}" for n in (10, 0, 1, 0, "unknown", 0, 0)
            ])

    def test_recovery_also_waits_for_old_connections(self):
        self.invoke("update", NEW, fail="interrupted", expected=143)
        self.assertIn("ACTIVE_SLOT=green", self.state.read_text())
        events = self.events()
        counts = [e.split(":")[-1] for e in events if e.startswith("inbound:")]
        self.assertEqual(counts, ["10", "0", "1", "0", "0"])
        self.assertEqual(events[-1], "stop:new-api-blue")

    def test_failed_confirmation_drains_candidate_only_after_verified_restore(self):
        self.invoke("update", NEW, fail="gateway", expected=None)
        events = self.events()
        stop = events.index("stop:new-api-green")
        self.assertEqual(events[stop - 2:stop], ["inbound:id-new-api-green:0"] * 2)
        self.assertLess(events.index("nginx:-s reload:3001"), stop - 2)
        self.reset()
        failed = self.invoke("update", NEW, fail="restore", expected=None)
        self.assertIn("may still serve traffic", failed.stderr)
        self.assertNotIn("stop:new-api-green", self.events())
        self.assertIn("running always", (self.slots / "new-api-green").read_text())

    def test_dry_run_refuses_unverifiable_connections(self):
        self.invoke("update", NEW, "--dry-run", fail="probe", expected=None)
        self.assertNotIn("dump", self.events())
        self.invoke("update", NEW)
        self.invoke("rollback", "--dry-run", fail="malformed", expected=None)
        self.assertIn("ACTIVE_SLOT=green", self.state.read_text())

    def test_pre_drain_timeout_still_allows_normal_grace(self):
        with self.config.open("a") as config:
            config.write("NEWAPI_INFLIGHT_TIMEOUT=2\n")
        result = self.invoke("update", NEW, fail="busy")
        self.assertIn("after 2s (inbound=1)", result.stderr)
        history = (self.state.parent / "history.tsv").read_text()
        self.assertRegex(history, r"\tinflight\t.*\ttimeout\t")
        self.assertIn("exited no 0", (self.slots / "new-api-blue").read_text())

    def test_precommit_failures_never_recreate_source(self):
        for failure in (
            "nginx-dump",
            "probe",
            "malformed",
            "backup",
            "preflight",
            "initial-test",
            "incompatible",
            "up",
            "health",
            "http201",
            "fatal",
            "restarts",
            "test",
            "reload",
            "gateway",
            "stale-peer",
            "before-HUP",
            "before-INT",
            "before-TERM",
        ):
            with self.subTest(failure=failure):
                self.reset()
                state = self.state.read_bytes()
                compose = self.compose.read_bytes()
                expected = {"before-HUP": 129, "before-INT": 130, "before-TERM": 143}.get(failure)
                self.invoke("update", NEW, fail=failure, expected=expected)
                self.assertEqual(self.snippet.read_text(), self.initial)
                self.assertEqual(self.state.read_bytes(), state)
                self.assertEqual(self.compose.read_bytes(), compose)
                self.assertIn("running always", (self.slots / "new-api-blue").read_text())
                self.assertFalse(
                    any(
                        e.startswith(
                            (
                                "up:new-api-blue",
                                "stop:new-api-blue",
                                "restart:new-api-blue",
                                "update:new-api-blue",
                            )
                        )
                        for e in self.events()
                    )
                )
                self.assertEqual((self.root / "gateway").read_text().strip(), "3001")
                if (self.slots / "new-api-green").exists():
                    self.assertIn("exited no", (self.slots / "new-api-green").read_text())
                self.assertFalse(list(self.root.glob("backups/one-click/*/SHA256SUMS")))

    def test_postcommit_signals_and_drain_failures_keep_target(self):
        for failure, expected in (
            ("after-HUP", 0),
            ("after-INT", 130),
            ("after-TERM", 143),
            ("drain", None),
            ("killed", None),
            ("http-timeout", None),
            ("late-restart", None),
            ("late-gateway", None),
        ):
            with self.subTest(failure=failure):
                self.reset()
                (self.root / "fault-fired").unlink(missing_ok=True)
                self.invoke("update", NEW, fail=failure, expected=expected)
                self.assertIn("ACTIVE_SLOT=green", self.state.read_text())
                self.assertIn(":3002 ", self.snippet.read_text())
                self.assertIn("running always", (self.slots / "new-api-green").read_text())
                self.assertIn("exited no", (self.slots / "new-api-blue").read_text())
                backup = Path(
                    next(
                        l.split("=", 1)[1]
                        for l in self.state.read_text().splitlines()
                        if l.startswith("LAST_BACKUP_DIR=")
                    )
                )
                self.assertEqual((backup / "SHA256SUMS").exists(), expected == 0)
                if expected != 0:
                    self.assertTrue((backup / "old-slot-drain.log").exists())

    def test_docker_27_timeout_flag(self):
        self.invoke("update", NEW, fail="older-cli")
        self.assertIn("ACTIVE_SLOT=green", self.state.read_text())
        self.assertIn("exited no", (self.slots / "new-api-blue").read_text())

    def test_online_and_offline_rollback(self):
        for online in (True, False):
            self.reset()
            self.invoke("update", NEW)
            active = self.slots / "new-api-green"
            if not online:
                active.write_text(active.read_text().replace(" running ", " exited "))
            self.invoke("rollback", "--dry-run")
            self.invoke("rollback")
            self.assertIn("ACTIVE_SLOT=blue", self.state.read_text())
            self.assertIn(OLD, (self.slots / "new-api-blue").read_text())
            self.assertIn("exited no", active.read_text())
            self.assertIn("release_state=synchronized", self.invoke("status").stdout)

    def test_drift_reconcile_and_explicit_recovery_commands(self):
        self.invoke("update", NEW)
        snap = self.snippet.read_bytes()
        self.compose.write_text(self.compose.read_text().replace(NEW, THIRD))
        self.state.write_text(self.state.read_text().replace("ACTIVE_SLOT=green", "ACTIVE_SLOT=blue"))
        self.assertIn("release_state=drifted", self.invoke("status").stdout)
        self.invoke("rollback", expected=None)
        (self.root / "events").write_text("")
        self.invoke("update", NEW)
        self.assertEqual(self.snippet.read_bytes(), snap)
        self.assertFalse(any(l.startswith(("up:", "stop:", "nginx:")) for l in self.events()))
        self.assertIn("ACTIVE_SLOT=green", self.state.read_text())
        standby = self.slots / "new-api-blue"
        standby.write_text(standby.read_text().replace("exited no", "restarting always"))
        self.assertIn("release_state=drifted", self.invoke("status").stdout)
        self.invoke("stop", "--dry-run")
        self.invoke("stop", expected=None)
        self.invoke("stop", "--yes")
        self.assertIn("exited no", standby.read_text())
        self.invoke("update", THIRD, expected=None)
        (self.root / "events").write_text("")
        old_compose = self.compose.read_bytes()
        old_state = self.state.read_bytes()
        self.invoke("start")
        self.invoke("start")
        self.invoke("restart")
        self.assertEqual(self.events(), ["start:new-api-green", "restart:new-api-green"])
        self.assertEqual(
            (self.compose.read_bytes(), self.snippet.read_bytes(), self.state.read_bytes()),
            (old_compose, snap, old_state),
        )
        self.assertIn("migration-stop requires", self.invoke("migration-stop", expected=1).stderr)
        self.assertIn("migration-create requires", self.invoke("migration-create", expected=1).stderr)


if __name__ == "__main__":
    unittest.main()
