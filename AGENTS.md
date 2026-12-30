# AGENTS.md — devcontainer-cli

`devcontainer-cli` is a Go CLI tool (module `github.com/joacohbc/my-devcontainer-installer/cli`, Go 1.26, built on `spf13/cobra`) that generates, builds, runs, and operates disposable, reproducible Docker devcontainers for human developers and autonomous AI agents.

This file holds the constitutional rules an agent must follow. Detailed documentation lives in `.docs/` (Spanish) and the domain vocabulary in `.docs/context.md`.

## Where to look

| Need | Read |
|---|---|
| Product purpose, personas, and end-to-end flows | `.docs/product.md` |
| Practical use cases handbook (human and agentic) | `MANUAL.md` |
| 4-layer architecture, boundaries, and decisions D1–D42 | `.docs/architecture.md` |
| Entities, Dockerfile modules, compose services, profiles | `.docs/domain-model.md` |
| Domain vocabulary (ubiquitous language) | `.docs/context.md` |
| Code conventions, `hbc-code-design`, command authoring | `.docs/code-conventions.md` |
| Local Go toolchain, CI workflows, GoReleaser, releases | `.docs/dev-environment.md` |
| Test pyramid, runner mocks, and invariant regression tests | `.docs/testing.md` |
| Cloudflare Tunnel private network access | `.docs/cloudflare-tunnel.md` |
| Tailscale private network access (host or Docker gateway) | `.docs/tailscale.md` |
| Post-install shell access, credentials, and DB operations | `.docs/post-install.md` |
| User connectivity overview (loopback default, SSH modes, forward/route/network) | `NETWORKING.md` |
| Container utilities (Zellij, detached processes, capy-web, remote access overview) | `UTILITIES.md` |
| Automated CLI commands and flags reference | `.docs/cli-reference.md` |

## Commands

All development commands run strictly from the `cli/` directory:

```bash
go build ./...                               # Build all packages
go test ./...                                # Run all unit and service tests
go vet ./...                                 # Static analysis (must be clean)
gofmt -l .                                   # Format check (must print nothing; fix with gofmt -w .)
go run ./cmd/devcontainer-cli [args]         # Run CLI in development
goreleaser check                             # Validate GoReleaser config
```

When operating on devcontainer workspaces, agents must strictly use the provided CLI commands:
- Inside container: `devcontainer-cli agent exec -- <cmd>`
- Port forwarding: `devcontainer-cli agent forward <ports>`
- SSH session: `devcontainer-cli access ssh --no-interactive -- <cmd>`
- Temporal environments: `devcontainer-cli agent run --profile <id>` (or `--image <name>` for an image definition)
- Tear down workspace: `devcontainer-cli agent destroy --yes`

## Architecture in five lines

- **Strict 4-layer separation**: `cmd/devcontainer-cli` → `internal/cli` → `internal/service` → `{internal/domain, internal/infra}`. A layer imports only below it.
- **Commands own interaction, not rules**: `internal/cli/commands` parses flags, drives prompts and menus, and delegates validation, file writes and Docker work to `internal/service`. Commands NEVER import `infra/docker`, `infra/git` or `os/exec`.
- **Domain has no processes**: `internal/domain` handles generation, validation, and fingerprinting and may read/write the CLI's own definition files, but never imports `infra`, `service`, `cli`, `os/exec` or `net/http` (Docker queries use `CaptureFunc`). `TestLayersOnlyImportDownward` enforces every layer rule (D35).
- **Workspace isolation**: Projects mount at `/workspaces/<workspace>` with `/workspace/<workspace>` alias, never bare `/workspace` (prevents cross-project agent history pollution).
- **Environment as data**: `ProvidesEnv` models `PATH` and variables as structured data, compiled to Dockerfile `ENV` and `~/.dc-env.sh`.

## MUST (Domain & Architectural Invariants)

- **Go toolchain only**: keep the tree `gofmt`-clean and `vet`-clean. CI blocks any unformatted file or vet finding.
- **Tests for logic changes**: every new or modified module, domain function, or service method requires a matching `_test.go`.
- **Documentation review**: every command or flag change requires updating its `Short`/`Long`/`Example`, flags description, and `.docs/code-conventions.md`.
- **Non-prompting recovery hints**: error hints must name commands that do not prompt (`workspace up`, `workspace start`, `agent create`), NEVER the bare root command or a prompting one.
- **Python container contract**: `UV_SYSTEM_PYTHON=1`, `UV_BREAK_SYSTEM_PACKAGES=1`, non-recursive `chown` on `sysconfig` paths. Never image-wide `VIRTUAL_ENV`.
- **Layer caching**: leading Dockerfile layers remain byte-identical across variants for `devcontainer-base` cache reuse; every `apt-get` passes `--no-install-recommends`.
- **Tests first for bugs**: every bug fix ships with a reproducing test.
- **Changelog**: every change that affects users adds an entry under `[Unreleased]` in `CHANGELOG.md`; an incompatible one goes under `Breaking`, with the steps to migrate (D42).
- **Documentation hygiene**: update the affected `.docs/` file and `.docs/context.md` in the same change.

## NEVER

- **NEVER** run direct Docker commands (`docker`, `docker compose`, `docker exec`) to interact with a workspace.
- **NEVER** manually edit generated files inside `.dc_<workspace>/`.
- **NEVER** import `internal/infra/docker` or `os/exec` inside `internal/cli/commands/`.
- **NEVER** suggest `devcontainer-cli` nakedly in error recovery hints.
- **NEVER** hardcode secrets or tokens in Dockerfile layers (use `RequiresEnv`).
- **NEVER** install global agent skills into shared volumes (`skills:` are project-scoped).

## Languages

- Code, identifiers, comments, logs, commits, `AGENTS.md`, skills, subagents: **English**.
- `.docs/*.md`, `README.md`, conversation: **Neutral Spanish** (strictly no regionalisms or voseo: never use *tenés, podés, hacé, fijate, borrá, agregá, acá*).
- Commits follow Conventional Commits (`feat`, `fix`, `refactor`, `test`, `docs`, `chore`) and explain the *why*.

## Skills (`.agents/skills/`)

| Skill | Use when |
|---|---|
| `dc-load-context` | Reading the exact `.docs/` sections, glossary terms, and action skills governing a change before touching code |
| `dc-task` | Executing a task end-to-end (`plan \| approve \| review \| finish \| publish`) with SPEC, isolated review, systemic retrospective, and merge; `judge`, `improve`, and unattended `iterate` |
| `dc-fix` | Applying a small, localized surgical fix with minimal blast radius and automatic escalation guardrail |
| `dc-explain` | Producing a read-only high-level explanation with 1–2 syntax-safe Mermaid diagrams |
| `dc-validate-idea` | Critically auditing a raw product or technical idea against `.docs/` before writing code |
| `dc-big-plan` | Planning and orchestrating multi-step initiatives as a DAG of Stacked PRs and parallel `git worktree`s; `iterate` delivers every step unattended |
| `dc-compress` | Auditing or compressing `.docs/`, `AGENTS.md`, and `.agents/skills/` to remove duplication and prose bloat |
| `dc-best-practices` | Enforcing Go 1.26 / Cobra / GoReleaser standards and executing scoped dependency updates |
| `dc-research` | Answering a question about the stack from its official documentation, at the versions the project uses |
| `dc-dev-ops-verify` | Running local Go toolchain verification (`gofmt`, `go vet`, `go build`, `go test`, `goreleaser check`) |
| `dc-release` | Filling in `CHANGELOG.md` and publishing a version (`changelog \| prepare \| publish \| verify`) |
| `dc-add-dockerfile-module` | Adding or updating a Dockerfile module in `internal/domain/modules/dockerfile/` |
| `dc-add-compose-service` | Adding or updating a companion Compose service in `internal/domain/modules/compose/` |
| `dc-add-cli-command` | Adding or modifying Cobra commands and subcommands in `internal/cli/commands/` |
| `dc-add-profile` | Creating or updating built-in plain profiles in `internal/domain/catalog/profiles.go` (script-carrying profiles are user profiles) |
| `dc-add-agent-skill` | Adding curated agent skills to `internal/domain/modules/skills/skills.yml` |

## Subagents (`.agents/agents/`)

| Agent | Use when |
|---|---|
| `test-runner` | Running verification checks and tests in `cli/` and reporting a compact pass/fail summary |
| `code-reviewer` | Auditing diffs in an isolated context against the approved SPEC, `AGENTS.md`, layering, `hbc-code-design`, and doc impact |
| `task-judge` | Giving an independent PASS/FAIL verdict on a SPEC, or on a branch against its acceptance criteria |
| `doc-editor` | Keeping `.docs/*.md`, `README.md`, `AGENTS.md`, skills, and subagents 100% synchronized with code |
| `docker-optimizer` | Auditing Dockerfile generators, layer caching, `apt-get --no-install-recommends`, and compose topology |
| `module-version-auditor` | Auditing catalog modules and Compose services against official sources for end-of-life, missing LTS or broken versions, and applying the updates (`audit` or `update`) |
| `contract-auditor` | Auditing multi-file synchronization contracts (remote variants, release triplets, shared volumes, labels, CLI reference) |
| `command-help-auditor` | Auditing the help (`Short`/`Long`/`Example`, flag help, hints) of every command a change adds, moves or alters, against the code and the domain tree |

## Workflow

- Standard task: `/dc-task plan` → `/dc-task approve` → `/dc-task review` → `/dc-task finish` → `/dc-task publish`
- Release a version: `/dc-release prepare` → `/dc-release publish`
- Unattended, up to an open PR: `/dc-task iterate` (or `/dc-big-plan iterate` for several PRs)
- Verdict on a SPEC or branch: `/dc-task judge`
- Improvements by aspect against `.docs/`: `/dc-task improve`
- Small surgical fix: `/dc-fix`
- Multi-step / parallel initiative: `/dc-big-plan`
- Discovery & comprehension: `/dc-validate-idea`, `/dc-explain`
- Doc deduplication & token optimization: `/dc-compress`
- Language best practices & dependency updates: `/dc-best-practices`
- Questions about the stack, from official docs: `/dc-research`
