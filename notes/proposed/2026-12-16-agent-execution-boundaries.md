# A single execution path for agent file work

Date: 2026-12-16

## Problem

The [personal agent contract](../implemented/2026-12-14-agent-access.md) supports clients with different grants and hosts without a guest runtime. Requiring execution for every note read would disable those clients. Retaining scratch state and admitting host calls would also change how long private data survives and which effects a guest can cause.

## Proposal

[Issue 14](https://github.com/core607/poketto-go/issues/14) settled opt-in working copies. The [agent contract](../implemented/2026-12-14-agent-access.md) owns that behavior.

Evaluate `repo_exec` as the primary interface for multi-step work. Keep typed calls available until clients can discover, inspect and save their authorized data without accepting new permissions. Decide separately whether to replace any tool, introduce deferred downloads or admit network or host operations. Each needs explicit approval and its own authorization and recovery contract. Existing credentials must gain none of these powers implicitly.

## Alternatives

The [Java file entrance](../../history/java/notes/implemented/2026-09-10-codeact-mcp-entrance.md) removed standalone file tools and required an executor. Its [account copies](../../history/java/notes/implemented/2026-09-14-account-working-copies.md) support reconnects through explicit copy identity. That model needs expiry, conflict recovery and cleanup beyond a single command. [Lease artifacts](../../history/java/notes/implemented/2026-09-10-session-artifacts.md) amortize large transfers but require a fresh access decision on every page. [URL and upload grants](../../history/java/notes/implemented/2026-09-15-mcp-image-transfers.md) add network and credential lifecycles to an offline service.

## Consequences

Keeping the existing paths preserves small clients and explicit per-call data selection. It costs repeated preparation and limits transfers to a single reply. Retention requires separate storage budgets, deletion guarantees and isolation from [participant programs](2026-12-14-sharing-and-interaction.md).

## Acceptance criteria

Before retiring a tool, demonstrate equivalent discovery, output and recovery with supported MCP clients, including installations without Sandcrab. Test credential reduction and revocation during a run, foreign-account denial, stale saves and failure after a write. For any retained data, verify restart, expiry, deletion and grant changes. Before enabling external effects, specify destination restrictions, separate owner consent and how callers distinguish a failed operation from a lost response.
