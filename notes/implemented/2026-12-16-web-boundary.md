# A community frontend on the account origin

Date: 2026-12-16

## Problem

People should be able to move from discovery to a work, its author and their own writing without setting up a space or a repository. Publishing, changing an agent grant and linking Steam need one source of authorization across the richer interface and the smaller installation.

## Decision

Serve the community frontend through the account origin. Go retains sessions, provider credentials, storage, publication and MCP. A separate Next.js process renders the application shell. Its loopback gateway receives only page and asset reads with selected presentation headers. Browser code loads data and submits changes directly to Go. A successful page request never proves that its visitor has a valid account. An ingress that requires admission must use an authenticated Go endpoint.

The browser can retain unfinished text in the current tab until the account changes. It never publishes on save. The owner reviews the stored revision, selected images and reuse choices. The [publication rules](2026-12-14-publication.md) apply equally to an album, Markdown, a text melody or a list of game choices. Only built-in renderers execute. A reader's one-time game selection stays within the first-party page.

## Alternatives

Go templates keep the smallest deployment practical, at the cost of separate presentation code for interactive previews and editing. The [Java frontend](../../history/java/notes/implemented/2026-08-30-nextjs-frontend.md) separated rendering from application authority while fetching public content for server-side rendering. Avoiding server-side account access here keeps the renderer out of private flows and avoids a second client for the pilot's admission policy. Allowing arbitrary theme scripts would give creators the reader's origin privileges.

## Consequences

The community interface needs JavaScript and another supervised process. Initial documents provide less information to link crawlers. Running on one origin keeps browser cookies and write checks in one place but makes every deployed application script trusted. The renderer needs the same review as Go, even though it receives no credentials.

## Verification

[Gateway and owner checks](../../internal/site/api_owner_test.go), [browser journeys](../../web/e2e) and the [release test](../../scripts/test-web-release.sh) cover the process boundary and end-to-end behavior.
