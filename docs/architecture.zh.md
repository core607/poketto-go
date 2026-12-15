# 架构图

[English](architecture.md) · [产品原则](product.zh.md)

[应用入口](../cmd/poketto/main.go)启动单个 HTTP 服务。[站点层](../internal/site/site.go)组装各存储模块和路由。浏览器通过[账号会话](../internal/account)访问，[MCP 入口](../internal/site/agents.go)使用[个人钥匙](../internal/agents)。两条路径都会先确定账号，再访问该账号的文件。

| 用户操作 | 相关代码 | 持久化位置 |
| --- | --- | --- |
| 保存或恢复笔记 | [笔记界面](../internal/site/notebook.go)、[版本管理](../internal/notes)、[媒体](../internal/media) | 每个账号的本地 Git 历史引用磁盘上不可变的原图。 |
| 发布、阅读或互动 | [发布流程](../internal/site/community_publish.go)、[社区](../internal/community) | PostgreSQL 存储作品快照、个人资料和互动记录。读取公开图片前要确认作品仍在发布且版本匹配。 |
| 连接 Steam 或准备展柜 | [Steam](../internal/steam)、[展柜路由](../internal/site/steam.go) | PostgreSQL 存储当前连接、私有快照和选中的游戏。 |
| 离线运行命令 | [MCP 工具](../internal/site/mcp.go)、[Sandcrab](../internal/sandbox) | 临时运行环境用完即销毁。明确选中的结果可通过笔记模块保存为私稿。 |

PostgreSQL 还保存账号、会话和钥匙摘要。恢复时须按照[试点指南](deployment.zh.md)使用配套的数据库与数据目录。[设计决策](../notes/README.md)记录了各模块的信任边界和取舍。
