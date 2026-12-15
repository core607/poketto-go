# Architecture map

[简体中文](architecture.zh.md) · [Product principles](product.md)

[Poketto](../cmd/poketto/main.go) starts one HTTP server. [Site](../internal/site/site.go) assembles the stores and routes. Browser requests use [account sessions](../internal/account). The [MCP endpoint](../internal/site/agents.go) uses [personal keys](../internal/agents). Both paths resolve the account before accessing its files.

| Follow a change | Where to look | Durable state |
| --- | --- | --- |
| Save or restore a note | [Notebook](../internal/site/notebook.go), [notes](../internal/notes), [media](../internal/media) | Each account's local Git history references immutable originals on disk. |
| Publish, read or interact | [Publication](../internal/site/community_publish.go), [community](../internal/community) | PostgreSQL owns snapshots, profiles and interactions. A public image request checks the active publication before opening the original. |
| Connect Steam or prepare a showcase | [Steam](../internal/steam), [showcase routes](../internal/site/steam.go) | PostgreSQL holds the current connection, private snapshot and selection. |
| Run an offline command | [MCP tools](../internal/site/mcp.go), [Sandcrab](../internal/sandbox) | The guest is temporary. A selected result can become a private save through the note store. |

PostgreSQL also holds accounts, sessions and key digests. Recover the database and data directory as a matching pair using the [pilot guide](deployment.md). The [decisions](../notes/README.md) explain the trust boundaries and trade-offs.
