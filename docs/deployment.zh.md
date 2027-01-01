# 部署受信试点

[English](deployment.md)

使用独立的 Linux x86-64 主机，供一位所有者或少量受信测试者试用。通过 VPN 或来源地址白名单限制入口。通过准入检查的访客都能阅读公开作品。与 Java 部署的凭据、任务和存储保持隔离。

## 安装已验证的发布包

选择审核通过的目标提交，确认它在**推送到 `main`** 后成功完成 [Quality checks](../.github/workflows/check.yml)。三天内下载该次运行的 `poketto-linux-amd64-<完整提交 SHA>` 构建产物并解压外层压缩包。使用前核对仓库、触发事件、提交和运行结果。随附的校验和用于发现传输损坏。请勿部署拉取请求生成的构建包。

在下载目录中校验文件，将程序解压到新的发布目录。

```sh
sha256sum --check --strict poketto-linux-amd64.tar.gz.sha256
mkdir release
tar -xzf poketto-linux-amd64.tar.gz -C release
```

[发布包](../scripts/package-web.sh)包含 `poketto`、`poketto-tools` 和独立运行的 `web/`，已带上公共资源和 `.next/static`。主机需要安装 Node.js 24.19.0 和 Git。另行保留同一提交的已审核源码，以便使用备份工具。[发布包检查脚本](../scripts/test-web-release.sh)使用一次性数据库，请勿在运行中的试点实例上执行。

更换配置名称、套接字或存储目录前，先停止接收新请求，让原配置下的副本过期并完成清理。确认 `poketto_agent_copies` 表已清空再切换。切换到其他配置后，原先的临时卷将无法由新配置清理。

## 双节点自动部署

启用[试点部署工作流](../.github/workflows/deploy.yml)后，推送到 `main` 的最新提交通过 Quality checks 即可触发部署。工作流使用该次检查生成的 Linux 包，按原生集成测试使用的 [Sandcrab 版本和校验值](../.github/ci/sandcrab-release.txt)选择配套的服务包。版本必须与 `go.mod` 中的 Go SDK 一致。Sandcrab 新版本在更新版本依赖的提交进入 `main` 并通过检查后生效。

限制 `production` 环境仅允许 `main` 部署。为应用与本地执行节点 `PRIMARY`、远程执行节点 `SECONDARY` 分别设置三个环境密钥。每个名称以节点角色开头，后缀分别为 `_TARGET`（user@host）、`_SSH_KEY`（专用私钥）和 `_HOST_KEY`（核验过的 known_hosts 条目）。每把密钥只能通过 22 端口调用该主机预装的更新程序，禁用转发和交互登录。已配置的主机完成恢复演练后，再设置仓库变量 `POKETTO_DEPLOY_ENABLED=true`。

[部署客户端](../scripts/deploy.py)要求应用包和 `poketto-tools-linux-amd64-<完整提交 SHA>` 工具包来自同一次检查，并确认工具与应用包内的副本逐字节相同。每台主机须用 GitHub 的构建产物摘要验证收到的原始 ZIP。主节点接收应用包和 Sandcrab，远程节点接收工具包。远程节点校验本地缓存的 Sandcrab 版本与摘要后可复用该服务包。如果缓存方式失败，客户端再向远程节点一起发送工具包和 Sandcrab 一次。

主节点需要完整的三项 SSH 密钥。仓库变量 `POKETTO_SECONDARY_MODE` 取 `off` 时只部署主节点，取 `optional` 时允许远程节点离线，默认值 `required` 要求两个节点同时就绪。可选模式下，若未配置任何远程密钥，则按单节点部署。启用远程节点时请配齐三项密钥，保留主机身份核验。

启用新模式前先安装匹配的接收器。可选模式下主节点接收 `quiesce SHA optional` 和 `activate SHA optional`。跳过远程节点或无法确认其已就绪时，后续主节点命令改用 `off`。主节点须停止向该节点分配新工作区，保留原有套接字和路由。再次接入前核验服务版本、配置和执行工具。主节点必须能独立回滚。远程切换结果不明时单独核查，禁止换节点重放结果不明的命令。

先备好安装包，再暂停流量。更换存储、执行工具或服务前须排空工作区。仅更新应用时，接收器可保留已核验且内容未变的服务与工具。主机资源限制由运维配置管理。重新开放入口前检查数据库、文件和应用。

必需的传包步骤失败时保持现有服务运行。恢复流量前，若暂停服务或切换版本失败，客户端依次请求远程节点和主节点回滚。最后一步切换主节点的调用失败时，客户端向主节点查询该版本的状态。只有 `withheld` 允许回滚，`admitted` 视为已成功，其他响应或连接失败均暂停等待人工核对。主机更新程序须记录当前版本、处理连接中断，并拒绝可能丢弃已接受写入的恢复操作。

部署中断后检查两台主机的日志和部署状态。如果提交仍是 `main` 最新版本且构建包尚未过期，可从 `main` 手动运行 Deploy pilot，填写原先通过 Quality checks 的 `run_id` 重试。

## 应用与存储

用服务管理器启动两个非特权进程，工作目录均为 `release/`。先用独立身份启动 `HOSTNAME=127.0.0.1 PORT=3188 NODE_ENV=production node web/server.js`，不给它应用凭据、数据目录访问权或环境变量文件。外部流量只经 HTTPS 代理转发给 Go。使用下表配置启动 `./poketto`，确保其 PATH 中有可信的 Git。只有 Go 需要访问私有数据目录，所在的本地文件系统须支持硬链接。只运行一个 Go 写入进程。服务账号、数据库、代理和备份目录由运维人员管理。

创建独立的 PostgreSQL 17 数据库，只存放 Poketto 数据。为应用分配非超级用户角色，使其能在 `public` 中创建并拥有自己的表。应用启动时初始化数据库结构。数据库和应用监听端口仅供本机访问。使用 systemd 时，将 Go 服务配置放在数据目录和代码仓库之外的 `EnvironmentFile` 中，由 root 持有并设为 `0600`。升级前先离线备份。如果升级改变了存储，回滚时将两个服务与配套的数据库和数据目录一起恢复。 [应用入口](../cmd/poketto/main.go)

| 环境变量 | 试点配置 |
| --- | --- |
| `POKETTO_PUBLIC_URL` | 规范的 HTTPS 源，例如 `https://notes.example.net`。代理使用相同的主机名，并在配置了显式端口时保留端口。 |
| `POKETTO_WEB_URL` | `http://127.0.0.1:3188`。使用 HTTP 回环 IP 和端口，末尾不加斜杠。留空时使用 Go 模板界面。 |
| `POKETTO_REGISTRATION` | 试点成员注册后设为 `closed`。留空或设为 `open` 时允许注册。其他值会阻止启动。 |
| `POKETTO_ADDR` | 回环 IP 和端口，例如 `127.0.0.1:8787`。 |
| `POKETTO_DATA_DIR` | 私有可写目录的绝对路径，例如 `/var/lib/poketto-go`。 |
| `DATABASE_URL` | 专用数据库的连接串。通过受保护的环境变量提供凭据。 |
| `POKETTO_STEAM_API_KEY` | 启用真实 Steam 连接和私有后台同步。演示可离线使用。服务器启动时和此后每 5 分钟检查一次到期连接，每轮依次处理最多 32 个，间隔 3 秒。每个真实连接在 30 分钟后再次到期。读取失败时保留原快照，等 5 到 80 分钟再试。触发限流时结束本轮。手动刷新与自动同步共用 30 秒冷却时间。 |
| `POKETTO_SB_SAVES` | 设为 `on` 启用 `sb` 的数据刷新、读取原图、笔记保存和草稿命令。需要工作区存储、原生工具箱和允许宿主调用的离线配置。关闭时，工作区只能运行离线命令和处理预载快照。 |
| `POKETTO_COPY_STORAGE` | 运行 `repo_exec` 命令需要设为 `on` 并在独立的 Sandcrab 实例启用原生存储。节点按自身配置分配字节和文件系统节点额度。Poketto 记录实际额度，清理时按原记录核对卷的身份。恢复备份时使用独立的空临时存储。清理程序在启动时及之后每分钟检查未完成的删除。 |
| `POKETTO_SANDCRAB_SOCKET` 和 `POKETTO_SANDCRAB_PROFILE` | 可选的 Unix 套接字绝对路径与配置名称。默认单节点模式须同时设置。 |

### 注册与准入

站点运营的 Bot 通过正常注册流程创建独立账号。发布前先核实账号的唯一 ID，再按该 ID 设置 `poketto_users.is_bot`。这个标记默认关闭，只用于标识身份，不授予额外权限。成员无法通过编辑个人资料或调用智能体修改它。

只在试点入口限制生效后开放注册。指定成员创建账号后，设置 `POKETTO_REGISTRATION=closed` 并重启 Go。此时 `/register` 和 `/api/register` 都不能创建账号。现有账号仍可登录，通过入口限制的访客仍可阅读公开内容。

若入口还要求浏览器用户登录，将其 Cookie 和原始 Host 转交给 `GET /api/admission`。只在返回 204 时放行。缺少会话或会话过期时返回 401，验证出错时应拒绝访问。通过试点准入的访客仍需能访问登录页、所需资源、`/api/session` 和 `/api/login`。MCP 使用 Bearer 令牌认证。显示登录提示的 HTML 页面也可能返回 200。

配置 `POKETTO_PUBLIC_URL` 后，OAuth 仅为该 HTTPS 来源的 `/mcp` 签发令牌。代理应将 `/.well-known/oauth-protected-resource`、`/.well-known/oauth-protected-resource/mcp`、`/.well-known/oauth-authorization-server` 和 `/oauth/authorize` 的 GET 请求及 `/oauth/register`、`/oauth/token` 的 POST 请求直接转给 Go，无需预先登录。保留 `/agents?oauth=…` 的查询字符串，允许登录后返回原页面。`/api/agents/consent` 仍需登录，写操作还需 CSRF 校验。在入口按来源地址限流。应用还会按直连对端限流，共用反向代理的客户端会共用此额度。不要记录 OAuth 请求参数、响应或返回地址。

## HTTPS 反向代理

将示例放入 Nginx 的 `http` 配置段。替换主机名和证书路径，先配置好试点准入规则，再接入流量。代理保留收到的 `Host`。应用会将其与 `POKETTO_PUBLIC_URL` 核对，为浏览器会话 Cookie 设置 `Secure`，并校验 MCP 请求中提供的 `Origin`。 [HTTP 边界](../internal/site/site.go)及 [MCP 身份验证](../internal/site/agents.go)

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

示例按直连客户端 IP 限流。前方如果还有受信代理，先配置可信的客户端 IP 解析，再依赖这些限额。限制代理错误日志的访问权限和保留时间。日志和追踪须排除请求正文、Cookie、授权头及 Steam 回调查询参数。只将代理密钥交给受信客户端，按需授权，并在 Poketto 中撤销闲置密钥。通过试点准入的访客都可以用公开链接打开相应作品和附图。 [公开路由](../internal/site/api_community.go)

## 可选的离线执行

应用为每次命令的初始输入最多预留 8 MiB，回传文件预留 4 MiB。复用工作区时，初始输入只需命令清单和指引。进程默认共享 64 MiB 的缓冲区预算，可以用 `POKETTO_MCP_BUFFER_MIB` 在 12 至 65536 之间调整。沙箱并发和排队由 Sandcrab 管理。

在使用 systemd 和 cgroup v2 的 Linux 主机上运行官方 Sandcrab `v0.7.0`。使用专用配置，将 Unix 套接字限制给 Poketto 服务身份。来宾命令以非特权用户运行，只以只读方式挂载所需运行环境和工具。来宾挂载范围须排除应用数据、套接字、数据库访问和密钥。设置 `network = "none"` 和 `host_calls = false`。仅当 `POKETTO_SB_SAVES=on` 时，在专用离线配置中启用 `host_calls = true`。限制 CPU、内存、进程数、临时磁盘、传输量、输出和执行时间。Sandcrab Go SDK 在开启会话前核对发布版本、会话及文件能力和离线配置，负责文件传输、命令提交和清理。Poketto 负责路径授权，判断暂存的修改能否保存。[应用要求](../internal/sandbox/sandbox.go)及[已测试配置](../scripts/test-sandcrab-release.sh)

两种离线配置都设置 `reduce_host_metadata = true`。来宾看到的 `/proc` 为空且只读，调用 `uname` 和 `sysinfo` 会收到 `EPERM`。上线前请验证依赖这些接口的工具能否正常运行。来宾仍与宿主共享内核。

所有节点的 Sandcrab 都必须支持分组说明，否则旧启动器会拒绝整份清单。先升级所有节点，再启用分组帮助。回退时先恢复清单生成端，再回退启动器。

切换命令前先暂停工作区准入，等运行中的命令结束。应用和所有执行节点的 `poketto-tools` 必须配套升级或回退，再恢复准入。客户端脚本需迁移到[分组命令](agents.zh.md)。用同一操作 ID 重试时不能更改命令文本。

将发布包的 `poketto-tools` 作为可执行文件安装到隔离环境配置指定的只读工具目录。Sandcrab 提供原生 `sb`，部署时确保配套的 `sandcrab-native`、`sandcrab-agent`、`sb` 和 `bwrap` 与服务程序在同一目录。安装后校验发布包并运行[真实代理命令](../.github/workflows/sandcrab.yml)。

### 可选的多节点路由（Linux）

停止接收新命令，等原模式下的工作副本全部回收后再切换模式。清空单节点的套接字与配置名，设置 `POKETTO_COPY_STORAGE=on`。为 Poketto 服务账号预建独立、持久、权限为 0700 的本地目录，支持硬链接与目录同步。所有进程须共用该目录。

```sh
export POKETTO_SANDCRAB_STATE=/var/lib/poketto-routes
export POKETTO_SANDCRAB_NODES='[{"id":"a","socket":"/run/a.sock","profile":"tools"},{"id":"b","socket":"/run/b.sock","profile":"tools"}]'
```

每个节点须启用主机元数据缩减，遵守上述离线与 Host Call 设置。套接字只可连接专用本机服务或通过私网双向认证、固定对端的 `sandcrab-link` 客户端，禁止公开暴露、负载均衡或改指其他实例。节点启动时无需全部在线。要停止分配新卷，在对应项添加 `"drain":true` 并重启所有 Poketto 进程，保留原 ID、套接字和配置直到清理完成。

原节点离线时，已有工作区无法使用，清理会重试。命令结果未知时，先核实文件与私人历史，禁止自动重放。持续出现清理警告时核对节点和路由目录。分配失败也可能留下未绑定的回收记录，需人工核对。路由状态丢失时立即停用执行，不要猜测卷位置。下方备份排除工作副本，恢复时使用新的路由目录与空白卷存储。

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

恢复失败后的目标不可使用。重试时另建空数据库和新目录。恢复后重新登录即可访问账号数据。转储会排除浏览器会话、代理密钥、OAuth 授权和令牌、临时工作副本记录、操作回执和未完成的 Steam 身份验证数据。重新签发还需要的代理密钥。将恢复的数据库与数据目录配对启动，先在受限地址验证，再切换流量。保留原来的一对数据以便回滚。

## 开放试点前的验证

- 运行 `nginx -t`。在试点地址核对 TLS 证书、错误主机名拒绝行为和会话 Cookie 的 `Secure` 属性。验证超出限额的请求返回 429。确认未认证的 `/mcp` 请求返回 401，而持有所需授权的客户端可以使用。
- 通过 HTTPS 网关打开 `/welcome`，检查样式和图片。登录前后分别检查 `/api/admission`。关闭注册后，确认两个注册入口都无法创建账号。只在一次性实例上运行[自动化浏览器检查](../README.zh.md#浏览器检查)。
- 用一次性账号保存和恢复含附图的笔记，确认其他账号无法访问。随后预览、发布并撤回一份公开快照。以访客身份确认撤回后也无法访问公开附图。
- 启用 Steam 时，验证授权绑定和发布前预览。启用 Sandcrab 时，选择一份沙箱结果保存为私人笔记，再确认失败的运行没有写入笔记。
- 在隔离的 PostgreSQL 数据库和新目录中演练备份与恢复。切换流量前验证账号登录、旧版笔记与附图、已发布快照，以及恢复前签发的代理密钥已失效。
