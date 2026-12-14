# 部署受信试点

[English](deployment.md)

在独立的 Linux 环境中部署，供单个主人或少量受信测试者使用。使用 VPN 或来源地址白名单限制入口。浏览器注册页允许创建新账号，通过入口限制的访客可以查看用户主动公开的作品。由入口负责试点准入和滥用控制。为 Go 试点使用独立的存储、凭据和任务，隔离原 Java 站点。手动安装或回滚 Go 二进制。

## 应用与存储

用 Go 1.27 从审核过的提交构建。在独立的非特权服务账号下运行，确保其 PATH 上有受信任的 Git。通过服务管理器只运行一个应用进程。数据目录使用支持硬链接的私有本地文件系统。服务账号、数据库、反向代理和备份目录均由运维人员管理。

```sh
go build -trimpath -o poketto ./cmd/poketto
```

创建独立的 PostgreSQL 17 数据库，只存放 Poketto 数据。为应用分配非超级用户角色，使其能在 `public` 中创建并拥有自己的表。应用启动时初始化数据库结构。数据库和应用监听端口仅供本机访问。使用 systemd 时，将配置放在数据目录和代码仓库之外的 `EnvironmentFile` 中，由 root 持有并设为 `0600`。升级前先离线备份。如果升级改变了存储，回滚时将二进制与配套的数据库和数据目录一起恢复。 [应用入口](../cmd/poketto/main.go)

| 环境变量 | 试点配置 |
| --- | --- |
| `POKETTO_PUBLIC_URL` | 规范的 HTTPS 源，例如 `https://notes.example.net`。代理使用相同的主机名，并在配置了显式端口时保留端口。 |
| `POKETTO_ADDR` | 回环 IP 和端口，例如 `127.0.0.1:8787`。 |
| `POKETTO_DATA_DIR` | 私有可写目录的绝对路径，例如 `/var/lib/poketto-go`。 |
| `DATABASE_URL` | 专用数据库的连接串。通过受保护的环境变量提供凭据。 |
| `POKETTO_STEAM_API_KEY` | 可选的服务端 Steam 密钥。留空时仍可使用演示，真实 Steam 连接不可用。 |
| `POKETTO_SANDCRAB_SOCKET` 和 `POKETTO_SANDCRAB_PROFILE` | 可选的 Unix 套接字绝对路径与配置名称。启用代理执行须同时设置。 |
| `POKETTO_SB_PATH` | 可选的 Sandcrab 工具箱路径。按下文校验文件。 |

## HTTPS 反向代理

将示例放入 Nginx 的 `http` 配置段。替换主机名和证书路径，先配置好试点准入规则，再接入流量。代理保留收到的 `Host`。应用会将其与 `POKETTO_PUBLIC_URL` 核对，为浏览器会话 Cookie 设置 `Secure`，并校验 MCP 请求中提供的 `Origin`。 [HTTP 边界](../internal/site/site.go)及 [MCP 身份验证](../internal/site/agents.go)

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

示例按直连客户端 IP 限流。前方如果还有受信代理，先配置可信的客户端 IP 解析，再依赖这些限额。限制代理错误日志的访问权限和保留时间。日志和追踪须排除请求正文、Cookie、授权头及 Steam 回调查询参数。只将代理密钥交给受信客户端，按需授权，并在 Poketto 中撤销闲置密钥。通过试点准入的访客都可以用公开链接打开相应作品和附图。 [公开路由](../internal/site/community.go)

## 可选的离线执行

在使用 systemd 和 cgroup v2 的 Linux 主机上运行官方 Sandcrab `v0.4.0`。使用专用配置，将 Unix 套接字限制给 Poketto 服务身份。来宾命令以非特权用户运行，只以只读方式挂载所需运行环境和工具。来宾挂载范围须排除应用数据、套接字、数据库访问和密钥。设置 `network = "none"` 和 `host_calls = false`。限制 CPU、内存、进程数、临时磁盘、传输量、输出和执行时间。适配器在每次准入时核对发布版本、会话及文件能力和离线配置。 [适配器检查](../internal/sandbox/protocol.go)及[已测试配置](../scripts/test-sandcrab-release.sh)

可选工具箱使用官方 `core607/sandcrab` 提交 `5bd0aa9e76a224197451bdc16d679b961916e9c7` 中的 `toolbox/sb.py`。核对 SHA-256 `d6c5956395d5e7d130baec0ac360236f011c4308171970a2165d5e937e0365c1`，只授予应用读取权限，再通过 `POKETTO_SB_PATH` 指向它。应用启动时会再次校验文件。启用执行前，使用官方归档及校验和在一次性 x86-64 Linux 主机上运行固定版本的发布测试。仅向受信代理开放执行权限，并且只提供选定的输入。 [发布包和工具箱的固定版本](../.github/workflows/sandcrab.yml)

## 备份与恢复

准备 Python 3、Git，以及与 PostgreSQL 版本兼容的 `psql`、`pg_dump` 和 `pg_restore`，确保它们位于 PATH。停止所有 Poketto 写入进程，保持 PostgreSQL 运行。确认所选数据库和数据目录来自同一安装。为备份命令设置下方四个 `PG*` 变量，并用权限为 `0600` 的 `.pgpass` 文件提供密码。备份目录必须尚未创建，且位于数据目录之外已有的私有父目录中。 [备份命令](../scripts/backup.py)及[存储边界](../notes/implemented/2026-12-14-personal-storage.md)

```sh
export PGHOST=127.0.0.1 PGPORT=5432 PGUSER=poketto PGDATABASE=poketto_go_pilot
backup="/srv/poketto-backups/pilot-$(date -u +%Y%m%dT%H%M%SZ)"
python3 scripts/backup.py backup --data-dir /var/lib/poketto-go --backup-dir "$backup"
```

完整保留备份目录，其中包含数据库转储、Git 历史、上传原件和校验清单。备份副本须加密并限制访问。另行保管服务管理器配置和部署密钥。只恢复自己制作且信任的备份。清单可检测文件损坏，`pg_restore` 会执行转储中的 SQL。

创建新的空数据库并选择尚未创建的数据目录。为恢复目标设置 `PGHOST`、`PGPORT`、`PGUSER` 和 `PGDATABASE`。将 `backup` 设为选中的备份目录。以目标服务身份运行，或确保恢复的数据归该服务身份所有。 [恢复命令](../scripts/backup.py)

```sh
export PGHOST=127.0.0.1 PGPORT=5432 PGUSER=poketto PGDATABASE=poketto_go_restore
python3 scripts/backup.py restore --backup-dir "$backup" --data-dir /var/lib/poketto-go-restored
```

恢复失败后的目标不可使用。重试时另建空数据库和新目录。恢复后重新登录即可访问账号数据。转储会排除浏览器会话、代理密钥和未完成的 Steam 身份验证数据。重新签发还需要的代理密钥。将恢复的数据库与数据目录配对启动，先在受限地址验证，再切换流量。保留原来的一对数据以便回滚。

## 开放试点前的验证

- 运行 `nginx -t`。在试点地址核对 TLS 证书、错误主机名拒绝行为和会话 Cookie 的 `Secure` 属性。验证超出限额的请求返回 429。确认未认证的 `/mcp` 请求返回 401，而持有所需授权的客户端可以使用。
- 用一次性账号保存和恢复含附图的笔记，确认其他账号无法访问。随后预览、发布并撤回一份公开快照。以访客身份确认撤回后也无法访问公开附图。
- 启用 Steam 时，验证授权绑定和发布前预览。启用 Sandcrab 时，选择一份沙箱结果保存为私人笔记，再确认失败的运行没有写入笔记。
- 在隔离的 PostgreSQL 数据库和新目录中演练备份与恢复。切换流量前验证账号登录、旧版笔记与附图、已发布快照，以及恢复前签发的代理密钥已失效。
