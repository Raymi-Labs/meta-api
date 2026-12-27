#!/usr/bin/env python3
"""Opt-in Linux/root migration exercise: private MySQL, internal network, local images.

The optional schema dump must contain schema ONLY, never production rows/options.
All resources have random names and are removed; no published ports or host data
mounts are used. The real release entrypoint runs twice against schema clones.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
import secrets
import shlex
import subprocess
import tempfile
import time
import uuid

RELEASE = Path(__file__).resolve().parents[1] / "newapi-release"


def schema_scope(sql):
    """Read the same normalized SHOW CREATE hashes as the independent seed audit."""
    import pitr_audit
    rows = sql("SELECT TABLE_NAME,TABLE_TYPE FROM information_schema.TABLES "
               "WHERE TABLE_SCHEMA='new-api' ORDER BY BINARY TABLE_NAME;").splitlines()
    tables = []
    for row in rows:
        name, kind = row.split("\t")
        if not re.fullmatch(r"[a-zA-Z0-9_]+", name) or kind != "BASE TABLE":
            raise RuntimeError("unsupported schema fixture object")
        tables.append(name)
    # mysql --batch --raw preserves quotes, tabs and line breaks in SHOW CREATE.
    marker = "\n__fixture_table_end__\n"
    statements = [f"SHOW CREATE TABLE {pitr_audit.ident(name)}; SELECT '__fixture_table_end__';" for name in tables]
    definitions = (sql("\n".join(statements)) + "\n").split(marker)
    if not tables or len(definitions) != len(tables) + 1 or definitions.pop():
        raise RuntimeError("incomplete fixture schema")
    scope = {}
    for table, definition in zip(tables, definitions):
        name, ddl = definition.split("\t", 1)
        if name != table or not ddl:
            raise RuntimeError("unexpected fixture schema")
        scope[name] = hashlib.sha256(pitr_audit.normalize_create(ddl).encode()).hexdigest()
    return scope


def rehearse_transition(sql, initialize, images, mysql, root):
    # No data, network endpoint or credentials from the live servers are used.
    tools = runpy.run_path(str(RELEASE.parent / "server-migration/audit-source-binlog.py"))
    import pitr_audit

    def position():
        name, offset = sql("SHOW MASTER STATUS;").split("\t")[:2]
        if not re.fullmatch(r"mysql-bin\.[0-9]{6}", name):
            raise RuntimeError("unexpected fixture binlog")
        return {"file": name, "position": int(offset)}

    before = schema_scope(sql)
    start = position()
    for image in images:
        initialize(image)
    stop = position()
    after = schema_scope(sql)
    # The small, isolated schema upgrade must fit in one binlog.
    if start["file"] != stop["file"]:
        raise RuntimeError("unexpected rotation during fixture upgrade")
    name = start["file"]
    with (root / name).open("xb") as output:
        subprocess.run(["docker", "exec", mysql, "cat", "/var/lib/mysql/" + name],
                       stdout=output, stderr=subprocess.DEVNULL, check=True, timeout=30)
    chain = tools["audit"](root, start, stop)
    return {"before_sha256": hashlib.sha256(pitr_audit.canonical(before)).hexdigest(),
            "after_scope": after, "images": images, "business_ddl_sha256": chain["business_ddl_sha256"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--execute", action="store_true")
    parser.add_argument("--image", required=True, help="already-local app repo@sha256 digest")
    parser.add_argument("--mysql-image", required=True, help="already-local MySQL 8.0.46 digest")
    parser.add_argument("--schema-file", type=Path, help="schema-only dump without rows, database/user DDL or routines")
    parser.add_argument("--upgrade-via-image", action="append", default=[],
                        help="rehearse intermediate pinned releases, then --image, on the original schema only")
    parser.add_argument("--deploy-mode", choices=("single", "blue-green"), default="single",
                        help="exercise single-container or blue-green migration entrypoints")
    args = parser.parse_args()
    if not args.execute or os.geteuid() != 0:
        parser.error("run as root on Linux with --execute after reviewing the fixture")
    if args.upgrade_via_image and (not args.schema_file or args.deploy_mode != "blue-green" or not __debug__):
        parser.error("upgrade rehearsal requires a baseline schema, blue-green mode and enabled assertions")
    for image in (args.image, args.mysql_image, *args.upgrade_via_image):
        if not re.fullmatch(r"[^\s]+@sha256:[a-f0-9]{64}", image):
            parser.error("all images must be immutable digests already present locally")
    schema = None
    if args.schema_file:
        schema = args.schema_file.read_text()
        # This is a schema fixture boundary, not a SQL security parser. Use only
        # an operator-reviewed mysqldump --no-data --skip-triggers output.
        if re.search(r"(?im)^\s*(INSERT|REPLACE|UPDATE|DELETE|CALL|USE|CREATE\s+(DATABASE|USER|PROCEDURE|FUNCTION|EVENT|TRIGGER))\b", schema):
            parser.error("schema fixture contains rows or unsupported statements")

    def run(command, *, env=None, data=None, timeout=120, expected=0):
        result = subprocess.run(command, input=data, text=True, capture_output=True, env=env, timeout=timeout)
        if result.returncode != expected:
            # Do not include raw commands, SQL, Compose configuration or logs.
            raise RuntimeError(f"fixture command failed (exit {result.returncode}, expected {expected}); phase={phase}")
        return result.stdout.strip()

    def docker(*arguments, **kwargs):
        return run(["docker", *arguments], **kwargs)

    phase = "validate local images"
    app_id = docker("image", "inspect", "-f", "{{.Id}}", args.image)
    docker("image", "inspect", args.mysql_image)
    for image in args.upgrade_via_image:
        docker("image", "inspect", image)
    name = "newapi-migration-e2e-" + uuid.uuid4().hex[:12]
    blue_green = args.deploy_mode == "blue-green"
    network, mysql, initializer = [name + suffix for suffix in ("-net", "-mysql", "-init")]
    app = name + ("-blue" if blue_green else "-app")
    standby = name + "-green"
    created = set()
    network_created = False
    holding = None
    with tempfile.TemporaryDirectory(prefix=name + "-") as directory:
        root = Path(directory)
        root.chmod(0o700)
        password = secrets.token_hex(24)
        mysql_env = root / "mysql.env"
        mysql_env.write_text(f"MYSQL_ROOT_PASSWORD={password}\nMYSQL_DATABASE=new-api\nMYSQL_USER=fixture\nMYSQL_PASSWORD={password}\n")
        mysql_env.chmod(0o600)
        app_env = root / "app.env"
        app_env.write_text(f"SQL_DSN=fixture:{password}@tcp({mysql}:3306)/new-api?charset=utf8mb4&parseTime=true&loc=Local\nGIN_MODE=release\n")
        app_env.chmod(0o600)
        service_common = {
            "image": args.image, "env_file": str(app_env),
            "restart": "no", "networks": ["fixture"], "mem_limit": "512m",
            "security_opt": ["no-new-privileges:true"], "cap_drop": ["ALL"],
        }
        if blue_green:
            services = {
                "new-api-blue": {**service_common, "container_name": app},
                "new-api-green": {**service_common, "container_name": standby},
            }
        else:
            services = {"new-api": {**service_common, "container_name": app}}
        compose = {"name": name, "services": services,
                   "networks": {"fixture": {"external": True, "name": network}}}
        (root / "docker-compose.yml").write_text(json.dumps(compose))
        # Internal networking intentionally publishes no host port. This curl
        # adapter performs a real HTTP request from the fixture namespace so
        # the unmodified restart health function can verify JSON success.
        bin_dir = root / "bin"
        bin_dir.mkdir()
        curl = bin_dir / "curl"
        curl.write_text("#!/bin/sh\nexec docker exec " + shlex.quote(app) + " wget -T 5 -qO- http://127.0.0.1:3000/api/status\n")
        curl.chmod(0o700)
        release_conf = root / "release.conf"
        release_conf_lines = [
            f"NEWAPI_IMAGE_REPOSITORY={args.image.split('@')[0]}",
            "NEWAPI_GITHUB_REPOSITORY=Raymi-Labs/meta-api",
            f"NEWAPI_DEPLOY_MODE={args.deploy_mode}",
        ]
        env = {**os.environ, "PATH": str(bin_dir) + os.pathsep + os.environ["PATH"],
               "NEWAPI_APP_DIR": str(root), "NEWAPI_STATE_DIR": str(root / "state"),
               "NEWAPI_LOCK_FILE": str(root / "release.lock"), "NEWAPI_CONTAINER_NAME": app,
               "NEWAPI_MYSQL_CONTAINER": mysql, "NEWAPI_DOCKER_NETWORK": network,
               "NEWAPI_HEALTH_TIMEOUT": "90", "NEWAPI_RESTART_STOP_TIMEOUT": "40",
               "NEWAPI_IMAGE_REPOSITORY": args.image.split("@")[0],
               "NEWAPI_RELEASE_CONFIG": str(release_conf),
               "NEWAPI_DEPLOY_MODE": args.deploy_mode}
        if blue_green:
            snippet_dir = root / "nginx-snippets"
            snippet_dir.mkdir(mode=0o755)
            snippet = snippet_dir / "newapi-upstream-server.conf"
            snippet.write_text("server 127.0.0.1:3001 max_fails=0;\n")
            snippet.chmod(0o644)
            release_conf_lines += [
                f"NEWAPI_NGINX_UPSTREAM_SNIPPET={snippet}",
                "NEWAPI_DRAIN_TIMEOUT=40",
            ]
            env.update({
                "NEWAPI_BLUE_SERVICE": "new-api-blue",
                "NEWAPI_GREEN_SERVICE": "new-api-green",
                "NEWAPI_BLUE_CONTAINER": app,
                "NEWAPI_GREEN_CONTAINER": standby,
                "NEWAPI_NGINX_UPSTREAM_SNIPPET": str(snippet),
                "NEWAPI_DRAIN_TIMEOUT": "40",
            })
        release_conf.write_text("\n".join(release_conf_lines) + "\n")
        release_conf.chmod(0o600)

        def sql(query):
            return docker("exec", "-i", mysql, "sh", "-c",
                          'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql --user=root --protocol=SOCKET --batch --raw --skip-column-names --default-character-set=utf8mb4 new-api', data=query)

        def invoke(*arguments, expected=0):
            return run(["bash", str(RELEASE), *arguments], env=env, expected=expected, timeout=180)

        def fingerprint():
            return run(["bash", "-c", 'source "$1"; schema_fingerprint new-api', "fixture", str(RELEASE)], env=env)

        def health(container):
            deadline = time.monotonic() + 90
            while time.monotonic() < deadline:
                probe = subprocess.run(["docker", "exec", container, "wget", "-T", "2", "-qO-", "http://127.0.0.1:3000/api/status"],
                                       capture_output=True, text=True, timeout=10)
                if probe.returncode == 0 and json.loads(probe.stdout).get("success") is True:
                    return
                time.sleep(1)
            raise RuntimeError("isolated application did not become healthy")

        def snapshot(container):
            return docker("inspect", "-f", "{{.Id}} {{.Image}} {{.State.Status}} {{.State.StartedAt}}", container)

        def initialize(image):
            created.add(initializer)
            docker("run", "-d", "--pull=never", "--name", initializer, "--network", network,
                   "--env-file", str(app_env), "--memory=512m", "--restart=no", image)
            health(initializer)
            docker("stop", "--time", "40", initializer, timeout=60)
            docker("rm", "-v", initializer)
            created.remove(initializer)

        try:
            phase = "create private MySQL"
            docker("network", "create", "--internal", network)
            network_created = True
            created.add(mysql)
            docker("run", "-d", "--pull=never", "--name", mysql, "--network", network,
                   "--env-file", str(mysql_env), "--memory=2g", "--pids-limit=256", "--restart=no",
                   "--tmpfs", "/var/lib/mysql:rw,size=1g", args.mysql_image,
                   "--character-set-server=utf8mb4", "--collation-server=utf8mb4_unicode_ci",
                   "--innodb-buffer-pool-size=128M", "--server-id=987654", "--log-bin=mysql-bin",
                   "--binlog-format=ROW", "--binlog-row-image=FULL", "--gtid-mode=OFF")
            deadline = time.monotonic() + 120
            while time.monotonic() < deadline:
                # The image's temporary initialization server has a socket but
                # no TCP listener; wait for the final server, not that phase.
                ready = subprocess.run(["docker", "exec", mysql, "sh", "-c", 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql --user=root --host=127.0.0.1 --protocol=TCP --batch --skip-column-names --execute="SELECT 1" new-api'], capture_output=True, timeout=10)
                if ready.returncode == 0:
                    break
                time.sleep(1)
            else:
                raise RuntimeError("isolated MySQL did not become ready")
            assert sql("SELECT VERSION();").startswith("8.0.46")
            mysql_before = snapshot(mysql)
            phase = "initialize synthetic schema"
            extra = {}
            if schema is not None:
                sql(schema)
                if args.upgrade_via_image:
                    phase = "reproduce schema transition on isolated baseline"
                    images = [*args.upgrade_via_image, args.image]
                    extra["schema_transition"] = rehearse_transition(sql, initialize, images, mysql, root)
                    extra["mysql_image"] = args.mysql_image
            else:
                initialize(args.image)
            source_schema = fingerprint()
            assert re.fullmatch("[a-f0-9]{64}", source_schema)
            phase = "two real MySQL schema-clone application passes"
            # preflight_target copies no options, rows, tasks or payment data.
            # Its containers inherit this fixture's internal-only network.
            # The same-version recovery gate inspects the source container's
            # immutable image ID. The destination app must still be absent.
            source = name + "-source"
            source_id = docker("create", "--pull=never", "--network", "none",
                               "--name", source, "--restart=no", args.image)
            created.add(source_id)
            assert docker("inspect", "-f", "{{.Image}} {{.State.Status}}", source_id) == app_id + " created"
            run(["bash", "-c", 'source "$1"; trap cleanup_preflight EXIT; TARGET_IMAGE="$2"; '
                 'TARGET_ID="$3"; PREFLIGHT_PASSES=2; preflight_target',
                 "fixture", str(RELEASE), args.image, app_id],
                env={**env, "NEWAPI_CONTAINER_NAME": source_id}, timeout=240)
            assert fingerprint() == source_schema
            assert sql("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME NOT IN ('mysql','information_schema','performance_schema','sys');") == "1"
            phase = "guarded readonly-target creation"
            sql("SET GLOBAL super_read_only=ON;")
            invoke("migration-create", args.image, "0" * 64, expected=1)
            invoke("migration-create", args.image, source_schema, "--dry-run")
            created.add(app)
            invoke("migration-create", args.image, source_schema)
            app_info = json.loads(docker("inspect", app))[0]
            assert app_info["State"]["Status"] == "created" and app_info["Image"] == app_id
            assert not app_info["HostConfig"]["PortBindings"]
            if blue_green:
                assert subprocess.run(["docker", "inspect", standby], capture_output=True).returncode != 0
            assert not (root / "state/state.env").exists()
            invoke("migration-create", args.image, source_schema, expected=1)
            assert sql("SELECT @@global.read_only,@@global.super_read_only;") == "1\t1"
            phase = "same-version restart and clean drain"
            sql("SET GLOBAL super_read_only=OFF; SET GLOBAL read_only=OFF;")
            invoke("restart")
            app_identity = json.loads(docker("inspect", app))[0]
            assert app_identity["Id"] == app_info["Id"] and app_identity["Image"] == app_id
            holding = subprocess.Popen(["docker", "exec", mysql, "bash", "-c", f"exec 3<>/dev/tcp/{app}/3000; sleep 20"],
                                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            time.sleep(1)
            invoke("migration-stop", app_info["Id"], app_id, "--ingress-frozen", expected=1)
            holding.wait(timeout=25)
            holding = None
            docker("update", "--restart=always", app)
            if blue_green:
                # Exercise blue-green single-writer guard: a stopped standby with
                # restart=always must be disabled to restart=no before active stop.
                created.add(standby)
                docker("compose", "-f", str(root / "docker-compose.yml"), "up", "--no-start",
                       "--no-deps", "--no-build", "--pull", "never", "new-api-green")
                docker("update", "--restart=always", standby)
            invoke("migration-stop", app_info["Id"], app_id, "--ingress-frozen", "--dry-run")
            assert json.loads(docker("inspect", app))[0]["HostConfig"]["RestartPolicy"]["Name"] == "always"
            if blue_green:
                assert json.loads(docker("inspect", standby))[0]["HostConfig"]["RestartPolicy"]["Name"] == "always"
            invoke("migration-stop", app_info["Id"], app_id, "--ingress-frozen")
            stopped = json.loads(docker("inspect", app))[0]
            assert stopped["State"]["Status"] == "exited" and stopped["State"]["ExitCode"] == 0
            assert stopped["HostConfig"]["RestartPolicy"]["Name"] == "no"
            receipts = list((root / "state").glob("migration-stop.*"))
            assert len(receipts) == 1
            receipt_data = json.loads(receipts[0].read_text())
            assert receipt_data["original_restart_policy"]["Name"] == "always"
            if blue_green:
                standby_after = json.loads(docker("inspect", standby))[0]
                assert standby_after["State"]["Status"] == "created"
                assert standby_after["HostConfig"]["RestartPolicy"]["Name"] == "no"
                assert receipt_data["deploy_mode"] == "blue-green"
                assert receipt_data["standby_original_restart_policy"]["Name"] == "always"
            assert snapshot(mysql) == mysql_before
            assert not (root / "state/state.env").exists()
            checks = ["wrong-schema-rejected", "readonly-create", "no-dependencies-started",
                      "same-container-restart", "active-connection-rejected", "clean-stop",
                      "mysql-identity-unchanged", "release-state-unset", "source-restart-disabled"]
            if blue_green:
                checks += ["standby-absent-after-create", "standby-restart-disabled"]
            print(json.dumps({"result": "passed", "deploy_mode": args.deploy_mode, "mysql": "8.0.46",
                              "image": args.image,
                              "schema_source": "provided-schema-only" if schema is not None else "synthetic-initialized",
                              "schema_sha256": source_schema, "preflight_passes": 2,
                              "checks": checks, **extra}, ensure_ascii=False))
        finally:
            if holding is not None:
                holding.terminate()
                holding.wait(timeout=5)
            for container in sorted(created):
                subprocess.run(["docker", "rm", "-f", "-v", container], capture_output=True, timeout=30)
            if network_created:
                subprocess.run(["docker", "network", "rm", network], capture_output=True, timeout=30)


if __name__ == "__main__":
    main()
