#!/usr/bin/env python3
"""Unit tests for scripts/backup.py using synthetic scratch data only (no real PG)."""
from __future__ import annotations

import hashlib
import io
import json
import os
import pathlib
import stat
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import backup as bk  # noqa: E402

ACCT_A = "0" * 32
ACCT_B = "a1b2c3d4" * 4
BASE_ENV = {
    "PATH": os.environ.get("PATH", ""),
    "PGHOST": "127.0.0.1",
    "PGPORT": "55468",
    "PGUSER": "poketto_test",
    "PGDATABASE": "poketto_test_db",
    "PGPASSFILE": "/tmp/fake.pgpass",
}
DEFAULT_TABLES = (
    "poketto_users",
    "poketto_sessions",
    "poketto_agent_keys",
    "poketto_agent_copies",
    "poketto_agent_operations",
    "poketto_oauth_grants",
    "poketto_oauth_tokens",
    "poketto_oauth_clients",
    "poketto_steam_attempts",
    "poketto_steam_nonces",
    "poketto_profiles",
)


def make_bare_repo(path: pathlib.Path, with_commit: bool = False) -> None:
    env = bk.build_git_env(os.environ)
    env.update({
        "GIT_AUTHOR_NAME": "Poketto",
        "GIT_AUTHOR_EMAIL": "notes@poketto.invalid",
        "GIT_COMMITTER_NAME": "Poketto",
        "GIT_COMMITTER_EMAIL": "notes@poketto.invalid",
    })
    subprocess.run(
        ["git", "init", "--bare", "--template=", "--initial-branch=main", "--object-format=sha1", str(path)],
        env=env, check=True, capture_output=True, text=True,
    )
    if with_commit:
        blob = subprocess.run(
            ["git", "--git-dir", str(path), "hash-object", "-w", "--stdin"],
            input="---\n{\"title\":\"Hi\",\"attachments\":[]}\n---\nBody\n",
            env=env, check=True, capture_output=True, text=True,
        ).stdout.strip()
        note_id = "1" * 32
        tree = subprocess.run(
            ["git", "--git-dir", str(path), "mktree"],
            input=f"100644 blob {blob}\t{note_id}.md\n",
            env=env, check=True, capture_output=True, text=True,
        ).stdout.strip()
        commit = subprocess.run(
            ["git", "--git-dir", str(path), "commit-tree", tree, "-m", "init"],
            env=env, check=True, capture_output=True, text=True,
        ).stdout.strip()
        subprocess.run(
            ["git", "--git-dir", str(path), "update-ref", "refs/heads/main", commit],
            env=env, check=True, capture_output=True, text=True,
        )


def make_data_dir(root: pathlib.Path, accounts: list[str]) -> pathlib.Path:
    root.mkdir()
    users = root / "users"
    users.mkdir()
    for i, aid in enumerate(accounts):
        acct = users / aid
        acct.mkdir()
        make_bare_repo(acct / "home.git", with_commit=(i == 0))
        if i == 0:
            media = acct / "media"
            media.mkdir()
            payload = b"\x89PNG\r\n\x1a\nfake-image-bytes"
            (media / hashlib.sha256(payload).hexdigest()).write_bytes(payload)
    return root


class FakePGRunner:
    """Mocks psql/pg_dump/pg_restore while forwarding git to real git."""

    def __init__(
        self,
        *,
        tables: tuple[str, ...] = DEFAULT_TABLES,
        extra_rels: list[tuple[str, str, str]] | None = None,
        accounts: list[str] | None = None,
        empty_db: bool = False,
        dump_bytes: bytes = b"PGDMP-SYNTHETIC-CUSTOM-DUMP",
        toc_override: str | None = None,
        dump_fail: bool = False,
        restore_fail: bool = False,
        post_restore_accounts: list[str] | None = None,
        post_restore_counts: dict[str, int] | None = None,
    ) -> None:
        self.tables = tables
        self.extra_rels = extra_rels or []
        self.accounts = list(accounts or [])
        self.empty_db = empty_db
        self.dump_bytes = dump_bytes
        self.toc_override = toc_override
        self.dump_fail = dump_fail
        self.restore_fail = restore_fail
        self.post_restore_accounts = post_restore_accounts
        self.post_restore_counts = post_restore_counts or {}
        self.restored = False
        self.restored_dump: bytes | None = None
        self.calls: list[tuple[list[str], dict[str, str]]] = []

    def _ok(self, cmd: list[str], out: str = "") -> subprocess.CompletedProcess[str]:
        return subprocess.CompletedProcess(cmd, 0, out, "")

    def _fail(self, cmd: list[str], err: str) -> subprocess.CompletedProcess[str]:
        return subprocess.CompletedProcess(cmd, 1, "", err)

    def __call__(self, cmd: list[str], **kwargs: object) -> subprocess.CompletedProcess[str]:
        env = dict(kwargs.get("env", {}))  # type: ignore[arg-type]
        self.calls.append((list(cmd), env))
        tool = cmd[0]
        if tool == "git":
            return subprocess.run(cmd, **kwargs)  # type: ignore[arg-type]
        if tool == "psql":
            sql = cmd[-1]
            if "UNION ALL SELECT 'func'" in sql:
                if self.empty_db and not self.restored:
                    return self._ok(cmd, "")
                return self._ok(cmd, "rel\tpublic.existing_table\n")
            if "FROM pg_catalog.pg_class" in sql:
                rows = [f"public\t{t}\tr" for t in self.tables]
                rows.extend(f"{s}\t{n}\t{k}" for s, n, k in self.extra_rels)
                return self._ok(cmd, "\n".join(rows) + ("\n" if rows else ""))
            if "SELECT id FROM public.poketto_users" in sql:
                accts = self.post_restore_accounts if (self.restored and self.post_restore_accounts is not None) else self.accounts
                return self._ok(cmd, "\n".join(sorted(accts)) + ("\n" if accts else ""))
            if sql.startswith("SELECT count(*) FROM public."):
                tbl = sql.split(".")[-1]
                return self._ok(cmd, f"{self.post_restore_counts.get(tbl, 0)}\n")
            return self._fail(cmd, f"unexpected SQL: {sql}")
        if tool == "pg_dump":
            if self.dump_fail:
                return self._fail(cmd, "pg_dump synthetic failure")
            out_path = pathlib.Path(cmd[cmd.index("-f") + 1])
            out_path.write_bytes(self.dump_bytes)
            return self._ok(cmd)
        if tool == "pg_restore":
            if "--list" in cmd:
                if self.toc_override is not None:
                    return self._ok(cmd, self.toc_override)
                lines = ["; Archive created"]
                for i, table in enumerate(self.tables, 1):
                    lines.append(f"{i}; 1259 {16385 + i} TABLE public {table} owner")
                    if table not in bk.EXCLUDED_TABLES:
                        lines.append(f"{100 + i}; 0 {16385 + i} TABLE DATA public {table} owner")
                return self._ok(cmd, "\n".join(lines) + "\n")
            self.restored_dump = pathlib.Path(cmd[-1]).read_bytes()
            if self.restore_fail:
                return self._fail(cmd, "pg_restore synthetic failure")
            self.restored = True
            return self._ok(cmd)
        raise AssertionError(f"unexpected tool: {tool}")


class BackupTests(unittest.TestCase):
    def setUp(self) -> None:
        self.root = pathlib.Path(tempfile.mkdtemp(prefix="poketto-bk-test-"))

    def tearDown(self) -> None:
        if self.root.exists():
            bk.cleanup_new_dir(self.root)

    def test_help_documents_offline_env_and_trust_model(self) -> None:
        buf = io.StringIO()
        with self.assertRaises(SystemExit) as ctx, redirect_stdout(buf):
            bk.main(["--help"])
        self.assertEqual(ctx.exception.code, 0)
        text = buf.getvalue()
        for phrase in ("OFFLINE", "PGHOST", "PGPORT", "PGUSER", "PGDATABASE", ".pgpass", "Trust model", "pg_restore"):
            self.assertIn(phrase, text)

    def test_env_validation_and_sanitization(self) -> None:
        env = bk.build_pg_env({
            **BASE_ENV,
            "DATABASE_URL": "postgres://x",
            "PGSERVICE": "bad",
            "PGOPTIONS": "-c x=1",
            "PGHOSTADDR": "192.0.2.1",
        })
        self.assertNotIn("DATABASE_URL", env)
        self.assertNotIn("PGHOSTADDR", env)
        self.assertEqual(env["PGHOST"], BASE_ENV["PGHOST"])
        self.assertNotIn("PGSERVICE", env)
        self.assertNotIn("PGOPTIONS", env)
        self.assertEqual(env["PGPASSFILE"], "/tmp/fake.pgpass")

        for missing in bk.PG_REQUIRED:
            bad = {k: v for k, v in BASE_ENV.items() if k != missing}
            with self.assertRaises(bk.BackupError):
                bk.build_pg_env(bad)
        for bad_val in ("postgres://127.0.0.1/db", "dbname=poketto", "-h", "has space", "bad\nline"):
            with self.assertRaises(bk.BackupError):
                bk.build_pg_env({**BASE_ENV, "PGDATABASE": bad_val})
        for bad_port in ("0", "65536", "abc", "-1"):
            with self.assertRaises(bk.BackupError):
                bk.build_pg_env({**BASE_ENV, "PGPORT": bad_port})

        genv = bk.build_git_env({"PATH": "/bin", "GIT_DIR": "/evil", "git_config": "/evil"})
        self.assertNotIn("GIT_DIR", genv)
        self.assertNotIn("git_config", genv)
        self.assertEqual(genv["GIT_CONFIG_NOSYSTEM"], "1")
        self.assertEqual(genv["GIT_CONFIG_GLOBAL"], os.devnull)

    def test_backup_and_restore_happy_path(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A, ACCT_B])
        bak = self.root / "bak_new"
        b_runner = FakePGRunner(accounts=[ACCT_A, ACCT_B])

        manifest = bk.backup(src, bak, environ=BASE_ENV, runner=b_runner)
        self.assertEqual(manifest["format_version"], 1)
        self.assertEqual(manifest["accounts"], [ACCT_A, ACCT_B])
        self.assertIn("public.poketto_agent_operations",manifest["excluded_table_data"])
        self.assertIn("public.poketto_agent_copies",manifest["excluded_table_data"])
        self.assertEqual(set(manifest["excluded_table_data"]), {f"public.{t}" for t in bk.EXCLUDED_TABLES})

        dump_calls = [c for c, _ in b_runner.calls if c[0] == "pg_dump"]
        self.assertEqual(len(dump_calls), 1)
        dump_cmd = dump_calls[0]
        self.assertIn("-w", dump_cmd)
        self.assertIn("-F", dump_cmd)
        self.assertIn("c", dump_cmd)
        for tbl in DEFAULT_TABLES:
            self.assertIn(f"--table=public.{tbl}", dump_cmd)
        for tbl in bk.EXCLUDED_TABLES:
            self.assertIn(f"--exclude-table-data=public.{tbl}", dump_cmd)
        self.assertTrue(any(c[0] == "pg_restore" and "--list" in c for c, _ in b_runner.calls))
        self.assertFalse(any("postgres://" in a or "postgresql://" in a for a in dump_cmd))

        psql_calls = [c for c, _ in b_runner.calls if c[0] == "psql"]
        self.assertTrue(psql_calls)
        for cmd in psql_calls:
            self.assertIn("-X", cmd)
            self.assertIn("-w", cmd)

        if os.name != "nt":
            self.assertEqual(stat.S_IMODE(os.lstat(bak).st_mode), 0o700)
            self.assertEqual(stat.S_IMODE(os.lstat(bak / "manifest.json").st_mode), 0o600)
            self.assertEqual(stat.S_IMODE(os.lstat(bak / "db.dump").st_mode), 0o600)

        dst = self.root / "restored_data"
        r_runner = FakePGRunner(accounts=[ACCT_A, ACCT_B], empty_db=True)
        info = bk.restore(bak, dst, environ=BASE_ENV, runner=r_runner)
        self.assertEqual(info["accounts"], [ACCT_A, ACCT_B])
        self.assertEqual(bk.scan_tree(src), bk.scan_tree(dst))

        restore_calls = [c for c, _ in r_runner.calls if c[0] == "pg_restore" and "--list" not in c]
        self.assertEqual(len(restore_calls), 1)
        rcmd = restore_calls[0]
        self.assertIn("--single-transaction", rcmd)
        self.assertIn("--exit-on-error", rcmd)
        self.assertNotIn("--clean", rcmd)
        self.assertNotIn("--if-exists", rcmd)
        self.assertNotIn("--create", rcmd)
        self.assertEqual(rcmd[rcmd.index("-d") + 1], BASE_ENV["PGDATABASE"])
        self.assertNotEqual(pathlib.Path(rcmd[-1]), bak / "db.dump")
        self.assertEqual(r_runner.restored_dump, b_runner.dump_bytes)
        self.assertFalse(pathlib.Path(rcmd[-1]).exists())

    def test_backup_rejects_an_archive_it_could_not_restore(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        bad_toc = (
            "215; 1259 16385 TABLE public poketto_users owner\n"
            "216; 1259 16386 TABLE public poketto_sessions owner\n"
            "3456; 0 16385 TABLE DATA public poketto_users owner\n"
            "195; 1255 16388 FUNCTION public unsupported() owner\n"
        )
        output = self.root / "bad_archive"
        with self.assertRaisesRegex(bk.BackupError, "unsupported entry"):
            bk.backup(src, output, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], toc_override=bad_toc))
        self.assertFalse(output.exists())

        incomplete_toc = (
            "215; 1259 16385 TABLE public poketto_users owner\n"
            "216; 1259 16386 TABLE public poketto_sessions owner\n"
        )
        with self.assertRaisesRegex(bk.BackupError, "expected durable table data"):
            bk.backup(src, output, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], toc_override=incomplete_toc))
        self.assertFalse(output.exists())

    def test_restore_uses_the_archive_bytes_it_validated(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        backup_dir = self.root / "backup"
        backup_runner = FakePGRunner(accounts=[ACCT_A])
        bk.backup(src, backup_dir, environ=BASE_ENV, runner=backup_runner)
        original_dump = backup_dir / "db.dump"

        class MutatingRunner(FakePGRunner):
            def __call__(self, cmd: list[str], **kwargs: object) -> subprocess.CompletedProcess[str]:
                result = super().__call__(cmd, **kwargs)
                if cmd[0] == "pg_restore" and "--list" in cmd:
                    original_dump.write_bytes(b"replaced-after-verification")
                return result

        restore_runner = MutatingRunner(accounts=[ACCT_A], empty_db=True)
        bk.restore(backup_dir, self.root / "restored", environ=BASE_ENV, runner=restore_runner)
        self.assertEqual(restore_runner.restored_dump, backup_runner.dump_bytes)
        self.assertEqual(original_dump.read_bytes(), b"replaced-after-verification")

    def test_refuse_foreign_or_empty_db_on_backup(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        bak = self.root / "bak_new"

        with self.assertRaisesRegex(bk.BackupError, "foreign database"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], extra_rels=[("public", "orders", "r")]))
        self.assertFalse(bak.exists())

        with self.assertRaisesRegex(bk.BackupError, "foreign database"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], extra_rels=[("other", "poketto_users", "r")]))
        self.assertFalse(bak.exists())

        with self.assertRaisesRegex(bk.BackupError, "missing core Poketto"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(tables=(), accounts=[]))
        self.assertFalse(bak.exists())

    def test_refuse_account_and_git_mismatches_on_backup(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        bak = self.root / "bak_new"

        # DB has extra user without home.git
        with self.assertRaisesRegex(bk.BackupError, "account mismatch"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A, ACCT_B]))
        self.assertFalse(bak.exists())

        # Disk has extra user not in DB
        with self.assertRaisesRegex(bk.BackupError, "account mismatch"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[]))
        self.assertFalse(bak.exists())

        # Corrupt a real Git object in ACCT_A/home.git -> git fsck fails
        objs = [p for p in (src / "users" / ACCT_A / "home.git" / "objects").rglob("*") if p.is_file()]
        self.assertTrue(objs)
        os.chmod(objs[0], 0o600)
        objs[0].write_bytes(b"corrupted-git-object")
        with self.assertRaisesRegex(bk.BackupError, "git failed"):
            bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A]))
        self.assertFalse(bak.exists())

    def test_refuse_overlap_existing_dest_and_links(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        runner = FakePGRunner(accounts=[ACCT_A])

        # Existing dest
        existing = self.root / "already_exists"
        existing.mkdir()
        with self.assertRaisesRegex(bk.BackupError, "already exists"):
            bk.backup(src, existing, environ=BASE_ENV, runner=runner)

        # Backup inside source
        with self.assertRaisesRegex(bk.BackupError, "overlap"):
            bk.backup(src, src / "nested_backup", environ=BASE_ENV, runner=runner)

        # Source equals destination
        with self.assertRaisesRegex(bk.BackupError, "already exists|overlap"):
            bk.backup(src, src, environ=BASE_ENV, runner=runner)

        # Source inside destination check directly
        with self.assertRaisesRegex(bk.BackupError, "overlap"):
            bk.check_no_overlap(self.root / "a" / "b", self.root / "a")

        # Real symlink (POSIX) or NTFS junction (Windows) inside data_dir
        link_path = src / "users" / ACCT_A / "link_dir"
        created_link = False
        if os.name == "nt":
            res = subprocess.run(["cmd", "/c", "mklink", "/J", str(link_path), str(existing)], capture_output=True)
            created_link = res.returncode == 0
        else:
            os.symlink(existing, link_path)
            created_link = True
        if created_link:
            try:
                with self.assertRaisesRegex(bk.BackupError, "symlink or junction"):
                    bk.backup(src, self.root / "bak_link", environ=BASE_ENV, runner=runner)
                self.assertFalse((self.root / "bak_link").exists())
            finally:
                if os.name == "nt":
                    os.rmdir(link_path)
                else:
                    link_path.unlink()

        # Also assert symlink rejection deterministically via mock
        with mock.patch.object(bk, "is_link", side_effect=lambda p: p == src):
            with self.assertRaisesRegex(bk.BackupError, "real directory"):
                bk.backup(src, self.root / "bak_mock_link", environ=BASE_ENV, runner=runner)

    def test_restore_rejects_non_empty_db_checksum_and_manifest_tampering_before_writes(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        bak = self.root / "bak_valid"
        bk.backup(src, bak, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A]))

        # 1. Non-empty DB refused before writing destination or calling pg_restore
        dst = self.root / "dst_nonempty"
        nonempty_runner = FakePGRunner(accounts=[ACCT_A], empty_db=False)
        with self.assertRaisesRegex(bk.BackupError, "not empty"):
            bk.restore(bak, dst, environ=BASE_ENV, runner=nonempty_runner)
        self.assertFalse(dst.exists())
        self.assertFalse(any(c[0] == "pg_restore" and "--list" not in c for c, _ in nonempty_runner.calls))

        # 2. TOC containing excluded ephemeral table data refused before writes
        dst_toc = self.root / "dst_toc"
        bad_toc = (
            "215; 1259 16385 TABLE public poketto_users owner\n"
            "3456; 0 16386 TABLE DATA public poketto_sessions owner\n"
        )
        toc_runner = FakePGRunner(accounts=[ACCT_A], empty_db=True, toc_override=bad_toc)
        with self.assertRaisesRegex(bk.BackupError, "ephemeral table"):
            bk.restore(bak, dst_toc, environ=BASE_ENV, runner=toc_runner)
        self.assertFalse(dst_toc.exists())
        self.assertFalse(any(c[0] == "pg_restore" and "--list" not in c for c, _ in toc_runner.calls))

        # 3. Corrupted db.dump checksum refused before writes
        orig_dump = (bak / "db.dump").read_bytes()
        (bak / "db.dump").write_bytes(orig_dump + b"X")
        chk_runner = FakePGRunner(accounts=[ACCT_A], empty_db=True)
        with self.assertRaisesRegex(bk.BackupError, "checksum mismatch for db.dump"):
            bk.restore(bak, self.root / "dst_bad_dump", environ=BASE_ENV, runner=chk_runner)
        self.assertFalse((self.root / "dst_bad_dump").exists())
        self.assertEqual(chk_runner.calls, [])
        (bak / "db.dump").write_bytes(orig_dump)

        # 4. Extra unmanifested file inside backup/data refused before writes
        stray = bak / "data" / "sneaky.txt"
        stray.write_text("evil", encoding="utf-8")
        with self.assertRaisesRegex(bk.BackupError, "does not match manifest"):
            bk.restore(bak, self.root / "dst_extra", environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True))
        self.assertFalse((self.root / "dst_extra").exists())
        stray.unlink()

        # 5. Path traversal in manifest refused before writes
        mpath = bak / "manifest.json"
        orig_manifest = mpath.read_text(encoding="utf-8")
        tampered = json.loads(orig_manifest)
        tampered["files"].append({"path": "../escape.txt", "size": 1, "sha256": "0" * 64})
        mpath.write_text(json.dumps(tampered), encoding="utf-8")
        with self.assertRaisesRegex(bk.BackupError, "unsafe manifest path"):
            bk.restore(bak, self.root / "dst_traversal", environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True))
        self.assertFalse((self.root / "dst_traversal").exists())
        mpath.write_text(orig_manifest, encoding="utf-8")

        # 6. Corrupted data file byte refused before writes
        head_file = bak / "data" / "users" / ACCT_A / "home.git" / "HEAD"
        orig_head = head_file.read_bytes()
        head_file.write_bytes(orig_head + b"\n")
        with self.assertRaisesRegex(bk.BackupError, "checksum mismatch"):
            bk.restore(bak, self.root / "dst_bad_file", environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True))
        self.assertFalse((self.root / "dst_bad_file").exists())
        head_file.write_bytes(orig_head)

        # 7. Restore refuses overlap and existing destination root
        existing_dst = self.root / "existing_dst"
        existing_dst.mkdir()
        with self.assertRaisesRegex(bk.BackupError, "already exists"):
            bk.restore(bak, existing_dst, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True))
        with self.assertRaisesRegex(bk.BackupError, "overlap"):
            bk.restore(bak, bak / "nested_restore", environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True))

        # 8. Corrupted Git object with matching manifest checksum still caught by pre-write git fsck
        objs = [p for p in (bak / "data" / "users" / ACCT_A / "home.git" / "objects").rglob("*") if p.is_file()]
        self.assertTrue(objs)
        os.chmod(objs[0], 0o600)
        objs[0].write_bytes(b"corrupt-object-bytes")
        rel_obj = objs[0].relative_to(bak / "data").as_posix()
        resigned = json.loads(mpath.read_text(encoding="utf-8"))
        for entry in resigned["files"]:
            if entry["path"] == rel_obj:
                entry["size"], entry["sha256"] = bk.stream_file(objs[0])
        mpath.write_text(json.dumps(resigned), encoding="utf-8")
        git_fail_runner = FakePGRunner(accounts=[ACCT_A], empty_db=True)
        with self.assertRaisesRegex(bk.BackupError, "git failed"):
            bk.restore(bak, self.root / "dst_bad_git", environ=BASE_ENV, runner=git_fail_runner)
        self.assertFalse((self.root / "dst_bad_git").exists())
        self.assertFalse(any(c[0] == "pg_restore" and "--list" not in c for c, _ in git_fail_runner.calls))

    def test_keeps_verified_files_once_database_restore_starts(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        bak_fail = self.root / "bak_fail"
        with self.assertRaisesRegex(bk.BackupError, "pg_dump failed"):
            bk.backup(src, bak_fail, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], dump_fail=True))
        self.assertFalse(bak_fail.exists())

        bak_ok = self.root / "bak_ok"
        bk.backup(src, bak_ok, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A]))

        dst_fail = self.root / "dst_pg_fail"
        with self.assertRaisesRegex(bk.BackupError, "pg_restore failed.*verified files were kept"):
            bk.restore(bak_ok, dst_fail, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A], empty_db=True, restore_fail=True))
        self.assertEqual(bk.scan_tree(dst_fail), bk.scan_tree(src))

        dst_mismatch = self.root / "dst_acct_mismatch"
        mismatch_runner = FakePGRunner(accounts=[ACCT_A], empty_db=True, post_restore_accounts=[ACCT_B])
        with self.assertRaisesRegex(bk.BackupError, "do not match manifest.*verified files were kept"):
            bk.restore(bak_ok, dst_mismatch, environ=BASE_ENV, runner=mismatch_runner)
        self.assertTrue(mismatch_runner.restored)
        self.assertEqual(bk.scan_tree(dst_mismatch), bk.scan_tree(src))

        dst_sessions = self.root / "dst_sessions"
        with self.assertRaisesRegex(bk.BackupError, "poketto_sessions is not empty"):
            bk.restore(
                bak_ok, dst_sessions, environ=BASE_ENV,
                runner=FakePGRunner(accounts=[ACCT_A], empty_db=True, post_restore_counts={"poketto_sessions": 2}),
            )
        self.assertEqual(bk.scan_tree(dst_sessions), bk.scan_tree(src))

    def test_cleans_failed_filesystem_copy_before_database_restore(self) -> None:
        src = make_data_dir(self.root / "src_data", [ACCT_A])
        backup_dir = self.root / "backup"
        bk.backup(src, backup_dir, environ=BASE_ENV, runner=FakePGRunner(accounts=[ACCT_A]))
        destination = self.root / "restored"
        runner = FakePGRunner(accounts=[ACCT_A], empty_db=True)
        stream = bk.stream_file

        def changed_copy(source: pathlib.Path, target: pathlib.Path | None = None) -> tuple[int, str]:
            result = stream(source, target)
            if target is not None and destination in target.parents:
                return result[0] + 1, result[1]
            return result

        with mock.patch.object(bk, "stream_file", side_effect=changed_copy):
            with self.assertRaisesRegex(bk.BackupError, "changed during restore"):
                bk.restore(backup_dir, destination, environ=BASE_ENV, runner=runner)
        self.assertFalse(destination.exists())
        self.assertFalse(runner.restored)


if __name__ == "__main__":
    unittest.main()
