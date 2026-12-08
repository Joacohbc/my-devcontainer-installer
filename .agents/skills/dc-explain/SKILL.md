---
name: dc-explain
description: Read-only high-level explanation of a task, CLI flow, Go package, container lifecycle, or diff, grounded in real code and supported by syntax-safe Mermaid diagrams.
argument-hint: "[task, flow, module, or branch/PR]"
---

# Explain with visual diagrams

Read-only skill. Never edit files or switch branches.

## Steps
1. **Load context**: Run `dc-load-context` for the topic's areas and read the real code (commands, services, domain generators, infra runners, embedded shell scripts). Never guess — the code is the sole empirical truth.
2. **Synthesize the high-level view**: Focus on *why* it exists, which actors (human developer or autonomous AI agent) interact with it, what files/env/containers move, and which domain invariants govern it.
3. **Render 1–2 syntax-safe Mermaid diagrams**:
   - Choose the best fit: `flowchart LR`/`TD` (layering/generation pipeline), `sequenceDiagram` (CLI → service → Docker/SSH interactions), or `stateDiagram-v2` (workspace/container lifecycle).
   - **Syntax rules**: quote node labels containing parentheses or special characters (`id["Generate Dockerfile (ProvidesEnv)"]`); never use HTML tags inside labels; keep diagrams readable (<= 12 nodes per diagram).

## Output
1. **Executive Summary** (3–5 bullets: purpose, actors, end-to-end flow or what changed).
2. **Visual Diagram(s)** (1–2 Mermaid blocks).
3. **Key Invariants & Entry Points** (clickable file/symbol references where the user can inspect details).
