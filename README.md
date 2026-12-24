# Poketto Go

[简体中文](README.zh.md) · [Product](docs/product.md) · [Architecture](docs/architecture.md) · [Decisions and proposals](notes/README.md) · [Java design history](history/README.md)

Poketto is a community for discovering writers and their work. Read published works in Discover. Sign in to write private notes, collect photos or ask your own AI to prepare a game showcase. The interface is in Simplified Chinese.

This independent development build uses a fresh database and data directory. Keep the Java deployment and its accounts, files and credentials separate. The default instance is local. Read the [pilot deployment and recovery guide](docs/deployment.md) before inviting friends.

## First visit

- Browse Discover or finish a daily selection of up to eight works. Search by work, creator or game. Open an author's page to see more or follow them. Signed-in readers can like, comment, bookmark privately and check their inbox.
- A **Bot** badge beside a name identifies an account operated by the site for automated or simulated posts. The label follows that account across the community and its share card.
- Choose Create to write a Markdown note, arrange an album, turn text into a melody or build a game picker from a list. Save privately, then preview the publication. Select the images to share and decide whether to join the community topic.
- Note authors can allow attributed reposts and adaptations independently. A repost links to the original. An adaptation creates a private copy with source credit. Withdrawal hides the original and reposts but cannot erase existing copies.
- Try a game showcase with the fictional demo. With `POKETTO_STEAM_API_KEY` configured on the host, sign in through Steam to link your own account. Poketto refreshes your visible library and recent activity about every 30 minutes until you disconnect. You can also refresh manually and look up achievements per game. Unknown playtime stays unknown. Library data cannot establish purchase dates. Arrange games, add reviews and choose whether to show playtime. Review before publishing. Refreshes and disconnection leave published showcases intact.
- Your community page (`/u/<username>`) shows public works and reposts. Preview your share card, edit its introduction and choose a theme for both pages. The card can follow all current and future original publications or a handpicked sequence. Confirm sharing to enable `/world/<username>`. Removing works from the card or disabling its link leaves the community page intact.

## Personal AI tools

[Connect your AI](docs/agents.md) from a Streamable HTTP MCP client using browser authorization or a revocable key. Authorize the current Steam connection and showcase drafts, then try “Pick three games I played recently and prepare a showcase without my hours.” A new connection requires a new grant. Only the owner can publish in the browser.

MCP exposes `repo_exec` and `wander`. Hosts without workspace storage support grant checks and public browsing. A Linux Sandcrab service with storage enables one shared workspace per key. Review and save older grants before using workspaces. Original images require explicit read permission.

## Start on Windows

Install Go 1.27, Git, Node.js 24.19.0, npm 12.0.2 and PostgreSQL 17 or 18 with `initdb` and `pg_ctl` on PATH. From the repository root, run in PowerShell 7.2 or later.

```powershell
pwsh -NoProfile -File .\scripts\dev.ps1
```

Open [Poketto](http://127.0.0.1:8787/welcome). Press Ctrl+C to stop. The [launcher](scripts/dev.ps1) builds `bin/poketto.exe` and the standalone Next.js site, then runs Go, Node on port 3188 and a dedicated PostgreSQL cluster on port 55468. Keep `%LOCALAPPDATA%\PokettoGo\dev` private. It holds the data, database and generated database password.

Use `-UseBuild` to reuse existing builds. Rebuild after changing source or assets. `-GoOnly` serves the older Go templates without Node. Start at [registration](http://127.0.0.1:8787/register) in that mode. The community features described here use Next.js.

## Start with your own development database

Build and start Next.js from the repository root in a clean shell without credentials or web environment files. Leave this terminal running.

```sh
cd web
npm ci
npm run build
mkdir -p .next/standalone/.next/static .next/standalone/public
cp -R .next/static/. .next/standalone/.next/static/
cp -R public/. .next/standalone/public/
HOSTNAME=127.0.0.1 PORT=3188 NODE_ENV=production node .next/standalone/server.js
```

In a second terminal at the repository root, create an empty local database under a role that can create tables. The example assumes local authentication. Supply credentials through your PostgreSQL password file if needed.

```sh
createdb -h 127.0.0.1 poketto_go
export DATABASE_URL='postgres://127.0.0.1/poketto_go?sslmode=disable'
export POKETTO_WEB_URL=http://127.0.0.1:3188
go run ./cmd/poketto
```

The server creates its tables on startup. `POKETTO_ADDR` defaults to `127.0.0.1:8787` and requires a loopback IP and port. `POKETTO_DATA_DIR` defaults to `./data`. Use a private local filesystem with hard links and only one trusted service writing these directories. Keep the same data root and database together across restarts.

Use a trusted development machine and browser profile. The server uses local HTTP. Other services on the same hostname can receive browser cookies across ports. Files are readable to the host operator. Use a restricted HTTPS pilot for any shared access.

## Try it

1. Register a username of 3–32 ASCII letters, digits, underscores or hyphens, and a password of 10–128 UTF-8 bytes. Usernames ignore case. Sessions expire after seven days. Signing out revokes the current session.
2. Create a note, add an image and save. Enter an optional one-line version message. Title and message each allow 200 characters. The body allows 1 MiB and supports Markdown. The editor can recover unsaved text in the same tab. Save to retain selected photos.
3. Edit the text, remove the image and save again. Open version history, select the first version and restore. The third version brings back both text and image. A stale edit returns a conflict. Copy the draft before opening the latest version.
4. Sign out and register another account. Its notebook starts empty. A private link from the first account cannot open the note or image.

A note can include eight PNG, JPEG or GIF originals, each up to 8 MiB and 20 million pixels. The server checks image dimensions and decoding, including the first frame of a GIF. Original bytes and embedded metadata are retained, including on images selected for publication.

## Data and recovery

PostgreSQL holds account IDs, salted Argon2id password hashes, session and key digests, Steam snapshots, profile data, public works and community interactions. Under `users/<account-id>/` in the data directory, `home.git` stores Markdown with JSON front matter and `media/<sha256>` stores the original images. Removing an attachment preserves earlier versions. A failed write can leave an unused directory or original. No automatic pruning runs.

Follow the [offline backup and restore procedure](docs/deployment.md#backup-and-restore). A Git copy alone omits images and accounts. No scheduled backup is included.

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
python3 scripts/test_ci.py
python3 scripts/test_web_ci.py
```

Formatting should print no paths. Python checks need Python 3.10+ and PyYAML. Without the test URL, database and [HTTP integration tests](internal/site/site_test.go) skip. Ordinary tests skip live Sandcrab. The [Linux quality check](.github/workflows/check.yml) requires Go race tests, backup and CI checks, [native Sandcrab](.github/workflows/sandcrab.yml) and the [web release job](.github/workflows/web.yml). [Optional AI reports](docs/agent-evaluation.md) are separate.

### Browser checks

Run these commands from `web/`. Point `POKETTO_E2E_URL` at a disposable Go instance serving the production Next.js build with registration open. Tests create users, posts and AI keys. Keep recordings and traces off. Use a separate database and data directory from your personal development instance.

```sh
npm run check
npm test
npx playwright install chromium
POKETTO_E2E_URL=http://127.0.0.1:8787 npm run e2e
```

The [browser suite](web/playwright.config.ts) uses Chromium at 320, 390 and 1440 pixels. To use installed Chrome, set `POKETTO_E2E_CHANNEL=chrome`. In PowerShell set variables with `$env:POKETTO_E2E_URL = 'http://127.0.0.1:8787'` before `npm run e2e`. CI [tests the extracted package](scripts/test-web-release.sh) through Go on port 18796 and rejects skipped or flaky results.

### Recovery drill

The [weekly recovery drill](.github/workflows/recovery.yml) runs independently with synthetic data. To repeat it, set `PGHOST`, `PGPORT` and `PGUSER` for a disposable cluster with database creation rights. With Python, Git and matching PostgreSQL tools on PATH, run `go test -tags recovery -count=1 -run '^TestOfflineRecovery$' -v ./internal/site`.
