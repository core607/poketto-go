# Poketto Go

[简体中文](README.zh.md) · [Decisions and proposals](notes/README.md) · [Java design history](history/README.md)

A small private notebook for a trusted local machine. Register, write a note, attach images and recover any earlier version. Each account gets its own history automatically. You need no Git hosting account. The interface is in Simplified Chinese.

This is an independent development build. Keep the Java application's databases, files and credentials separate. There is no production deployment, account import, publishing, MCP or third-party connection in this build.

## Start on Windows

Install Go 1.27, Git and PostgreSQL 17 or 18 with `initdb` and `pg_ctl` on PATH. From the repository root, run in PowerShell 7.2 or later.

```powershell
pwsh -NoProfile -File .\scripts\dev.ps1
```

Open [Poketto](http://127.0.0.1:8787/register). Press Ctrl+C to stop. The [launcher](scripts/dev.ps1) builds `bin/poketto.exe`, runs a separate loopback PostgreSQL cluster on port 55468 and keeps its files, database and generated database password in `%LOCALAPPDATA%\PokettoGo\dev`. Keep that directory private. Use `-UseBuild` to run an existing binary without compiling. Rebuild after changing code, templates or CSS.

## Start with your own development database

Use an empty, dedicated local PostgreSQL database and a role that can create tables. The example assumes local authentication is configured. Supply credentials through your local PostgreSQL password file if needed.

```sh
createdb -h 127.0.0.1 poketto_go
export DATABASE_URL='postgres://127.0.0.1/poketto_go?sslmode=disable'
go run ./cmd/poketto
```

The server creates its tables on startup. `POKETTO_ADDR` defaults to `127.0.0.1:8787` and requires a loopback IP and port. `POKETTO_DATA_DIR` defaults to `./data`. Use a private local filesystem with hard links and only one trusted service writing these directories. Keep the same data root and database together across restarts.

Use a trusted development machine and browser profile. The server uses local HTTP. Other services on the same hostname can receive browser cookies across ports. Files are readable to the host operator. Do not expose this build through a public proxy.

## Try it

1. Register a username of 3–32 ASCII letters, digits, underscores or hyphens, and a password of 10–128 UTF-8 bytes. Usernames ignore case. Sessions expire after seven days. Signing out revokes the current session.
2. Create a note, add an image and save. Enter an optional one-line version message. Title and message each allow 200 characters. The body allows 1 MiB and displays as plain text.
3. Edit the text, remove the image and save again. Open version history, select the first version and restore. The third version brings back both text and image. A stale edit returns a conflict. Copy the draft before opening the latest version.
4. Sign out and register another account. Its notebook starts empty. A private link from the first account cannot open the note or image.

A note can include eight PNG, JPEG or GIF originals, each up to 8 MiB and 20 million pixels. The server checks image dimensions and decoding, including the first frame of a GIF. Original bytes and metadata are retained.

## Data and recovery

PostgreSQL stores account IDs, salted Argon2id password hashes and session digests. Under `users/<account-id>/` in the data directory, `home.git` stores Markdown with JSON front matter and `media/<sha256>` stores the original images. Removing an attachment preserves earlier versions. A failed write can leave an unused directory or original. No automatic pruning runs.

For a consistent backup, stop writes, back up PostgreSQL and copy the entire data directory together. Restore the matching pair to an isolated instance before relying on it. A Git copy alone omits images and accounts. No scheduled backup is included.

## Verify

Use a separate disposable database with permission to create schemas. Tests create and drop their own schemas. PowerShell users can set `$env:POKETTO_TEST_DATABASE_URL` instead of `export`.

```sh
createdb -h 127.0.0.1 poketto_go_test
export POKETTO_TEST_DATABASE_URL='postgres://127.0.0.1/poketto_go_test?sslmode=disable'
go mod tidy -diff
go run ./cmd/repocheck
gofmt -l cmd internal
go vet ./...
go test -count=1 -v ./...
```

Formatting should print no paths. Without the test URL the database and [HTTP workflow](internal/site/site_test.go) tests skip. [Linux CI](.github/workflows/check.yml) also runs the race detector.
