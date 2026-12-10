---
name: dc-validate-idea
description: Critically validate a raw product or technical idea against .docs/ (product, architecture, domain-model, code-conventions, networking, and Dn decisions) to evaluate fit, surface contradictions or risks, and propose concrete improvements before committing to implementation. Read-only by default.
argument-hint: "[raw idea description]"
---

# Validate raw idea

Read-only by default. Be constructively critical (anti-sycophancy): surface real tensions, hidden costs, and simpler alternatives before any code is written.

## Steps
1. **Read governing docs**: Inspect the existing `.docs/` files relevant to the idea:
   - `.docs/product.md` (personas: human developer & AI agent, core flows)
   - `.docs/architecture.md` (4-layer boundaries, workspace isolation, Environment as Data, decisions `D1..D31`)
   - `.docs/domain-model.md` (Dockerfile modules, Compose services, profiles, agent skills)
   - `.docs/code-conventions.md` (domain-based CLI paradigm, canonical flags, non-prompting recovery hints)
   - `.docs/tailscale.md` / `.docs/cloudflare-tunnel.md` / `NETWORKING.md` (when touching connectivity or security)
2. **Evaluate across 5 axes**:
   - **Product & Persona Fit**: Does it solve a real problem for human developers or autonomous agents, or duplicate/contradict an existing domain command or profile mechanism?
   - **CLI Ergonomics & Paradigm (D18, D31)**: Does it fit cleanly into the canonical domains (`workspace`, `container`, `access`, `inspect`, `profile`, `image`, `skill`, `volume`, `system`, `config`; D40) or `agent` facade without adding aliases, flat commands, or redundant clones?
   - **Architectural & Invariant Cost**: Does it violate any `Dn` decision, 4-layer boundary (`cli` → `service` → `domain`/`infra`), workspace isolation (`/workspaces/<ws>`), loopback-only binding (`127.0.0.1`), layer caching, or Python/shared-volume contract?
   - **Maintenance & Cross-File Lockstep**: Does it expand synchronized contracts (remote variants, release triplets, `cli-reference.md`, `skills/devcontainer-cli/`)?
   - **Refinement & MVP**: How can the idea be simplified, reframed, or sliced for maximum value with minimum complexity?

## Output
- **Verdict**: `Proceed` | `Pivot / Adjust` | `Defer` | `Discard`
- **Alignment & Strengths** (with `.docs/` references)
- **Tensions, Risks & Contradictions** (citing specific `Dn` decisions or invariants)
- **Concrete Improvements / Suggested MVP**
- **Next Step (ask, do not auto-write)**: Offer to start `/dc-task plan`, escalate to `/dc-big-plan`, or record a new `Dn` decision if the user wants to proceed.
