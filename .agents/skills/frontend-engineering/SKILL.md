---
name: frontend-engineering
description: Design, implement, investigate or review browser interactions and layout in the Next.js interface or Go templates, including navigation, asynchronous state and recovery.
---

# Follow the interaction

Start where the user enters and follow the affected task through success or recovery. Match the work to the change. A spacing adjustment calls for layout checks, not a framework comparison.

## Respect the page boundary

Check adjacent screens, shared components, styles and interaction patterns before making variants. Compare the assembled page for hierarchy, density, alignment and reachable controls at narrow and wide widths, with long content and zoom. Check keyboard operation and where focus goes after a transition. For a new UI dependency, include supported devices and accessibility when comparing options.

Keep the [renderer separate from account authority](../../../notes/implemented/2026-12-16-web-boundary.md). Follow the actual browser call to Go. Check typed contracts on both sides and validate untrusted route, storage and network values at runtime. Malformed data is not an empty list.

## Give state an owner and an end

- Separate URL state, server records, in-progress edits and transient controls. Check what deep links, back, forward and reload restore. Scope caches and drafts to the right identity and invalidate them when access or ownership changes.
- Distinguish pending, empty, stale, failed and recovered views. Preserve work where safe and offer a reachable recovery action. Release obsolete requests and listeners. Delay a response across a change from A to B and back to A. Only the current identity, view and request generation may update data, errors or pending flags. Cancellation and matching query strings are insufficient.
- Exercise repeated clicks, keyboard submission and navigation during a save. Check the actual requests and stored effects. A disabled button cannot deduplicate writes. Hold the save response, then edit again where allowed or navigate away and back to edit. Release the response and check that it cannot redirect a newer view or erase changes made after submission. On an uncertain reply, use the server's operation identity or reconcile against authoritative state before retrying. Report any ambiguity that remains.

In the browser, observe the visible result, focus, history and durable changes. Label simulated responses separately from real service behavior.
