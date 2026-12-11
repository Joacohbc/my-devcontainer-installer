---
name: dc-best-practices
description: Project-specific Go 1.26, Cobra, Charmbracelet TUI, GoReleaser, and Docker CLI best practices and dependency update protocol for devcontainer-cli. Use when upgrading Go or module dependencies, resolving CVEs/deprecations, or checking toolchain/release compatibility.
argument-hint: "[audit|update|check] [optional package or scope]"
---

# devcontainer-cli Stack Best Practices & Dependency Updates

Stack: **Go 1.26 (`go 1.26.0`), `spf13/cobra`, `spf13/pflag`, `charm.land/{huh,bubbletea,lipgloss,log}/v2` (plus `github.com/charmbracelet/x/ansi`), `goccy/go-yaml`, GoReleaser** (verified from `cli/go.mod`, `.github/workflows/cli-tests.yml`, and `cli/.goreleaser.yaml`).

## 1. Language & Tooling Standards
- **Toolchain & Strictness**: `go 1.26` pinned in `cli/go.mod` and `.github/workflows/cli-tests.yml` (Linux + macOS matrix). Never relax `gofmt` or `go vet`.
- **Project-Specific Idioms & Forbidden Patterns**:
  - **4-layer boundaries**: `internal/cli/commands/` NEVER imports `internal/infra/docker` or `os/exec`; `internal/domain/` NEVER imports `internal/infra/` or `internal/cli/` (use `CaptureFunc` callbacks).
  - **Explicit DI in `service/`**: Inject `Runner`, `Reporter`, and `Prompter` interfaces so tests run deterministically with `fakeRunner`, `nopReporter`, and `scriptedPrompter`.
  - **Self-documenting Go (`hbc-code-design`)**: Guard clauses (max 2 nesting levels), explicit error wrapping (`fmt.Errorf("...: %w", err)`), zero redundant explanatory comments.
  - **Zero secrets in logs or Dockerfile layers**: Runtime tokens flow exclusively via `RequiresEnv` and `.env` / Compose `environment: NAME=${NAME:-}`.
- **Formatting & Static Analysis Gate**: Run `dc-dev-ops-verify` from `cli/` (`gofmt -l .`, `go vet ./...`, `go build ./...`, `go test ./...`, `goreleaser check`) before any commit.

## 2. Subprocess, Docker & Release Conventions
- **Docker / SSH Subprocesses**: All external command execution lives in `internal/infra/` behind testable runner interfaces. Never invoke `docker` directly from commands or domain packages.
- **Loopback-First Networking**: Every published port or forwarded endpoint defaults to `127.0.0.1`, never `0.0.0.0`.
- **Cross-Platform Release Triplets**: Keep `cli/.goreleaser.yaml`, `internal/service/upgrade.go` (`getTargetTriplet()`), and `cli/install.sh` synchronized (`linux-x64`, `linux-arm64`, `darwin-x64`, `darwin-arm64`).

## 3. Dependency & Toolchain Update Protocol
All Go dependency commands run strictly from `cli/`:

1. **Audit First (Outdated & CVEs)**:
   ```bash
   go list -u -m all
   govulncheck ./...   # if installed; otherwise inspect Go advisory DB for direct deps
   ```
2. **Scoped, Reversible Bumps**:
   - Never run a blind `go get -u ./...` across major versions in one commit. Group patch/minor updates separately from breaking upgrades (e.g., `charm.land/huh/v2`, `charm.land/bubbletea/v2`, `cobra`, `go-yaml`).
   - Run `go mod tidy` and always commit `cli/go.mod` and `cli/go.sum` together.
   - If bumping the Go toolchain version in `cli/go.mod`, update `go-version` in `.github/workflows/cli-tests.yml` and `.github/workflows/cli-release.yml` in lockstep.
3. **Compatibility & Deprecation Check**:
   - Inspect release notes for `cobra`, `pflag`, `huh`, `bubbletea`, `lipgloss`, and `go-yaml` bumps and replace deprecated APIs immediately.
   - Charm v2 vanity paths live under `charm.land/*/v2`; never reintroduce the v1 `github.com/charmbracelet/{bubbletea,huh,lipgloss,log}` modules. lipgloss v2 does not downsample colours in `Render`: styled output must go through `lipgloss.Fprint*` (the `ui` print helpers, `ui.Fprintln`), and an unbounded huh v2 `MultiSelect` hides rows, so wizard lists set an explicit `Height` (see D41 in `.docs/architecture.md`).
   - Verify generated CLI docs and invariants still hold (`TestCLIParadigmInvariants`, `TestCLIReference_UpToDate`, `TestDocumentedInvocationsExist`).
4. **Mandatory Post-Update Verification**:
   - Run `test-runner` / `dc-dev-ops-verify` from `cli/`:
     ```bash
     gofmt -l . && go vet ./... && go build ./... && go test ./... && goreleaser check
     ```
