# Poketto Go

[English](README.md) · [设计决策与提案](notes/README.md) · [Java 版设计历史](history/README.md)

在自己信任的电脑上用一本私人笔记本。注册后就能写笔记、附照片、找回旧版本。每个账号都有独立的历史记录，无需注册 Git 托管平台。界面使用简体中文。

这是独立的本地开发版。请与 Java 版的数据库、文件和凭据分开使用。本版尚未部署到生产环境，也没有导入旧账号、发布内容、连接 MCP 或第三方服务的功能。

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

请使用可信的开发电脑和浏览器配置。服务使用本机 HTTP，同一主机名上其他端口的服务也可能收到浏览器 Cookie。主机管理员可以读取文件。请勿通过代理把本版开放到公网。

## 动手试一下

1. 注册时，用户名用 3 至 32 个英文字母、数字、下划线或短横线，大小写视为相同。密码按 UTF-8 计算，长度为 10 至 128 字节。登录有效期为七天，退出登录会撤销当前会话。
2. 点「新建笔记」，写下内容，附一张图片并保存。可以添加一行保存说明。标题和说明各限 200 字，正文最多 1 MiB，页面按纯文本显示。
3. 改写正文，勾选「保存时移除」，再次保存。打开「版本历史」，选第 1 版并恢复。第 3 版会找回原文和图片。如果另一页已保存了更新版本，系统会提示冲突。请先复制草稿，再打开最新版。
4. 退出后注册另一个账号。新笔记本为空，用第一个账号的链接也打不开原来的笔记或图片。

每篇笔记最多附 8 张 PNG、JPEG 或 GIF 原图，每张最多 8 MiB、2,000 万像素。服务会检查图片尺寸和解码结果，GIF 解码检查覆盖首帧。原始字节和元数据都会保留。

## 数据与恢复

PostgreSQL 保存账号标识、加盐的 Argon2id 密码哈希和会话摘要。数据目录下每个 `users/<账号标识>/` 都有独立的 `home.git`，保存带 JSON 头部的 Markdown 文件。原图按 `media/<sha256>` 单独存放。从当前版本移除图片后，历史版本仍然可用。写入失败可能留下未引用的目录或原图，目前不会自动清理。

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
```

格式检查应当没有输出。未设置测试数据库地址时，数据库和 [HTTP 端到端测试](internal/site/site_test.go)会跳过。[Linux CI](.github/workflows/check.yml) 还会执行竞态检测。
