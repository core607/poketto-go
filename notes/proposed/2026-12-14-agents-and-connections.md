# Personal agents and external connections

Date: 2026-12-14

## Problem

A reader who wants an evening game recommendation should not need to learn storage setup. Giving a trusted personal agent access to notes does not answer whether it may read a connected account, send mail or act through another person's application.

## Proposal

Offer built-in tasks that work by hand and show concrete examples of what a person can delegate to their own AI over MCP. Keep scheduling and agent setup with that client. Leave a hosted assistant and a separate Q&A product out of this scope.

Retain the [CodeAct entry point principle](../../history/java/notes/implemented/2026-09-10-codeact-mcp-entrance.md). An isolated execution can read authorized files, work in temporary files and explicitly save selected changes with an optional message. The host validates ownership, paths and expected revisions. Exiting an execution does not save the working directory. Keep a possible local client CLI distinct from commands available inside a sandbox. Sandcrab integration and command syntax need separate design.

A connection belongs to the account. Keep provider credentials on the host. Offer a read-only view with a description, source, coverage and refresh time. Authorize the personal agent separately for each connection. Split reading from actions that change the provider. Present missing permissions when the owner requests a new feature and allow refusal without losing prior grants. New capabilities never silently expand old grants.

Try a Steam library and playtime view first. Distinguish unavailable or hidden data from zero playtime. A library entry alone does not establish a purchase. A report the owner saves belongs to their [private history](../implemented/2026-12-14-personal-storage.md). Sharing it follows [publication rules](2026-12-14-sharing-and-interaction.md).

## Alternatives

Mirroring every refresh to Git mixes provider churn with deliberate saves. A tool per endpoint duplicates navigation and pagination across providers. Extending the [Java account key model](../../history/java/notes/implemented/2026-10-18-holder-issued-keys-act-for-the-account.md) to all future provider actions would make adding a capability change existing consent.

## Consequences

Files suit inspection and cross-source analysis. The host still needs service-specific adapters for authentication, refresh, rate limits and explicit effects. A dated snapshot can remain useful during an outage. Provider retention and revocation rules must govern cached data. The storage engine, refresh policy and any external write flow remain open.

## Acceptance

- A new owner can complete a built-in task without an agent or remote repository and see how to delegate it.
- A permitted agent can compare the Steam view with private notes. Nothing persists from scratch work until an explicit save succeeds.
- An ungranted or revoked connection is inaccessible to new executions. New scopes require a separate decision. Reading grants no write authority and the sandbox receives no credentials.
