#!/usr/bin/env bash
# Reproducible benchmarks for stativ. Requires Go, Git and GNU time.
# Usage: scripts/bench.sh [--quick]
#   --quick skips the 10,000-file and large-history fixtures.
# Environment:
#   BENCH_50K=1 adds the optional 50,000-commit workload where resources permit.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${STATIV_BIN:-$ROOT/stativ}"
WORK="${BENCH_DIR:-$ROOT/_build/bench}"
QUICK=0
[[ "${1:-}" == "--quick" ]] && QUICK=1

if [[ ! -x "$BIN" ]]; then
  (cd "$ROOT" && go build -trimpath -o "$BIN" .)
fi
mkdir -p "$WORK"
rm -rf "$WORK/fixtures" "$WORK/out" "$WORK/bin" "$WORK"/*.log "$WORK"/*.tsv "$WORK"/*.stdout
mkdir -p "$WORK/fixtures" "$WORK/out" "$WORK/bin"

TIME_BIN=""
for candidate in /usr/bin/time /run/current-system/sw/bin/time; do
  if [[ -x "$candidate" ]]; then TIME_BIN="$candidate"; break; fi
done
if [[ -z "$TIME_BIN" ]]; then
  echo "GNU time not found; peak RSS will be unavailable" >&2
fi

REAL_GIT="$(command -v git)"
cat > "$WORK/bin/git" <<EOF
#!/usr/bin/env bash
if [[ "\${STATIV_COUNT_GIT:-0}" == "1" ]]; then
  printf '%s\n' "\$*" >> "\${STATIV_GIT_LOG}"
fi
exec "$REAL_GIT" "\$@"
EOF
chmod +x "$WORK/bin/git"

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME="Bench Author" GIT_AUTHOR_EMAIL="bench@example.invalid"
export GIT_COMMITTER_NAME="Bench Author" GIT_COMMITTER_EMAIL="bench@example.invalid"
export GIT_AUTHOR_DATE="2024-01-02T03:04:05Z" GIT_COMMITTER_DATE="2024-01-02T03:04:05Z"
export SOURCE_DATE_EPOCH="1704164645"

gitc() { git -C "$1" -c commit.gpgsign=false -c tag.gpgsign=false "${@:2}"; }

init_and_commit() {
  local dir="$1" msg="$2"
  git -C "$dir" init -q -b main
  gitc "$dir" add -A
  gitc "$dir" commit -q -m "$msg"
}

fast_repo() {
  local dir="$1" files="$2" commits="$3" readme="$4"
  rm -rf "$dir"
  mkdir -p "$dir"
  git -C "$dir" init -q -b main
  local args=(-files "$files" -commits "$commits")
  [[ "$readme" == "1" ]] && args+=(-readme)
  go run "$ROOT/scripts/benchhist.go" "${args[@]}" | git -C "$dir" fast-import --quiet
}

tsv_single() { printf 'repo\t%s\tSynthetic benchmark\n' "$1" > "$WORK/one.tsv"; }

# Parse the incremental summary from stdout; 0 if not present.
parse_reused() {
  local stdout="$1"
  local n
  n=$(grep -o 'reused [0-9]* of [0-9]* output files' "$stdout" 2>/dev/null | awk '{print $2}' | head -1 || true)
  if [[ -z "$n" ]]; then n=0; fi
  echo "$n"
}

print_row() {
  local label="$1" ms="$2" gits="$3" pages="$4" reused="$5" regen="$6" bytes="$7" rss="$8"
  printf '%-34s %10s ms %8s git %10s pages %10s reused %10s regen %12s bytes %10s KB RSS\n' \
    "$label" "$ms" "$gits" "$pages" "$reused" "$regen" "$bytes" "${rss:-n/a}"
}

run_bench() {
  local label="$1" repo_dir="$2" extra="${3:-}"
  local out="$WORK/out/$label"
  rm -rf "$out" "$out.stativ-manifest.json"
  local log="$WORK/$label.git.log"
  : > "$log"
  local timefile="$WORK/$label.time"
  local stdout="$WORK/$label.stdout"
  tsv_single "$repo_dir"
  local start end bytes pages rss elapsed
  start=$(date +%s%N)
  PATH="$WORK/bin:$PATH" STATIV_COUNT_GIT=1 STATIV_GIT_LOG="$log" \
    ${TIME_BIN:+$TIME_BIN -v -o "$timefile"} \
    "$BIN" -out "$out" -repos "$WORK/one.tsv" $extra >"$stdout" 2>"$WORK/$label.stderr"
  end=$(date +%s%N)
  elapsed=$(( (end - start) / 1000000 ))
  bytes=$(du -sb "$out" | cut -f1)
  pages=$(find "$out" -type f | wc -l | tr -d ' ')
  local gits reused regen
  gits=$(wc -l < "$log" | tr -d ' ')
  reused=0
  regen=$pages
  if [[ "$extra" == *--incremental* ]]; then
    reused=$(parse_reused "$stdout")
    regen=$((pages - reused))
  fi
  rss="n/a"
  if [[ -n "$TIME_BIN" && -f "$timefile" ]]; then
    rss=$(awk -F': ' '/Maximum resident set size/ {print $2}' "$timefile" | tr -d ' ')
  fi
  print_row "$label" "$elapsed" "$gits" "$pages" "$reused" "$regen" "$bytes" "$rss"
}

# --- Standard clean-build fixtures -----------------------------------------
R100="$WORK/fixtures/r100"; rm -rf "$R100"; go run "$ROOT/scripts/benchgen.go" -dir "$R100" -files 100; init_and_commit "$R100" "initial"
R500="$WORK/fixtures/r500"; rm -rf "$R500"; go run "$ROOT/scripts/benchgen.go" -dir "$R500" -files 500 -readme=false; init_and_commit "$R500" "initial"
R500R="$WORK/fixtures/r500-readme"; rm -rf "$R500R"; go run "$ROOT/scripts/benchgen.go" -dir "$R500R" -files 500; init_and_commit "$R500R" "initial"
R1000="$WORK/fixtures/r1000"; rm -rf "$R1000"; go run "$ROOT/scripts/benchgen.go" -dir "$R1000" -files 1000; init_and_commit "$R1000" "initial"
H500_5K="$WORK/fixtures/hist500-5k"; fast_repo "$H500_5K" 500 5000 0
H500_5KR="$WORK/fixtures/hist500-5k-readme"; fast_repo "$H500_5KR" 500 5000 1
RDEEP="$WORK/fixtures/deep"; rm -rf "$RDEEP"; go run "$ROOT/scripts/benchgen.go" -dir "$RDEEP" -files 100 -depth 20; init_and_commit "$RDEEP" "initial"
RBIN="$WORK/fixtures/large-binary"; rm -rf "$RBIN"; go run "$ROOT/scripts/benchgen.go" -dir "$RBIN" -files 2 -binary-mb 5; init_and_commit "$RBIN" "initial"
RSRC="$WORK/fixtures/large-source"; rm -rf "$RSRC"; go run "$ROOT/scripts/benchgen.go" -dir "$RSRC" -files 2 -source-mb 2; init_and_commit "$RSRC" "initial"
RHIST="$WORK/fixtures/long-history-100"; fast_repo "$RHIST" 10 100 0

if [[ "$QUICK" == 0 ]]; then
  R10000="$WORK/fixtures/r10000"; rm -rf "$R10000"; go run "$ROOT/scripts/benchgen.go" -dir "$R10000" -files 10000; init_and_commit "$R10000" "initial"
  H1000_10K="$WORK/fixtures/hist1000-10k"; fast_repo "$H1000_10K" 1000 10000 0
fi
if [[ "${BENCH_50K:-0}" == "1" ]]; then
  H50K="$WORK/fixtures/hist100-50k"; fast_repo "$H50K" 100 50000 0
fi

# Mixed multi-repository fixture with different histories and README presence.
MULTI="$WORK/fixtures/multi"
rm -rf "$MULTI"; mkdir -p "$MULTI"
go run "$ROOT/scripts/benchgen.go" -dir "$MULTI/one" -files 100; init_and_commit "$MULTI/one" "initial"
fast_repo "$MULTI/two" 50 200 0
fast_repo "$MULTI/three" 200 1000 1
fast_repo "$MULTI/four" 10 50 0
{
  printf 'one\t%s\tMulti one\n' "$MULTI/one"
  printf 'two\t%s\tMulti two\n' "$MULTI/two"
  printf 'three\t%s\tMulti three\n' "$MULTI/three"
  printf 'four\t%s\tMulti four\n' "$MULTI/four"
} > "$WORK/multi.tsv"

run_bench "100-files-1-commit" "$R100"
run_bench "500-files-1-commit-no-readme" "$R500"
run_bench "500-files-1-commit-readme" "$R500R"
run_bench "1000-files-1-commit" "$R1000"
run_bench "deep-dirs" "$RDEEP"
run_bench "large-binary-5MiB" "$RBIN"
run_bench "large-source-2MiB" "$RSRC"
run_bench "long-history-100-commits" "$RHIST"
run_bench "500-files-5000-commits-noreadme" "$H500_5K"
run_bench "500-files-5000-commits-readme" "$H500_5KR"
if [[ "$QUICK" == 0 ]]; then
  run_bench "10000-files-1-commit" "$R10000"
  run_bench "1000-files-10000-commits" "$H1000_10K"
fi
if [[ "${BENCH_50K:-0}" == "1" ]]; then
  run_bench "100-files-50000-commits" "$H50K"
fi

# Multiple repositories with mixed histories: measure separately because TSV
# contains more than one repo.
out="$WORK/out/multi"; rm -rf "$out" "$out.stativ-manifest.json"; log="$WORK/multi.git.log"; : > "$log"
start=$(date +%s%N)
PATH="$WORK/bin:$PATH" STATIV_COUNT_GIT=1 STATIV_GIT_LOG="$log" \
  ${TIME_BIN:+$TIME_BIN -v -o "$WORK/multi.time"} \
  "$BIN" -out "$out" -repos "$WORK/multi.tsv" >"$WORK/multi.stdout" 2>"$WORK/multi.stderr"
end=$(date +%s%N); elapsed=$(( (end - start) / 1000000 ))
bytes=$(du -sb "$out" | cut -f1); pages=$(find "$out" -type f | wc -l | tr -d ' ')
gits=$(wc -l < "$log" | tr -d ' '); rss="n/a"
if [[ -n "$TIME_BIN" && -f "$WORK/multi.time" ]]; then rss=$(awk -F': ' '/Maximum resident set size/ {print $2}' "$WORK/multi.time" | tr -d ' '); fi
print_row "multi-mixed-histories" "$elapsed" "$gits" "$pages" 0 "$pages" "$bytes" "$rss"

# --- Incremental scenarios on the 500-file fixture -------------------------
prepare_incremental() {
  local name="$1" clone_url="${2:-}"
  local repo="$WORK/fixtures/inc-$name" out="$WORK/out/inc-$name"
  rm -rf "$repo" "$out" "$out.stativ-manifest.json"
  cp -a "$R500" "$repo"
  tsv_single "$repo"
  local args=()
  [[ -n "$clone_url" ]] && args+=(--clone "$clone_url")
  PATH="$WORK/bin:$PATH" "$BIN" -out "$out" -repos "$WORK/one.tsv" "${args[@]}" >/dev/null 2>"$WORK/inc-$name-base.stderr"
}

run_incremental() {
  local name="$1" extra="${2:-}"
  local out="$WORK/out/inc-$name" log="$WORK/inc-$name.git.log" stdout="$WORK/inc-$name.stdout" timefile="$WORK/inc-$name.time"
  : > "$log"
  local start end bytes pages gits reused regen rss elapsed
  start=$(date +%s%N)
  PATH="$WORK/bin:$PATH" STATIV_COUNT_GIT=1 STATIV_GIT_LOG="$log" \
    ${TIME_BIN:+$TIME_BIN -v -o "$timefile"} \
    "$BIN" -out "$out" -repos "$WORK/one.tsv" --incremental $extra >"$stdout" 2>"$WORK/inc-$name.stderr"
  end=$(date +%s%N); elapsed=$(( (end - start) / 1000000 ))
  bytes=$(du -sb "$out" | cut -f1); pages=$(find "$out" -type f | wc -l | tr -d ' ')
  gits=$(wc -l < "$log" | tr -d ' '); reused=$(parse_reused "$stdout"); regen=$((pages - reused))
  rss="n/a"
  if [[ -n "$TIME_BIN" && -f "$timefile" ]]; then rss=$(awk -F': ' '/Maximum resident set size/ {print $2}' "$timefile" | tr -d ' '); fi
  print_row "incremental-$name" "$elapsed" "$gits" "$pages" "$reused" "$regen" "$bytes" "$rss"
}

# Unchanged incremental
prepare_incremental "unchanged"
run_incremental "unchanged"

# Single-file update
prepare_incremental "file-change"
printf '// single-file incremental update\n' >> "$WORK/fixtures/inc-file-change/dir00/file00000.go"
gitc "$WORK/fixtures/inc-file-change" add -A
GIT_AUTHOR_DATE="2024-01-02T04:04:05Z" GIT_COMMITTER_DATE="2024-01-02T04:04:05Z" \
  gitc "$WORK/fixtures/inc-file-change" commit -q -m "single-file update"
run_incremental "file-change"

# Tag-only change
prepare_incremental "tag-only"
gitc "$WORK/fixtures/inc-tag-only" tag "bench-tag"
run_incremental "tag-only"

# Branch-only change
prepare_incremental "branch-only"
gitc "$WORK/fixtures/inc-branch-only" branch "bench-branch"
run_incremental "branch-only"

# Clone URL-only change
prepare_incremental "clone-url" "https://one.test/{repo}"
run_incremental "clone-url" "--clone https://two.test/{repo}"
