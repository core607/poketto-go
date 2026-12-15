# Poketto Go

[简体中文](README.zh.md) · [Product](docs/product.md) · [Architecture](docs/architecture.md) · [Decisions and proposals](notes/README.md) · [Java design history](history/README.md)

Poketto is a community for discovering writers and their work. Read published works in Discover. Sign in to write private notes, collect photos or ask your own AI to prepare a game showcase. The interface is in Simplified Chinese.

This independent development build uses a fresh database and data directory. Keep the Java deployment and its accounts, files and credentials separate. The default instance is local. Read the [pilot deployment and recovery guide](docs/deployment.md) before inviting friends.

## First visit

- Write a note or add photos from the album. Open the note to restore a version or preview a publication. Select each image you want to include in public.
- Open the built-in game showcase. Start with a fictional offline demo, or configure `POKETTO_STEAM_API_KEY` on the host and link your own account through Steam sign-in. Manually refresh the visible library and recent activity. Look up achievements per game. Missing data stays unknown. The library cannot establish purchase dates.
- Open the personal AI settings. Issue a 90-day key for a Streamable HTTP client. Use the displayed `/mcp` address and bearer token. The token appears once. Keep it out of chat. The client must be able to reach the host. You can adjust or revoke each key later.
- Grant access to the current Steam connection and showcase drafts. Try “Pick three games I played recently and prepare a showcase without my hours.” Review the selection and explicitly confirm publication. A new connection requires a new grant. Disconnecting leaves existing publications intact.
- Open My Profile for your standard community page (`/u/<username>`). Select Share Card to preview the default design. Confirm once to make it public and copy its `/world/<username>` link. Stop sharing to turn off the card while keeping the community page and published works available.
- Edit your profile to customize the card’s introduction, theme and layout. Include all current and future original publications automatically or handpick and order them. Reposts stay on the community page. A curated card does not hide other publications from the community.
- Discover supports latest and following feeds, comments and private bookmarks. Note authors can independently disable attributed reposts or adaptations. A remix creates a private copy with source credit. Withdrawal cannot erase existing copies.

## Personal AI tools

The client can inspect `access`, read and explicitly save Markdown with `notebook`, inspect playtime and achievements or arrange games with `showcase` and propose a profile and card design using `profile_draft`. Publication requires browser confirmation. Only an authorized client on a host configured with Linux Sandcrab can use `repo_exec`. Offline commands discard changes unless an explicit output is selected and the run succeeds. All other tools work on Windows.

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

Use a trusted development machine and browser profile. The server uses local HTTP. Other services on the same hostname can receive browser cookies across ports. Files are readable to the host operator. Use a restricted HTTPS pilot for any shared access.

## Try it

1. Register a username of 3–32 ASCII letters, digits, underscores or hyphens, and a password of 10–128 UTF-8 bytes. Usernames ignore case. Sessions expire after seven days. Signing out revokes the current session.
2. Create a note, add an image and save. Enter an optional one-line version message. Title and message each allow 200 characters. The body allows 1 MiB and displays as plain text.
3. Edit the text, remove the image and save again. Open version history, select the first version and restore. The third version brings back both text and image. A stale edit returns a conflict. Copy the draft before opening the latest version.
4. Sign out and register another account. Its notebook starts empty. A private link from the first account cannot open the note or image.

A note can include eight PNG, JPEG or GIF originals, each up to 8 MiB and 20 million pixels. The server checks image dimensions and decoding, including the first frame of a GIF. Original bytes and metadata are retained.

## Data and recovery

PostgreSQL holds account IDs, salted Argon2id password hashes, session and key digests, Steam snapshots, profile data, public works and community interactions. Under `users/<account-id>/` in the data directory, `home.git` stores Markdown with JSON front matter and `media/<sha256>` stores the original images. Removing an attachment preserves earlier versions. A failed write can leave an unused directory or original. No automatic pruning runs.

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
python3 -m unittest discover -s scripts -p test_backup.py
```

Formatting should print no paths. Without the test URL the database and [HTTP workflow](internal/site/site_test.go) tests skip. [Linux CI](.github/workflows/check.yml) also runs the race detector. The `quality` check requires both the Go and backup checks and the separate [native Sandcrab integration](.github/workflows/sandcrab.yml). Ordinary tests skip live Sandcrab. Backup checks require Python 3.10 or later. With PyYAML installed, `python3 scripts/test_ci.py` checks the workflow and backup tests together.

The [weekly recovery drill](.github/workflows/recovery.yml) runs independently with synthetic data. To repeat it, set `PGHOST`, `PGPORT` and `PGUSER` for a disposable cluster with database creation rights. With Python, Git and matching PostgreSQL tools on PATH, run `go test -tags recovery -count=1 -run '^TestOfflineRecovery$' -v ./internal/site`.
