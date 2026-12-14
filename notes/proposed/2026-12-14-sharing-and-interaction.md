# Participant data in interactive works

Date: 2026-12-14

## Problem

A reader may want to try somebody else's program on their own data without sending the raw inputs or secrets to its creator. A room may have several participants with different grants.

## Proposal

Treat creator code as untrusted. A participant chooses what to supply to a specific version of a work. Keep its computation separate from personal agents, primary browser sessions, creator networking, logging, analytics and shared state. The host must mediate inputs and outputs. Results begin private. A shared comparison needs each contributor's consent to that specific disclosure.

Keep running a work, publishing a result, making a copy and joining a room independent. A new version or a copy starts without participant state or grants. Design a shared model for interactive works, including games. The [built-in showcase](../implemented/2026-12-14-publication.md) and standard publishing do not execute creator code.

## Alternatives

Arbitrary scripts on the primary origin would inherit browser authority. A [game-specific runtime](../../history/java/notes/implemented/2026-10-09-pocket-games.md) solves a narrower problem. Reusing the [personal agent grant](../implemented/2026-12-14-agent-access.md) would transfer trust to an unrelated author.

## Consequences

Private computation needs enforced disclosure controls. Prompts alone cannot prevent embedding inputs in a shared result. Multiplayer persistence, the execution boundary and exact third-party license terms remain open. Scheduling stays with the owner's client. Revisit new providers, public ranking or hosting a personal assistant only with separate requirements.

## Acceptance

A second person can run an authorized report without disclosing credentials, raw data or a private result to its creator. A shared comparison exposes only the agreed output. Refusal keeps that person's data out. Verify actual isolation, network restrictions, revocation, version changes and shared output controls before enabling creator code.
