# Configuration

stativ is configured with command-line flags plus either a positional
repository path, a TSV repository list, or directory scanning. There is no
database and no separate configuration language.

## Repository sources and precedence

Exactly one repository source is selected:

1. A positional repository path: `stativ /path/to/repo` or `stativ .`
2. Directory scanning: `stativ --scan DIR`
3. A TSV list: `stativ -repos repos.tsv` (the default when no positional path
   or `--scan` is given)

Passing a positional path together with `--scan` or an explicit `-repos` is a
usage error (exit status 2). `--scan` and an explicit `-repos` are also a usage
error. Flags may appear before or after the positional path. `--` ends flag
parsing.

Relative paths:

- A positional repository path is resolved relative to the current working
  directory.
- Paths inside a TSV file are resolved relative to the directory containing the
  TSV file, not the current working directory.
- `-out`, `-footer`, `--custom-css`, `--scan`, and `-repos` are resolved
  relative to the current working directory.
- `--include` and `--exclude` match repository directory names only, using Go
  `path.Match` globs; comma-separated lists are accepted.

Empty TSV files, comments-only TSV files and scans with no matching repositories
are errors (exit status 1). Duplicate repository names are rejected, including
case-insensitive collisions, because output paths could collide on
case-insensitive filesystems.

## TSV format

Tab-separated fields, one repository per line:

```text
name<TAB>path<TAB>description<TAB>ref<TAB>extra-branches
```

Only `name` and `path` are required. Blank lines and lines whose trimmed content
starts with `#` are ignored. `description` is plain text. `ref` selects a
branch, tag or other Git revision; an empty `ref` uses the repository's HEAD
(including detached HEAD or an unborn branch). `extra-branches` is a
comma-separated list of additional local branches to generate. Errors include
the configuration filename and line number.

Repository names:

- Must be valid UTF-8, non-empty and not start or end with whitespace.
- Must not start with `.` or `-`, must not contain control characters or
  `/ \ < > : " | ? *`, and must not end with `.` or a space because those names
  are not portable.
- Must not be Windows reserved device names (`CON`, `PRN`, `AUX`, `NUL`,
  `COM1`–`COM9`, `LPT1`–`LPT9`, including with extensions).
- Must not collide with generated top-level names (`assets`, `index.html`,
  `sitemap.xml`, `feed.xml`, `robots.txt`, `favicon.ico`) case-insensitively.

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-out DIR` | `www` | Output directory. |
| `-repos FILE` | `repos.tsv` | Repository TSV file. |
| `-site TITLE` | `Code` | Site title on the homepage and in titles. |
| `-owner NAME` | empty | Appended to page titles as ` — NAME`. |
| `-home URL` | `/` | Home breadcrumb. A path is placed under `-base`; an absolute http(s) URL is used as-is; empty hides it. |
| `-footer FILE` | empty | Path to an HTML fragment inserted verbatim as trusted operator HTML. |
| `-star` | off | Render the optional Sirius ASCII mark. |
| `-clone TEMPLATE` | empty | Clone URL template; `{repo}` is replaced by the repository name. |
| `-base PREFIX` | empty | Public URL prefix (for example `/code`) applied to every internal link, canonical URL, feed and sitemap URL. |
| `--scan DIR` | empty | Discover immediate non-hidden child Git repositories. |
| `--include GLOBS` | empty | Include repository directory names matching any comma-separated glob. |
| `--exclude GLOBS` | empty | Exclude repository directory names matching any comma-separated glob. |
| `--branch REF` | empty | Primary revision override when a repository does not specify `ref`. |
| `--extra-branches LIST` | empty | Additional branches to generate (combined with TSV extra branches). |
| `--check` | off | Validate configuration, repositories, revisions and output path without writing. |
| `--dry-run` | off | Validate and print a per-repository plan without writing. |
| `--no-raw` | off | Do not publish raw repository files; links and inline raster previews fall back. |
| `--no-archive` | off | Do not generate ZIP archives. |
| `--no-history` | off | Omit commit log, diff and per-file history pages and commit links. |
| `--no-remote-images` | off | Render remote `http(s)` Markdown images as blocked placeholders. |
| `--show-email` | off | Include commit author emails on commit pages (off by default). |
| `--tag-archives` | off | Generate ZIP archives for tags that are not already covered by a generated branch archive. |
| `--file-history` | off | Generate optional per-file commit history pages from the same Git log stream. |
| `--incremental` | off | Reuse unchanged generated files from the previous build. |
| `--force` | off | Ignore previous manifest entries and force a full render. |
| `--jobs N` | CPUs (max 8) | Bounded worker pool size. Must be between 1 and 256. |
| `--max-commits N` | 0 | Maximum commits loaded/rendered per branch; 0 is unlimited. |
| `--commit-page-size N` | 50 | Commits per log page. Must be positive. |
| `--max-highlight-bytes N` | 262144 | Above this size files are shown as escaped plain text. |
| `--max-preview-bytes N` | 1048576 | Above this size blob pages show a fallback download page; raw files still stream fully when enabled. |
| `--max-readme-bytes N` | 524288 | README rendering limit; larger READMEs are truncated with a notice. |
| `--max-diff-bytes N` | 1048576 | Per-commit rendered diff limit; truncated diffs are marked. |
| `--site-url URL` | empty | Public absolute `http(s)` site root without query, fragment or whitespace. Enables canonical URLs, Open Graph metadata, `sitemap.xml` and Atom feeds. If URL already ends with `-base`, it is not duplicated. |
| `--description TEXT` | empty | Site description for meta descriptions and Open Graph. |
| `--custom-css FILE` | empty | Additional CSS copied to `assets/custom.css` and linked after built-in CSS. |
| `--verbose` | off | Print per-repository details. |
| `--quiet` | off | Suppress normal output; warnings and errors still print to stderr. |
| `--version` | off | Print version, commit and build date, then exit 0. |
| `-h`, `--help` | off | Print usage, then exit 0. |

`--verbose` and `--quiet` together are rejected. `--force` only bypasses the
incremental cache; it never permits replacing an unrelated directory.

## Exit status and output

- `0` — success, or `--check`, `--dry-run`, `--help`, `--version` success.
- `1` — configuration, validation, Git, rendering, archive or publication
  failure.
- `2` — command-line usage error (unknown flag, conflicting sources, too many
  positional arguments).
- `130` — interrupted by SIGINT/SIGTERM (context cancellation cleans up staging
  artifacts and leaves the previous output intact).

Normal output is a concise summary: repository count, source file count, commit
count, output size, duration, incremental reuse counts when applicable, and
warnings on stderr. `--quiet` suppresses stdout while preserving warnings. No
terminal interaction is required; this is suitable for CI.

## Output semantics and safety

- Generation happens in a hidden temporary staging directory in the parent of
  `-out`. Only after all repositories, pages, archives, feeds and the manifest
  succeed is the completed directory published.
- An existing non-empty output directory is replaced only when it contains a
  stativ-generated `index.html` marker (`<meta name="generator" content="stativ">`).
  Empty existing directories are accepted. Unrelated non-empty directories,
  output files, and symbolic-link output paths are refused without modification.
- `-out` must not be the filesystem root, the current working directory, a
  repository itself, an ancestor containing a repository, or inside `.git`.
  Output inside a repository working tree (for example `www/`) is allowed with
  a warning.
- Generated paths are checked to stay under the output root; symlinks in the
  output tree are never followed, and duplicate output paths are errors.
- On Unix, a per-output lock file prevents concurrent builds of the same output
  directory. Stale locks whose PID is no longer alive are recovered safely.
  Interrupted builds are recovered from a backup directory when publication was
  interrupted between renaming the old and new site.
- On Windows, atomic directory replacement has platform limitations: an existing
  directory cannot be renamed over if files are open in another program. Builds
  fail safely and leave the previous output when possible; close browsers or
  editors before publishing.
- `--incremental` stores a versioned manifest next to the output at
  `<out>.stativ-manifest.json` (outside the published site). It stores dependency-
  aware cache keys, each cached file's size and SHA-256 digest, resolved
  revisions, renderer/schema/template/configuration/asset fingerprints and
  public summary metadata — no local repository paths. A cached file is reused
  only when its key matches and the old file is a regular non-symlink file with
  the recorded size and SHA-256 digest. Missing or modified cached files are
  regenerated; corrupt or version-mismatched manifests are ignored with a
  warning and trigger a full rebuild. Reused files are copied, never
  hardlinked, so staging writes cannot modify the previous published site. A
  clean build and an incremental build produce equivalent output.

## Limits and behavior notes

- `--max-commits` limits history loading/rendering per branch. When it truncates
  history, older files may not have last-commit metadata and tags pointing to
  omitted commits are shown without commit links.
- Per-file history (`--file-history`) follows literal paths and records the new
  path from a rename commit onward; it does not perform Git `--follow`
  rename tracking.
- Archive generation uses `git archive` and therefore honors Git's
  `export-ignore` / `export-subst` attributes and includes the complete commit
  content (not only rendered pages).
- Author date/time is rendered consistently in UTC; relative timestamps are not
  emitted by static HTML.
- Site generation time is independent of the executable's compilation date.
  `SOURCE_DATE_EPOCH` sets the generation timestamp for reproducible builds;
  otherwise the generation timestamp is the build session start time. The
  release binary's `-X main.date=...` metadata is shown only by `--version`.
  The site generation date appears in the homepage footer and is keyed only on
  the homepage, so a new calendar day updates the homepage without invalidating
  other unchanged pages.
