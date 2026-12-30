#!/usr/bin/env bash
# Build a deterministic demo website from synthetic repositories.
# No user repositories or home directories are scanned.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${STATIV_BIN:-$ROOT/stativ}"
WORK="$ROOT/_build/demo"
REPOS="$WORK/repos"
SITE="$WORK/site"

if [[ ! -x "$BIN" ]]; then
  (cd "$ROOT" && go build -trimpath -o "$BIN" .)
fi

rm -rf "$REPOS" "$SITE" "$SITE.stativ-manifest.json"
mkdir -p "$REPOS"

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME="Demo Author" GIT_AUTHOR_EMAIL="demo@example.invalid"
export GIT_COMMITTER_NAME="Demo Author" GIT_COMMITTER_EMAIL="demo@example.invalid"
export GIT_AUTHOR_DATE="2025-01-10T10:00:00Z" GIT_COMMITTER_DATE="2025-01-10T10:00:00Z"
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-1738411200}"

g() { git -C "$1" -c commit.gpgsign=false -c tag.gpgsign=false "${@:2}"; }
init_repo() { mkdir -p "$1"; git -C "$1" init -q -b main; }
write_file() { mkdir -p "$(dirname "$1")"; printf '%s' "$2" > "$1"; }

# --- atlas: Go + Rust project with docs, image, tags and a branch ---------
ATLAS="$REPOS/atlas"
init_repo "$ATLAS"
write_file "$ATLAS/README.md" '# Atlas

**Atlas** is a small synthetic project used to demonstrate stativ'\''s static
repository pages.

![Atlas mark](assets/mark.png)

See the [guide](docs/guide.md#getting-started) and the [API notes](docs/api.md)
or browse the [source](src/main.go).

| Component | Language | Status |
| --- | --- | --- |
| Engine | Go | Stable |
| Parser | Rust | Preview |

- [x] Static pages
- [x] Commit diffs
- [ ] World domination

```go
package main

func main() {
    println("hello from atlas")
}
```

> Built for people who like plain HTML.
'
write_file "$ATLAS/docs/guide.md" '# Guide

## Getting Started

Create an engine and inspect its output.

```sh
go run ./src
```

## Links

Return to the [Atlas README](../README.md).
'
write_file "$ATLAS/docs/api.md" '# API

The public API is intentionally tiny.

1. `New()` creates an engine.
2. `Run()` does the work.

See [Getting Started](guide.md#getting-started).
'
write_file "$ATLAS/docs/README.md" '# Documentation

This directory contains the guide and API notes.
'
write_file "$ATLAS/docs/a-very-long-documentation-file-name-that-tests-responsive-wrapping-and-elision-in-tables-and-breadcrumbs.md" '# Long Filename

This file tests long filename display in tables, breadcrumbs and titles.
'
write_file "$ATLAS/docs/überblick-日本語.md" '# Überblick

Unicode filename content.
'
write_file "$ATLAS/src/main.go" 'package main

import "fmt"

func main() {
	fmt.Println("atlas ready")
}
'
write_file "$ATLAS/internal/engine/engine.go" 'package engine

// Version is the synthetic engine version.
const Version = "0.2.0"

func Run() string { return "running " + Version }
'
write_file "$ATLAS/rust/parser.rs" 'pub fn parse(input: &str) -> Vec<&str> {
    input.split_whitespace().collect()
}
'
write_file "$ATLAS/assets/mark.png" ''
B64='iVBORw0KGgoAAAANSUhEUgAAAKAAAABQCAIAAAARP+ljAAAB0ElEQVR4nOzbQW7qQBAA0f8jDkA2Fvc/HfIpsrBkIRgNJrE93dVVyyyi0bx0mxBy+b5e/xm3r9EHsGMTGJ7A8ASGJzA8geEJDE9geALDExiewPAEhlcLeJ7v83wffYpTqwVcMIHhFQJel3OpLV0IuGZVgJ+mts4QVwEum8DwSgA3F3KRLV0CuHICw+MDd1ZxhS3NBy4eHPjtjOKHGA5sAsMjA29cv+wt/R/234V/15qm205nCVEC4MgTFv+nIcGKDnuJYQ/2WALgmFcZ8EjNcgBHu9BQh+mXBjjOtQY5xsYSvMh6bdTLrly0S5kmeG3IRWfUzQp8/nUn1U0MfOal59XN+gx+6rhHcmrapcQTvHYQA0AXAnwEBkOXA7wvCUYXBWzNBIYnMDyB4XGAd/xtOPJHDD6NA2zNBIYnMDwI8Man5jTdNr6JgXkMQ4C3tNKS3qh622X0Ac7oVXT5CmZMOxEmuO/Umdf+KDP4yRO8ZRXjR5kwwc0+etCCn8rACf6dFnWU039k55Fkr0E84nuOirOi/YN/M8KKPsIDs7HTr2jrx1nR1kxgeALDExiewPAEhicwPIHhCQxPYHgCwxMYnsDwBIYnMDyB4QkM7ycAAP//5khftMzbezoAAAAASUVORK5CYII='
printf '%s' "$B64" | base64 -d > "$ATLAS/assets/mark.png"
write_file "$ATLAS/scratch.txt" 'temporary file that will be removed
'
write_file "$ATLAS/old-name.txt" 'this file will be renamed
'
g "$ATLAS" add -A
g "$ATLAS" commit -q -m "Initial atlas commit"

g "$ATLAS" mv old-name.txt new-name.txt
rm "$ATLAS/scratch.txt"
write_file "$ATLAS/new-name.txt" 'this file was renamed and edited
'
g "$ATLAS" add -A
g "$ATLAS" commit -q -m "Rename a file and remove scratch" -m "The old path is kept in history."

g "$ATLAS" tag -a v0.1.0 -m "First atlas release"
write_file "$ATLAS/CHANGELOG.md" '# Changelog

## v0.2.0

- Added a Rust parser sketch
- Added documentation guide
'
write_file "$ATLAS/rust/lib.rs" 'mod parser;

pub fn tokenize(input: &str) -> usize {
    parser::parse(input).len()
}
'
g "$ATLAS" add -A
g "$ATLAS" commit -q -m "Add Rust parser and changelog"
g "$ATLAS" tag v0.2.0

g "$ATLAS" checkout -q -b feature/search
write_file "$ATLAS/internal/engine/search.go" 'package engine

func Search(query string) string { return "search:" + query }
'
g "$ATLAS" add -A
g "$ATLAS" commit -q -m "Add a search helper on a feature branch"
g "$ATLAS" checkout -q main
write_file "$ATLAS/README.md" "$(cat "$ATLAS/README.md")

## Status

The demo is up to date.
"
g "$ATLAS" add -A
g "$ATLAS" commit -q -m "Update README on main"
GIT_AUTHOR_DATE="2025-02-01T12:00:00Z" GIT_COMMITTER_DATE="2025-02-01T12:00:00Z" \
  g "$ATLAS" merge -q --no-ff feature/search -m "Merge feature/search"

# --- notes: Markdown-first repository -------------------------------------
NOTES="$REPOS/notes"
init_repo "$NOTES"
write_file "$NOTES/README.md" '# Notes

Small notes rendered as static pages.

- [Week one](notes/week-one.md)
- [Week two](notes/week-two.md)
'
write_file "$NOTES/notes/week-one.md" '# Week One

## Monday

Started the synthetic notebook.

## Friday

Added links to [week two](week-two.md#week-two).
'
write_file "$NOTES/notes/week-two.md" '# Week Two

## Week Two

Collected a few thoughts on static publishing.

```txt
no server, no database, just files
```
'
write_file "$NOTES/notes/README.md" '# Notebook

Nested directory README example.
'
g "$NOTES" add -A
g "$NOTES" commit -q -m "Add initial notes"
write_file "$NOTES/notes/week-three.md" '# Week Three

## Week Three

Wrapped up the demo notes.
'
write_file "$NOTES/README.md" '# Notes

Small notes rendered as static pages.

- [Week one](notes/week-one.md)
- [Week two](notes/week-two.md)
- [Week three](notes/week-three.md)
'
g "$NOTES" add -A
g "$NOTES" commit -q -m "Add week three"
g "$NOTES" tag notes-v1

printf 'atlas\t%s\tA small Go and Rust project with docs, tags and a branch.\t\tfeature/search\nnotes\t%s\tMarkdown-first notes with nested README files.\n' \
  "$ATLAS" "$NOTES" > "$WORK/repos.tsv"

"$BIN" -repos "$WORK/repos.tsv" -out "$SITE" \
  -site "Stativ Demo" -owner "Demo" \
  -clone "https://example.com/git/{repo}.git" \
  -star --tag-archives --file-history \
  --commit-page-size 2 \
  --site-url "https://example.com" \
  --description "A reproducible demo of stativ's static output."

printf '\nDemo generated at %s\n' "$SITE"
printf 'Preview with: python3 -m http.server 8000 -d %q\n' "$SITE"
