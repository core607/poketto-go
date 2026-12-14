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

Use the commands in [CI](../../../.github/workflows/check.yml) for each affected surface. Supply an isolated PostgreSQL database through POKETTO_TEST_DATABASE_URL so integration tests actually run. Check formatting and vet before pushing. Reproduce storage behavior with a real Git executable. Linux CI owns the race detector. The [native release job](../../../.github/workflows/sandcrab.yml) verifies the sandbox and MCP path on a real Linux host. Recovery changes need an isolated backup and restore drill.

For user-visible changes, exercise the actual workflows in a real browser against the candidate. For auth and write changes, verify the persisted outcome and cross-account isolation. Record tests and unverified conditions in the PR. Keep secrets, machine-specific instructions and session data out of the tree.

## Delivery

Use the [repository rules](../../../AGENTS.md) for commits, reviews and merges. Diagnose and correct failing checks before pushing. Check CI and reviews on the actual PR head before merging. A pass on a previous revision is stale. Verify the final default branch commit and attribution. This repository has no production deployment.
