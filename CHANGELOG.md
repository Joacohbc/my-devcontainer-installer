# Changelog

Changes that affect users of `devcontainer-cli`, newest first. Releases up to
1.27.0 are described only in
[GitHub Releases](https://github.com/Joacohbc/my-devcontainer-installer/releases).

Add each change under `[Unreleased]`, in one of these categories: Breaking,
Added, Changed, Deprecated, Removed, Fixed, Security. Before publishing a
release, rename that section to `[X.Y.Z] - YYYY-MM-DD` and open a new, empty
`[Unreleased]` above it.

## [Unreleased]

## [2.1.0] - 2026-12-30

### Changed

- `system upgrade changelog` says how to read the changes of the installed version
  when it is already the latest.

## [2.0.0] - 2026-12-30

### Breaking

- Redis support was removed; Valkey replaces it. The `redis` service is now
  `valkey` and the `redis-client` module is now `valkey-client`. A project or
  profile that still names the old ones fails to generate. To migrate:
  1. Replace the ids in `devcontainer.config.json` and in your own profiles.
     Remove the stored `version` of the service, because the tags differ.
  2. Connect to host `valkey` instead of `redis`. The port, the protocol and
     `redis://` URLs stay the same.
  3. Use `valkey-cli` instead of `redis-cli`.
  4. Export any data you need before switching. Valkey starts with a new, empty
     volume and cannot load data files from Redis 7.4 or later.

### Added

- `system upgrade changelog` shows and validates the changes between the
  installed version and the latest release.
- Every release includes this file.
- PostgreSQL 19 and MongoDB 9.0 as service versions, and `psql` 19 in the
  `postgres-client` module. Changing the version of a service that already has
  data needs a manual migration.
- Node.js 26 in the `nodejs` module.
- JDK 25 in the `java-temurin` and `java-openjdk` modules.
- Android 16 (API 36) and Android 17 (API 37) in the `android-sdk` module.
- `version` option in the `php` module: PHP 8.3 to 8.6, or the default version of
  the Ondřej PPA, as before.

### Changed

- `system upgrade` rejects arguments, so a mistyped subcommand no longer installs
  an upgrade.
- The `go` module falls back to Go 1.27.5 when it cannot detect the latest
  version. Go 1.25.0, the previous fallback, is no longer supported.
- Version labels are accurate again: Node.js 24 is in maintenance, PostgreSQL 18
  and MongoDB 8.3 are no longer the latest, and MongoDB 8.0 is not an LTS.
- The `android-sdk` module installs the command-line tools 22.0 instead of 12.0,
  and states that `adb` and the build-tools need emulation on arm64.
- The `php` module no longer claims to install the latest PHP. Without
  a chosen version, it installs the default one of the Ondřej PPA.

### Fixed

- Node.js 26, which the `lts` option now installs, works in the image: it needs
  `libatomic1`, which was missing. Rebuild images created with the `nodejs` module.
- The `yarn` module installs Corepack from npm, since Node.js 25 and later no
  longer include it.
- The PostgreSQL 18 service mounts its volume where the image expects it.
- `~/CONTEXT.md` names the Antigravity CLI command correctly: `agy`.
