---
name: dc-task
description: Work a task end to end in four phases - plan (read-only context, SPEC, tests first, contracts, Dn decisions), approve (create branch, implement plan, green tests via test-runner), review (isolated SPEC-driven code-reviewer + domain subagents, fix blockers/majors, re-verify), and finish (doc-editor, systemic retrospective, atomic commits and PR).
argument-hint: "plan|approve|review|finish [task description]"
---

# Task workflow

Run the phase named in `$ARGUMENTS` (`plan`, `approve`, `review`, or `finish`). Never skip a phase silently.

## plan (read-only — no branch, no code edits)
1. **Clarify goal and scope** directly with the user (ad-hoc work tracking mode).
2. **Run `dc-load-context`** for all affected areas, then read the real code that will change and its callers.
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
1. **Docs & Cleanup**: Run `doc-editor` to update affected `.docs/*.md` files, `.docs/context.md`, regenerate `.docs/cli-reference.md` if commands/flags changed (`UPDATE_CLI_REF=1 go test ./internal/cli/commands -run TestCLIReference_UpToDate`), and record new `Dn` entries in `.docs/architecture.md`. Remove any ephemeral `.docs/wayfinder/<slug>.md` file if one was created.
2. **Retrospective**:
   - Classify any mistake, user correction, or misleading doc as **one-off** (do nothing) or **systemic** (likely to happen again to another agent).
   - For systemic items only, propose the smallest effective fix in this order: 1) clarify the misleading sentence in the existing `.docs/` file; 2) add a mechanical test/architecture rule; 3) add one line in the `.docs/` file that owns the topic. A new `AGENTS.md` rule is the last resort.
3. **Commit & PR**: Create atomic Conventional Commits in English explaining the *why*, present the summary (`Summary`, `Tests`, `Review`, `Docs`, `Retrospective`), and ask before pushing or opening a PR.
