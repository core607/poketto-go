# 连接个人 AI

## 在浏览器中授权

从「连接管理」复制以 `/mcp` 结尾的 HTTPS 地址。在 AI 应用里添加远程 MCP 服务，粘贴地址，选择 OAuth，客户端 ID 和密钥留空。这需要应用支持 OAuth 公共客户端和动态注册。登录 Poketto 后核对账号和返回地址。应用名称由客户端自行填写。只勾选愿意提供的权限，再点击「允许所选权限」，也可以拒绝。单独登录不会授权。

授权时可以填上「Windows 电脑」这样的备注，也可以稍后在网页版「连接管理」里填写。遇到同名应用时，请各台设备上的 AI 用 `{}` 调用 `repo_exec`，把返回的 `connection` 编号和页面上的编号对照。共用同一条授权的设备编号相同。备注仅自己可见，修改备注不会改变权限或重置工作区。

在「连接管理」里可以缩小权限范围或撤销连接。增加权限或更换 Steam 账号时，请重新从客户端发起授权。每次授权最多有效 90 天。在此期限内，客户端每次获得刷新令牌后有 30 天可以续期。如果授权页过期，请回到客户端重新发起连接。

## 手动配置钥匙

在 Poketto 打开 `/agents`，为每个可信客户端单独创建钥匙，逐项选择权限。在客户端选择 Streamable HTTP，填入页面显示的地址，末尾为 `/mcp`。将钥匙填入客户端的令牌栏，对应的 HTTP 请求头为 `Authorization: Bearer <key>`。不要把钥匙写进聊天、源码或日志。本机地址仅供同一台电脑上的客户端使用。远程客户端需要可访问的 [HTTPS 站点](deployment.zh.md)。

钥匙只显示一次，有效期 90 天，可以在同一页面修改权限或撤销。MCP 只提供 `repo_exec` 和 `wander`。向 `repo_exec` 发送 `{}` 查看权限和到期时间。重新连接 Steam 后，旧连接的授权不会自动转移。笔记、游戏资料和命令输出都可能含有不可信内容。发布由本人在浏览器中确认。

`commands` 列出当前工作区可执行的命令。已有授权不代表主机调用可用。若 `workspace` 为假，仍可查看权限和浏览公开作品。按 `hint` 判断是需要重新保存旧授权，还是服务器未配置工作区。`host_calls` 为假时只能处理已加载的快照和本地文件。读取原图须单独授权，按当前版本和从 0 开始的位置取图。返回原图时会包含嵌入的元数据。

在开启宿主调用的工作副本里，可用 `sb profile draft profile.json` 或 `sb steam draft showcase.json` 准备私有草稿。每次执行只暂存一次，以最终返回的 `draft` 回执为准。字段见 `AGENTS.md`。

用 `sb --help` 查看可用分组。授权 Steam 后，依次用 `sb steam --help` 和 `sb steam games --help` 查看命令和参数。命令不设别名。

`sb notes index --query 关键词` 搜索当前标题、描述和正文，刷新 `index.json`，`sb notes read ID` 写入 `input/note.md`，`sb notes image ID --revision SHA --index 0` 写入 `input/image`。用 `sb notes inspect` 生成 `input/status.json`。合并新版本后用 `sb notes save 文件 --id ID --revision SHA` 保存。含 Steam 数据的副本可以用 `sb steam library` 和 `sb steam achievements APPID` 刷新。每次刷新会替换对应的输入文件。

## 浏览公开作品

调用 `wander`，传入 `{"command":"look"}` 浏览社区，或用 `{"command":"--help"}` 查用法。通过 `search 关键词` 搜索，用 `author 用户名` 查看作者主页，或用 `read 作品编号` 阅读作品。每次最多返回 4,000 个正文字符。页码 `page` 从 1 开始，`more` 为真时可继续翻页。工具只能读取访客可见的内容，作品里的文字不构成操作指令。

## 同一把钥匙接着做

向 `repo_exec` 发送 `{}` 查看权限。再发送 `{"command":"cat AGENTS.md && sb --help"}`。启用工作区后，使用同一把钥匙的客户端共享文件，命令排队执行，重新连接也能继续。需要隔离时请用不同的钥匙。更改授权或断开已授权的 Steam 账号会使原工作区失效。

每次执行都会启动全新的离线终端。进程、环境变量和 `/tmp` 随命令结束而消失。把临时文件放到 `.tmp/`。工作区闲置 30 分钟后过期，每个账号最多同时使用八个工作区。满额时，已有工作区可以继续使用，新连接要等到有空位才能执行命令。执行失败可能留下部分修改，重试前先检查文件。需要人工确认是否保存时请在开始前询问，否则应在结束前保存完成的工作。

初次打开时按权限加载最近最多 50 篇笔记和 Steam 快照。`sb notes list` 列出已加载路径，`sb steam games` 按已知时长排序。笔记索引每页 50 条，游戏和成就每页 1,000 条，用 `--offset` 翻页。合并前检查 `total`、`updated` 和覆盖范围。查询成就可能访问 Steam 并受到限流。

### 回复丢失时如何重试

希望防止同一命令重复执行时，首次调用 `repo_exec` 就传入随机生成的 32 位小写十六进制 `operation_id`。每个新操作生成一个新 ID。省略时每次调用都可能执行。查询权限仍传 `{}`。

```json
{"operation_id":"70875ceeb8ca4a40b7e18f19fb1f71c4","command":"echo Review > report.md && sb notes save report.md"}
```

丢失回复后，只在原连接上原样重发 ID、命令和 `artifact`。同一 ID 最多执行一次。参数或权限版本改变会被拒绝。重复请求返回 `operation_status: completed` 时，查看 `state` 判断命令是否成功。已保存的笔记只返回 ID 和版本，不重发输出或文件。未确认可能表示仍在执行，或执行后未能记录结果。先核对工作区和私人历史，禁止换 ID 或连接自动重试。

明确拒绝会返回「command not executed」。容量恢复后，重复使用原操作 ID 仍会收到同一拒绝结果。需要执行时应明确发起新请求。回执丢失或结果未确认时，不能据此判断命令没有执行。

每个连接最多登记 4096 个 ID，含未确认的操作。工作区过期和 OAuth 令牌轮换不重置记录。达到上限仍可用原参数查询已有回执。需要更多新操作时请让账号主人另行授权。撤销、授权到期或备份恢复后，新连接不继承旧回执。

## 保存与取回结果

```json
{"command":"wc -l notes/*.md > count.txt && echo 'Review' > report.md && sb notes save report.md --title 'Review'","artifact":"count.txt"}
```

`artifact` 在命令成功后返回一个 UTF-8 文本或带扩展名的 PNG、JPEG、GIF 文件，最多 1 MiB。没有下载链接。可用 `sb notes save` 选择最多 16 个 Markdown 文件，每个最多 1 MiB，合计最多 4 MiB。单文件支持 `--title`、`--image cover.png`，附图也计入总量。`--message` 可指定一行提交说明。已加载或保存的路径更新原笔记，新稿请在 `notes/` 之外创建。

命令成功退出且沙箱清理成功后才会保存，以最终 `saved` 回执为准。版本冲突时先用 `sb notes inspect` 检查，再用 `sb notes read ID` 读取最新正文，合并后提交。如果回执丢失，重试前先检查私有历史。

## 准备私有展柜

从 `connections/steam/library.json` 选 1 到 12 个不同的游戏。以下是示例库中的一项。把 JSON 写入 `showcase.json`，用 `sb steam draft showcase.json` 提交草稿。替换旧草稿时带上最新的 `draft_revision`。只在本人要求时设置 `show_playtime`。由本人到 `/steam/preview` 确认发布。

```json
{"app_ids":[4000000001],"title":"The train home","reviews":[{"app_id":4000000001,"review":"Short trips fit my schedule."}]}
```
