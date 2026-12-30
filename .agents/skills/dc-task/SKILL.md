---
name: dc-task
description: Work a task end to end in five phases - plan (read-only context, SPEC, tests first, contracts, Dn decisions), approve (create branch, implement plan, green tests via test-runner), review (isolated SPEC-driven code-reviewer + domain subagents, fix blockers/majors, re-verify), finish (doc-editor, changelog, systemic retrospective, atomic commits and PR), and publish (merge the PR once CI is green, check what main deploys, and hand over to dc-release). Also judge (independent verdict on a SPEC or branch), improve (analyze a SPEC, branch, or existing area against .docs/ with one subagent per aspect and propose improvements), and iterate (run the full cycle unattended with maximum testing and open the PR).
argument-hint: "plan|approve|review|finish|publish|judge|improve|iterate [task description] [iterate: max rounds]"
---

# Task workflow

Run the phase named in `$ARGUMENTS` (`plan`, `approve`, `review`, `finish`, `publish`, `judge`, `improve`, or `iterate`). Never skip a phase silently. Only run `iterate` when the user asks for it by name.

## plan (read-only — no branch, no code edits)
1. **Clarify goal and scope** directly with the user (ad-hoc work tracking mode).
2. **Run `dc-load-context`** for all affected areas, then read the real code that will change and its callers. If the task relies on an unfamiliar or version-sensitive external API, confirm it with `dc-research`.
3. **For a bug, identify how to reproduce it** (failing Go test or deterministic steps).
4. **Design against invariants**:
   - **Tests first**: table-driven unit tests for domain logic, fake runner/reporter/prompter for service methods, and invariant tests (`TestCLIParadigmInvariants`, `TestCLIReference_UpToDate`, `TestAptInstallsSkipRecommends`, `TestBuiltinProfileRemoteFlagMatchesPublishedVariants`) where applicable.
   - Follow the relevant action skills (`dc-add-dockerfile-module`, `dc-add-compose-service`, `dc-add-cli-command`, `dc-add-profile`, `dc-add-agent-skill`, `dc-best-practices`).
   - Ask the user about unsettled design choices and note any new `Dn` decision to record in `.docs/architecture.md`.
5. **Present the Task Card (SPEC) + Plan in chat** (`Task`, `Areas`, `Acceptance`, `Steps`, `Tests / Verification`, `Docs`, `Decisions`, `Explicit Exceptions / Workarounds` *(if any)*, `Risks`, `Out of scope`) and wait for `/dc-task approve`. Never commit plan files into the repo (if pausing across sessions, you may persist an ephemeral copy in `.docs/wayfinder/<slug>.md` and delete it on `finish`).
   - *Important*: Any accepted workaround or temporary exception MUST be written into the SPEC now—reviewers will only see this SPEC and `.docs/`, never the chat history.

## approve (branch + implement + verify)
1. **Check the working tree** (`git status`). Never stash, reset, or delete branches without asking.
2. **Create a branch** from up-to-date `main`: `git fetch origin && git switch -c <type>/<short-slug> origin/main`.
3. **Implement the approved SPEC** following the planned TDD/verification strategy and applicable `dc-*` action skills.
4. **Verify**: Run `test-runner` (following `dc-dev-ops-verify` in `cli/`) until `gofmt`, `go vet`, `go build`, and `go test ./...` are green.

## review (isolated SPEC-driven audit + remediate)
1. **Audit in clean context**: Launch `code-reviewer` plus every applicable domain subagent (`docker-optimizer`, `contract-auditor`, and `command-help-auditor` whenever a command or flag is added, moved, renamed or changes behaviour) in an **isolated context** passing **ONLY**:
   - The **approved SPEC / Task Card** from `plan`,
   - `AGENTS.md` and the governing `.docs/*.md` files, and
   - The branch diff (`git diff main...HEAD`). `approve` does not commit, so until `finish` this is empty: pass the working tree instead (`git diff origin/main` plus `git diff --no-index /dev/null <file>` for each untracked file), written to a file the reviewers read.
   - **Never pass the conversation history** to reviewers. Unrecorded chat clarifications or ad-hoc workarounds must be flagged by the reviewer so structural compromises never go unnoticed by the user.
2. **Remediate**: Fix every `blocker` and `major` finding (and any `minor` worth addressing). If a finding reveals a deliberate workaround the user wants to keep, update the SPEC / `.docs/` explicitly before re-reviewing.
3. **Re-verify**: Re-run `test-runner` (and the flagging domain subagent if needed) so the branch stays green.

## finish (docs + retrospective + commit & PR)
1. **Docs & Cleanup**: Run `doc-editor` to update affected `.docs/*.md` files, `.docs/context.md`, regenerate `.docs/cli-reference.md` if commands/flags changed (`UPDATE_CLI_REF=1 go test ./internal/cli/commands -run TestCLIReference_UpToDate`), and record new `Dn` entries in `.docs/architecture.md`. Add user-facing changes to `CHANGELOG.md` under `[Unreleased]` (D42), following the `changelog` section of `dc-release`. Remove any ephemeral `.docs/wayfinder/<slug>.md` file if one was created.
2. **Retrospective**:
   - Classify any mistake, user correction, or misleading doc as **one-off** (do nothing) or **systemic** (likely to happen again to another agent).
   - For systemic items only, propose the smallest effective fix in this order: 1) clarify the misleading sentence in the existing `.docs/` file; 2) add a mechanical test/architecture rule; 3) add one line in the `.docs/` file that owns the topic. A new `AGENTS.md` rule is the last resort.
3. **Commit & PR**: Create atomic Conventional Commits in English explaining the *why*, present the summary (`Summary`, `Tests`, `Review`, `Docs`, `Retrospective`), and ask before pushing or opening a PR.

## publish (merge + deployment)
Starts with the PR open. It needs the user's approval to merge; a release needs a separate one.
1. **Wait for CI** (`gh pr checks <n> --watch`). Every check must pass, macOS included. Fix the failures the branch caused. If a job was never acquired by a runner, it did not test anything: rerun it with `gh run rerun <id> --failed`.
2. **Check the changelog**: a change that affects users has its entry under `[Unreleased]` in the PR.
3. **Merge** the exact commit that was checked: `gh pr merge <n> --merge --match-head-commit <sha>`.
4. **Check what `main` deploys**: a change under `cli/` or `images/` rebuilds and publishes the images (`docker-image.yml`). Follow that run to the end. If the change affects generated images, pull a published variant that includes it and run the changed tool.
5. **Release**: the merge does not publish binaries, so users do not have the change in their CLI yet. Tell the user what is pending under `[Unreleased]` and propose `/dc-release prepare`. Do not start it on your own.

## judge (independent verdict — read-only)
`review` looks for defects; `judge` decides whether the work does what was asked. Launch `task-judge` in an isolated context with the SPEC, `AGENTS.md`, the governing `.docs/`, and, for a branch, the diff (built as in `review`). Never pass the conversation or your own opinion of the work.
- **A SPEC** (before `approve`): Is every acceptance criterion verifiable? Does the plan cover them all, respect the `Dn` decisions, and avoid work nobody asked for?
- **A branch** (after `approve`): Is there evidence for every acceptance criterion, from a test or a command the judge ran itself?

Report the verdict (`PASS` or `FAIL`) with its table unchanged. Do not fix anything in this mode.

## improve (documentation-based analysis, one subagent per aspect)
`review` checks that a change is correct; `improve` looks for how the work could be better, measured against what `.docs/` says the project should be.

1. **Pick the target** from the arguments: a SPEC, the current branch (default when it has changes), or an existing area or feature of the project.
2. **Choose the aspects**: Run `dc-load-context` for the target and take every row that applies to it. Say which ones you skip and why. `general` is a general-purpose subagent limited to reading.

   | Aspect | Measured against | Subagent |
   | --- | --- | --- |
   | Product and domain rules | `.docs/product.md`, `.docs/domain-model.md` | general |
   | Architecture and boundaries | `.docs/architecture.md` (`Dn`) | general |
   | CLI experience: commands, flags, help, wizard, hints | `.docs/code-conventions.md` §2–§3, D18, D40, D41 | `command-help-auditor` |
   | Isolation, network exposure, and secrets | `AGENTS.md`, `.docs/architecture.md` (D6, D13, D28), `NETWORKING.md` | general |
   | Generated containers: layers, size, cache | `.docs/domain-model.md` §2–§3, `.docs/architecture.md` §3 | `docker-optimizer` |
   | Multi-file contracts | the contracts listed in the subagent | `contract-auditor` |
   | Code quality | `.docs/code-conventions.md` §1 | general |
   | Tests | `.docs/testing.md` | general |
   | Stack usage | official docs, through `dc-research` | general |

3. **Analyze in parallel**: Launch one read-only subagent per aspect, in an isolated context, with only the target (SPEC, diff, or paths), `AGENTS.md`, and that aspect's documents. Ask each one for improvements, not only defects, in this format:
   `<path:line or SPEC section> — <current state> → <improvement> — <benefit> — <basis: .docs/ section, Dn, or official URL> — <effort: S|M|L>`
4. **Consolidate**: Check each proposal against the real code, merge duplicates, and resolve conflicts between aspects (e.g., image size vs. layer cache reuse) by stating the trade-off. Drop matters of taste and anything without a concrete benefit. Label an idea that no document supports as `no documented basis`. Finding nothing worth changing is a valid result for an aspect.
5. **Present** the proposals ordered by impact, with their aspect, benefit, basis, and effort. Separate those that fit the current SPEC from those that need a new task. List apart the **documentation gaps**: rules that are missing, outdated, or contradicted by the code.
6. **Apply what the user chooses**:
   - *In a SPEC*: update it and show it again for approval.
   - *In a branch, within its SPEC*: apply one at a time, run `test-runner` after each, and revert any that breaks behavior.
   - *Outside the SPEC, or in an existing area*: start `/dc-task plan`. Never mix it into the current branch.
   - *Changes to a `Dn` decision or a documented rule*: need the user's explicit agreement, and the document changes together with the code.

## iterate (full cycle, unattended)
Runs `plan → approve → review → finish` without pauses after one confirmation at the start. Nobody corrects the course along the way, so its planning and review are **stricter** than in the manual phases. Confirming the contract authorizes the branch, the commits, the push, and the PR for this task. It never authorizes a merge, a release, or a destructive operation.

### 1. Strict plan
Run `plan`, and also:
- **Objectives**: Write each problem to solve as `O1..On`, with the current behavior (reproduced or located at `path:line`), the expected result, and the criteria that prove it. An objective that two people could read differently is not ready.
- **No assumptions**: Read every file to be changed and its callers, and confirm external APIs with `dc-research`. What cannot be confirmed becomes a question.
- **Traceability**: Each objective maps to criteria, steps, and tests. A step that serves no objective is removed.
- **Risks**: List what could go wrong, how it would be detected, and how to revert it.
- **Baseline**: Run `dc-dev-ops-verify` before changing anything and record the failures that already exist. If Go cannot run (`.docs/dev-environment.md` §1), solve that with the user before the contract.

Then `judge` the SPEC and correct it until it returns `PASS` (at most 3 attempts; after that, ask the user). If the task needs several independent PRs, continue with `/dc-big-plan iterate`.

### 2. Contract (the only planned pause)
Show the contract with every open question in one message, and wait for confirmation. Take the limits from the arguments when given; otherwise propose the defaults, adjusted to the size and risk of the task.

```markdown
# Iterate: <title>
Objectives:
- O1 — <problem> → <expected result> — proven by <criteria and tests>
Out of scope: <what will not be touched>
Limits:
- Maximum review rounds: 5
- Consecutive clean rounds to finish: 2
- Attempts at the same finding: 2
- Files or areas that may change: <list>
Decisions I will make alone: <list>
I will stop if: <conditions specific to this task>
```

After confirmation, the contract is **frozen**. Only the user can raise a limit or change an objective. Keep the contract and the round log in `.docs/wayfinder/<slug>.md` (gitignored), so another session can resume without resetting the count.

### 3. Implement with maximum testing
Run `approve`, and also:
- Every acceptance criterion has at least one automated test, seen failing before the implementation.
- Cover the edges: empty and limit values, invalid input, missing arguments with `--no-interactive`, prompt cancellation, Docker failures through `fakeRunner`, and repeated calls.
- Test at every level the change touches: `go test ./internal/domain/...`, `go test ./internal/service/...`, `go test ./internal/cli/...`, plus the invariant tests of `.docs/testing.md` §3 that guard it.
- Run the **full** gate of `dc-dev-ops-verify`, not only the affected tests.
- Check that the tests detect errors: break the new logic on purpose, confirm that a test fails, and restore it.
- Use the real application for the changed flow: `go run ./cmd/devcontainer-cli <command>`. Tests never touch Docker, so when the change affects generated files or container behavior, also try it in a throwaway project outside this repository, and afterwards destroy only what you created.

### 4. Strict review rounds
Each round, in this order:
1. **Review** the full diff, not only the last fix, with **new** subagents in isolated contexts: `code-reviewer` and every applicable domain subagent. Do not tell them what earlier rounds found.
2. **Judge** the branch with a new `task-judge`, objective by objective.
3. **Verify** each finding against the code. Discard a false one only with written evidence in the log.
4. **Log** the round: `Round <n>/<max> — <blockers>/<majors>/<minors> — <judge verdict> — <clean streak>`.

A round is **clean** when it has no confirmed `blocker`, `major`, or `minor`, the judge returns `PASS`, and the full gate is green. In the manual phases a `minor` can wait; here it is fixed or listed in the PR with the reason, and only then stops counting.
- **Not clean**: fix the cause, add a test that would have caught it, run the full gate, and start the next round. The clean streak returns to 0.
- **First clean round**: run the analysis of `improve` once. Apply only the proposals that fit the SPEC, have a documented basis, and cost little (`S`); list the rest in the PR. If anything changed, the streak returns to 0.
- **Streak reached**: go to step 5. Any later change to the code needs another clean round.

### 5. Finish
Run `finish` without its confirmation questions: docs, commits, push, and PR. Include the objectives with their evidence, the round log, the decisions made without the user, and what was left out. Then watch CI (`gh pr checks --watch`) and fix the failures this branch caused; each fix uses a round from the limit. `docker-image.yml` runs only on `main`, so say in the PR when a change can only be proven there. Leave the merge to the user (`/dc-task publish`).

### Limits and stops
**Never obtain a clean round by** weakening, skipping, or deleting a test, adding an exception to an invariant test, downgrading the severity of a finding, or editing the contract.

**Stop and ask the user when**:
- The maximum number of rounds is reached without the clean streak, or a finding survives its allowed attempts.
- Two rounds in a row do not reduce the findings: the approach is probably wrong.
- The solution requires changing an objective, an acceptance criterion, a `Dn` decision, or files outside the contract.
- It needs new credentials, spending, a release, or removing containers, volumes, or images you did not create.
- The environment prevents running the required tests. Never publish with verification missing.

When stopping, keep the work on the local branch and do not push anything more. Report the state of each objective, the round log, the remaining findings, and the decision needed.
