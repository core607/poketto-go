---
name: architecture-design
description: Evaluate requirements, technology choices and changes to responsibilities, contracts or state from discussion through implementation. Reassess the whole design before coding and when premises change.
---

# Test the design against a real operation

Start with the first proposal, even a small call across a trust boundary. A repair within an unchanged local contract needs no architecture exercise. Use [product review](../product-review/SKILL.md) for the journey and owner decisions.

## While options are open

Trace a current operation from the [entry point](../../../docs/architecture.md) to its owners and downstream readers. Separate the intended result, observable acceptance and firm constraints from suggestions and assumptions. Compare the proposal with the smallest workable alternative, including doing less, on the same inputs and failures. Explain the deciding evidence, cost and what could change your recommendation. Investigate objections before revising it. Ask only about unresolved choices that affect the result.

For a technology choice, compare existing facilities, a platform primitive, a maintained component and a focused implementation where plausible. Check supported versions, contract fit, security history, dependencies, license, operating cost and how to migrate away. Test a decisive uncertainty rather than treating missing documentation as incompatibility. Before owning new infrastructure, show why adapting an existing option falls short, what stays outside the implementation, who maintains it and how to test its edge cases. Respect a mandated choice and identify any remaining conflict.

## Before implementation

Even on a direct assignment, reconsider the entire proposal from the original need. Where permitted and available, have an independent same-model reviewer challenge the design read-only. Supply the constraints, alternatives, evidence and gaps without the preferred answer. If unavailable or inconclusive, make a fresh self-assessment and identify the missing independent evidence. Discussion or a pending review is not approval.

- What failure justifies the change? Which smaller change would also prevent it?
- Who supplies, reads and decides each fact, and when? Follow calls in both directions. A callback can turn a one-way dependency into a cycle. Try an outage and a grant revoked between admission and use.
- Trace variable policy, business values and environment settings to one authoritative source and its validation. Never hard-code copies, even as named constants or fallback defaults.
- Who can diagnose and recover a failed operation? Check the cost of migration and continued support alongside the normal path.

For a major architecture change, a shift in requirements that changes the model or a full refactor, design from the new outcome. Rebuild the whole affected module by default. Bound it by responsibilities, not line count. Preserve necessary contracts, readable data, regressions and recovery, not a wrapper around the old engine. Reuse a component only with evidence of continuing value, matching semantics and dependency direction, maintainable quality and isolated tests of the new behavior and failures. Plan the [retirement](../find-simplifications/SKILL.md) with its consumers.

State what to keep, change or omit and the counterexample that tests the choice. Resolve material objections. Carry the invariants and failure examples through each slice. Revisit the decision if requirements, dependencies or evidence change. Check the integrated result with [acceptance](../acceptance/SKILL.md); design reasoning cannot verify the implementation.
