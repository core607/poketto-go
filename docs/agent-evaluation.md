# Optional DeepSeek reports

[简体中文](agent-evaluation.zh.md) · [Required checks](../.github/workflows/check.yml)

Both workflows are off by default and independent of `quality`. Before enabling paid requests, the repository owner must restrict the `deepseek` environment to `main` and put `DEEPSEEK_API_KEY` there. In Actions, select `main` and check `confirm_paid` to authorize a single run. A rerun does not authorize another payment. Automatic runs require separate **repository variables**. Unset them to stop new automatic requests.

| Report | Automatic opt-in | Data sent and limits per run |
| --- | --- | --- |
| [Advisory review](../.github/workflows/deepseek-review.yml) | `DEEPSEEK_AUTO_REVIEW=true` after a successful first run of Quality checks on an internal PR | Public patch index and source paths, then the patch and source lines the agent selects. Fifteen-minute job timeout. |
| [Agent evaluation](../.github/workflows/deepseek-evaluation.yml) | `DEEPSEEK_NIGHTLY_EVAL=true` daily at 03:43 UTC | Task, tool definitions, synthetic games and results from a disposable notebook. Fifteen-minute job timeout. |

Each [request](../scripts/deepseek.py) uses [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/) with thinking disabled, at most 128 KiB of input, 4,096 output tokens and no automatic retry. Each job tracks input tokens plus four times the output tokens. It reserves one unit per request byte and the full output allowance before the next call, stopping if the estimate exceeds one million units. Logs show cumulative usage. Actual charges depend on provider rates and cache hits.

## Read the results

For manual review, enter the number of an open same-repository PR targeting `main`. The [reviewer](../scripts/deepseek_review.py) checks both revisions before and after review. Only trusted code from `main` runs. The agent reads public patches and permitted source files at the pinned head through GitHub’s API. One read returns at most 200 lines and 24,000 bytes. Never include secrets in source. Check the Actions summary for the head SHA, actual reads, omitted patches and unread lines. Verify suggestions against the code. The job cannot execute changes, comment or approve.

The [evaluation](../scripts/deepseek_eval.py) starts a loopback server with a fresh database and data directory. It checks the temporary key’s grants and gives the agent only `repo_exec` with `{}` or a command. Commands share one offline Sandcrab workspace containing a demo Steam library. The agent can inspect the files, write a report, save it privately with `sb notes save` and verify its work. The provider receives command output, exit status and save receipts. The server and sandbox receive no provider key.

The evaluator reads the owner API to check the top game and the saved revision of a single, never-published note. The note must rank known recent minutes in descending order, then list every game in the library with its lifetime minutes and purchase status. Zero recorded minutes and unknown playtime must stay distinct. The snapshot supplies no purchase history, so purchase status must remain unknown. A guest must be denied both the page and the API. Discovery and the public feed must reveal no private content. Logs record calls and saves without command text or output. A pass covers this task only.

## Rehearse without a key

Run the mocked tests with Python 3.10+ on any development machine.

```sh
python3 -m unittest discover -s scripts -p 'test_deepseek*.py' -v
```

The required [native job](../.github/workflows/sandcrab.yml) runs a scripted client against real MCP. To repeat it, use a disposable x86-64 Linux host with systemd, cgroup v2, sudo, the [Go development tools](../README.md) and PostgreSQL clients. Set `POKETTO_TEST_DATABASE_URL` for the disposable test database. Set `PGPORT` and `PGUSER` for a disposable loopback cluster with database creation rights. Use local authentication or a temporary password through `PGPASSWORD`. Download and verify the [pinned service](../.github/ci/sandcrab-release.txt) with Python 3 and curl.

```sh
archive=$(mktemp)
SHA256=$(python3 scripts/sandcrab_release.py --download "$archive") &&
  bash scripts/test-sandcrab-release.sh "$archive" "$SHA256"
```

The client ranks games from the mounted snapshot and saves the report in a second command. The rehearsal removes its temporary database on exit. It makes no provider requests and cannot verify model behavior.
