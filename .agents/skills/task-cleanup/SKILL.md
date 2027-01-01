---
name: task-cleanup
description: Inventory task leftovers or account for temporary build, test and diagnostic resources at completion, interruption, failure or handoff. Not for code removal or host maintenance.
---

# Account for temporary resources

Keep scratch space separate from deliverables. Track what created each significant resource, its inputs and last consumer. An inventory request is read-only. Finishing a task grants no deletion authority.

- Match each candidate to this task's creation records. A familiar path, age, ignored status or shared account is insufficient. Check locks, open handles, workers, pending retries and downstream users. Do not stop other work.
- Protect user edits, shared caches, deliverables, backups and rollback inputs. Preserve enough permitted evidence to diagnose a failure or resume work. At handoff, identify who needs what and when to reconsider it.
- Reclaim only unused, reproducible scratch covered by existing authorization and retention rules. If unclear, keep the item and report the specific uncertainty. Never sweep a parent directory because some children qualify.

For authorized removal, measure the scoped usage and free space on the same filesystem. Inspect the path from a trusted root, including ancestors and contents. Avoid links, mount crossings, mixed ownership and unexpected children. Recheck permission, identity, containment and use immediately before acting. Skip anything that changed or could be redirected during removal.

Verify the intended resources are gone and retained outputs still work. Compare usage and free space separately; an unlinked file may still occupy blocks. Report leftovers and cleanup failures separately from the original outcome. Reconcile partial results before retrying.
