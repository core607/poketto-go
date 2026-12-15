# Poketto Go

[English](README.md) · [产品原则](docs/product.zh.md) · [架构图](docs/architecture.zh.md) · [设计决策与提案](notes/README.md) · [Java 版设计历史](history/README.md)

Poketto 是一个创作社区。打开「发现」就能认识作者、阅读作品。注册后还可以写笔记、收照片，或让自己的 AI 帮忙布置游戏展柜。个人文件默认只有自己能看到。

这是独立的开发版。请使用新数据库和目录，与 Java 版的账号、内容和凭据分开。默认只在本机使用。与朋友一起试用前，请阅读[独立试点部署和备份指南](docs/deployment.zh.md)。

## 第一次使用

- 想记录生活，点「新建笔记」或在「相册」里放入照片。打开一篇笔记可以查看版本、恢复旧稿或预览发布效果。发布时单独选择要公开的图片。
- 想展示游戏，点「游戏展柜」。可以先启用虚构的本机演示。配置服务端 `POKETTO_STEAM_API_KEY` 后可通过 Steam 登录绑定本人账号，手动刷新可见的游戏库和近期游玩记录，按游戏查看成就。未公开或未知的数据不会计为零。游戏库不能证明购买时间。
- 想让 AI 帮忙，点「连接我的 AI」。创建有效期 90 天的专属钥匙，在支持 Streamable HTTP 的客户端填入页面给出的 `/mcp` 地址和 Bearer 令牌。只显示一次，请勿贴进对话。客户端与服务需要能互相访问。你可以随时按钥匙补授权或撤销权限。
- 授权查看当前 Steam 数据和布置展柜后，试着说「挑三款我最近常玩的游戏，做成展柜，先别公开时长」。在「游戏展柜」预览，确认后才会发布。重新连接 Steam 后要重新授权。断开连接不会撤回已发布的作品。
- 打开「我的主页」就能看到社区里的标准主页（`/u/用户名`）。点「分享名片」先预览默认样式，首次确认公开后即可复制专属链接（`/world/用户名`）。停止分享后，名片链接失效，社区主页和已发布的作品仍可访问。
- 点「编辑主页」可以自定义名片的介绍、配色和作品顺序。默认自动展示现在和以后发布的原创作品，也可以自己挑选、排序。转发仅显示在社区主页。从名片中移除作品不会撤回它在社区里的发布。
- 「发现」可以按最新发布或已关注作者浏览，也可评论、收藏。笔记发布者可分别关闭署名转发和改编。改编生成保留来源的私人副本，日后撤回原文不会删除已建立的副本。

## AI 能做什么

客户端可以使用 `access` 查看权限，`notebook` 读取和显式保存 Markdown，`showcase` 查询时长、成就和布置展柜，`profile_draft` 设计主页和名片草稿。AI 不能直接发布。仅在部署 Linux Sandcrab 并单独授权后，`repo_exec` 可以离线运行命令。命令默认丢弃所有更改，只有显式指定输出并成功完成后才会保存为笔记。Windows 本机模式可直接使用其他功能。

## 在 Windows 上启动

准备好 Go 1.27、Git 和 PostgreSQL 17 或 18，确保命令行可以找到 `initdb` 和 `pg_ctl`。在仓库根目录用 PowerShell 7.2 或更高版本执行。

```powershell
pwsh -NoProfile -File .\scripts\dev.ps1
```

打开 [Poketto 注册页](http://127.0.0.1:8787/register)。按 Ctrl+C 停止。[启动脚本](scripts/dev.ps1)会编译 `bin/poketto.exe`，在本机 55468 端口启动独立的 PostgreSQL 实例，把文件、数据库和随机生成的数据库密码保存在 `%LOCALAPPDATA%\PokettoGo\dev`。请保管好这个目录。已有可执行文件时，加 `-UseBuild` 可以跳过编译。修改代码、模板或样式后需要重新编译。

## 使用自备的开发数据库

准备一个独立的空 PostgreSQL 数据库，账号需要有建表权限。下面的示例假设已配置本机认证。需要密码时可使用本机 PostgreSQL 密码文件。

```sh
createdb -h 127.0.0.1 poketto_go
export DATABASE_URL='postgres://127.0.0.1/poketto_go?sslmode=disable'
go run ./cmd/poketto
```

服务启动时自动建表。`POKETTO_ADDR` 默认为 `127.0.0.1:8787`，只允许回环 IP 和端口。`POKETTO_DATA_DIR` 默认为 `./data`。请选择支持硬链接的私有本地文件系统，只让受信任的服务写入这些目录。每次重启都要使用配套的数据库和数据目录。

请使用可信的开发电脑和浏览器配置。服务使用本机 HTTP，同一主机名上其他端口的服务也可能收到浏览器 Cookie。主机管理员可以读取文件。多人试用请通过限制访问的 HTTPS 入口。

## 动手试一下

1. 注册时，用户名用 3 至 32 个英文字母、数字、下划线或短横线，大小写视为相同。密码按 UTF-8 计算，长度为 10 至 128 字节。登录有效期为七天，退出登录会撤销当前会话。
2. 点「新建笔记」，写下内容，附一张图片并保存。可以添加一行保存说明。标题和说明各限 200 字，正文最多 1 MiB，页面按纯文本显示。
3. 改写正文，勾选「保存时移除」，再次保存。打开「版本历史」，选第 1 版并恢复。第 3 版会找回原文和图片。如果另一页已保存了更新版本，系统会提示冲突。请先复制草稿，再打开最新版。
4. 退出后注册另一个账号。新笔记本为空，用第一个账号的链接也打不开原来的笔记或图片。

每篇笔记最多附 8 张 PNG、JPEG 或 GIF 原图，每张最多 8 MiB、2,000 万像素。服务会检查图片尺寸和解码结果，GIF 解码检查覆盖首帧。原始字节和元数据都会保留。

## 数据与恢复

PostgreSQL 保存账号标识、加盐的 Argon2id 密码哈希、会话和钥匙摘要、Steam 快照、个人资料、公开作品及互动。数据目录下每个 `users/<账号标识>/` 都有独立的 `home.git`，保存带 JSON 头部的 Markdown 文件。原图按 `media/<sha256>` 单独存放。从当前版本移除图片后，历史版本仍然可用。写入失败可能留下未引用的目录或原图，目前不会自动清理。

备份前先停止写入，配套备份 PostgreSQL 和完整数据目录。在独立实例上恢复并验证后再依赖这份备份。单独复制 Git 仓库会缺少图片和账号。本版不提供定时备份。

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
python3 -m unittest discover -s scripts -p test_backup.py
```

格式检查应当没有输出。未设置测试数据库地址时，数据库和 [HTTP 端到端测试](internal/site/site_test.go)会跳过。[Linux CI](.github/workflows/check.yml) 还会执行竞态检测。Go 和备份检查、独立的 [Sandcrab 原生集成](.github/workflows/sandcrab.yml)都通过后，`quality` 才能通过。普通测试不会启动沙箱。备份检查需 Python 3.10 或更高版本。安装 PyYAML 后可用 `python3 scripts/test_ci.py` 一并验证工作流和备份测试。

[每周恢复演练](.github/workflows/recovery.yml)用模拟数据独立运行。要在本地复现，请用 `PGHOST`、`PGPORT`、`PGUSER` 指向可丢弃的临时集群，账号需有建库权限。将 Python、Git 和配套的 PostgreSQL 工具加入 PATH 后，运行 `go test -tags recovery -count=1 -run '^TestOfflineRecovery$' -v ./internal/site`。
