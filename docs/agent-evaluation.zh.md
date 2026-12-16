# 可选的 DeepSeek 报告

[English](agent-evaluation.md) · [必跑检查](../.github/workflows/check.yml)

两条工作流默认关闭，均不影响 `quality`。启用付费请求前，仓库所有者必须将 `deepseek` 环境限制在 `main`，把 `DEEPSEEK_API_KEY` 存在该环境中。在 Actions 中选定 `main` 并勾选 `confirm_paid`，可以授权一次付费运行。重新运行旧任务不会再次调用模型。自动运行需要分别设置**仓库变量**，删除变量即可停止后续自动请求。

| 报告 | 自动运行开关 | 每次运行发送的数据和限制 |
| --- | --- | --- |
| [审阅建议](../.github/workflows/deepseek-review.yml) | 设置 `DEEPSEEK_AUTO_REVIEW=true`，同仓库 PR 首次运行 Quality checks 成功后触发 | 先发送公开差异索引和源码路径，再按智能体选择提供差异和源码片段。任务限时 15 分钟。 |
| [智能体评测](../.github/workflows/deepseek-evaluation.yml) | 设置 `DEEPSEEK_NIGHTLY_EVAL=true`，每天 UTC 03:43 运行 | 最多两次调用，发送任务、工具定义和模拟游戏名称及时长。任务限时 7 分钟。 |

[请求](../scripts/deepseek.py)使用关闭思考模式的 [DeepSeek Flash](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/)。每次请求最多 128 KiB，最多输出 4,096 个 token，不自动重试。每个任务按输入 token 数加上输出 token 数的四倍累计用量。每次发出请求前，按请求的字节数和最大输出量预留额度，预计累计超过一百万单位就停止。日志记录累计用量。实际费用取决于服务商费率和缓存命中情况。

## 查看结果

手动审阅时，输入同仓库中仍开放、目标分支为 `main` 的 PR 编号。[审阅脚本](../scripts/deepseek_review.py)在审阅前后核对两个分支的版本，只运行 `main` 上的可信代码。智能体通过 GitHub API 读取公开差异和指定提交中允许查阅的源码，每次最多 200 行、24,000 字节。请勿在源码中包含秘密信息。Actions 摘要会列出提交 SHA、实际读取范围、无法获取的差异数量和未读行数。所有建议都要回到代码核实。任务无权执行改动、评论或批准 PR。

[评测脚本](../scripts/deepseek_eval.py)使用新数据库和新目录在回环地址启动服务。它为笔记和 Steam 示例库签发临时钥匙，初始化 Streamable HTTP MCP 并检查工具和授权。若获得读取原图权限，评测立即失败。模型须读取游戏库，选出近期游玩时间最长的游戏，只把游戏名写入一篇私稿。测试用作者会话重新打开笔记。访客打开笔记必须跳转到登录页，响应不得含有私人内容。发现页不得显示这篇笔记，提供公开信息流 API 的版本还必须返回空列表。通过仅代表这条任务成功。

## 无钥匙演练

需要 Python 3.10+、[Go 开发工具](../README.zh.md)和 PostgreSQL 客户端。用 `PGPORT` 和 `PGUSER` 指定本机可丢弃的临时集群和有建库权限的账号。可使用本地认证，或通过 `PGPASSWORD` 提供临时密码。Windows 下给构建产物加上 `.exe` 后缀，使用 `python` 运行脚本。

```sh
python3 -m unittest discover -s scripts -p 'test_deepseek*.py' -v
go build -trimpath -o bin/poketto-eval ./cmd/poketto
python3 scripts/deepseek_eval.py
```

日常质量检查会运行模拟测试，不调用模型服务。默认演练命令使用固定的模拟客户端调用真实 MCP，退出时移除临时数据库。这种演练无法验证模型本身的表现。
