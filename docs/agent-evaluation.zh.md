# 可选的 DeepSeek 报告

[English](agent-evaluation.md) · [必跑检查](../.github/workflows/check.yml)

两条工作流默认关闭，均不影响 `quality`。启用付费请求前，仓库所有者必须将 `deepseek` 环境限制在 `main`，把 `DEEPSEEK_API_KEY` 存在该环境中。在 Actions 中选定 `main` 并勾选 `confirm_paid`，可以授权一次付费运行。重新运行旧任务不会再次调用模型。自动运行需要分别设置**仓库变量**，删除变量即可停止后续自动请求。

| 报告 | 自动运行开关 | 每次运行发送的数据和限制 |
| --- | --- | --- |
| [审阅建议](../.github/workflows/deepseek-review.yml) | 设置 `DEEPSEEK_AUTO_REVIEW=true`，同仓库 PR 首次运行 Quality checks 成功后触发 | 先发送公开差异索引和源码路径，再按智能体选择提供差异和源码片段。任务限时 15 分钟。 |
| [智能体评测](../.github/workflows/deepseek-evaluation.yml) | 设置 `DEEPSEEK_NIGHTLY_EVAL=true`，每天 UTC 03:43 运行 | 发送任务、工具定义、模拟游戏和一次性笔记本中的操作结果。任务限时 15 分钟。 |

[请求](../scripts/deepseek.py)使用关闭思考模式的 [DeepSeek Flash](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/)。每次请求最多 128 KiB，最多输出 4,096 个 token，不自动重试。每个任务按输入 token 数加上输出 token 数的四倍累计用量。每次发出请求前，按请求的字节数和最大输出量预留额度，预计累计超过一百万单位就停止。日志记录累计用量。实际费用取决于服务商费率和缓存命中情况。

## 查看结果

手动审阅时，输入同仓库中仍开放、目标分支为 `main` 的 PR 编号。[审阅脚本](../scripts/deepseek_review.py)在审阅前后核对两个分支的版本，只运行 `main` 上的可信代码。智能体通过 GitHub API 读取公开差异和指定提交中允许查阅的源码，每次最多 200 行、24,000 字节。请勿在源码中包含秘密信息。Actions 摘要会列出提交 SHA、实际读取范围、无法获取的差异数量和未读行数。所有建议都要回到代码核实。任务无权执行改动、评论或批准 PR。

[评测脚本](../scripts/deepseek_eval.py)用新数据库和新目录在回环地址启动服务。核对临时钥匙的权限后，只向智能体开放 `repo_exec`，参数限于 `{}` 或一条命令。各条命令共用一个离线的 Sandcrab 工作区，其中已载入 Steam 示例游戏库。智能体可以查看文件、撰写报告、用 `sb notes save` 私下保存并核对结果。模型服务商会收到命令输出、退出状态和保存回执。测试服务器和沙箱均不会收到模型服务密钥。

脚本通过作者 API 独立核实榜首游戏和保存的版本，并确认只有一篇从未发布的笔记，正文先按近期分钟数从高到低列出近期时长已知的游戏，再逐一列出所有在库游戏的累计时长和购买情况。累计记录为零和时长未知必须分开。快照没有购买记录，购买情况只能写未知。访客无法访问私稿页面和接口，发现页和公开信息流不得泄露私稿。日志记录调用与保存情况，省略命令原文和输出。通过仅代表这条任务成功。

## 无钥匙演练

在开发机上用 Python 3.10+ 运行模拟测试。

```sh
python3 -m unittest discover -s scripts -p 'test_deepseek*.py' -v
```

必跑的[原生集成任务](../.github/workflows/sandcrab.yml)会用脚本客户端调用真实 MCP。复现时需要一台可丢弃的 x86-64 Linux 主机，配有 systemd、cgroup v2、sudo、[Go 开发工具](../README.zh.md)和 PostgreSQL 客户端。用 `POKETTO_TEST_DATABASE_URL` 指定可丢弃的测试数据库。用 `PGPORT` 和 `PGUSER` 指定本机可丢弃的临时集群和有建库权限的账号。可使用本地认证，或通过 `PGPASSWORD` 提供临时密码。用 Python 3 和 curl 下载并验证[指定的服务版本](../.github/ci/sandcrab-release.txt)。

```sh
archive=$(mktemp)
SHA256=$(python3 scripts/sandcrab_release.py --download "$archive") &&
  bash scripts/test-sandcrab-release.sh "$archive" "$SHA256"
```

客户端根据工作区内的快照给游戏排序，再用第二条命令保存报告。演练退出时移除临时数据库，全程不调用模型服务，无法验证模型本身的表现。
