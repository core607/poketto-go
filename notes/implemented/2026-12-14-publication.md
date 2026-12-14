# Publication and participation

Date: 2026-12-14

## Problem

A person can share a game collection or adapt a note while keeping private material out of community reading, copies and public profiles. A later edit or synchronization must not change what the reader sees without a new publication decision.

## Decision

A game showcase is a built-in content type. A personal agent or the owner prepares a private selection. The browser confirms a specific rendering. A database transaction verifies its current link and preview digest before publishing only the selected games and optional times. The community receives no Steam identifier, key or private library. Removing a link removes private connection state. The owner can withdraw the published selection separately.

A published note is a snapshot of the chosen revision and explicitly selected images. The public route resolves authorization through the active publication and version. An image digest by itself grants no public access. A refresh of the public post requires the expected publication version. Withdrawal removes the public content while [private history](2026-12-14-personal-storage.md) remains available.

Reposts reference the original. An authorized adaptation copies only the public version and its media into the recipient's private history. The server keeps source credit apart from the editable body and includes it on subsequent publication. Withdrawal prevents new adaptations and hides reposts. Existing independent copies remain. The two author choices apply to notes. Neither authorizes copying an account, connection, executable program or provider credential.

The standard profile and the separately enabled personal world share the same public selection. The latter adds a presentation chosen from host templates. An [agent](2026-12-14-agent-access.md) can propose a private design. The owner decides whether to publish it.

## Alternatives

Serving a live private file would expose later edits. Giving every viewer a copy would prevent withdrawal of reposts. The [Java game runtime](../../history/java/notes/implemented/2026-10-09-pocket-games.md) requires execution and state isolation that a read-only collection does not need. Arbitrary scripts on a shared origin would inherit the reader's browser authority.

## Consequences

The service stores public snapshots alongside account data in PostgreSQL. It must back up that database with the complete file store. The [community](../../history/java/notes/implemented/2026-09-23-community-interactions.md) has one consistent reading surface. A creator has a smaller set of presentation choices until stronger isolation is available. Withdrawal cannot undo independent copies or previous disclosure.

## Verification

[Community storage](../../internal/community/community_test.go), [community browser flows](../../internal/site/community_test.go), [Steam publication](../../internal/site/steam_test.go) and [MCP integration](../../internal/site/agents_test.go) exercise private drafts, confirmed sharing and later changes.
