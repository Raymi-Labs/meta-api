"""Exercise retention against disposable packages sealed by the real release tool."""
import gzip
import hashlib
import importlib.util
import io
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch


HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("retain_backups", HERE / "backup-retain.py")
retain = importlib.util.module_from_spec(spec)
spec.loader.exec_module(retain)


class BackupRetentionTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        base = Path(temp.name)
        app = base / "meta-api"
        self.root = app / "backups/one-click"
        self.root.mkdir(parents=True)
        self.state = app / ".release-manager/state.env"
        self.state.parent.mkdir()
        legacy = base / "newapi"
        legacy.symlink_to(app)
        settings = patch.multiple(retain, APP=app, LEGACY=legacy, LOCK=base / "release.lock",
                                  RELEASE=HERE.parent / "newapi-release")
        settings.start()
        self.addCleanup(settings.stop)
        # Directory names deliberately disagree with the chronological seal order.
        self.old, self.second, self.latest = [self.package(day) for day in (1, 2, 3)]
        self.state.write_text(f"LAST_BACKUP_DIR={self.latest}\n")

    def package(self, day):
        directory = self.root / f"202612{20 - day:02}-010203-v1.0.0-to-v1.0.1-123"
        (directory / "config").mkdir(parents=True)
        for name in (".env.app", "config/mysql.cnf", "docker-compose.yml", "deploy-success.log"):
            (directory / name).write_text("fixture\n")
        dump = gzip.compress(b"test")
        (directory / "mysql.sql.gz").write_bytes(dump)
        (directory / "DATABASE_SHA256SUMS").write_text(hashlib.sha256(dump).hexdigest() + "  mysql.sql.gz\n")
        (directory / "release-state-after.env").write_text(f"LAST_BACKUP_DIR={directory}\n")
        (directory / "recovery-metadata.env").write_text(
            f"FORMAT_VERSION=1\nSEALED_AT=2026-12-{day:02}T01:02:03Z\n")
        subprocess.run(["bash", "-c", 'source "$1"; backup_manifest seal "$2"', "test",
                        retain.RELEASE, directory], check=True, capture_output=True, timeout=20)
        return directory

    def test_preview_apply_and_noop_protect_unsealed_and_other_data(self):
        pending = self.root / "20261223-000000-old-to-new-876"
        pending.mkdir()
        (pending / "mysql.sql.gz").write_bytes(b"pending")
        manual = self.root.parent / "manual"
        manual.mkdir()
        (manual / "mysql.sql.gz").write_bytes(b"manual")
        with patch("sys.stdout", new_callable=io.StringIO) as output:
            retain.run()
            self.assertIn("candidates=1", output.getvalue())
        self.assertTrue(self.old.exists())
        retain.run(True)
        self.assertEqual(set(self.root.iterdir()), {self.latest, self.second, pending})
        self.assertEqual((pending / "mysql.sql.gz").read_bytes(), b"pending")
        self.assertEqual((manual / "mysql.sql.gz").read_bytes(), b"manual")
        with patch.object(subprocess, "run") as verify:
            retain.run(True)
            verify.assert_not_called()

    def test_legacy_alias_and_older_rollback_protected_in_addition_to_two(self):
        self.state.write_text(f"LAST_BACKUP_DIR={retain.LEGACY}/backups/one-click/{self.old.name}\n")
        newest = self.package(4)
        retain.run(True)
        self.assertEqual(set(self.root.iterdir()), {self.old, self.latest, newest})

    def test_bad_state_never_authorizes_deletion(self):
        for value in ("", str(self.root / "missing"), str(self.root.parent / self.latest.name),
                      f"{self.old}\nLAST_BACKUP_DIR={self.latest}"):
            with self.subTest(value=value):
                self.state.write_text(f"LAST_BACKUP_DIR={value}\n")
                with self.assertRaises(ValueError):
                    retain.run(True)
                self.assertTrue((self.old / "SHA256SUMS").exists())

    def test_corrupt_second_package_stops_before_first_delete(self):
        (self.second / "mysql.sql.gz").write_bytes(b"broken")
        with self.assertRaises(subprocess.CalledProcessError):
            retain.run(True)
        self.assertTrue((self.old / "SHA256SUMS").exists())

    def test_rejects_unlisted_content_links_and_invalid_metadata(self):
        extra = self.old / "extra"
        extra.touch()
        with self.assertRaises(ValueError):
            retain.run(True)
        extra.unlink()
        config = self.old / "config/mysql.cnf"
        config.unlink()
        config.symlink_to(self.state)
        with self.assertRaises(ValueError):
            retain.run(True)
        config.unlink()
        os.link(self.state, config)
        with self.assertRaises(ValueError):
            retain.run(True)
        config.unlink()
        config.write_text("fixture\n")
        (self.old / "recovery-metadata.env").write_text("SEALED_AT=2000-01-01T00:00:00Z\n")
        with self.assertRaises(ValueError):
            retain.run(True)
        self.assertTrue((self.old / "SHA256SUMS").exists())

    def test_busy_lock_and_changes_during_verification_cancel_cleanup(self):
        with retain.release_lock(), self.assertRaises(BlockingIOError):
            retain.run(True)

        def change_during_hash(*args, **kwargs):
            with retain.release_lock():
                (self.latest / "mysql.sql.gz").write_bytes(b"changed")

        with patch.object(subprocess, "run", side_effect=change_during_hash):
            with self.assertRaisesRegex(ValueError, "inventory changed"):
                retain.run(True)
        self.assertTrue((self.old / "SHA256SUMS").exists())

    def test_changed_rollback_during_verification_cancels_cleanup(self):
        with patch.object(subprocess, "run", side_effect=lambda *args, **kwargs:
                          self.state.write_text(f"LAST_BACKUP_DIR={self.old}\n")):
            with self.assertRaisesRegex(ValueError, "inventory changed"):
                retain.run(True)
        self.assertTrue((self.old / "SHA256SUMS").exists())
