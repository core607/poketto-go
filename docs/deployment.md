# Deploy a trusted pilot

[Simplified Chinese](deployment.zh.md)

Run the pilot on a dedicated Linux x86-64 host for one owner or a small group of trusted testers. Restrict ingress with a VPN or source allowlist. Anyone admitted can read published works. Keep the Java deployment, credentials, jobs and storage separate.

## Install the verified package

Select a successful [Quality checks](../.github/workflows/check.yml) **push to `main`** for the exact reviewed commit. Within three days, download and unzip its `poketto-linux-amd64-<full-commit-SHA>` artifact. Check the repository, event, commit and run result before trusting the files. The included checksum detects transfer errors. A pull-request build is unsuitable for deployment.

From the download directory, verify and extract into a new release directory.

```sh
sha256sum --check --strict poketto-linux-amd64.tar.gz.sha256
mkdir release
tar -xzf poketto-linux-amd64.tar.gz -C release
```

The [package](../scripts/package-web.sh) includes `poketto`, `poketto-tools` and the standalone `web/` runtime with public assets and `.next/static`. Install Node.js 24.19.0 and Git on the host. Keep the matching reviewed source checkout for backup tools. The [release check](../scripts/test-web-release.sh) uses a disposable database and is unsuitable for a live pilot.

Before changing the profile name, socket or storage root, stop new requests and drain working copies with the old configuration. Wait until the cleanup ledger `poketto_agent_copies` is empty. A different profile cannot remove those volumes.

## Automatic deployment to two nodes

The optional [Deploy pilot workflow](../.github/workflows/deploy.yml) runs after a successful Quality checks push to the current tip of `main`. It pairs that run's Linux package with the [Sandcrab version and checksum](../.github/ci/sandcrab-release.txt) used by native integration. The version must match the Go SDK in `go.mod`. A new Sandcrab release takes effect when its pin update passes these checks on `main`.

Restrict the `production` environment to `main`. For each configured node, `PRIMARY` (application and local execution) or `SECONDARY` (remote execution), set three environment secrets with that prefix and the suffixes `_TARGET` (user@host), `_SSH_KEY` (dedicated private key) and `_HOST_KEY` (verified known_hosts entry). Restrict each key to a preinstalled updater on port 22. Disable forwarding and interactive access. Set the repository variable `POKETTO_DEPLOY_ENABLED=true` only after rehearsing recovery on the configured hosts.

The [client](../scripts/deploy.py) requires the application and `poketto-tools-linux-amd64-<full-commit-SHA>` artifacts from the same run. It verifies that the tool matches the copy inside the application package. Each host verifies its own original ZIP against GitHub's artifact digest. The primary receives the application and Sandcrab. The secondary receives the tool and may reuse the exact Sandcrab version after verifying its cached checksum. If staging from cache fails, the client sends the tool and Sandcrab together once.

The primary needs all three SSH secrets. Set `POKETTO_SECONDARY_MODE` to `off` for a primary-only installation, `optional` for a best-effort secondary, or `required` for coordinated activation (the default). With no secondary secrets, optional mode behaves like off. Configure all three together. Keep host identity checks enabled.

Install compatible receivers before enabling either new mode. In optional mode the primary receives `quiesce SHA optional` and `activate SHA optional`. A skipped or unreachable secondary changes the remaining primary requests to `off`. The primary must withhold new placements on that node, retain its socket and route for existing workspaces and verify its version, profile and guest tool before readmission. Rollback must be able to restore the primary independently. Check the secondary separately after an unconfirmed activation. Never replay an uncertain command on another node.

Stage before closing traffic. Drain workspaces before changing storage, execution tools or the service. A receiver can retain an unchanged verified provider and tool for application-only updates. Keep the operator's provider limits in the host profile. Check the database, files and application before reopening traffic.

If required staging fails, the current installation stays live. If quiescing or activation fails before admission, the client requests rollback on the secondary and then the primary. On a failed final activation call, the client checks the primary's status for the revision. Only `withheld` permits rollback. It accepts `admitted` as success and stops for operator review on any other response or lost connection. Host updaters must track the active revision, handle disconnections and refuse recovery that could discard accepted writes.

Check both host logs and deployment states after an interruption. To retry, run Deploy pilot from `main` with the original successful Quality checks `run_id` while that commit is still current and its package is available.

## Application and storage

Supervise two unprivileged processes with `release/` as their working directory. Start `HOSTNAME=127.0.0.1 PORT=3188 NODE_ENV=production node web/server.js` under a separate identity with no application credentials, data access or environment files. Route external traffic only to Go through the HTTPS proxy. Start `./poketto` with a trusted Git executable on PATH and the settings below. Only Go needs access to the private data directory on a local filesystem supporting hard links. Run one Go writer. Keep service accounts, database, proxy and backup directories under operator control.

Create a dedicated PostgreSQL 17 database with no unrelated objects. Give the application a non-superuser role with the rights to create and own its tables in `public`. The application initializes the schema at startup. Bind PostgreSQL and the application listener to loopback for this installation. For systemd, put configuration in a root-owned Go service `EnvironmentFile` with mode `0600` outside both the data directory and the checkout. Take an offline backup before upgrading. If an upgrade changes storage, roll back both services and the matching database and data directory together. [Application entry point](../cmd/poketto/main.go)

| Variable | Pilot setting |
| --- | --- |
| `POKETTO_PUBLIC_URL` | Canonical HTTPS origin, for example `https://notes.example.net`. Use the same host and explicit port, if any, at the proxy. |
| `POKETTO_WEB_URL` | `http://127.0.0.1:3188`. Use an HTTP loopback IP and port without a trailing slash. Unset for the Go template interface. |
| `POKETTO_REGISTRATION` | Use `closed` after onboarding. Unset or `open` allows registration. Other values prevent startup. |
| `POKETTO_ADDR` | Loopback IP and port, for example `127.0.0.1:8787`. |
| `POKETTO_DATA_DIR` | Absolute path to a private writable directory, for example `/var/lib/poketto-go`. |
| `DATABASE_URL` | DSN for this dedicated database. Supply credentials through the protected environment. |
| `POKETTO_STEAM_API_KEY` | Enables live Steam linking and private background sync. The demo works offline. The server checks for due links at startup and every five minutes, reading up to 32 serially per pass with a three-second pause. Each live link is due again after 30 minutes. Failed reads keep the previous snapshot and back off for 5 to 80 minutes. A provider rate limit ends the pass. Manual refresh shares the 30-second cooldown. |
| `POKETTO_SB_SAVES` | Set to `on` for `sb` input refreshes, image reads, saves and drafts. Requires workspace storage, the native toolbox and an offline profile with host calls enabled. Otherwise commands can only process preloaded snapshots and local files. |
| `POKETTO_COPY_STORAGE` | Running `repo_exec` commands requires `on` and a dedicated Sandcrab installation with native storage. The node grants the default byte and inode limits. Poketto records the actual grant to check the volume identity during cleanup. Use a separate empty scratch store on restore. The collector retries interrupted deletions at startup and every minute. |
| `POKETTO_SANDCRAB_SOCKET` and `POKETTO_SANDCRAB_PROFILE` | Optional absolute Unix socket path and profile name. Set both for the default single node. |

### Registration and admission

For an operator-run Bot, register a dedicated account through the ordinary onboarding flow. Verify its immutable account ID and set `poketto_users.is_bot` for that ID before publishing. The default is false. The flag labels the account and grants no permissions. Members cannot edit it through a profile or agent.

Open registration only behind the pilot ingress policy. After creating the intended accounts, set `POKETTO_REGISTRATION=closed` and restart Go. This disables account creation through both `/register` and `/api/register`. Existing logins and guest access to public content continue.

If the edge requires a signed-in browser, forward its cookie and original Host to `GET /api/admission`. Admit only on 204. A missing or expired session returns 401. Fail closed on verification errors. Keep the login page, its assets, `/api/session` and `/api/login` reachable to admitted guests. MCP uses bearer authentication. An HTML page can return 200 while displaying a sign-in prompt.

With `POKETTO_PUBLIC_URL` configured, OAuth issues tokens for that HTTPS origin's exact `/mcp` resource. Route GET requests for `/.well-known/oauth-protected-resource`, `/.well-known/oauth-protected-resource/mcp`, `/.well-known/oauth-authorization-server` and `/oauth/authorize` and POST requests for `/oauth/register` and `/oauth/token` directly to Go without a browser login gate. Preserve the `/agents?oauth=…` query through sign-in. Keep session and CSRF checks for consent writes. Rate-limit by address at ingress. Application limits also count the immediate peer, which clients behind a proxy share. Keep OAuth parameters, responses and callback URLs out of logs.

## HTTPS proxy

Place this example in the Nginx `http` context. Replace the hostname and certificate paths and install the pilot ingress policy before starting traffic. The proxy preserves the incoming `Host`. The application also checks it against `POKETTO_PUBLIC_URL`, marks browser session cookies `Secure`, and checks the `Origin` of MCP requests when present. [HTTP boundaries](../internal/site/site.go) and [MCP authentication](../internal/site/agents.go)

```nginx
map $uri $poketto_auth_key {
    default "";
    /login $binary_remote_addr;
    /register $binary_remote_addr;
    /api/login $binary_remote_addr;
    /api/register $binary_remote_addr;
}
map $uri $poketto_work_key {
    default "";
    /mcp $binary_remote_addr;
    /oauth/register $binary_remote_addr;
    /oauth/authorize $binary_remote_addr;
    /oauth/token $binary_remote_addr;
    /save $binary_remote_addr;
    /api/notes/save $binary_remote_addr;
    /api/steam/refresh $binary_remote_addr;
    /api/steam/achievements $binary_remote_addr;
    /steam/callback $binary_remote_addr;
    /steam/refresh $binary_remote_addr;
}
limit_req_zone $poketto_auth_key zone=poketto_auth:10m rate=10r/m;
limit_req_zone $poketto_work_key zone=poketto_work:10m rate=60r/m;

server {
    listen 443 ssl;
    server_name notes.example.net;
    ssl_certificate /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;
    access_log off;
    error_log /var/log/nginx/poketto-error.log crit;

    if ($http_host != "notes.example.net") { return 421; }

    client_max_body_size 66m;
    limit_req_status 429;
    location / {
        limit_req zone=poketto_auth burst=6 nodelay;
        limit_req zone=poketto_work burst=12 nodelay;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 95s;
        proxy_pass http://127.0.0.1:8787;
    }
}
```

The limits in this example apply to each direct client IP. If another trusted proxy sits in front, configure verified client IP resolution before relying on them. Keep proxy error logs private with short retention. Keep request bodies, cookies, authorization headers, and Steam callback query strings out of logs and tracing. Give agent bearer keys only to trusted clients, grant only the required scopes, and revoke unused keys in Poketto. Published attachments and posts are reachable through their public links by everyone admitted to the pilot. [Public routes](../internal/site/api_community.go)

## Optional offline execution

The application reserves up to 8 MiB for initial inputs and 4 MiB for captured files per command. A reused workspace only needs the command manifest and guide for input. The process shares a 64 MiB reservation budget by default. Set `POKETTO_MCP_BUFFER_MIB` to 12–65536 to adjust it. This bounds planned buffer space. Sandcrab controls execution slots and queues.

Use the official Sandcrab `v0.7.0` release on a Linux host with systemd and cgroup v2. Use a dedicated profile and restrict its Unix socket to the Poketto service identity. Run guest commands as an unprivileged user. Mount only the read-only guest runtime and required tools. Keep application data, sockets, database access, and secrets outside guest mounts. Configure `network = "none"` and `host_calls = false` by default. A dedicated staging profile must instead set `host_calls = true` when `POKETTO_SB_SAVES=on`. Keep finite CPU, memory, process, temporary disk, transfer, output, and time limits. The Sandcrab Go SDK verifies the release, session and file capabilities, and offline profile before opening a session. It handles transfers, command admission and cleanup. Poketto authorizes paths and decides whether a staged save can be committed. [Application requirements](../internal/sandbox/sandbox.go) and [tested profile](../scripts/test-sandcrab-release.sh)

Set `reduce_host_metadata = true` on both offline profiles. Guests see an empty, read-only `/proc`. The kernel denies `uname` and `sysinfo` with `EPERM`. Test tools that depend on these interfaces before rollout. The guest still shares the host kernel.

Group descriptions require a compatible Sandcrab release on every node. Older launchers reject the entire manifest. Upgrade the nodes before enabling grouped help and revert the manifest producer before downgrading the launcher.

Pause workspace admissions and drain active commands before switching the CLI. Update `poketto-tools` on every execution node and the application as one release. Roll both back together before resuming. Migrate client scripts to the [grouped commands](agents.md); never change the command text on a retry with the same operation ID.

The archive includes `poketto-tools`. Install it as an executable in the profile's read-only tools directory before opening the pilot. Only the guest needs that executable. Sandcrab supplies the native `sb` binary. Keep the matching `sandcrab-native`, `sandcrab-agent`, `sb` and `bwrap` binaries alongside the service. Verify the pinned archive and a real [agent command](../.github/workflows/sandcrab.yml) after installation.

### Optional node routing on Linux

Stop new commands and let the current mode collect every workspace before switching modes. Unset the single socket and profile, and set `POKETTO_COPY_STORAGE=on`. Precreate a dedicated persistent local directory owned by the Poketto service account with mode 0700, hard links and directory sync. All processes must share it.

```sh
export POKETTO_SANDCRAB_STATE=/var/lib/poketto-routes
export POKETTO_SANDCRAB_NODES='[{"id":"a","socket":"/run/a.sock","profile":"tools"},{"id":"b","socket":"/run/b.sock","profile":"tools"}]'
```

Enable reduced host metadata on every node and apply the offline and Host Call settings above. Each socket must reach a dedicated local daemon or a `sandcrab-link` client with mutual authentication and a pinned peer on a private network. Never expose, load balance or repoint it. Startup tolerates offline nodes. To stop new placements, add `"drain":true` to that entry and restart all Poketto processes. Keep its ID, socket and profile until cleanup finishes.

An offline node blocks its existing workspaces. Cleanup retries on that node. If a command outcome is unknown, inspect files and private history before taking action. Never replay automatically. For recurring cleanup warnings, check the nodes and route directory. Failed placement can leave an unbound cleanup record requiring manual reconciliation. Stop execution if route state is lost. Never guess where a volume lives. The backup below excludes workspaces, so use a fresh route directory and empty scratch stores on restore.

## Backup and restore

Use Python 3, Git, and PostgreSQL-compatible `psql`, `pg_dump`, and `pg_restore` on PATH. Stop every Poketto writer and leave PostgreSQL running. Confirm that the selected database and data directory belong to the same installation. Set the four `PG*` variables below for the backup CLI. Provide the password through an owner-readable `.pgpass` file with mode `0600`. The backup destination must be new, with an existing private parent outside the data tree. [Backup CLI](../scripts/backup.py) and [storage boundary](../notes/implemented/2026-12-14-personal-storage.md)

```sh
export PGHOST=127.0.0.1 PGPORT=5432 PGUSER=poketto PGDATABASE=poketto_go_pilot
backup="/srv/poketto-backups/pilot-$(date -u +%Y%m%dT%H%M%SZ)"
python3 scripts/backup.py backup --data-dir /var/lib/poketto-go --backup-dir "$backup"
```

Keep the entire backup directory together. It contains the database dump, Git histories, uploaded originals, and a checksum manifest. Encrypt and restrict stored copies. Store the supervisor configuration and deployment secrets separately. Restore only a trusted backup that you created. The manifest detects damaged files, and `pg_restore` executes SQL from the dump.

Create a fresh, empty target database and choose a new data directory. Set `PGHOST`, `PGPORT`, `PGUSER`, and `PGDATABASE` for the target. Set `backup` to the chosen backup directory. Run as the intended service identity or ensure it owns the restored data. [Restore CLI](../scripts/backup.py)

```sh
export PGHOST=127.0.0.1 PGPORT=5432 PGUSER=poketto PGDATABASE=poketto_go_restore
python3 scripts/backup.py restore --backup-dir "$backup" --data-dir /var/lib/poketto-go-restored
```

Treat a failed restore as an unusable target and retry with a fresh database and directory. The restored account data is available after a new login. Browser sessions, agent keys, OAuth grants and tokens, temporary working-copy records, operation receipts, and pending Steam authentication data are excluded from the dump. Reissue the agent keys you still need. Start with the restored database and data directory as a pair, verify them at a restricted origin, and switch traffic only after they pass. Retain the original pair for rollback.

## Acceptance before admitting testers

- Run `nginx -t`. At the pilot origin, check the TLS certificate, wrong-host rejection, and `Secure` session cookie. Check that the configured limits return 429 when exceeded. Check that unauthenticated `/mcp` requests return 401 and scoped client requests work.
- Check `/welcome` and its styles and images through the HTTPS gateway. Verify `/api/admission` before and after login. With registration closed, confirm both account creation routes reject new users. Run [automated browser checks](../README.md#browser-checks) only against a disposable instance.
- With disposable accounts, save and restore a note with an image, confirm cross-account denial, then preview, publish, and withdraw a snapshot. In a guest session, confirm that withdrawing the post also removes access to its public images.
- If Steam is enabled, verify consented linking and preview before publication. If Sandcrab is enabled, save a selected sandbox result as a private note and check that a failed run leaves nothing saved.
- Rehearse backup and restore into an isolated PostgreSQL database and fresh data directory. Verify account login, an old note revision and its image, a published snapshot, and rejection of a previously issued agent key before switching traffic.
