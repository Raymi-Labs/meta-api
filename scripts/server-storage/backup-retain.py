#!/usr/bin/env python3
"""Keep the two latest sealed new-api upgrade packages and the rollback reference."""
import argparse
from contextlib import contextmanager
from datetime import datetime
import fcntl
import hashlib
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
from typing import NamedTuple


APP = Path("/opt/meta-api")
LEGACY = Path("/opt/newapi")
LOCK = Path("/run/newapi-release.lock")
RELEASE = Path("/usr/local/bin/newapi-release")
KEEP = 2
UPGRADE = re.compile(r"[0-9]{8}-[0-9]{6}-[A-Za-z0-9._-]+-to-[A-Za-z0-9._-]+-[0-9]+")
REQUIRED = {"mysql.sql.gz", "DATABASE_SHA256SUMS", "docker-compose.yml",
            "release-state-after.env", "recovery-metadata.env", "deploy-success.log"}
OPTIONAL = {"state.env", "release-state-before.env", ".env", ".env.db", ".env.app",
            "nginx-upstream-before.conf", "nginx-upstream-after.conf", "config/mysql.cnf",
            "config/redis.conf", "config/99-preparation-readonly.sql"}


class Package(NamedTuple):
    path: Path
    sealed: datetime
    entries: dict
    size: int


def check(ok, message):
    if not ok:
        raise ValueError(message)


def trusted(info, directory=False):
    kind = stat.S_ISDIR(info.st_mode) if directory else (
        stat.S_ISREG(info.st_mode) and info.st_nlink == 1)
    return kind and info.st_uid == os.geteuid() and not info.st_mode & 0o022


@contextmanager
def release_lock():
    fd = os.open(LOCK, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        check(trusted(os.fstat(fd)), "unsafe release lock")
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        check(os.path.samestat(os.fstat(fd), LOCK.lstat()), "release lock replaced")
        yield
    finally:
        os.close(fd)


def field(path, key):
    # The release tool writes simple ASCII values for these fields. Never source state.
    values = [line[len(key) + 1:] for line in path.read_text().splitlines()
              if line.startswith(key + "=")]
    check(len(values) == 1 and values[0], f"missing or ambiguous {key} in {path}")
    return values[0]


def fingerprint(info):
    return (info.st_dev, info.st_ino, info.st_mode, info.st_nlink, info.st_size,
            info.st_mtime_ns, info.st_ctime_ns)


def inspect_package(path, device):
    entries = {}
    size = 0
    files = set()
    for directory in (path, path / "config"):
        if directory != path and not os.path.lexists(directory):
            continue
        info = directory.lstat()
        check(trusted(info, True) and info.st_dev == device, f"unsafe directory: {directory}")
        entries[directory] = fingerprint(info)
        for child in directory.iterdir():
            if child == path / "config":
                continue
            info = child.lstat()
            check(trusted(info) and info.st_dev == device, f"unsafe file: {child}")
            entries[child] = fingerprint(info)
            size += info.st_size
            files.add(child.relative_to(path).as_posix())

    checksums = {}
    for line in (path / "SHA256SUMS").read_text().splitlines():
        check(re.fullmatch(r"[0-9a-f]{64}  .+", line) and line[66:] not in checksums,
              f"invalid manifest: {path}")
        checksums[line[66:]] = line[:64]
    check(REQUIRED <= checksums.keys() <= REQUIRED | OPTIONAL
          and files == set(checksums) | {"SHA256SUMS"}, f"unexpected file set: {path}")
    for name in ("recovery-metadata.env", "release-state-after.env"):
        check(hashlib.sha256((path / name).read_bytes()).hexdigest() == checksums[name],
              f"modified {name}: {path}")
    metadata = path / "recovery-metadata.env"
    check(field(metadata, "FORMAT_VERSION") == "1", f"unknown recovery format: {path}")
    after = field(path / "release-state-after.env", "LAST_BACKUP_DIR")
    check(after in (str(path), str(LEGACY / "backups/one-click" / path.name)),
          f"wrong package reference: {path}")
    sealed = datetime.strptime(field(metadata, "SEALED_AT"), "%Y-%m-%dT%H:%M:%SZ")
    return Package(path, sealed, entries, size)


def inventory():
    root = APP / "backups/one-click"
    state = APP / ".release-manager/state.env"
    for directory in (APP, root.parent, root, state.parent):
        check(trusted(directory.lstat(), True), f"unsafe directory: {directory}")
    state_id = state.lstat()
    check(trusted(state_id), "unsafe release state")
    reference = Path(field(state, "LAST_BACKUP_DIR"))
    check(reference.parent == root or (reference.parent == LEGACY / "backups/one-click"
          and reference.parent.samefile(root)), "unrecognized rollback directory")

    packages = []
    device = root.stat().st_dev
    for path in root.iterdir():
        if not UPGRADE.fullmatch(path.name):
            continue
        check(trusted(path.lstat(), True), f"unsafe upgrade directory: {path}")
        if os.path.lexists(path / "SHA256SUMS"):
            packages.append(inspect_package(path, device))
    packages.sort(key=lambda p: p.sealed, reverse=True)
    check(len({p.sealed for p in packages}) == len(packages), "ambiguous seal order")
    check(any(p.path.name == reference.name for p in packages), "rollback package not sealed")
    keep = [p for i, p in enumerate(packages) if i < KEEP or p.path.name == reference.name]
    remove = [p for p in packages[KEEP:] if p.path.name != reference.name]
    return keep, remove, fingerprint(state_id)


def run(apply=False):
    with release_lock():
        before = inventory()
    keep, remove, _ = before
    total = sum(p.size for p in remove)
    print(f"apply={apply} keep={len(keep)} candidates={len(remove)} bytes={total}")
    for package in keep:
        print("keep", package.path.name)
    if not apply:
        for package in remove:
            print("candidate", package.path.name)
        return
    if not remove:
        return

    # Hashing large dumps must not hold the deployment lock. Recheck the entire
    # plan, including inode and change times, under the same lock before unlink.
    for package in keep:
        subprocess.run([RELEASE, "verify-backup", package.path], check=True)
    with release_lock():
        check(inventory() == before, "release state or backup inventory changed")
        for package in reversed(remove):
            path = package.path
            # Invalidate the seal first. Never recursively delete unknown content.
            (path / "SHA256SUMS").unlink()
            for entry in package.entries:
                if entry not in (path, path / "config", path / "SHA256SUMS"):
                    entry.unlink()
            if path / "config" in package.entries:
                (path / "config").rmdir()
            path.rmdir()
            print("removed", path.name, flush=True)
    print(f"removed={len(remove)} bytes={total}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="verify retained packages and prune older ones")
    args = parser.parse_args()
    try:
        check(os.geteuid() == 0, "run as root")
        run(args.apply)
    except BlockingIOError:
        print("release lock busy, skipped", file=sys.stderr)
        sys.exit(75)
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"retention stopped: {error}")
