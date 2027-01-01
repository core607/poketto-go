# Poketto Go

This is the independent Go application. The deployed Java site, its repositories, database, secrets and deployment jobs are outside this checkout. Use disposable data, a separate database and loopback for development. Keep `.env` first in .gitignore and never commit credentials.

## Arrival

- Start with [product principles](docs/product.md) and the [architecture map](docs/architecture.md). The [README](README.md) and [Chinese counterpart](README.zh.md) describe what runs.
- Read the [decision index](notes/README.md) and the records for the affected subject. Implement only assigned work. Use [product review](.agents/skills/product-review/SKILL.md) for changed behavior and rewrites. Major decisions outside agreed scope require owner approval in an issue before implementation. Keep proposals in proposed/ until delivery.
- [Java history](history/README.md) preserves the original decisions, agent rules and skills verbatim. They apply only to the historical snapshot. This repository has its own verification and delivery workflow.
- Preserve privacy and data ownership across all interfaces. The authenticated account determines the storage root. Bind grants to the current connection and keep publication behind an owner confirmation. Check the current revision before mutating a note. A browser must never be able to select a host path or Git ref.

## Scope and routing

Discussion and review alone authorize neither edits nor publication. Before product development, verify and link the relevant issue. Search by outcome before filing; create one only if needed and authorized. A failed lookup is not an empty result. For filing alone, stop after verifying the issue. A tracking issue does not replace an owner decision. Report unrelated findings separately.

- From the first discussion of dependencies, responsibilities, contracts or technology, use [architecture design](.agents/skills/architecture-design/SKILL.md). For these choices, reassess the whole design before coding, even on direct assignments. For major rewrites, start from the new goal and justify any reuse.
- For layout and interaction design, implementation, investigation or review, use [frontend engineering](.agents/skills/frontend-engineering/SKILL.md).
- For error handling, diagnostics, readiness reviews or runtime changes, use [production readiness](.agents/skills/production-readiness/SKILL.md). Trace a UI failure through both skills on the same operation.
- When a task with temporary resources ends, fails, pauses or changes hands, or when asked to inventory or reclaim them, use [task cleanup](.agents/skills/task-cleanup/SKILL.md).

## Verification and delivery

- Before coding or delegating, split a large goal into independently testable PRs using [pre-push checks](.agents/skills/pre-push-checks/SKILL.md). Keep each change with its regression tests and deliver the remaining slices in order.
- Use Go 1.27, Git and an isolated PostgreSQL database. [Pilot operations](docs/deployment.md) covers the optional Linux runtime, explicit origins and offline recovery. Use `go test ./...` for a fast pass and `go vet ./...` for static checks. Set `POKETTO_TEST_DATABASE_URL` for database and end-to-end tests. A skipped suite provides no evidence.
- [Pre-push checks](.agents/skills/pre-push-checks/SKILL.md) owns delivery verification. Never replace an explicitly required check with a manual equivalent. A failed or unavailable check blocks claims and actions that depend on it.
- Work on short-lived branches. Never push directly to main. For assigned changes, use small conventional commits, open a pull request, answer review and drive it to merge after the checks pass. Stop for destructive operations or decisions that need the owner.
- Preserve existing attribution and include `Co-authored-by: Hiyori <noreply@openai.com>` once at the end of each commit message, PR description and final merge message, separated from the body by a blank line. Verify the resulting text.
- Use [acceptance](.agents/skills/acceptance/SKILL.md) for observable results and [deployment](.agents/skills/deployment/SKILL.md) for an authorized pilot or recovery.
- Use [review](.agents/skills/review/SKILL.md) for semantic review and [find-simplifications](.agents/skills/find-simplifications/SKILL.md) when evaluating reductions or retiring obsolete paths during assigned work.

## Writing

- Agent instructions, skills and decisions use English. Use [prose-standard](.agents/skills/prose-standard/SKILL.md) for substantive writing. Public-facing docs have paired English and Simplified Chinese editions. Machine-specific procedures stay out of the repository.
- Give each fact a single owner. Document current behavior in READMEs, durable reasoning in [decisions](notes/README.md) and reusable procedures in skills.
- [Maintain-notes](.agents/skills/maintain-notes/SKILL.md) governs new decisions, same-topic audits and lifecycle transitions. Use `YYYY-MM-DD-topic.md` under notes/implemented, proposed, rejected or archived. Freeze archived records and preserve the Java snapshot.
- Edit skills in `.agents/skills`. Run `go run ./cmd/repocheck -sync` after frontmatter changes to regenerate the Claude stubs. Keep rules that guard against a specific failure.
