---
name: deployment
description: Use when preparing, rehearsing or carrying out an authorized Go pilot deployment, rollback or restore.
---

# Deploy a pilot

Confirm the authorized target, reviewed revision, enabled integrations and rollback point. A merge grants no access to an installation. Follow the [pilot guide](../../../docs/deployment.md) and keep host details, credentials and backups in private operator storage.

1. Confirm the candidate's [checks](../pre-push-checks/SKILL.md). Rehearse recovery on disposable data. Before an upgrade, stop writers and preserve the matching database and files with the previous binary.
2. Keep traffic restricted. Run the guide's acceptance checks on the candidate, including every enabled integration. Record the revision, observed outcomes and any exclusions without disclosing tokens or user data.
3. Admit traffic only after those checks pass. On failure keep the target isolated. If storage changed, recover the previous binary and matching pair together. Verify the restored service before reopening. Escalate any rollback that could discard new writes to the owner.

After an uncertain activation, reconcile admission, active revisions and new writes on the affected nodes before any retry or rollback. Verify a live installation instead of undoing it. If isolation or write safety is unknown, preserve state and escalate.
