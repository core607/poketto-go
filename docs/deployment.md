# Deploy a trusted pilot

[Simplified Chinese](deployment.zh.md)

Use a dedicated Linux installation for one owner or a small group of trusted testers. Restrict ingress with a VPN or source allowlist. The browser registration route accepts new accounts, and admitted guests can read explicitly published work. Pilot admission and abuse controls belong at the edge. Keep the original Java deployment and its storage, credentials, and jobs separate. Install and roll back the Go binary manually.

## Application and storage

Build a reviewed commit with Go 1.27. Install the resulting binary under a dedicated, unprivileged service account with a trusted Git executable on its PATH. Run one application process under a service supervisor. Use a private local filesystem that supports hard links for the data directory. Keep the service account, database, proxy, and backup directories under operator control.

```sh
go build -trimpath -o poketto ./cmd/poketto
```

Create a dedicated PostgreSQL 17 database with no unrelated objects. Give the application a non-superuser role with the rights to create and own its tables in `public`. The application initializes the schema at startup. Bind PostgreSQL and the application listener to loopback for this installation. For systemd, put configuration in a root-owned `EnvironmentFile` with mode `0600` outside both the data directory and the checkout. Take an offline backup before upgrading. If an upgrade changes storage, roll back the binary and the matching database and data directory together. [Application entry point](../cmd/poketto/main.go)

| Variable | Pilot setting |
| --- | --- |
| `POKETTO_PUBLIC_URL` | Canonical HTTPS origin, for example `https://notes.example.net`. Use the same host and explicit port, if any, at the proxy. |
| `POKETTO_ADDR` | Loopback IP and port, for example `127.0.0.1:8787`. |
| `POKETTO_DATA_DIR` | Absolute path to a private writable directory, for example `/var/lib/poketto-go`. |
| `DATABASE_URL` | DSN for this dedicated database. Supply credentials through the protected environment. |
| `POKETTO_STEAM_API_KEY` | Optional server-side Steam key. An unset key leaves the demo available and real Steam linking unavailable. |
| `POKETTO_SANDCRAB_SOCKET` and `POKETTO_SANDCRAB_PROFILE` | Optional absolute Unix socket path and profile name. Set both to enable agent execution. |
| `POKETTO_SB_PATH` | Optional path to the verified Sandcrab toolbox file described below. |

## HTTPS proxy

Place this example in the Nginx `http` context. Replace the hostname and certificate paths and install the pilot ingress policy before starting traffic. The proxy preserves the incoming `Host`. The application also checks it against `POKETTO_PUBLIC_URL`, marks browser session cookies `Secure`, and checks the `Origin` of MCP requests when present. [HTTP boundaries](../internal/site/site.go) and [MCP authentication](../internal/site/agents.go)

```nginx
map $uri $poketto_auth_key {
    default "";
    /login $binary_remote_addr;
    /register $binary_remote_addr;
}
map $uri $poketto_work_key {
    default "";
    /mcp $binary_remote_addr;
    /save $binary_remote_addr;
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

The limits in this example apply to each direct client IP. If another trusted proxy sits in front, configure verified client IP resolution before relying on them. Keep proxy error logs private with short retention. Keep request bodies, cookies, authorization headers, and Steam callback query strings out of logs and tracing. Give agent bearer keys only to trusted clients, grant only the required scopes, and revoke unused keys in Poketto. Published attachments and posts are reachable through their public links by everyone admitted to the pilot. [Public routes](../internal/site/community.go)

## Optional offline execution

Use the official Sandcrab `v0.4.0` release on a Linux host with systemd and cgroup v2. Use a dedicated profile and restrict its Unix socket to the Poketto service identity. Run guest commands as an unprivileged user. Mount only the read-only guest runtime and required tools. Keep application data, sockets, database access, and secrets outside guest mounts. Configure `network = "none"` and `host_calls = false`. Keep finite CPU, memory, process, temporary disk, transfer, output, and time limits. The adapter checks the release, session and file capabilities, and offline profile at admission. [Adapter checks](../internal/sandbox/protocol.go) and [tested profile](../scripts/test-sandcrab-release.sh)

For the optional toolbox, use `toolbox/sb.py` from the official `core607/sandcrab` commit `5bd0aa9e76a224197451bdc16d679b961916e9c7`. Verify SHA-256 `d6c5956395d5e7d130baec0ac360236f011c4308171970a2165d5e937e0365c1` and give the application a read-only copy at `POKETTO_SB_PATH`. The application checks the file again at startup. Run the pinned release test with the official archive and checksum on a disposable x86-64 Linux host before enabling execution. Keep execution grants limited to trusted agents and selected inputs. [Release and toolbox pins](../.github/workflows/sandcrab.yml)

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

Treat a failed restore as an unusable target and retry with a fresh database and directory. The restored account data is available after a new login. Browser sessions, agent keys, and pending Steam authentication data are excluded from the dump. Reissue the agent keys you still need. Start with the restored database and data directory as a pair, verify them at a restricted origin, and switch traffic only after they pass. Retain the original pair for rollback.

## Acceptance before admitting testers

- Run `nginx -t`. At the pilot origin, check the TLS certificate, wrong-host rejection, and `Secure` session cookie. Check that the configured limits return 429 when exceeded. Check that unauthenticated `/mcp` requests return 401 and scoped client requests work.
- With disposable accounts, save and restore a note with an image, confirm cross-account denial, then preview, publish, and withdraw a snapshot. In a guest session, confirm that withdrawing the post also removes access to its public images.
- If Steam is enabled, verify consented linking and preview before publication. If Sandcrab is enabled, save a selected sandbox result as a private note and check that a failed run leaves nothing saved.
- Rehearse backup and restore into an isolated PostgreSQL database and fresh data directory. Verify account login, an old note revision and its image, a published snapshot, and rejection of a previously issued agent key before switching traffic.
