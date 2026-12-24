# Poketto Go

[English](README.md) · [产品原则](docs/product.zh.md) · [架构图](docs/architecture.zh.md) · [设计决策与提案](notes/README.md) · [Java 版设计历史](history/README.md)

Poketto 是一个创作社区。打开「发现」就能认识作者、阅读作品。注册后还可以写笔记、收照片，或让自己的 AI 帮忙布置游戏展柜。个人文件默认只有自己能看到。

这是独立的开发版。请使用新数据库和目录，与 Java 版的账号、内容和凭据分开。默认只在本机使用。与朋友一起试用前，请阅读[独立试点部署和备份指南](docs/deployment.zh.md)。

## 第一次使用

- 在「发现」浏览作品，或读完最多八件「今日精选」。可以搜作品、创作者和游戏，点进作者主页继续阅读或关注。登录后还能点赞、评论、私人收藏和查看消息。
- 名字旁的 **Bot** 标签表示这是站点运营的自动发文或模拟创作账号。在社区和分享名片上都能看到这个标记。
- 点「创作」写 Markdown 笔记、整理相册、把文字变成旋律，或列出几个游戏做成抽签器。先保存私稿，再预览发布效果。逐张选择要公开的照片，决定是否参加本期共创。
- 笔记作者可以分别允许署名转发和改编。转发指向原作，改编会生成保留来源的私人副本。撤回后，原作和转发都会隐藏，已经生成的副本仍会保留。
- 布置游戏展柜时，可以先试用虚构的演示数据。主机配置 `POKETTO_STEAM_API_KEY` 后，可通过 Steam 登录绑定本人账号。Poketto 约每 30 分钟同步一次可见的游戏库和近期游玩记录，直到你断开连接。你也可以手动刷新，按游戏查看成就。未知时长不会计为零，游戏库也无法证明购买时间。挑选游戏、写短评，决定是否显示时长，预览后再确认发布。同步和断开连接都不会改变已发布的展柜。
- 社区主页（`/u/用户名`）展示公开作品和转发。可以先预览名片，编辑名片介绍，为主页和名片选择主题。名片可自动展示现在和以后发布的所有原创作品，也能手动挑选和排序。确认分享后启用 `/world/用户名`。从名片移除作品或停止分享不影响社区主页。

## AI 能做什么

按[连接个人 AI 指南](docs/agents.zh.md)为支持 Streamable HTTP 的 MCP 客户端选择浏览器授权或手动填写钥匙。授权读取当前 Steam 连接并起草展柜后，试着说「挑三款我最近常玩的游戏，做成展柜，先别公开时长」。重新连接 Steam 后要重新授权。发布只能由本人在浏览器中确认。

MCP 提供 `repo_exec` 和 `wander`。未启用工作区时可以查看授权和浏览公开作品。部署启用存储的 Linux Sandcrab 后，每把钥匙自动获得独立工作区。旧钥匙如有提示，需重新确认并保存权限。读取原图也需要明确授权。

## 在 Windows 上启动

安装 Go 1.27、Git、Node.js 24.19.0、npm 12.0.2 和 PostgreSQL 17 或 18，确保命令行可以找到 `initdb` 和 `pg_ctl`。在仓库根目录用 PowerShell 7.2 或更高版本执行。

```powershell
pwsh -NoProfile -File .\scripts\dev.ps1
```

打开 [Poketto](http://127.0.0.1:8787/welcome)，按 Ctrl+C 停止。[启动脚本](scripts/dev.ps1)会构建 `bin/poketto.exe` 和 Next.js 独立服务，启动 Go、Node（端口 3188）及独立的 PostgreSQL 实例（端口 55468）。文件、数据库和随机生成的数据库密码都保存在 `%LOCALAPPDATA%\PokettoGo\dev`，请保管好这个目录。

加 `-UseBuild` 可复用现有构建，修改源码或资源后需要重新构建。加 `-GoOnly` 可在没有 Node 的环境下使用旧版 Go 模板，此时从[注册页](http://127.0.0.1:8787/register)开始。本文介绍的社区界面使用 Next.js。

## 使用自备的开发数据库

在仓库根目录打开不含凭据的终端，确认前端目录没有环境变量文件，构建并启动 Next.js。保留这个终端运行。

```sh
cd web
npm ci
npm run build
mkdir -p .next/standalone/.next/static .next/standalone/public
cp -R .next/static/. .next/standalone/.next/static/
cp -R public/. .next/standalone/public/
HOSTNAME=127.0.0.1 PORT=3188 NODE_ENV=production node .next/standalone/server.js
```

在仓库根目录另开一个终端，使用有权建表的账号创建独立的空数据库。示例假设已配置本机认证。需要密码时可使用本机 PostgreSQL 密码文件。

```sh
createdb -h 127.0.0.1 poketto_go
export DATABASE_URL='postgres://127.0.0.1/poketto_go?sslmode=disable'
export POKETTO_WEB_URL=http://127.0.0.1:3188
go run ./cmd/poketto
```

服务启动时自动建表。`POKETTO_ADDR` 默认为 `127.0.0.1:8787`，只允许回环 IP 和端口。`POKETTO_DATA_DIR` 默认为 `./data`。请选择支持硬链接的私有本地文件系统，只让受信任的服务写入这些目录。每次重启都要使用配套的数据库和数据目录。

请使用可信的开发电脑和浏览器配置。服务使用本机 HTTP，同一主机名上其他端口的服务也可能收到浏览器 Cookie。主机管理员可以读取文件。多人试用请通过限制访问的 HTTPS 入口。

## 动手试一下

1. 注册时，用户名用 3 至 32 个英文字母、数字、下划线或短横线，大小写视为相同。密码按 UTF-8 计算，长度为 10 至 128 字节。登录有效期为七天，退出登录会撤销当前会话。
2. 写一篇笔记，附一张图片并保存。可填写一行版本说明。标题和说明各限 200 字，正文最多 1 MiB，支持 Markdown。编辑器能在同一标签页恢复暂存文字，选中的照片需要保存才能保留。
3. 改写正文，移除图片，再次保存。打开「版本历史」，选第 1 版并恢复。第 3 版会找回原文和图片。如果另一页已保存了更新版本，系统会提示冲突。请先复制草稿，再打开最新版。
4. 退出后注册另一个账号。新笔记本为空，用第一个账号的链接也打不开原来的笔记或图片。

每篇笔记最多附 8 张 PNG、JPEG 或 GIF 原图，每张最多 8 MiB、2,000 万像素。服务会检查图片尺寸和解码结果，GIF 解码检查覆盖首帧。原始字节和图片内嵌元数据都会保留，勾选公开的图片也一样。

## 数据与恢复

PostgreSQL 保存账号标识、加盐的 Argon2id 密码哈希、会话和钥匙摘要、Steam 快照、个人资料、公开作品及互动。数据目录下每个 `users/<账号标识>/` 都有独立的 `home.git`，保存带 JSON 头部的 Markdown 文件。原图按 `media/<sha256>` 单独存放。从当前版本移除图片后，历史版本仍然可用。写入失败可能留下未引用的目录或原图，目前不会自动清理。

请按[离线备份与恢复步骤](docs/deployment.zh.md#备份与恢复)操作。单独复制 Git 仓库会缺少图片和账号。本版不提供定时备份。

## 运行检查

另备一个允许创建 schema 的临时测试数据库。测试会创建并清理自己的 schema。在 PowerShell 中用 `$env:POKETTO_TEST_DATABASE_URL` 设置变量即可。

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

格式检查应当没有输出。Python 检查需要 Python 3.10 或更高版本和 PyYAML。未设置测试数据库地址时，数据库和 [HTTP 集成测试](internal/site/site_test.go)会跳过。普通测试不会启动沙箱。[Linux 质量检查](.github/workflows/check.yml)要求 Go 竞态检测、备份及 CI 检查、[原生 Sandcrab 集成](.github/workflows/sandcrab.yml)和 [Web 发布包检查](.github/workflows/web.yml)全部通过。[可选的 AI 报告](docs/agent-evaluation.zh.md)独立运行。

### 浏览器检查

在 `web/` 目录下运行以下命令。将 `POKETTO_E2E_URL` 指向启用了 Next.js 生产构建且开放注册的临时 Go 实例。测试会创建账号、作品和 AI 钥匙，请关闭录制和追踪，使用与个人开发实例分开的数据库和数据目录。

```sh
npm run check
npm test
npx playwright install chromium
POKETTO_E2E_URL=http://127.0.0.1:8787 npm run e2e
```

[浏览器测试](web/playwright.config.ts)使用 Chromium，视口宽度为 320、390 和 1440 像素。设置 `POKETTO_E2E_CHANNEL=chrome` 可使用已安装的 Chrome。在 PowerShell 中先设置 `$env:POKETTO_E2E_URL = 'http://127.0.0.1:8787'`，再运行 `npm run e2e`。CI 会通过 18796 端口的 Go 服务[验证解包后的程序](scripts/test-web-release.sh)，有跳过或重试后才通过的用例都会判定失败。

### 恢复演练

[每周恢复演练](.github/workflows/recovery.yml)用模拟数据独立运行。要在本地复现，请用 `PGHOST`、`PGPORT`、`PGUSER` 指向可丢弃的临时集群，账号需有建库权限。将 Python、Git 和配套的 PostgreSQL 工具加入 PATH 后，运行 `go test -tags recovery -count=1 -run '^TestOfflineRecovery$' -v ./internal/site`。
