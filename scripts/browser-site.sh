#!/usr/bin/env bash
# Build the demo site and a base-prefixed copy for development-only browser tests.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${STATIV_BIN:-$ROOT/stativ}"
if [[ ! -x "$BIN" ]]; then
  (cd "$ROOT" && go build -trimpath -o "$BIN" .)
fi
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-1738411200}"
"$ROOT/scripts/demo.sh" >/dev/null
BASE_OUT="$ROOT/_build/browser/site-base"
rm -rf "$BASE_OUT" "$BASE_OUT.stativ-manifest.json"
mkdir -p "$ROOT/_build/browser"
"$BIN" -repos "$ROOT/_build/demo/repos.tsv" -out "$BASE_OUT" \
  -site "Stativ Demo" -owner "Demo" \
  -clone "https://example.com/git/{repo}.git" \
  -star --tag-archives --file-history \
  --commit-page-size 2 \
  --base /code --site-url "https://example.com/code" \
  --description "A reproducible demo of stativ's static output." >/dev/null
printf 'browser sites ready: %s and %s\n' "$ROOT/_build/demo/site" "$BASE_OUT"
