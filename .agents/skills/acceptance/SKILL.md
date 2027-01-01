---
name: acceptance
description: Use to plan and verify a user-visible outcome and collect replayable evidence for a pull request.
---

# Verify the outcome

For each changed behavior, identify the actor, starting state, action and expected observation. Exercise the actual entry point on the candidate with disposable data. Include the nearest plausible failure and verify what stayed unchanged.

- For UI changes, use a real browser. Check the relevant viewport sizes, back navigation and reload. Inspect the result as a second account or guest when visibility changes.
- For writes, read the saved result in a fresh request. Try a stale revision for conflicting edits. For publication, check the public snapshot and its images after a private edit and after withdrawal.
- For MCP changes, use a client with the intended grant. Verify the durable effect and repeat after denial or revocation. For workspace tools, compare grants, advertised commands and actual execution with a restricted key and with host calls off. Call a hidden operation directly. Revoke access between admission and use, then check both disclosed data and durable effects. Use the native integration for offline execution.

Use [frontend engineering](../frontend-engineering/SKILL.md) to choose interaction cases and [production readiness](../production-readiness/SKILL.md) to follow failures. For uncertain writes, simulate a lost response after commit and verify reconciliation before retry. For intermittent failures, recreate the resource pressure or ordering and observe completion and cleanup. A passing rerun alone proves no fix.

For a replacement, capture the old behavior and a distinguishing failure first. Replay both on the candidate. Verify which implementation handles the new and retained entries, even on error. Inspect the shipped artifact and registrations for retired paths. Check old data, migration and recovery where affected. Separate real observations, simulations and missing evidence.

Record the command or steps and observed result per behavior in the [PR](../../../.github/pull_request_template.md). Link the test or sanitized screenshot when useful. Name skipped checks and remaining risks. A screenshot alone cannot establish persistence or isolation.
