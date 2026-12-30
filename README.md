# stativ

[![CI](https://github.com/omerdduran/stativ/actions/workflows/ci.yml/badge.svg)](https://github.com/omerdduran/stativ/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/omerdduran/stativ)](https://github.com/omerdduran/stativ/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A static Git browser for your repositories.

Turn local Git repositories into beautiful, browsable static websites. Explore
source code, render Markdown documentation, browse commit history and inspect
diffs without running an application server.

![stativ dark homepage screenshot](docs/screenshots/home-dark.png)

## Why stativ

`stativ` is a single standalone Go binary that reads local Git repositories and
writes a plain static website: HTML, CSS, JavaScript, local fonts and
downloadable files. There is no database, no runtime backend, no frontend build
pipeline, no CDN dependency, no external font request, no telemetry and no
network access during normal generation.

It is deliberately small and personal: a clean way to publish source code and
documentation on any static host.

## Features

- Single Go binary producing self-contained static HTML; host it on any
  ordinary static file server.
- Repository index with lightweight client-side filtering; every repository
  remains reachable without JavaScript.
- Directory and file browsing with separate filesystem and URL paths, Unicode
  filenames, spaces, `#`, `+`, brackets and other special characters.
- Syntax highlighting powered by Chroma with light and dark themes and
  GitHub-style syntax colours.
- Markdown READMEs and nested directory READMEs with GFM tables, task lists,
  footnotes, strikethrough, fenced code highlighting, safe URL validation,
  automatic heading anchors and rewritten local links/images.
- Commit history with static pagination, diff pages, rename/binary/empty-file
  handling and truncation for oversized diffs.
- Line permalinks (`#L42`, `#L42-L68`) with clickable line numbers, shift-click
  ranges and copy permalinks; copy actions for clone URLs, hashes, paths and
  source code.
- Fast client-side file finder backed by a generated `files.json` index, with
  keyboard navigation.
- Incremental website generation with dependency-aware cache invalidation and
  SHA-256 verification of reused files.
- Tags (annotated and lightweight), local branch listings, explicit branch
  selection, optional extra-branch generation and Atom feeds/sitemap when a
  public site URL is configured.
- Dark, light and system themes with persistent preference and no theme flash.
- Privacy-friendly defaults and controls: author emails are hidden unless
  requested, and raw files, archives, history pages and remote Markdown images
  can be disabled with `--no-raw`, `--no-archive`, `--no-history` and
  `--no-remote-images`.
- Safe raster image previews (PNG, JPEG, WebP, GIF), symbolic-link targets
  shown as text and submodule references without network access.
- Safe transactional output publication and versioned incremental builds.
- Single-repository, TSV-list and controlled directory-scan workflows.
- Configurable limits for previews, READMEs, highlighting, diffs, commits and
  worker concurrency.

## Quick start

Install the latest release with Go:

```sh
go install github.com/omerdduran/stativ@latest
```

Generate a site from any local Git repository:

```sh
cd my-project
stativ .
python3 -m http.server 8000 -d www
```

Open <http://localhost:8000>. The default output directory is `www/`; it
contains only static files and can be uploaded to any static host. Git is
required when generating a site; visitors only need a static file server.

**Requirements:** Git 2.31+ on `PATH` for generation. Go 1.26+ is required for
`go install` or building from source. CGO is not required.

### Installation

Prebuilt archives for Linux (amd64/arm64), macOS (amd64/arm64) and Windows
(amd64), with SHA-256 checksums, are published on the
[latest release page](https://github.com/omerdduran/stativ/releases/latest).
See [docs/installation.md](docs/installation.md) for download verification,
archive extraction, Nix, and source builds.

From a source checkout:

```sh
go build -trimpath -o stativ .
```

To install the latest tagged version with Go:

```sh
go install github.com/omerdduran/stativ@latest
```

### Single repository

```sh
stativ /path/to/repository -out www
stativ . -out www -site "My Code"
```

### Multiple repositories

Create a tab-separated file (see [repos.example.tsv](repos.example.tsv)):

```tsv
# name	path	description	ref	extra-branches
demo	../demo	A small demo repository.	main	feature/search
notes	../notes	Notes rendered as static pages.
```

Paths are resolved relative to the directory containing the TSV file.

```sh
stativ -repos repos.tsv -out www -site "Code" -owner "Jane Doe" \
  -clone "https://example.com/git/{repo}.git"
```

### Repository discovery

```sh
stativ --scan /path/to/projects -out www --include 'site-*' --exclude 'private-*'
```

`--scan` inspects only immediate, non-hidden child directories of the given
directory, skips symlinks, and includes a directory only if it is a Git
repository (working tree or bare). It never recurses into nested repositories.
Discovered repositories are printed unless `--quiet` is used. Review the
discovered list before publishing: scanning is deliberate, but it still
publishes whatever matching repositories are present.

## CLI examples

```sh
# Validate configuration and repositories without writing output.
stativ -repos repos.tsv -out www --check

# Show what would be rendered without writing.
stativ . --dry-run

# Incremental rebuild with public canonical URLs, feeds and sitemap.
stativ -repos repos.tsv -out www --incremental \
  --site-url https://example.com --tag-archives

# Privacy-conscious output: no raw files, no archives, no remote Markdown
# images and no history pages.
stativ . -out www --no-raw --no-archive --no-history --no-remote-images

# Custom CSS and trusted footer HTML.
stativ . -out www --custom-css custom.css -footer footer.html -star
```

Run `stativ --help` or `stativ --version` for the complete list.

## Configuration and flags

Existing flags are preserved:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-out` | `www` | Output directory. Existing non-empty output is replaced only if it was generated by stativ. |
| `-repos` | `repos.tsv` | Tab-separated repository list. |
| `-site` | `Code` | Site title. |
| `-owner` | empty | Appended to page titles as ` — NAME`. |
| `-home` | `/` | Home breadcrumb href: path under `-base` or absolute http(s) URL; empty hides it. |
| `-footer` | empty | Path to trusted HTML footer fragment. |
| `-star` | `false` | Render the optional Sirius ASCII mark. |
| `-clone` | empty | Clone URL template; `{repo}` is replaced by repository name. |
| `-base` | empty | Public URL prefix, for example `/code`. |

Additional flags include `--version`, `--help`, `--check`, `--dry-run`, `--verbose`,
`--quiet`, `--jobs`, `--max-commits`, `--commit-page-size`,
`--no-archive`, `--no-raw`, `--no-history`, `--no-remote-images`,
`--incremental`, `--force`, `--show-email`, `--site-url`, `--description`,
`--custom-css`, `--branch`, `--extra-branches`, `--scan`, `--include`,
`--exclude`, `--tag-archives`, `--file-history` and the four
`--max-*-bytes` limits. Configuration details, precedence rules and exit codes
are documented in [docs/configuration.md](docs/configuration.md).

## Generated output

```text
<out>/index.html
<out>/assets/style.css, theme.js, ui.js, syntax.css, favicon.svg, custom.css, fonts/
<out>/<repo>/index.html
<out>/<repo>/tree/<ref>/<dir>/index.html
<out>/<repo>/blob/<ref>/<path>/index.html
<out>/<repo>/raw/<ref>/<path>          (unless --no-raw)
<out>/<repo>/log/                      (paginated commit history)
<out>/<repo>/commit/<sha>/index.html
<out>/<repo>/tags/index.html
<out>/<repo>/branches/index.html
<out>/<repo>/files.json                (lightweight file-finder index)
<out>/<repo>/archive/<repo>-<ref>.zip  (unless --no-archive)
<out>/feed.xml, <out>/<repo>/feed.xml  (with --site-url)
<out>/sitemap.xml                      (with --site-url)
```

Every HTML page lives in a directory with `index.html`, so normal static file
servers need no URL rewriting. Directory URLs end with `/`. Branch and tag names
containing `/` are encoded into a single filesystem component and URL-escaped;
URLs for ordinary names remain stable across versions.

## Deployment

Any static file server works. See [docs/deployment.md](docs/deployment.md) for
generic hosting, Python preview, Caddy, Nginx, GitHub Pages, subdirectory
(`-base`) deployment and CI regeneration examples.

For untrusted repository content, read [docs/security.md](docs/security.md)
first. Raw files are published on the same origin by default unless `--no-raw`
is used; the deployment guide includes security-header examples (CSP,
`X-Content-Type-Options: nosniff`, download handling) and explains the limits
of static hosting.

## Performance

Benchmarks from this repository's reproducible `scripts/bench.sh` on the
500-file, one-commit synthetic workload complete in about **0.20 s** with **9
Git subprocesses**. A 500-file/5,000-commit fixture completes in about 0.9 s,
and a 10,000-file repository in about 1.7 s, each with 9 Git subprocesses. The
full benchmark procedure, synthetic workload definitions, peak RSS and
incremental measurements are in [docs/performance.md](docs/performance.md).

Performance is driven by a single recursive `ls-tree`, streaming
`git log --name-status -z`, one persistent `git cat-file --batch` process, one
streamed multi-commit patch process and one archive process per branch.

## Security and trust model

- stativ never adds wildcard `safe.directory` overrides and never modifies Git configuration.
  Git's repository ownership checks apply normally. Explicitly trust a
  repository yourself if needed, for example
  `git config --global --add safe.directory /path/to/repo`.
- Git execution is centralized, shell-free, uses explicit argv, disables
  external diff drivers, textconv, interactive prompts, optional locks, remote
  protocols and lazy fetching where applicable.
- Repository names, revision names, output paths, Markdown URLs and output
  symlinks are validated. Publication is staged and transactional: a failed
  build leaves the previous working site intact, and unrelated non-empty
  output directories are refused.
- Markdown raw HTML is not rendered. Links and images are validated against
  allowed schemes and unresolved links are rendered deliberately as text.
  The `-footer` HTML fragment is a documented operator-trusted boundary.
- Author emails are hidden by default; use `--show-email` to include them.
- Repository history and archives can expose previously committed data.
  Repository contents are untrusted input.

Full details and hosting recommendations are in [docs/security.md](docs/security.md).

## Known limitations

- Purely static: no search backend, authentication, comments, issues or Git
  hosting. File finding is client-side over a generated path index.
- One selected primary branch is rendered by default; additional branches must
  be requested explicitly. Tags do not create duplicate source trees.
- Per-file history (when enabled with `--file-history`) follows literal paths;
  it does not automatically follow content across renames.
- Diffs are unified only; a side-by-side view is intentionally not generated
  to avoid duplicating content and breaking narrow layouts.
- Raw files and ZIP archives retain their original bytes. On static hosting
  the server's headers determine whether an `.html` or `.svg` raw file can run
  active content; use `--no-raw` or host raw paths on a separate origin when in
  doubt.
- Windows publication cannot atomically replace a directory that has open
  handles; see [docs/configuration.md](docs/configuration.md) and
  [docs/deployment.md](docs/deployment.md).
- Automatic license detection is best-effort and conservative; unknown
  licenses are omitted and the license file remains browsable.
- Very large repositories are bounded by configured preview, highlight, README,
  diff and commit limits; large blobs stream to raw files without loading fully
  into memory.

## Development

```sh
make build      # build ./stativ
make test       # go test ./...
make check      # format check, vet, tests and build
make coverage   # coverage profile and summary
make bench      # reproducible benchmarks (use --quick for no 10k fixture)
make demo       # generate the synthetic demo under _build/demo/site
make browser-test  # development-only Playwright interaction/accessibility tests
```

See [docs/development.md](docs/development.md) and [docs/performance.md](docs/performance.md).
Optional tools such as `staticcheck`, `govulncheck` and `goreleaser` are
documented there. Nix users can use the provided `flake.nix`.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security reports should follow
[SECURITY.md](SECURITY.md).

## License

MIT — see [LICENSE](LICENSE). Bundled Inter and Lora fonts are licensed under
the SIL Open Font License 1.1; see
[internal/render/assets/fonts/OFL.txt](internal/render/assets/fonts/OFL.txt)
and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
