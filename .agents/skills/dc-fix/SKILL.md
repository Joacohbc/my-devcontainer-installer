---
name: dc-fix
description: Apply a small, localized surgical change (bugfix, copy tweak, config fix, small polish) with minimal blast radius and zero ceremony. Automatically escalates to /dc-task plan if the change exceeds surgical boundaries.
argument-hint: "[short description or bug report]"
---

# Surgical fix

Fast-track workflow for tightly scoped, localized changes. No Task Card, no formal plan, no heavy retrospective.

## Escalation Guardrail (Check First)
Stop immediately and escalate to `/dc-task plan` if **any** of these conditions hold:
- It introduces **new architectural behavior, cross-cutting layer changes, or non-local product logic** *(a localized fix that happens to touch several files—e.g., updating a field or signature across callers and tests—stays in `dc-fix`; a change that alters structural boundaries or requires planning escalates)*.
- It alters **CLI command hierarchy / flags (D18, D31), published remote variants, shared-config contracts, Docker label contracts, or workspace isolation / security boundaries**.
- It depends on an **unsettled architectural or product decision** requiring a new `Dn` entry in `.docs/architecture.md`.

## Steps
1. **Minimal context**: Run `dc-load-context` strictly for the exact area and read only the target file(s) and direct callers.
2. **Reproduce (for bugs)**: Write a targeted failing Go test or run deterministic reproduction steps first.
3. **Surgical patch**: Apply the smallest change that fixes the root cause. **Strictly forbid drive-by refactors, unrelated renames, or opportunistic cleanup** outside the exact seam.
4. **Targeted verification**: Run `test-runner` (or `gofmt -l .`, `go vet ./...`, and `go test ./...` in `cli/`) on the affected scope.
5. **Docs (only if needed)**: Run `doc-editor` *only* if documented behavior, `.docs/cli-reference.md`, or `.docs/context.md` changed.
6. **Commit**: Create one atomic Conventional Commit (`fix(...)` or `chore(...)`) explaining the *why*. Ask before pushing.
