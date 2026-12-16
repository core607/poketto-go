# A private file history for each account

Date: 2026-12-14

## Problem

A person should be able to register, write and recover an earlier draft without choosing a workspace, creating a remote repository or granting access to an external provider. The service must keep private files isolated and retain the images used by an old draft.

## Decision

PostgreSQL owns account identity and revocable sessions. Registration provisions storage under a random account identifier before committing the account. The session selects that identifier for every private operation. Missing storage after registration is an error. The service controls the directories and Git configuration.

One local bare Git repository per account owns Markdown history. A save checks the last commit affecting the specific note, then advances the account branch only if its previous tip still matches. An unrelated change permits a fresh attempt against the new tip. A change to the same note requires the writer to resolve the conflict. A [batch](../../internal/notes/batch_test.go) validates every selected predecessor against one branch tip and publishes one commit, so a stale edit cannot expose the rest of the batch. The caller can recheck its authority immediately before each publication attempt. Restore appends the selected contents with the current revision as predecessor, including when the text is identical. A timed-out publication can succeed if the new commit is reachable from the branch.

The service validates the image batch and publishes immutable originals under the same account before referencing their digests in Git. Historical references keep their meaning when a later draft drops an image. This carries forward the [original separation of content and media](../../history/java/notes/implemented/2026-09-09-codeact-content-and-media.md).

## Alternatives

The [remote authority](../../history/java/notes/implemented/2026-09-01-remote-repository-authority.md) allows direct external pushes and disposable local caches. Requiring that setup at registration introduces the provider credentials and lifecycle that motivated the [earlier rejection of automatic provisioning](../../history/java/notes/rejected/2026-09-01-consumer-accounts-and-personal-workspaces.md). A local repository removes that dependency.

Plain current files simplify copying but need another mechanism to recover revisions. Committing original media alongside text makes each history copy carry the binary payloads. A shared repository would make a single account's history harder to isolate or export.

## Consequences

The host holds durable private data. Recovery needs a consistent copy of the database, histories and originals. Git alone cannot recover an account. Listing reads the current blobs and scans back to the least recently changed note. This favors a small installation and avoids another index to reconcile.

Database commit, image publication and Git updates cannot form one transaction. An interrupted registration can leave a directory and a failed save can leave complete images. Cleanup requires an offline check against committed account IDs and every retained revision. Deleting files during rollback risks losing a concurrent save. The service leaves them in place.

## Verification

[Account tests](../../internal/account/account_test.go), [Git tests](../../internal/notes/notes_test.go), [media tests](../../internal/media/media_test.go) and [TestPrivateNotebookWorkflow](../../internal/site/site_test.go) cover these boundaries. The account and HTTP suites require PostgreSQL.
