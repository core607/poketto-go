---
name: pre-push-checks
description: Use before splitting or delegating a large goal, when preparing a push or pull request, or when assessing delivery readiness.
---

# Pre-Push Checks

Run the checks affected by the change. Report which commands ran and what they verified; a CI job that was skipped supplies no evidence.

## Plan one reviewable outcome per PR

Before parallel work, assign each PR a purpose, base and acceptance check. Split unrelated behavior, mechanical edits and infrastructure onto separate branches. Keep the code, tests and documentation needed for one working change together. A dependent PR can target its predecessor. Describe only what each PR changes relative to its base and recheck the diff when the base changes.

The [size check](../../../scripts/check_pr_size.py) measures the whole PR from its merge base. It warns above 500 review lines or 25 files and fails above 1,000 review lines. Additions and deletions count, including CSS, tests and docs. A whole text file deletion counts as one line. Binary files, `go.sum` and `web/package-lock.json` count toward file totals only.

At a warning, split separable work or explain in the PR why it belongs together. At a failure, split before pushing. Extra commits on the same branch do not reduce the diff. Keep the tests that prove each outcome.

## Inspect the outgoing change

Confirm the repository, branch, and worktree state, then read the complete diff against the live PR base or intended target branch, including staged, unstaged, and untracked files. Do not guess the base from a stale local branch, and re-inspect after a base merge or rebase.

```sh
git rev-parse --show-toplevel
git status --short --branch
```

Stage the intended files, including new files. Run `python3 scripts/check_pr_size.py origin/main --cached` before committing and `python3 scripts/check_pr_size.py origin/main HEAD` before pushing. Substitute the fetched target for a different base. Use `python` on Windows.

## Check what leaves the repository

Before committing, inspect staged content, file types, generated files, identities and message. Before pushing, compare every effective push destination after URL rewriting with the authorized repository, owner, stable ID, visibility and exact target ref. Use trusted platform state, not the candidate's claims. Stop on redirects or unexpected recipients. Inspect every outgoing commit, including side parents, metadata and files deleted later.

Check disclosure separately for branch names, PR text, logs and attachments, including hidden metadata. Verify the audience and any automatic external actions before sharing. Hold an unverified disclosure. If material already escaped, stop propagation and report the location privately without reproducing it.

## Evidence

Use the commands in [CI](../../../.github/workflows/check.yml) for each affected surface. Supply an isolated PostgreSQL database through POKETTO_TEST_DATABASE_URL so integration tests actually run. Check formatting and vet before pushing. Reproduce storage behavior with a real Git executable. Linux CI owns the race detector. The [native release job](../../../.github/workflows/sandcrab.yml) verifies the sandbox and MCP path on a real Linux host. For recovery changes run the [isolated restore drill](../../../README.md#verify) on the candidate.

Follow [acceptance](../acceptance/SKILL.md) for changed behavior. For workflow changes run `python3 scripts/test_ci.py` and `python3 scripts/test_web_ci.py` with PyYAML and inspect the actual job graph. For frontend work run the [browser suite](../../../README.md#verify) against a production build with disposable users. Linux CI tests the packaged runtime. A passing build cannot establish layout quality or grant isolation. Keep secrets, machine-specific instructions and session data out of the tree.

## Delivery

Use the [repository rules](../../../AGENTS.md) for commits, reviews and merges. Diagnose and correct failing checks before pushing. Check reviews and the `quality` result on the actual PR head before merging. A failed, cancelled, missing or skipped dependency blocks delivery. Separate scheduled drills and advisory reports never substitute for required evidence. A pass on a previous revision is stale. Verify the final default branch commit and attribution. If [automatic deployment](../../../docs/deployment.md#automatic-deployment-to-two-nodes) is enabled, verify the deploy job for that revision separately.

Respect assignment limits on publication and merge. Read back the target and revision after each authorized write. Resolve an ambiguous result before retrying. A queued merge is not a merged change. Check for dependents before removing a branch. Use non-closing references until all required changes land and the tracked outcome itself passes acceptance. Verify parent outcomes separately.
