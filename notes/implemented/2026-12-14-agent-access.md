# Personal agents and external data

Date: 2026-12-14

## Problem

An owner wants their own AI to work with private notes and recommend games. A credential that silently gains access to every new connection or publication surface gives that client more authority than the owner reviewed.

## Decision

A personal MCP client uses its own expiring bearer key. The server stores a digest. Changing grants compares and increments the key revision. An older tab cannot silently reinstate permissions withdrawn elsewhere. Each request resolves the owner and each tool checks the current grant after reading its arguments. Note reading, original images, note writes, presentation drafts and a specific Steam link have distinct permissions. Approval on a workspace-enabled host covers execution and temporary storage together. Older keys require renewed consent unless both were already approved. A Steam showcase draft also requires library access. An agent cannot publish, edit permissions, refresh Steam, post a comment or act as a different account.

Browser consent binds the Steam grant to the local link ID. The verified Steam identity and host Web API key remain outside the agent projection. Reconnecting creates a fresh link and prior grants stop matching. A successful manual refresh replaces a dated private snapshot. Missing playtime stays unknown. An invisible collection and a known empty list lead to different conclusions.

The [Sandcrab adapter](../../internal/sandbox/sandbox.go) opens a fresh offline session on a trusted local service. A bounded snapshot of authorized notes and games initializes the workspace once. Refresh commands replace specific inputs so local edits survive. The application authorizes each input separately. A note can contain private originals with embedded metadata, so a Markdown grant alone cannot read them. Image access requires explicit opt-in, including on existing keys. The current note revision and attachment position bind the selection.

The [workspace ledger](../../internal/agents/copies.go) binds one volume to the account, key, revision and authorized Steam link. A key is stable across reconnects. Client-provided task or subagent names cannot establish separate identities. Serializing commands under the key prevents concurrent writes to the same files. Separate keys isolate scratch files while sharing committed account history. Every invocation gets a fresh shell to exclude processes and environment variables. Expiry denies reuse even if cleanup is delayed. Restores exclude scratch data and require new keys. [Lease tests](../../internal/agents/workspace_test.go) cover revision changes, restart and cleanup.

A caller can receive one bounded artifact inline after successful execution and cleanup. The reply creates no reusable download authority. Edits retain existing attachments and source credit. An unavailable service cannot cause a host shell to run.

The optional [staging operation](../../internal/site/mcp_save.go) accepts one selection during a retained command. An immediate write would outlive a failed command and could race the reply. The agent sends path digests through the guest bridge. The application verifies each requested snapshot against its digest, admits only bounded Markdown and an optional image, and commits the batch after successful teardown. These are independent file snapshots with one Git publication, not a simultaneous directory snapshot. A modified manifest grants no authority. An edit must match the recorded baseline or explicitly name the same note and the current revision after reconciliation.

## Alternatives

The [Java account-wide key decision](../../history/java/notes/implemented/2026-10-18-holder-issued-keys-act-for-the-account.md) simplified owner actions, but extending it to new providers would make a new feature silently change consent. Mirroring every refresh into [personal history](2026-12-14-personal-storage.md) would mix provider churn with intentional saves. A separate model tool for every file operation would duplicate the [CodeAct entry point](../../history/java/notes/implemented/2026-09-10-codeact-mcp-entrance.md).

## Consequences

All keys discover the same two tools. The [execution entry point](../../internal/site/mcp_workspace.go) reports current permissions without allocating storage. A second set of direct tools would have to duplicate every permission, input and commit check. Hosts without workspace storage therefore support only grant discovery and public browsing. A separate [public reader](../../internal/site/wander.go) always uses the anonymous view to keep private state out of discovery. The [Java account copies](../../history/java/notes/implemented/2026-09-14-account-working-copies.md) could survive reconnects at the cost of a longer deletion window. Commands sharing a key can read each other’s unfinished work until expiry. A deferred download credential or network bridge would add a separate grant and retention lifecycle. A provider adapter still owns authentication, data coverage and failures. Grants apply at admission. Long executions recheck before returning results and saving. Revocation cannot erase data already disclosed to the client or an admitted guest. The host and the agent chosen by the owner must be trusted. A missing reply after a save requires inspection before retrying.

## Verification

[Key lifecycle](../../internal/agents/store_test.go), [provider contracts](../../internal/steam/steam_test.go), [HTTP boundaries](../../internal/site/security_test.go), [MCP workflow](../../internal/site/agents_test.go), [image access and owner publication](../../internal/site/mcp_acceptance_test.go), [output handling](../../internal/site/mcp_exec_test.go), [offline protocol](../../internal/sandbox/protocol_test.go) and [native release](../../.github/workflows/sandcrab.yml) cover these decisions.
