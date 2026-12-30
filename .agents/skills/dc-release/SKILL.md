---
name: dc-release
description: Publish a devcontainer-cli release and keep CHANGELOG.md ready for it - changelog (write or complete the [Unreleased] entries), prepare (choose the version, date the section, open the release PR), publish (create the GitHub release and follow cli-release.yml), and verify (check the published binaries and changelog). Use when the user asks to release, deploy, tag, or publish a version, or to fill in the changelog.
argument-hint: "changelog|prepare|publish|verify [X.Y.Z]"
---

# Release (`dc-release`)

Run the phase named in `$ARGUMENTS`. Without one, find out where the release stands (`[Unreleased]`, dated section in `main`, existing tag) and propose the next phase.

## What gets deployed, and when

| Artifact | Published by | When |
| --- | --- | --- |
| Images `ghcr.io/joacohbc/devcontainer-*:latest` | `docker-image.yml` | On every push to `main` that touches `cli/` or `images/`, and weekly. Not tied to a release |
| Binaries, `.sha256` files, and `CHANGELOG.md` | `cli-release.yml` | When a GitHub release is **published**. Creating only a tag builds nothing |

## Invariants

1. **`CHANGELOG.md` first, tag second.** The workflow reads the changelog of the tagged commit. Without a section for that version it fails, and the release stays public, as the latest one, without binaries: `install.sh` and `system upgrade` break for everyone.
2. **Tags are `vX.Y.Z`**, or `vX.Y.Z-<suffix>` for a pre-release, which also needs its own section. Old tags without the `v` or the patch number are not an example to follow.
3. **Never move, reuse, or delete a published tag or release** on your own, and never upload binaries by hand. A bad release is corrected with a new patch version.
4. **Publishing needs the user's explicit approval of that version**, given after seeing its changelog section. Approval of a task, a PR, or a merge does not cover it.

## changelog — fill in `CHANGELOG.md`

Each PR adds its own entries (`/dc-task finish`). Before a release, check that none is missing:

```bash
git fetch origin --tags
LAST=$(gh release view --json tagName --jq .tagName)
git log --no-merges --oneline "$LAST"..origin/main    # --first-parent would hide stacked PRs
git diff "$LAST"..origin/main -- cli/internal cli/install.sh
```

For each commit, read what it changed, not only its title, and compare it with `[Unreleased]`.

**What goes in**: anything a user of the CLI can notice: commands, flags, output, defaults, generated files, module and service versions, published images, fixed bugs. **What stays out**: refactors, tests, CI, `.docs/`, skills, and bugs that were introduced and fixed since the last release.

| Category | Use for |
| --- | --- |
| `Breaking` | Something that worked stops working or needs action from the user. **Include the steps to migrate** |
| `Added` | New commands, flags, modules, versions |
| `Changed` | Different behavior or default that needs no action |
| `Deprecated` | Still works, will be removed; name the replacement |
| `Removed` | Removed without affecting existing projects; otherwise it is `Breaking` |
| `Fixed` | Bugs. Say what now works, and whether the user must rebuild or upgrade something |
| `Security` | Vulnerabilities |

**How to write an entry**: English, `- ` bullet, lines up to about 80 columns. Describe the effect for the user with the exact command, option, or module id in backticks; leave out PR numbers and internal names. One entry per effect, even if several PRs contributed to it.

```markdown
- Bad:  refactor nodeRuntimeLibraries to add libatomic1 (#171)
- Good: Node.js 26 works in the image: it needs `libatomic1`, which was missing.
        Rebuild images created with the `nodejs` module.
```

`domain.ParseChangelog` rejects any other category, a repeated or empty category, a dated section without entries, and versions out of order. An empty `[Unreleased]` is valid, but only without category headings. Check it from `cli/`:

```bash
go run ./cmd/devcontainer-cli system upgrade changelog --file ../CHANGELOG.md
```

## prepare — version and release PR

1. **Check `main`**: the last `CLI Tests` and `Docker Image CI` runs of `origin/main` are green (`gh run list --branch main`). A new CLI expects the images built from the same code.
2. **Run `changelog`** and correct what is missing. If `[Unreleased]` is empty, there is nothing to release: say so and stop.
3. **Choose the version** from the categories, compared with the last release, and confirm it with the user:

   | `[Unreleased]` contains | Next version |
   | --- | --- |
   | `Breaking` | Major: `X+1.0.0` |
   | `Added`, `Changed`, `Deprecated`, or `Removed` | Minor: `X.Y+1.0` |
   | Only `Fixed` or `Security` | Patch: `X.Y.Z+1` |

4. **Create the branch** `chore/release-X.Y.Z` from `origin/main`. In `CHANGELOG.md`, leave `## [Unreleased]` empty and add the dated heading below it, above the existing entries:

   ```markdown
   ## [Unreleased]

   ## [X.Y.Z] - YYYY-MM-DD

   ### Breaking
   ```

   The date is the day of publication; correct it if the release is delayed. Nothing else needs a version bump: GoReleaser takes it from the tag.
5. **Verify** from `cli/` with the command of the workflow, then run `dc-dev-ops-verify`:

   ```bash
   go run ./cmd/devcontainer-cli system upgrade changelog --file ../CHANGELOG.md --release vX.Y.Z
   ```

6. **Commit** `chore(release): prepare X.Y.Z`, show the section to the user, and ask before pushing and opening the PR. The PR contains only the changelog.

## publish — create the release

Only after the release PR is merged and `CLI Tests` is green on that commit.

1. **Fix the commit and validate it once more**, from the repository root:

   ```bash
   git fetch origin --tags
   SHA=$(git rev-parse origin/main)
   git show "$SHA:CHANGELOG.md" > /tmp/CHANGELOG-vX.Y.Z.md
   (cd cli && go run ./cmd/devcontainer-cli system upgrade changelog \
     --file /tmp/CHANGELOG-vX.Y.Z.md --release vX.Y.Z)
   # Notes: the section without its heading. Escape the dots: 2\.0\.0
   awk '/^## \[X\.Y\.Z\]/{on=1; next} /^## /{on=0} on' /tmp/CHANGELOG-vX.Y.Z.md > /tmp/notes-vX.Y.Z.md
   git log --oneline "$SHA" -1; git ls-remote --tags origin vX.Y.Z   # the tag must not exist
   ```

   If something was merged after the release PR, its entries are under `[Unreleased]` but its code would be released: move them into the section with another PR, or use the merge commit of the release PR as `SHA`.
2. **Ask for approval**, showing the version, the commit, whether it is a pre-release, and the notes. Wait for an explicit yes.
3. **Create the release.** This creates the tag and starts the workflow:

   ```bash
   gh release create vX.Y.Z --target "$SHA" --title vX.Y.Z \
     --notes-file /tmp/notes-vX.Y.Z.md --generate-notes    # add --prerelease for a pre-release
   ```

4. **Follow the workflow** to the end (about 2 minutes), then run `verify`:

   ```bash
   gh run list --workflow cli-release.yml --limit 1
   gh run watch <id> --exit-status
   ```

## verify — check what was published

```bash
gh release view vX.Y.Z --json isDraft,isPrerelease,targetCommitish,assets \
  --jq '.isDraft, .isPrerelease, .targetCommitish, (.assets[].name)'
```

- There are **9 assets**: 4 binaries (`linux-x64`, `linux-arm64`, `darwin-x64`, `darwin-arm64`), their 4 `.sha256` files, and `CHANGELOG.md`.
- In an empty temporary directory, download the binary for this machine and its checksum with `gh release download vX.Y.Z --pattern '<name>*'`. The `.sha256` file holds only the hash, so compare it with the output of `sha256sum <name>` (`sha256sum -c` rejects it). `--version` prints `X.Y.Z`. Do not replace the user's installed CLI.
- That binary reads the published changelog: `system upgrade changelog --release vX.Y.Z`.

Report the release URL, the result of each check, and what was not checked.

## When the workflow fails

The release is already public, so tell the user at once. Read the failing step with `gh run view <id> --log-failed`:

| Cause | Action |
| --- | --- |
| Temporary failure (network, runner) before GoReleaser uploaded anything | `gh run rerun <id> --failed` |
| Temporary failure after some assets were uploaded | List the assets first. GoReleaser does not overwrite them, so a rerun can fail: agree the next step with the user |
| Missing or invalid changelog section, failing test, broken build | The tag cannot be corrected: fix it in `main` and release the next patch version |

While a release has no binaries, propose `gh release edit vX.Y.Z --prerelease`: `install.sh` and `system upgrade` go back to the previous stable version. It changes a public release, so the user decides.
