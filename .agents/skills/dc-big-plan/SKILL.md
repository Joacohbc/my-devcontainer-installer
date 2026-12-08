---
name: dc-big-plan
description: Plan and orchestrate a multi-step initiative as a DAG of vertical slices. Chains dependent steps as Stacked PRs (git + gh pr create --base) and isolates independent steps in sibling git worktrees so multiple agents or sessions can work in parallel safely.
argument-hint: "plan|status|restack|cleanup [initiative slug or description]"
---

# Big plan (DAG + Stacked PRs + Parallel Worktrees)

Use when an initiative spans multiple vertical slices that should ship as small reviewable PRs — stacked when dependent, parallelized in `git worktree` folders when independent.

## Phase 1: Design the DAG & Ephemeral Tracker (`plan`)
1. **Load context**: Run `dc-load-context` across all affected areas and check existing `Dn` decisions in `.docs/architecture.md`.
2. **Slice vertically**: Break the initiative into small, compilable, testable vertical slices (`S1..Sn`). Never slice horizontally (e.g., "all domain structs first, then all services, then all Cobra commands").
3. **Classify dependencies**:
   - **Dependent edge (`S2` depends on `S1`)** → **Stacked PR** (max 3–4 PRs deep before merging the base).
   - **Independent steps (`S3` ∥ `S4`)** → **Parallel `git worktree`** (sibling folders `../wt-<slug>-s3`, `../wt-<slug>-s4`) so subagents or separate sessions can execute concurrently.
4. **Reserve shared resources upfront**:
   - Pre-assign `Dn` numbers in the tracker if multiple parallel steps introduce new `.docs/architecture.md` decisions.
   - Avoid parallel edits to generated `.docs/cli-reference.md` or shared registries (`catalog.go`, `domains.go`) when possible; otherwise coordinate regeneration in the final step.
5. **Write the ephemeral tracker** at `.docs/wayfinder/<slug>.md` (`.docs/wayfinder/` is gitignored — never commit it and remove on `cleanup`):

```markdown
# Big Plan: <Initiative Title>

- **Slug**: `<slug>`
- **Work Source**: `ad-hoc`
- **Reserved Dn**: `D32` (S1), `D33` (S3)

| Step | Title | Depends On | Mode | Branch | Base | Worktree | Status | PR |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S1 | Domain contract & unit tests | — | main-wt | `feat/<slug>-s1` | `main` | `.` | `pending` | — |
| S2 | Service + Cobra command slice | S1 | stacked | `feat/<slug>-s2` | `feat/<slug>-s1` | `.` | `pending` | — |
| S3 | Independent profile/module slice | — | worktree | `feat/<slug>-s3` | `main` | `../wt-<slug>-s3` | `pending` | — |
```

Present the DAG (with a Mermaid `flowchart LR`) and tracker to the user and wait for approval before spawning branches/worktrees.

## Phase 2: Execute Steps (Stacked PRs & Parallel Worktrees)

### A. Dependent Step → Stacked PR
```bash
# Branch from the previous step's branch (not main)
git switch -c feat/<slug>-s2 feat/<slug>-s1
# Implement, run test-runner + isolated code-reviewer, commit atomically, then open stacked PR:
git push -u origin feat/<slug>-s2
gh pr create --base feat/<slug>-s1 --title "feat(<scope>): <S2 title>" --body "Stacked on #<S1-PR>."
```

### B. Independent Step → Parallel Worktree
```bash
git fetch origin
git worktree add ../wt-<slug>-s3 -b feat/<slug>-s3 origin/main
```
- Each parallel agent/session runs the same quality bar (`test-runner` in `cli/` → isolated `code-reviewer` + domain subagents → `doc-editor` for its own `.docs/` section) and opens its PR against `main`.
- Update the step's `Status` and `PR` column in `.docs/wayfinder/<slug>.md` as each step finishes.

## Phase 3: Restack After Base Merge (`restack`)
When a base PR (`S1`) merges into `main` (or receives review edits), propagate cleanly up the stack:
```bash
git fetch origin
git rebase --onto origin/main feat/<slug>-s1 feat/<slug>-s2
git push --force-with-lease origin feat/<slug>-s2
gh pr edit feat/<slug>-s2 --base main
```
Repeat for any remaining upper steps in topological order.

## Phase 4: Close & Cleanup (`cleanup`)
Once all steps are merged:
1. Remove sibling worktrees: `git worktree remove ../wt-<slug>-<step>` and `git worktree prune`.
2. Run `doc-editor` for a final consistency pass across `.docs/*.md`, `.docs/context.md`, and `.docs/cli-reference.md`.
3. Delete `.docs/wayfinder/<slug>.md`.
