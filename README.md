# stativ

A static site generator for Git repositories. It reads a list of local
repositories and writes a browsable site — file tables, rendered READMEs,
commit history and per-commit diffs — as plain HTML. Nothing runs at request
time: any static file server can serve the output.

## Why

The existing static generators each left something out. stagit does not render
Markdown and has no diff view. pgit renders Markdown but leaves relative links
broken. repo-renderer looks good but drops commit history. stativ keeps all
three: Markdown READMEs with working links, a real commit log with diffs, and a
plain static tree.

## Features

- Repository index with the dominant language, licence and last commit.
- File table with the last commit and date for every path.
- Markdown READMEs (GFM: tables, task lists, footnotes) with relative links and
  images rewritten to the site's own pages.
- Syntax-highlighted file view with line numbers and a raw link.
- Commit log, and a commit page with a unified diff: old and new line numbers,
  `+`/`-` markers, additions and deletions per file. Files that only changed
  permissions are counted in one line instead of producing empty diff cards.
- Binary files get a download page instead of a broken blob page.
- Clone command with a copy button, and a ZIP archive of the branch.
- SPDX-style licence detection from `LICENSE` / `LICENSE-CONTENT` (MIT,
  Apache-2.0, GPL, AGPL, MPL, BSD, CC BY-NC, Unlicense); dual licences are
  joined with `+`.
- Dark theme, one 640px column, embedded Inter and Lora, cross-document view
  transitions.

## Usage

```sh
go build -o stativ .
./stativ -out www -repos repos.tsv -site "Code" \
  -clone "https://example.com/git/{repo}.git"
```

`repos.tsv` is one repository per line: name, path and description separated by
tabs. Blank lines and lines starting with `#` are ignored. The branch is read
from `HEAD`.

```tsv
offline-kit	../offline-kit	A small, offline-first emergency kit for a USB card.
portfolio-nano	../portfolio-nano	This site: a small Astro portfolio served as static HTML by Caddy.
```

Flags:

| flag | default | meaning |
| --- | --- | --- |
| `-out` | `www` | output directory |
| `-repos` | `repos.tsv` | repository list |
| `-site` | `Code` | site title |
| `-clone` | `https://public.omerduran.dev/omer/{repo}.git` | clone URL template |
| `-base` | *(empty)* | URL prefix for every generated link, e.g. `/code` for a copy mounted under a prefix |

The clone URL must point at a dumb-HTTP bare repository. stativ does not publish
the `.git` directory itself.

## Output layout

```
<out>/index.html
<out>/assets/style.css, ui.js, fonts/, syntax-dark.css
<out>/<repo>/index.html
<out>/<repo>/tree/<branch>/<dir>/index.html
<out>/<repo>/blob/<branch>/<path>/index.html
<out>/<repo>/raw/<branch>/<path>
<out>/<repo>/log/index.html
<out>/<repo>/commit/<sha>/index.html
<out>/<repo>/archive/<repo>-<branch>.zip
```

Every page lives in a directory with an `index.html`, so no URL rewriting is
needed. Directory URLs must end in `/`.

## Status

Prototype, used for one site. It renders the tip of one branch per repository,
with no pagination, search or extra-branch browsing. The file table runs one
`git log -1` per path, which is fine for small repositories and slow for large
ones.

Unit tests cover URL building, hunk parsing, diff parsing and licence
detection; the HTML output has no snapshot tests yet.

## Design

The CSS is embedded in `assets.go` and follows one site's typography: Inter for
the interface, Lora for prose, a 640px column, hairline rules and a dark
palette. It is meant to be edited — the templates and the stylesheet are in the
same binary so that a fork is one file away.

## Requirements

Go 1.26 and `git` on `PATH`. The build is CGO-free; the binary is about 12 MB
and needs no runtime dependencies.

## Licence

MIT.
