# Personal agents and external data

Date: 2026-12-14

## Problem

An owner wants their own AI to work with private notes and recommend games. A credential that silently gains access to every new connection or publication surface gives that client more authority than the owner reviewed.

## Decision

A personal MCP client uses its own expiring bearer key. The server stores a digest. Each request resolves the owner and each tool checks the current grant after reading its arguments. Notes, note writes, presentation drafts, isolated execution and a specific Steam link have distinct permissions. A Steam showcase draft also requires library access. An agent cannot publish, edit permissions, refresh Steam, post a comment or act as a different account.

Browser consent binds the Steam grant to the local link ID. The verified Steam identity and host Web API key remain outside the agent projection. Reconnecting creates a fresh link and prior grants stop matching. A successful manual refresh replaces a dated private snapshot. Missing playtime stays unknown. An invisible collection and a known empty list lead to different conclusions.

The [Sandcrab adapter](../../internal/sandbox/sandbox.go) opens a fresh offline session on a trusted local service. Only selected Markdown bodies, a guide, the requested Steam projection and optional pinned toolbox code enter it. One explicit file capture can become a private save after successful execution and confirmed cleanup. Edits retain the expected revision, existing attachments and source credit. A command without capture has no persistence. An unavailable service cannot cause a host shell to run.

## Alternatives

The [Java account-wide key decision](../../history/java/notes/implemented/2026-10-18-holder-issued-keys-act-for-the-account.md) simplified owner actions, but extending it to new providers would make a new feature silently change consent. Mirroring every refresh into [personal history](2026-12-14-personal-storage.md) would mix provider churn with intentional saves. A separate model tool for every file operation would duplicate the [CodeAct entry point](../../history/java/notes/implemented/2026-09-10-codeact-mcp-entrance.md).

## Consequences

Small typed tools keep notes and built-in drafts usable on hosts without Sandcrab. A provider adapter still owns authentication, data coverage and failures. Grants apply at admission. Long executions recheck before returning results and saving. Revocation cannot erase data already disclosed to the client or an admitted guest. The host and the agent chosen by the owner must be trusted. A missing reply after a save requires inspection before retrying.

## Verification

[Key lifecycle](../../internal/agents/store_test.go), [provider contracts](../../internal/steam/steam_test.go), [HTTP boundaries](../../internal/site/security_test.go), [MCP workflow](../../internal/site/agents_test.go), [offline protocol](../../internal/sandbox/protocol_test.go) and [native release](../../.github/workflows/sandcrab.yml) cover these decisions.
