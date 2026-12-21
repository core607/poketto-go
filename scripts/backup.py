#!/usr/bin/env python3
"""Offline backup and restore CLI for Poketto Go (PostgreSQL + data directory).

Run OFFLINE only after stopping Poketto Go writers while PostgreSQL stays running.
Uses explicit PGHOST, PGPORT, PGUSER, PGDATABASE env vars (.pgpass supported);
never passes DSNs on the command line.

Trust model: restore only backups you created and trust. pg_restore executes SQL
from db.dump and git fsck reads local repository metadata.
"""
from __future__ import annotations

import argparse, datetime as dt, hashlib, json, os, pathlib, re, shutil, stat, subprocess, sys, tempfile
from typing import Any, Callable, Mapping

HEX32, HEX64 = re.compile(r"^[0-9a-f]{32}$"), re.compile(r"^[0-9a-f]{64}$")
TOC_ENTRY = re.compile(
    r"^\d+;\s+\d+\s+\d+\s+(TABLE DATA|TABLE|VIEW|MATERIALIZED VIEW|SEQUENCE|"
    r"FOREIGN TABLE|FUNCTION|PROCEDURE|TRIGGER|EVENT TRIGGER|RULE|EXTENSION)\s+(\S+)\s+(\S+)"
)
PG_REQUIRED = ("PGHOST", "PGPORT", "PGUSER", "PGDATABASE")
PG_STRIP = frozenset({"PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE", "PGOPTIONS", "DATABASE_URL"})
EXCLUDED_TABLES = ("poketto_sessions", "poketto_agent_keys", "poketto_agent_copies", "poketto_agent_operations", "poketto_oauth_grants", "poketto_oauth_tokens", "poketto_oauth_clients", "poketto_steam_attempts", "poketto_steam_nonces")
POKETTO_TABLES = frozenset({
    "poketto_users", *EXCLUDED_TABLES, "poketto_profiles", "poketto_profile_drafts",
    "poketto_public_posts", "poketto_follows", "poketto_comments", "poketto_reposts",
    "poketto_bookmarks", "poketto_steam_links", "poketto_likes", "poketto_read_notices",
})
NS_FILTER = "n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%' AND n.nspname NOT LIKE 'pg_temp%'"
O_BIN, O_NOFOLLOW = getattr(os, "O_BINARY", 0), getattr(os, "O_NOFOLLOW", 0)
REPARSE = getattr(stat, "FILE_ATTRIBUTE_REPARSE_POINT", 0)
Runner = Callable[..., subprocess.CompletedProcess[str]]


class BackupError(RuntimeError):
    """Operational or integrity error."""


def build_pg_env(environ: Mapping[str, str]) -> dict[str, str]:
    env = {k: v for k, v in environ.items() if k.upper() not in PG_STRIP}
    for key in PG_REQUIRED:
        val = env.get(key, "")
        if not val or any(c.isspace() or ord(c) < 32 for c in val):
            raise BackupError(f"missing or invalid {key} environment variable")
        if "://" in val or "=" in val or val.startswith("-"):
            raise BackupError(f"{key} must be a plain value, not a DSN or option")
    if not env["PGPORT"].isdigit() or not (1 <= int(env["PGPORT"]) <= 65535):
        raise BackupError("PGPORT must be an integer between 1 and 65535")
    return env


def build_git_env(environ: Mapping[str, str]) -> dict[str, str]:
    env = {k: v for k, v in environ.items() if not k.upper().startswith("GIT_")}
    env.update(
        GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull, GIT_ALLOW_PROTOCOL="",
        GIT_NO_LAZY_FETCH="1", GIT_NO_REPLACE_OBJECTS="1", GIT_TERMINAL_PROMPT="0",
    )
    return env


def run_cmd(cmd: list[str], env: Mapping[str, str], runner: Runner) -> str:
    try:
        res = runner(cmd, env=dict(env), stdin=subprocess.DEVNULL, capture_output=True, text=True, check=False)
    except FileNotFoundError as exc:
        raise BackupError(f"required tool not found on PATH: {cmd[0]}") from exc
    if res.returncode != 0:
        lines = (res.stderr or res.stdout or "").strip().splitlines()
        raise BackupError(f"{cmd[0]} failed: {lines[-1] if lines else f'exit code {res.returncode}'}")
    return res.stdout


def is_link(path: pathlib.Path) -> bool:
    if os.path.islink(path) or (getattr(os.path, "isjunction", None) and os.path.isjunction(path)):
        return True
    try:
        return bool(REPARSE and (getattr(os.lstat(path), "st_file_attributes", 0) & REPARSE))
    except OSError:
        return False


def check_no_overlap(a: pathlib.Path, b: pathlib.Path) -> None:
    def norm(path: pathlib.Path) -> str:
        p = pathlib.Path(os.path.abspath(path))
        res = os.path.realpath(p) if os.path.lexists(p) else os.path.join(os.path.realpath(p.parent), p.name)
        return os.path.normcase(os.path.abspath(res))

    pa, pb = norm(a), norm(b)
    try:
        if os.path.commonpath([pa, pb]) in (pa, pb):
            raise BackupError("source and destination directories must not overlap")
    except ValueError:
        return


def require_dir(path: pathlib.Path, label: str, *, must_exist: bool) -> None:
    exists = os.path.lexists(path)
    if must_exist:
        if not exists:
            raise BackupError(f"{label} does not exist: {path}")
        if is_link(path) or not stat.S_ISDIR(os.lstat(path).st_mode):
            raise BackupError(f"{label} must be a real directory (not a symlink): {path}")
    else:
        if exists:
            raise BackupError(f"{label} already exists (must be a new directory): {path}")
        parent = pathlib.Path(os.path.abspath(path)).parent
        if not parent.is_dir():
            raise BackupError(f"{label} parent directory does not exist: {parent}")


def mkdir_private(path: pathlib.Path) -> None:
    os.mkdir(path, 0o700)
    if os.name != "nt":
        os.chmod(path, 0o700)


def safe_rel_path(raw: Any) -> str:
    if not isinstance(raw, str) or not raw or any(c in raw for c in ("\\", ":", "\x00")):
        raise BackupError(f"invalid manifest path: {raw!r}")
    if raw.startswith("/") or raw.endswith("/") or any(p in ("", ".", "..") for p in raw.split("/")):
        raise BackupError(f"unsafe manifest path: {raw!r}")
    return raw


def scan_tree(root: pathlib.Path) -> tuple[list[str], list[str]]:
    dirs, files, stack = [], [], [pathlib.PurePosixPath()]
    while stack:
        rel = stack.pop()
        cur = root.joinpath(*rel.parts) if rel.parts else root
        with os.scandir(cur) as it:
            for entry in sorted(it, key=lambda e: e.name):
                p = pathlib.Path(entry.path)
                if is_link(p):
                    raise BackupError(f"symlink or junction refused: {p}")
                mode, child = os.lstat(p).st_mode, rel / entry.name
                if stat.S_ISDIR(mode):
                    dirs.append(child.as_posix())
                    stack.append(child)
                elif stat.S_ISREG(mode):
                    files.append(child.as_posix())
                else:
                    raise BackupError(f"non-regular filesystem entry refused: {p}")
    return sorted(dirs), sorted(files)


def stream_file(src: pathlib.Path, dst: pathlib.Path | None = None) -> tuple[int, str]:
    if is_link(src):
        raise BackupError(f"symlink refused: {src}")
    h, size = hashlib.sha256(), 0
    try:
        rf = os.fdopen(os.open(src, os.O_RDONLY | O_NOFOLLOW | O_BIN), "rb")
    except OSError as exc:
        raise BackupError(f"cannot open regular file {src}: {exc}") from exc
    with rf:
        if not stat.S_ISREG(os.fstat(rf.fileno()).st_mode):
            raise BackupError(f"not a regular file: {src}")
        wf = os.fdopen(os.open(dst, os.O_WRONLY | os.O_CREAT | os.O_EXCL | O_BIN, 0o600), "wb") if dst else None
        try:
            while chunk := rf.read(65536):
                h.update(chunk)
                size += len(chunk)
                if wf is not None:
                    wf.write(chunk)
        finally:
            if wf is not None:
                wf.close()
                if os.name != "nt":
                    os.chmod(dst, 0o600)  # type: ignore[arg-type]
    return size, h.hexdigest()


def psql_lines(sql: str, env: Mapping[str, str], runner: Runner) -> list[str]:
    out = run_cmd(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-At", "-F", "\t", "-c", sql], env, runner)
    return [line for line in out.splitlines() if line]


def inspect_poketto_db(env: Mapping[str, str], runner: Runner) -> tuple[set[str], list[str]]:
    rels = psql_lines(
        f"SELECT n.nspname, c.relname, c.relkind FROM pg_catalog.pg_class c "
        f"JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace "
        f"WHERE {NS_FILTER} AND c.relkind IN ('r','p','v','m','S','f') ORDER BY 1, 2",
        env, runner,
    )
    tables: set[str] = set()
    for row in rels:
        parts = row.split("\t")
        if len(parts) != 3 or parts[0] != "public" or parts[2] != "r" or parts[1] not in POKETTO_TABLES:
            raise BackupError(f"refusing foreign database object: {row}")
        tables.add(parts[1])
    if not {"poketto_users", "poketto_sessions"}.issubset(tables):
        raise BackupError("database is missing core Poketto Go tables (poketto_users, poketto_sessions)")
    accounts = psql_lines("SELECT id FROM public.poketto_users ORDER BY id", env, runner)
    if any(not HEX32.match(aid) for aid in accounts):
        raise BackupError("poketto_users contains an invalid account ID")
    return tables, accounts


def check_db_empty(env: Mapping[str, str], runner: Runner) -> None:
    objs = psql_lines(
        f"SELECT 'schema', n.nspname FROM pg_catalog.pg_namespace n WHERE n.nspname<>'public' AND {NS_FILTER} "
        f"UNION ALL SELECT 'rel', n.nspname||'.'||c.relname FROM pg_catalog.pg_class c "
        f"JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE {NS_FILTER} AND c.relkind IN ('r','p','v','m','S','f') "
        f"UNION ALL SELECT 'func', n.nspname||'.'||p.proname FROM pg_catalog.pg_proc p "
        f"JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE {NS_FILTER} LIMIT 5",
        env, runner,
    )
    if objs:
        raise BackupError(f"target database is not empty ({objs[0]}); restore requires a fresh empty database")


def check_accounts_tree(data_root: pathlib.Path, accounts: list[str], g_env: Mapping[str, str], runner: Runner) -> None:
    users_dir = data_root / "users"
    require_dir(users_dir, "data users directory", must_exist=True)
    fs_accounts: set[str] = set()
    with os.scandir(users_dir) as it:
        for entry in it:
            p = pathlib.Path(entry.path)
            if is_link(p) or not stat.S_ISDIR(os.lstat(p).st_mode) or not HEX32.match(entry.name):
                raise BackupError(f"unexpected entry under users/: {entry.name}")
            fs_accounts.add(entry.name)
    expected = set(accounts)
    if fs_accounts != expected:
        raise BackupError(f"account mismatch between database and data dir (missing={len(expected - fs_accounts)}, extra={len(fs_accounts - expected)})")
    for aid in sorted(expected):
        home = users_dir / aid / "home.git"
        require_dir(home, f"account repository for {aid}", must_exist=True)
        base = ["git", "-c", f"core.hooksPath={os.devnull}", "-c", "core.fsmonitor=false", "--git-dir", str(home)]
        if run_cmd([*base, "rev-parse", "--is-bare-repository"], g_env, runner).strip() != "true":
            raise BackupError(f"not a bare Git repository: {home}")
        run_cmd([*base, "fsck", "--full", "--strict"], g_env, runner)


def check_dump_toc(dump_path: pathlib.Path, env: Mapping[str, str], runner: Runner) -> set[str]:
    tables: set[str] = set()
    data: set[str] = set()
    for line in run_cmd(["pg_restore", "--list", str(dump_path)], env, runner).splitlines():
        if not (m := TOC_ENTRY.match(line.strip())):
            continue
        kind, schema, name = m.group(1), m.group(2).strip('"'), m.group(3).strip('"')
        if kind not in ("TABLE", "TABLE DATA") or schema != "public" or name not in POKETTO_TABLES:
            raise BackupError(f"dump contains foreign or unsupported entry: {kind} {schema}.{name}")
        if kind == "TABLE":
            tables.add(name)
        else:
            if name in EXCLUDED_TABLES:
                raise BackupError(f"dump must not include table data for ephemeral table: {name}")
            data.add(name)
    if not {"poketto_users", "poketto_sessions"}.issubset(tables):
        raise BackupError("dump is missing core Poketto Go table definitions")
    if data != tables.difference(EXCLUDED_TABLES):
        raise BackupError("dump does not contain exactly the expected durable table data")
    return tables


def cleanup_new_dir(path: pathlib.Path) -> None:
    def _unprotect(func: Callable[..., Any], p: str, _exc: Any) -> None:
        try:
            os.chmod(p, 0o700)
            func(p)
        except OSError:
            pass
    shutil.rmtree(path, **({"onexc": _unprotect} if sys.version_info >= (3, 12) else {"onerror": _unprotect}))


def backup(
    data_dir: pathlib.Path, backup_dir: pathlib.Path,
    environ: Mapping[str, str] | None = None, runner: Runner = subprocess.run,
) -> dict[str, Any]:
    data_dir, backup_dir = pathlib.Path(os.path.abspath(data_dir)), pathlib.Path(os.path.abspath(backup_dir))
    raw = os.environ if environ is None else environ
    pg_env, g_env = build_pg_env(raw), build_git_env(raw)
    require_dir(data_dir, "data directory", must_exist=True)
    require_dir(backup_dir, "backup directory", must_exist=False)
    check_no_overlap(data_dir, backup_dir)
    tables, accounts = inspect_poketto_db(pg_env, runner)
    dirs, files = scan_tree(data_dir)
    check_accounts_tree(data_dir, accounts, g_env, runner)

    mkdir_private(backup_dir)
    try:
        out_data = backup_dir / "data"
        mkdir_private(out_data)
        for rel in sorted(dirs, key=lambda d: (d.count("/"), d)):
            mkdir_private(out_data.joinpath(*rel.split("/")))
        manifest_files = []
        for rel in files:
            parts = rel.split("/")
            size, digest = stream_file(data_dir.joinpath(*parts), out_data.joinpath(*parts))
            manifest_files.append({"path": rel, "size": size, "sha256": digest})
        dump_path = backup_dir / "db.dump"
        run_cmd(
            ["pg_dump", "-w", "-F", "c", "--no-owner", "--no-privileges", "--strict-names",
             *[f"--table=public.{t}" for t in sorted(tables)],
             *[f"--exclude-table-data=public.{t}" for t in EXCLUDED_TABLES if t in tables],
             "-f", str(dump_path)],
            pg_env, runner,
        )
        if check_dump_toc(dump_path, pg_env, runner) != tables:
            raise BackupError("dump table definitions do not match the source database")
        if os.name != "nt":
            os.chmod(dump_path, 0o600)
        db_size, db_sha = stream_file(dump_path)
        manifest = {
            "format_version": 1, "app": "poketto-go",
            "created_at": dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "accounts": accounts, "excluded_table_data": [f"public.{t}" for t in EXCLUDED_TABLES],
            "database": {"path": "db.dump", "format": "custom", "size": db_size, "sha256": db_sha},
            "dirs": dirs, "files": manifest_files,
        }
        mpath = backup_dir / "manifest.json"
        with os.fdopen(os.open(mpath, os.O_WRONLY | os.O_CREAT | os.O_EXCL | O_BIN, 0o600), "wb") as mf:
            mf.write((json.dumps(manifest, indent=2, sort_keys=True) + "\n").encode("utf-8"))
        if os.name != "nt":
            os.chmod(mpath, 0o600)
        return manifest
    except BaseException:
        cleanup_new_dir(backup_dir)
        raise


def load_and_verify_backup(
    backup_dir: pathlib.Path, staged_dump: pathlib.Path,
    pg_env: Mapping[str, str], g_env: Mapping[str, str], runner: Runner,
) -> tuple[list[str], list[str], dict[str, tuple[int, str]]]:
    require_dir(backup_dir, "backup directory", must_exist=True)
    top = {e.name: pathlib.Path(e.path) for e in os.scandir(backup_dir)}
    if set(top) != {"manifest.json", "db.dump", "data"} or any(is_link(p) for p in top.values()):
        raise BackupError("backup directory must contain only real manifest.json, db.dump, and data/")
    try:
        m = json.loads((backup_dir / "manifest.json").read_text(encoding="utf-8"))
    except (OSError, UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise BackupError(f"invalid manifest.json: {exc}") from exc
    if not isinstance(m, dict) or m.get("format_version") != 1 or m.get("app") != "poketto-go":
        raise BackupError("unsupported or invalid backup manifest")
    accounts, db, raw_dirs, raw_files = m.get("accounts"), m.get("database"), m.get("dirs"), m.get("files")
    if (not isinstance(accounts, list)
            or any(not isinstance(a, str) or not HEX32.fullmatch(a) for a in accounts)
            or len(accounts) != len(set(accounts))):
        raise BackupError("manifest accounts list is invalid")
    if (not isinstance(db, dict) or db.get("path") != "db.dump" or db.get("format") != "custom"
            or type(db.get("size")) is not int or db["size"] < 0 or not isinstance(db.get("sha256"), str) or not HEX64.match(db["sha256"])):
        raise BackupError("manifest database metadata is invalid")
    if not isinstance(raw_dirs, list) or not isinstance(raw_files, list):
        raise BackupError("manifest dirs/files must be lists")

    dirs, seen, expected_files = [safe_rel_path(d) for d in raw_dirs], set(), {}
    for d in dirs:
        if d.lower() in seen:
            raise BackupError(f"duplicate or colliding manifest dir: {d}")
        seen.add(d.lower())
    for item in raw_files:
        if not isinstance(item, dict):
            raise BackupError("invalid file entry in manifest")
        rel, sz, sha = safe_rel_path(item.get("path")), item.get("size"), item.get("sha256")
        if type(sz) is not int or sz < 0 or not isinstance(sha, str) or not HEX64.match(sha) or rel.lower() in seen:
            raise BackupError(f"invalid or colliding manifest file entry: {rel}")
        seen.add(rel.lower())
        expected_files[rel] = (sz, sha)

    data_src = backup_dir / "data"
    require_dir(data_src, "backup data directory", must_exist=True)
    if (sorted(dirs), sorted(expected_files)) != scan_tree(data_src):
        raise BackupError("backup data directory does not match manifest file/directory list")
    if stream_file(backup_dir / "db.dump", staged_dump) != (db["size"], db["sha256"]):
        raise BackupError("checksum mismatch for db.dump")
    for rel, expected in expected_files.items():
        if stream_file(data_src.joinpath(*rel.split("/"))) != expected:
            raise BackupError(f"checksum mismatch for data/{rel}")
    check_dump_toc(staged_dump, pg_env, runner)
    check_accounts_tree(data_src, accounts, g_env, runner)
    return accounts, sorted(dirs), expected_files


def restore(
    backup_dir: pathlib.Path, data_dir: pathlib.Path,
    environ: Mapping[str, str] | None = None, runner: Runner = subprocess.run,
) -> dict[str, Any]:
    backup_dir, data_dir = pathlib.Path(os.path.abspath(backup_dir)), pathlib.Path(os.path.abspath(data_dir))
    raw = os.environ if environ is None else environ
    pg_env, g_env = build_pg_env(raw), build_git_env(raw)
    require_dir(data_dir, "destination data directory", must_exist=False)
    check_no_overlap(backup_dir, data_dir)
    with tempfile.TemporaryDirectory(prefix=".poketto-restore-", dir=data_dir.parent) as staging:
        staged_dump = pathlib.Path(staging) / "db.dump"
        accounts, dirs, expected_files = load_and_verify_backup(backup_dir, staged_dump, pg_env, g_env, runner)
        check_db_empty(pg_env, runner)

        data_src = backup_dir / "data"
        mkdir_private(data_dir)
        try:
            for rel in sorted(dirs, key=lambda d: (d.count("/"), d)):
                mkdir_private(data_dir.joinpath(*rel.split("/")))
            for rel, expected in sorted(expected_files.items()):
                parts = rel.split("/")
                if stream_file(data_src.joinpath(*parts), data_dir.joinpath(*parts)) != expected:
                    raise BackupError(f"backup file changed during restore: {rel}")
            check_accounts_tree(data_dir, accounts, g_env, runner)
        except BaseException:
            cleanup_new_dir(data_dir)
            raise

        try:
            run_cmd(
                ["pg_restore", "-w", "--single-transaction", "--exit-on-error",
                 "--no-owner", "--no-privileges", "-d", pg_env["PGDATABASE"], str(staged_dump)],
                pg_env, runner,
            )
            tables, restored_accounts = inspect_poketto_db(pg_env, runner)
            if restored_accounts != sorted(accounts):
                raise BackupError("restored poketto_users accounts do not match manifest")
            for tbl in EXCLUDED_TABLES:
                if tbl in tables and psql_lines(f"SELECT count(*) FROM public.{tbl}", pg_env, runner) != ["0"]:
                    raise BackupError(f"restored {tbl} is not empty")
        except (BackupError, OSError, KeyboardInterrupt) as exc:
            # Once pg_restore starts, even a client-side error can follow a commit.
            reason = "restore interrupted" if isinstance(exc, KeyboardInterrupt) else str(exc)
            raise BackupError(f"{reason}; verified files were kept at {data_dir}. Inspect the target database before retrying.") from exc
        return {"accounts": restored_accounts, "files": len(expected_files), "dirs": len(dirs)}


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(
        prog="backup.py",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        description=(
            "Offline backup and restore for Poketto Go (PostgreSQL + data directory).\n\n"
            "Run OFFLINE only: stop all Poketto Go writers first while PostgreSQL stays running.\n"
            "Set explicit PGHOST, PGPORT, PGUSER, and PGDATABASE environment variables\n"
            "(.pgpass / pgpass.conf is supported; never pass DSNs on the command line).\n\n"
            "Trust model: restore only backups you created and trust. pg_restore executes\n"
            "SQL from db.dump and git fsck reads local repository metadata."
        ),
    )
    sub = p.add_subparsers(dest="command", required=True)
    b = sub.add_parser("backup", help="Back up Poketto Go database and data tree to a new private directory.")
    b.add_argument("--data-dir", required=True, type=pathlib.Path, help="Existing Poketto Go data directory.")
    b.add_argument("--backup-dir", required=True, type=pathlib.Path, help="New destination directory for the backup.")
    r = sub.add_parser("restore", help="Verify and restore a backup into a new data dir and fresh empty database.")
    r.add_argument("--backup-dir", required=True, type=pathlib.Path, help="Existing Poketto Go backup directory.")
    r.add_argument("--data-dir", required=True, type=pathlib.Path, help="New destination Poketto Go data directory.")
    args = p.parse_args(argv)
    try:
        if args.command == "backup":
            m = backup(args.data_dir, args.backup_dir)
            print(f"Backup complete: {args.backup_dir} ({len(m['accounts'])} accounts, {len(m['files'])} files)")
        else:
            info = restore(args.backup_dir, args.data_dir)
            print(f"Restore complete: {args.data_dir} ({len(info['accounts'])} accounts, {info['files']} files)")
        return 0
    except (BackupError, OSError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
