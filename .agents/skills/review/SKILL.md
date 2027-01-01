---
name: review
description: Use for semantic review of a pull request, a specified change, a reported defect or a module boundary.
---

# Reviewing a Poketto Change

This skill is guidance, not a complete checklist. For a review-only request, **output findings only; do not fix things as you go**. If the user also explicitly requests fixes, complete the review and then apply fixes within that scope; do not request the same authorization again.

## Establish the review scope

1. For an existing defect, establish the affected revision and reproduction path. For a change, verify the live base and exact head. Fetch them when necessary; do not trust an old branch name or PR summary.
2. For a change, inspect committed, staged, unstaged, and untracked paths that belong to it.
3. Read any relevant diff and enough owning code, requirements, configuration, tests, and documentation to understand both sides of every changed interface.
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

## Follow the affected boundary

For design changes, compare the actual calls, data freshness and configuration sources with the [design constraints](../architecture-design/SKILL.md). Show which input or setting exposes a hard-coded policy. For a rewrite, check each reuse exception and look for [obsolete paths](../find-simplifications/SKILL.md) in the delivered result.

For structural changes, trace a decision from its caller to its owner and tests. Check dependency direction, cycles and newly exposed internals. Identify the caller and consequence, not a directory size. For moves, check loaders, test discovery, build inputs and exclusions, packaging and startup instructions. Exercise the delivered entry without sibling checkouts when independent use is promised.

Check layout and interactions with [frontend engineering](../frontend-engineering/SKILL.md). Trace failures and runtime behavior with [production readiness](../production-readiness/SKILL.md).

## Poketto invariants to trace

- For list and preload paths, compare one item with a representative full page. Count subprocesses, queries and bytes read, not just output size. Look for repeated reads after a batch fetch. Check that any reduction preserves the same snapshot, per-item revisions, limits and stale-write protection.
- Verify the account namespace comes from a current session. Trace every read and mutation, including media, version history and restore. A missing or foreign resource must disclose nothing about the other account.
- Verify private contents have no public, logging or caching path. Check output escaping, request size limits and form forgery protections.
- Trace each save from its submitted revision to the local Git reference update. A concurrent change must never be overwritten. Previous revisions must retain their media and a failed save must not appear as a success.
- Treat the filesystem and database as separate durability boundaries. Check restart, failure and cleanup behavior. Include both resources in any recovery claim.

## Weigh review evidence

Reuse a trusted semantic review only for the revision and scope it examined. Check coverage and reproduce material findings. A green build is not a review. When independent review is wanted and no current report suffices, use an authorized independent reviewer if available. Label self-review and gaps. Never enable a paid or external review without permission. Missing advisory feedback is not a required check failure; unresolved defects still matter.

## Reporting findings

For each finding identify location, consequence, triggering conditions and evidence. State any residual risk or unverified behavior even if there are no blockers.
