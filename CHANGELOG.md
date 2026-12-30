# Changelog

## [Unreleased]

## [0.1.0] - 2026-12-30

Initial public release of stativ, a standalone static Git browser written in
Go.

### Added

- Single binary that turns local Git repositories into self-contained static
  websites with embedded HTML templates, CSS, JavaScript and local Inter/Lora
  fonts; no database, application server or CDN is required.
- Single-repository generation (`stativ .` or a path), tab-separated repository
  lists and controlled `--scan` discovery with include/exclude globs.
- Repository and directory browsing with Unicode and special-character
  filename support, separate filesystem/URL paths, and safe transactional
  output publication with locking, stale-build recovery and refusal to replace
  unrelated directories.
- Markdown README and nested directory README rendering with GFM tables, task
  lists, footnotes, strikethrough, fenced code highlighting, heading anchors,
  local image resolution, relative link rewriting, safe URL validation and
  `--no-remote-images`.
- Syntax-highlighted source pages with Chroma, line permalinks (`#L42`,
  `#L42-L68`), shift-click ranges, copy actions and raster image previews.
- Commit history with static pagination, unified diff pages, rename/binary/
  empty-file handling, configurable diff/commit/highlight/preview/README
  limits and optional per-file history.
- Branches, annotated and lightweight tags, optional extra-branch generation and
  downloadable ZIP archives for branches and tags.
- Fast client-side file finder backed by generated `files.json`, homepage
  repository filtering, keyboard navigation and copy actions.
- Light, dark and system themes with persistent preference and no theme flash;
  responsive layout, accessible focus handling and local SVG favicon.
- Incremental website generation (`--incremental`) with dependency-aware cache
  keys, schema/template/asset fingerprints, a versioned sidecar manifest and
  SHA-256 integrity verification of reused files; `--force` for a full rebuild.
- Optional Atom feeds and sitemap generation with `--site-url`, custom CSS,
  configurable site title/owner/description, clone URL templates and trusted
  footer HTML.
- Privacy-focused defaults and controls: author emails are hidden unless
  `--show-email` is used; raw files, archives, history pages and remote
  Markdown images can be disabled.
- Documentation, demo generator, reproducible benchmark scripts, MIT license,
  third-party notices, CI, GoReleaser configuration, Nix flake and Makefile.
- Test suites covering unit/integration behavior, HTTP link crawling, fuzzing,
  repeated Git process lifecycle scenarios, incremental differential builds,
  output transaction recovery, and development-only Playwright browser and
  accessibility tests.

### Reliability and security

- Centralized shell-free Git execution with no wildcard `safe.directory`
  overrides; persistent `git cat-file --batch` processes are bound to the
  repository session lifetime with cooperative cancellation and safe cleanup.
- Transactional staging and publication preserve the previous website on
  failure or cancellation; reused incremental files are copied and verified
  instead of hardlinked.
- Site generation timestamps are separate from binary build metadata and
  reproducible with `SOURCE_DATE_EPOCH`.
- Static-site security guidance for raw files, archives and hosting headers is
  documented in [docs/security.md](docs/security.md) and
  [docs/deployment.md](docs/deployment.md).
