# 架构图

[English](architecture.md) · [产品原则](product.zh.md)

浏览器统一访问 [Go 服务](../cmd/poketto/main.go)。配置 `POKETTO_WEB_URL` 后，[HTTP 网关](../internal/site/api.go)将页面和静态资源的读取请求转交给回环地址上的 [Next.js 渲染服务](../web/app)，转发时移除 Cookie、授权头和请求正文。未配置时使用旧版 [Go 模板](../internal/site/views)。

[浏览器客户端](../web/lib/client.ts)调用同源 JSON API。Go 在写入时核验[会话](../internal/account)、请求来源和 CSRF 令牌，并直接处理媒体、Steam 回调和 [MCP 请求](../internal/site/agents.go)。MCP 接受[个人钥匙和 OAuth 访问令牌](../internal/agents)，每个连接独立授权。两种接口都根据已认证的账号确定存储目录。

| 用户操作 | 相关代码 | 持久化位置 |
| --- | --- | --- |
| 保存或恢复笔记 | [笔记 API](../internal/site/api_notes.go)、[版本管理](../internal/notes)、[媒体](../internal/media) | 每个账号的本地 Git 历史引用磁盘上不可变的原图。 |
| 发布、阅读或互动 | [社区 API](../internal/site/api_community.go)、[社区](../internal/community) | PostgreSQL 存储作品快照、个人资料和互动记录。读取公开图片前要确认作品仍在发布且版本匹配。 |
| 连接 Steam 或准备展柜 | [Steam](../internal/steam)、[展柜路由](../internal/site/api_steam.go) | PostgreSQL 存储当前连接、私有快照和选中的游戏。 |
| 离线运行命令 | [MCP 执行](../internal/site/mcp_workspace.go)、[Sandcrab](../internal/sandbox) | 终端在每次执行后销毁。同一把钥匙的命令排队执行，共用临时文件。通过 `sb notes save` 明确选中的私稿进入笔记历史。 |

工作区[命令目录](../internal/site/mcp_catalog.go)无需开卷即可选择命令。把本地计算放在对应[业务目录](../internal/tools)，宿主操作放在其 `host/` 包，用完整命令名注册处理函数。SDK 根据输入结构体推导参数，生成帮助并分发调用。来宾程序不能引入宿主服务依赖。新的持久写操作须单独设计授权、校验和提交策略。

[编辑器](../web/components/Editor.tsx)可以在当前标签页暂存未保存的文字，服务端保存成功后才产生私稿版本。[内置抽签器](../web/components/public/Reader.tsx)在读者浏览器中抽取结果。读者确认使用自己的游戏库后，页面仅获取本次使用的游戏编号和名称。

PostgreSQL 还保存账号、会话和钥匙摘要。恢复时须按照[试点指南](deployment.zh.md)使用配套的数据库与数据目录。[设计决策](../notes/README.md)记录了各模块的信任边界和取舍。
