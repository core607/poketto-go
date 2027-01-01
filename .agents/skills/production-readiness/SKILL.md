---
name: production-readiness
description: Investigate, design or review error handling, diagnostics, resource limits, packaging, runtime dependencies, startup and recovery. Does not authorize deployment.
---

# Trace a failure from the caller to its cause

Use disposable inputs in isolation. A message change needs the relevant failure, not an installation rehearsal. Leave live systems and user data alone.

## Can both the caller and the operator act?

Follow the operation across browser or MCP, Go, storage and external services as applicable. Locate the original failure and each translation, including background work and cleanup. Keep invalid input, denial, cancellation, unavailability and an uncertain commit distinct where they require different actions. Do not let cleanup hide the first failure or let missing data appear as a successful empty result. For degraded service, establish what remains valid and how the caller knows.

Check that the rendered message or machine response identifies the affected action, the state of the user's work and a safe next step. Reconcile uncertain writes before retrying. Avoid raw exceptions. Where details would disclose a private resource, preserve indistinguishable public responses.

Start with that observation alone. Can an operator use an opaque reference to find the operation, stage, outcome and sanitized cause across calls and retries? Try different failures with the same outward symptom. Verify recovery and side effects. Inspect both surfaces for leaks, including nested errors, URLs, payloads and telemetry labels. Restrict access and retention. Keep high-cardinality identifiers out of metrics and distinguish expected rejections from sustained faults.

## When runtime conditions change

For a readiness assessment or changes to delivery or runtime, exercise the affected parts of the [pilot package](../../../docs/deployment.md) in a clean target-like environment.

- Use only shipped files and declared dependencies. Vary essential configuration at its source, verify its effect and try an invalid setting. Test a real operation, not just process startup.
- Exercise dependency loss and return, bounded waits and retries, storage growth and other affected budgets. Check work in flight, cleanup and durability across a restart.
- For upgrades include prior data, interruption, compatibility and a viable recovery path. When components upgrade independently, test old producers with new readers and vice versa. For workspace commands include retained manifests and the guest executable. If a combination fails, verify how to prevent it during rollout and rollback without replaying an uncertain write. Identify who can recover, with what instructions, capacity and time. Account for new writes before considering rollback.

Record the artifact, environment, observed recovery and gaps. Distinguish simulations from target results. A readiness check grants no authority to deploy or restore.
