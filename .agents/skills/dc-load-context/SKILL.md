---
name: dc-load-context
description: Read the documentation in .docs/ that governs the code you are about to touch, and only that. Maps an area (modules, compose services, commands, profiles, skills, SSH, networking, docker runner, release) to the .docs/ sections, glossary terms, and dc-* action skills that apply. Use before planning or editing code, or when checking which docs a change affects.
---

# Load the context for a change

Goal: before writing code, know the domain rules, architectural contracts, and `Dn` decisions of the area you will touch, without reading all of `.docs/`.

## Steps

1. **Name the areas.** From the task description or the files you expect to change, pick every matching row of the table below.
2. **Read `AGENTS.md`** if it is not already in context.
3. **Read the documents of each area.** Read only the listed sections.
4. **Look up domain terms** of the task in `.docs/context.md`, and use those exact names in code.
5. **Check architectural constraints.** Verify open constraints and `Dn` decisions directly in `.docs/architecture.md` (this repository uses ad-hoc work tracking without `.docs/roadmap.md`).
6. **Read the code you will change**, plus one existing example of the same kind to match its idiom.

## Area → documents & action skills

| Area (packages, modules, domain flows) | Read |
| --- | --- |
| Dockerfile modules (`internal/domain/modules/dockerfile/`, `internal/domain/catalog/`) | `.docs/domain-model.md` §2, `.docs/architecture.md` §3 (Environment as Data, Python Contract); skill `dc-add-dockerfile-module` |
| Compose services (`internal/domain/modules/compose/`, `internal/domain/catalog/`) | `.docs/domain-model.md` §3, `.docs/architecture.md` §1; skill `dc-add-compose-service` |
| CLI commands and subcommands (`internal/cli/commands/`, `internal/cli/ui/`) | `.docs/code-conventions.md` §2–§3, `.docs/architecture.md` §1, §4 (D18, D31, D40; D41 for `ui/` and the wizards), `.docs/cli-reference.md`; skill `dc-add-cli-command` |
| Service orchestration (`internal/service/`) | `.docs/architecture.md` §1–§2, `.docs/testing.md` §2, `.docs/code-conventions.md` §1 |
| Generator and fingerprint logic (`internal/domain/{generator,resolver,fingerprint}.go`) | `.docs/architecture.md` §3–§4 (D5, D6, D10, D20), `.docs/domain-model.md` §1; skill `dc-add-dockerfile-module` |
| Profiles and custom scripts (`internal/domain/catalog/profiles.go`) | `.docs/domain-model.md` §4, `.docs/architecture.md` §4 (D8); skill `dc-add-profile` |
| Agent skills catalog (`internal/domain/modules/skills/`, `skills.yml`) | `.docs/domain-model.md`, `.docs/architecture.md` §3 (D11); skill `dc-add-agent-skill` |
| SSH lifecycle, port forwarding, and networking (`internal/service/{ssh,portforward}.go`, `NETWORKING.md`) | `.docs/architecture.md` §3–§4 (D13, D28, D29, D38), `.docs/post-install.md`, `.docs/tailscale.md`, `.docs/cloudflare-tunnel.md`, `NETWORKING.md` |
| Per-module shared volumes (`internal/service/sharedvolume.go`, `internal/infra/assets/shared-volumes.sh`) | `.docs/architecture.md` §3 (D32) |
| Docker runner, exec, and subprocesses (`internal/infra/docker/`) | `.docs/architecture.md` §1–§2 (CaptureFunc), `.docs/testing.md` §2 |
| Build, release, version injection, Go dependencies, and upgrade (`cli/go.mod`, `.goreleaser.yaml`, `CHANGELOG.md`, `commands/system_upgrade*.go`, `internal/service/{upgrade,changelog}.go`) | `.docs/dev-environment.md` §2–§3, `.docs/architecture.md` §4 (D42); skills `dc-release`, `dc-best-practices`, `dc-research` |
| User workflows, practical cases, and handbooks (`README.md`, `MANUAL.md`, `UTILITIES.md`, `commands/`) | `MANUAL.md`, `UTILITIES.md`, `.docs/product.md` |
| Verification and test patterns (`*_test.go`, `helpers_test.go`) | `.docs/testing.md` §1–§3; skill `dc-dev-ops-verify` |

The same table tells `code-reviewer` and `doc-editor` which documents a change can make stale.

## Output

Report in 4–6 lines:
- the areas and `.docs/` files read;
- the domain/architectural rules that constrain this task (with doc references);
- relevant `Dn` decisions that touch it;
- any contradiction between `.docs/` and code (the code wins; flag the doc for `doc-editor`).
