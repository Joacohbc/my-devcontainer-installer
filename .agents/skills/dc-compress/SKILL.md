---
name: dc-compress
description: Audit and compress .docs/ (especially architecture.md and domain-model.md), AGENTS.md, .docs/context.md, and .agents/skills/ to eliminate duplicates, accumulated punctual model notes, redundant clarifications, and prose bloat—reducing token consumption while preserving every domain invariant and Dn decision.
argument-hint: "[audit|apply] [optional path or scope, e.g. .docs/architecture.md]"
---

# Compress documentation (`audit | apply`)

Optimize context-window efficiency across `.docs/`, `AGENTS.md`, and `.agents/skills/`. Over time, agent sessions accumulate punctual notes, incremental `Dn` caveats, and repeated clarifications across multiple files; this skill distills them into a single, crisp source of truth.

Default mode is **`audit`** (read-only). Only edit files when invoked as `/dc-compress apply` or after the user confirms the audit report.

## What to Audit (6 Compression Axes)
1. **Accumulated `Dn` Decisions & Punctual Notes (`.docs/architecture.md`, `.docs/domain-model.md`)**:
   - Merge incremental notes or repeated caveats about the same entity, CLI domain, or `Dn` decision into **one** crisp rule or compact table row.
   - Collapse superseded or historical "why" prose into a 1–2 line summary; move obsolete alternatives out unless still needed to prevent regressions.
2. **Cross-Doc Duplication**:
   - Identify invariants, flags, commands, or tables repeated across `AGENTS.md`, `.docs/*.md`, `.docs/context.md`, and `.agents/skills/*.md`.
   - Keep **one owning section** (per `dc-load-context` routing) and replace every duplicate with a short relative link (`[architecture.md §4](.docs/architecture.md)`).
   - Never manually compress `.docs/cli-reference.md` (it is auto-generated and verified by `TestCLIReference_UpToDate`).
3. **Repeated Clarifications & Prose Bloat**:
   - Rewrite multi-paragraph explanations or repeated warnings into single-line bullets, guard tables, or `MUST`/`NEVER` rules.
   - Keep `AGENTS.md` under ~150 lines (executive constitution, not an encyclopedia).
4. **`.docs/context.md` & `dc-load-context` Bloat**:
   - Trim `.docs/context.md` entries that duplicate full behavioral specs from `.docs/domain-model.md`—keep only `Término | Código | Definición breve + link`.
   - Keep `dc-load-context` routing rows minimal (`Area → Exact sections/skills`), never repeating doc summaries.
5. **Generic Framework Boilerplate**:
   - Remove explanations of standard Go, Cobra, or Docker basics that agents already know; retain only project-specific invariants.
6. **Stale / Orphaned Drift**:
   - Flag orphaned `.docs/wayfinder/*.md` trackers or contradictory statements between docs and code (verify against code; **the code wins**).

## Hard Guardrails (Never Compress Away)
- **Zero invariant loss**: Never delete or soften domain invariants, 4-layer boundaries, CLI paradigm rules (D18, D31), workspace isolation rules, `Dn` decision IDs, exact CLI commands, or file/symbol references.
- **Anchor & link integrity**: Never break `dc-load-context` section anchors or relative links across `AGENTS.md`, `.docs/`, and `.agents/skills/`.
- **Language rules**: Keep `.docs/*.md`, `README.md`, `MANUAL.md`, `NETWORKING.md`, and `UTILITIES.md` in standard neutral Spanish (no regionalisms or voseo); keep `AGENTS.md`, `.agents/skills/`, and `.agents/agents/` in English.

## Steps
1. **Measure baseline**: Record line count and byte/estimated-token size (`wc -l -c AGENTS.md .docs/*.md .agents/skills/*/SKILL.md`) for the target scope.
2. **Scan & cross-check**: Read the target files, detect redundancies across the 6 axes, and verify any contradiction against real code before proposing a merge or deletion.
3. **In `audit` mode**: Present the **Compression Report** (findings grouped by owning file, proposed consolidations, and estimated line/token savings) and ask whether to apply them.
4. **In `apply` mode**:
   - Edit `AGENTS.md` / `.agents/skills/` directly (or `.docs/` via `doc-editor` rules), consolidating duplicates into the single owning section and replacing copies with relative links.
   - Verify all relative markdown links and `dc-load-context` section anchors resolve cleanly.
   - Verify standard neutral Spanish in `.docs/` (`grep -rnE "\b(tenés|podés|hacé|fijate|borrá|agregá|acá)\b" .docs/ README.md`).
   - Re-measure `wc -l -c` and report exact before/after savings.

## Output
- **Size Delta**: Table of `File | Before (lines / ~tokens) | After (lines / ~tokens) | Saved`.
- **Consolidations**: Bullet list of `Owning section ← removed/linked duplicates`.
- **Verification**: Link check + neutral Spanish check + confirmation that zero invariants or `Dn` IDs were dropped.
