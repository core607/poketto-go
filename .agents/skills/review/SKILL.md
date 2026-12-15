---
name: review
description: Use when reviewing a pull request or a specified repository change.
---

# Reviewing a Poketto Change

This skill is guidance, not a complete checklist. For a review-only request, **output findings only; do not fix things as you go**. If the user also explicitly requests fixes, complete the review and then apply fixes within that scope; do not request the same authorization again.

## Establish the review scope

1. Verify the live base and exact head. Fetch them when necessary; do not trust an old branch name or PR summary.
2. Inspect committed, staged, unstaged, and untracked paths that belong to the requested change.
3. Read the diff and enough owning code, requirements, configuration, tests, and documentation to understand both sides of every changed interface.
4. Follow [AGENTS.md](../../../AGENTS.md) and applicable subtree rules. Use its document routes for the affected subject, and read every decision record the change claims to implement or supersede. Local wording and mechanical changes do not require an unrelated architecture survey.

## Priorities

Correctness, lifecycle (are resources released), security, and broken required behavior come before style.
One substantiated blocking finding beats a list of nitpicks. If nothing substantive is wrong, say so; do not pad.

## Required checks

1. **Intent and decision:** use [product review](../product-review/SKILL.md) for changed behavior and rewrites. Check that the change stays inside the requested scope and settled requirements, and the implementation matches any decision record it implements rather than only its title. Disagreement with a record is a design question, not an automatic veto. Lasting rationale updates its owning record under the creation rule in [AGENTS.md](../../../AGENTS.md); a new record resolves its same-topic audit. A record written for a local UI or mechanical change, or an implemented proposal kept without lasting rationale, is itself a finding.
2. **Correctness and interfaces:** trace producers and consumers, success and failure paths, empty and boundary values, cancellation, retry, idempotency, and cleanup. Defaults and public choices need current-consumer evidence.
3. **Authority and state:** identify the authoritative source for every retained value. Derived projections, caches, events, UI echoes, and acknowledgments update only after the owning operation's commit point.
4. **Concurrency and lifecycle:** check publication-before-ready races, cancellation during waits, callback containment, ownership transfer, rollback, complete detach, and disposal-to-quiescence where applicable.
5. **Security:** trace enforcement to the operation that executes it, including alternate callers that bypass schemas or wrappers. Use the [architecture map](../../../docs/architecture.md) to check session and grant enforcement, provider boundaries, sandbox isolation and secrets on the affected paths.
6. **Bounds:** apply byte, token, item, and time limits to the complete emitted or retained result, including wrappers and metadata. Check tiny, exact, oversized-single-item, and multibyte cases.
7. **Evidence:** tests or replayable evidence must exercise the real entry path and observe external state, durable data, rendered output, or emitted events — not trust the agent's own report. An invalid case should fail for the intended rule.
8. **Documentation:** affected README, Go documentation, user docs, and bilingual public pairs update with the behavior, and new prose meets [prose-standard](../prose-standard/SKILL.md): flag change narration, restated test cases, review history, and rationale repeated outside its home. Generated artifacts change through their owner. A note statement the change makes false is corrected in the same change.

## Poketto invariants to trace

- Verify the account namespace comes from a current session. Trace every read and mutation, including media, version history and restore. A missing or foreign resource must disclose nothing about the other account.
- Verify private contents have no public, logging or caching path. Check output escaping, request size limits and form forgery protections.
- Trace each save from its submitted revision to the local Git reference update. A concurrent change must never be overwritten. Previous revisions must retain their media and a failed save must not appear as a success.
- Treat the filesystem and database as separate durability boundaries. Check restart, failure and cleanup behavior. Include both resources in any recovery claim.

## Reporting findings

For each finding identify location, consequence, triggering conditions and evidence. State any residual risk or unverified behavior even if there are no blockers.
