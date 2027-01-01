# Architecture map

[简体中文](architecture.zh.md) · [Product principles](product.md)

[Go](../cmd/poketto/main.go) owns the browser origin. The [HTTP gateway](../internal/site/api.go) sends page and asset reads to the loopback [Next.js renderer](../web/app) when `POKETTO_WEB_URL` is set. It strips cookies, authorization headers and request bodies on that hop. Without a renderer, [Go templates](../internal/site/views) serve the older interface.

The [browser client](../web/lib/client.ts) calls same-origin JSON APIs. Go checks the [session](../internal/account), request origin and CSRF token on writes. Go handles media, the Steam callback and [MCP](../internal/site/agents.go) directly. MCP accepts [revocable keys and OAuth access tokens](../internal/agents) with separate grants per connection. Both interfaces derive the storage root from the authenticated account.

| Follow a change | Where to look | Durable state |
| --- | --- | --- |
| Save or restore a note | [Notebook API](../internal/site/api_notes.go), [notes](../internal/notes), [media](../internal/media) | Each account's local Git history references immutable originals on disk. |
| Publish, read or interact | [Community API](../internal/site/api_community.go), [community](../internal/community) | PostgreSQL owns snapshots, profiles and interactions. A public image request checks the active publication before opening the original. |
| Connect Steam or prepare a showcase | [Steam](../internal/steam), [showcase routes](../internal/site/api_steam.go) | PostgreSQL holds the current connection, private snapshot and selection. |
| Run an offline command | [MCP execution](../internal/site/mcp_workspace.go), [Sandcrab](../internal/sandbox) | The shell is temporary. Commands on one key run serially and share temporary files. Only `sb notes save` selections reach private note history from the shell. |

The [workspace catalog](../internal/site/mcp_catalog.go) selects commands without opening a volume. Add local calculations under the matching [domain](../internal/tools) and host operations under its `host/` package. Register each handler with its full command name. The SDK derives arguments from the input struct and builds both help and dispatch. Keep service dependencies out of the guest build. New persistent effects need their own grant, validation and commit policy.

The [editor](../web/components/Editor.tsx) can cache unsaved text in the current tab. Only a successful server save creates a private revision. The [built-in picker](../web/components/public/Reader.tsx) draws in the reader’s browser. Using their own library requires confirmation and supplies only game IDs and names for that view.

PostgreSQL also holds accounts, sessions and key digests. Recover the database and data directory as a matching pair using the [pilot guide](deployment.md). The [decisions](../notes/README.md) explain the trust boundaries and trade-offs.
