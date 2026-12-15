# Optional DeepSeek reports

[简体中文](agent-evaluation.zh.md) · [Required checks](../.github/workflows/check.yml)

Both workflows are off by default and independent of `quality`. Before enabling paid requests, the repository owner must restrict the `deepseek` environment to `main` and put `DEEPSEEK_API_KEY` there. In Actions, select `main` and check `confirm_paid` to authorize a single run. A rerun does not authorize another payment. Automatic runs require separate **repository variables**. Unset them to stop new automatic requests.

| Report | Automatic opt-in | Data sent and limits per run |
| --- | --- | --- |
| [Advisory review](../.github/workflows/deepseek-review.yml) | `DEEPSEEK_AUTO_REVIEW=true` after a successful first run of Quality checks on an internal PR | One call with the first 24,000 bytes of the public diff or less to fit the encoded request. Four-minute job timeout. |
| [Agent evaluation](../.github/workflows/deepseek-evaluation.yml) | `DEEPSEEK_NIGHTLY_EVAL=true` daily at 03:43 UTC | Up to two calls with the task, tool definitions and synthetic game names and minutes. Seven-minute job timeout. |

Each [request](../scripts/deepseek.py) uses [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/) with thinking disabled, a 32 KiB request limit, 768 output tokens and no retry. Charges depend on usage. Each new eligible PR run may incur a charge.

## Read the results

For manual review, enter the number of an open same-repository PR targeting `main`. The [reviewer](../scripts/deepseek_review.py) reads the diff via GitHub's API, checks the revisions before and after and runs only trusted code from `main`. Never include secrets in a diff. The model has no tools. The Actions summary shows the filtered text, head SHA and the actual prefix size if truncated. Treat every suggestion as untrusted, especially for partial diffs. Verify it against the code. The job cannot comment or approve.

The [evaluation](../scripts/deepseek_eval.py) starts a loopback server with a fresh database and data directory. It issues a temporary key for notes and the Steam demo, initializes Streamable HTTP MCP and checks the available tools and grants. Access to original images fails the trial. The model must read the library, select the game with the highest recent playtime and save just its name in one private note. The test reopens the note through the owner session. A guest must be redirected to login without receiving private content. Discovery must hide the note, and the public feed must be empty on versions with a feed API. A pass measures this task only.

## Rehearse without a key

Use Python 3.10+, the [Go development tools](../README.md) and PostgreSQL clients. Set `PGPORT` and `PGUSER` for a disposable loopback cluster with database creation rights. Use local authentication or a temporary password through `PGPASSWORD`. On Windows append `.exe` to the build output and use `python`.

```sh
python3 -m unittest discover -s scripts -p 'test_deepseek*.py' -v
go build -trimpath -o bin/poketto-eval ./cmd/poketto
python3 scripts/deepseek_eval.py
```

Quality checks run the mocked tests with no provider access. The default rehearsal command uses a scripted client against real MCP and removes its temporary database on exit. It cannot verify model behavior.
