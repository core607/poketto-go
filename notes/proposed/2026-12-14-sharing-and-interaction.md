# Profiles, sharing and interactive works

Date: 2026-12-14

## Problem

People want to read other people's work comfortably, share a distinctive page outside the community and try tools that operate on their own data. A reader, the author of the tool and the people taking part can have different permissions.

## Proposal

Give each person a standard profile and a consistent reading experience inside the community. Start with built-in ways to display selected writing, photos and collections. Offer an optional personal world as the outward-facing page, with its own link and custom presentation. An owner can delegate that presentation to a [personal agent](2026-12-14-agents-and-connections.md). Keep private drafts and their history outside the published selection.

For original work the publisher can license, propose allowing reposting and adaptations with credit by default unless the publisher says otherwise. Show two independent choices when publishing. A public link grants neither access to source accounts nor the ability to copy third-party material. The exact terms, software license and handling of exceptions need review before release.

Use a common model for interactive works, including games. Treat creator code as untrusted. A participant chooses what to supply to a specific version of a work. The host mediates inputs and outputs. Keep data-bearing execution isolated from creator-controlled networking, logs, analytics, public state and the primary site session. Restrict a custom page to safe presentation until isolation can be verified.

A participant's result starts private. Showing a common games list requires consent from each contributor for that specific result. Sharing a result, contributing to a room, making a copy and authorizing a connection are separate acts. A copy starts without participant state or grants.

## Alternatives

Arbitrary scripts on the main origin would inherit access to the reader's session. A game-only model like the [Java games contract](../../history/java/notes/implemented/2026-10-09-pocket-games.md) solves a narrower problem. Making every profile a custom page adds work before a first post and makes community navigation inconsistent.

## Consequences

The product can retain recognizable [community interactions](../../history/java/notes/implemented/2026-09-23-community-interactions.md) while authors control their external presentation. Private computation requires enforced output rules. Permission prompts alone cannot prevent a malicious author from embedding inputs in shared results. Discovery, ranking, multiplayer persistence and the precise execution mechanism remain open.

## Acceptance

- A person can publish selected content to a standard profile and share an optional personal world without revealing drafts or requiring readers to configure anything.
- A second person can run an authorized report without revealing their credentials, raw data or private results to its creator. A copy or an updated program cannot inherit the participant's consent.
- A shared comparison exposes only the agreed result. Refusal by either participant keeps their data out of the comparison. Tests exercise the actual isolation and output controls before enabling custom code.
