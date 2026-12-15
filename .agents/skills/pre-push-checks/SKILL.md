---
name: pre-push-checks
description: Use when preparing a push or pull request, or assessing delivery readiness. Reporting an individual test result does not require this workflow.
---

# Pre-Push Checks

Run the checks affected by the change. Report which commands ran and what they verified; a CI job that was skipped supplies no evidence.

## Inspect the outgoing change

Confirm the repository, branch, and worktree state, then read the complete diff against the live PR base or intended target branch, including staged, unstaged, and untracked files. Do not guess the base from a stale local branch, and re-inspect after a base merge or rebase.

```sh
git rev-parse --show-toplevel
git status --short --branch
```

## Evidence

Use the commands in [CI](../../../.github/workflows/check.yml) for each affected surface. Supply an isolated PostgreSQL database through POKETTO_TEST_DATABASE_URL so integration tests actually run. Check formatting and vet before pushing. Reproduce storage behavior with a real Git executable. Linux CI owns the race detector. The [native release job](../../../.github/workflows/sandcrab.yml) verifies the sandbox and MCP path on a real Linux host. For recovery changes run the [isolated restore drill](../../../README.md#verify) on the candidate.

Follow [acceptance](../acceptance/SKILL.md) for changed behavior. For workflow changes run `python3 scripts/test_ci.py` and `python3 scripts/test_web_ci.py` with PyYAML and inspect the actual job graph. For frontend work run the [browser suite](../../../README.md#verify) against a production build with disposable users. Linux CI tests the packaged runtime. A passing build cannot establish layout quality or grant isolation. Keep secrets, machine-specific instructions and session data out of the tree.

## Delivery

Use the [repository rules](../../../AGENTS.md) for commits, reviews and merges. Diagnose and correct failing checks before pushing. Check reviews and the `quality` result on the actual PR head before merging. A failed, cancelled, missing or skipped dependency blocks delivery. Separate scheduled drills and advisory reports never substitute for required evidence. A pass on a previous revision is stale. Verify the final default branch commit and attribution. This repository has no production deployment.
