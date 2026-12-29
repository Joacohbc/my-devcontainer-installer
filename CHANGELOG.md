# Changelog

Changes that affect users of `devcontainer-cli`, newest first. Releases up to
1.27.0 are described only in
[GitHub Releases](https://github.com/Joacohbc/my-devcontainer-installer/releases).

Add each change under `[Unreleased]`, in one of these categories: Breaking,
Added, Changed, Deprecated, Removed, Fixed, Security. Before publishing a
release, rename that section to `[X.Y.Z] - YYYY-MM-DD` and open a new, empty
`[Unreleased]` above it.

## [Unreleased]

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

### Changed

- The `go` module falls back to Go 1.27.5 when it cannot detect the latest
  version. Go 1.25.0, the previous fallback, is no longer supported.

### Fixed

- The `yarn` module installs Corepack from npm, since Node.js 25 and later no
  longer include it.
- The PostgreSQL 18 service mounts its volume where the image expects it.
