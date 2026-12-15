---
name: product-review
description: Use before changing product behavior, reviewing a rewrite or deciding whether a major choice needs owner approval.
---

# Review the user journey

Start with the [principles](../../../docs/product.md). Name who needs the change and what they should be able to do. Walk the shortest path through the current product. Check the reader's path to the author, the author's private work and public preview, and any agent's exact authority where relevant. What changes for an existing account that takes no action?

For a rewrite, compare [Go decisions](../../../notes/README.md) with the relevant [Java history](../../../history/README.md). Find the problem the older design solved and what it cost. Cite the record and explain what stays, what goes and why. If there is no precedent, say so. Put durable reasoning in the owning decision and local trade-offs in the PR.

For a major choice outside agreed work, such as widening visibility, changing durable storage or running creator code, open a decision issue. State the strongest alternative, affected users and observable acceptance. Wait for the owner's explicit decision there before implementing that choice. An assigned, settled change needs no second approval. Follow [maintain-notes](../maintain-notes/SKILL.md) through delivery.
