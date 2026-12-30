# Performance

Performance is a core feature of stativ. The implementation avoids per-file Git
subprocesses and uses streaming/batched Git operations.

## How generation uses Git

For a typical single-branch repository, clean generation uses about **9 Git
subprocesses** total regardless of file count:

1. `rev-parse --git-dir` (repository validation)
2. `symbolic-ref --short HEAD`
3. `rev-parse --verify HEAD^{commit}`
4. recursive `ls-tree -r -t -l -z`
5. streaming `log --name-status -z` (metadata, last-commit map, optional file history)
6. one persistent `cat-file --batch` process (blobs, license, streaming raw files)
7. `for-each-ref` (branches and tags)
8. streaming `log -p --stdin` for only the commit pages that need rendering
9. `git archive` for the branch ZIP

Additional generated branches add tree/blob/archive work; `--tag-archives` adds
one archive process for tags not already covered by a generated branch archive.

## Reproducible benchmark procedure

```sh
make bench                    # full suite, including 10,000-file and 5k/10k-history fixtures
BENCH_50K=1 make bench        # adds the optional 50,000-commit workload
scripts/bench.sh --quick      # skips large fixtures
```

The script in `scripts/bench.sh` creates deterministic synthetic repositories
under `_build/bench` (ignored by Git and the Go tool), wraps `git` only to count
invocations, and measures wall time, Git subprocess count, generated page/file
count, output bytes and peak RSS using GNU `time` where available. Fixtures
include 100/500/1,000/10,000 files, deep directories (depth 20), a 5 MiB binary
file, a 2 MiB source file, 100-commit, 5,000-commit, 10,000-commit and optional
50,000-commit histories (with and without README), multiple repositories with
mixed histories, and unchanged, single-file, tag-only, branch-only and
clone-URL-only incremental runs on the 500-file fixture.

Measurements vary with CPU, filesystem cache, Git version and storage. The
numbers below are from a local run in this environment with Go 1.26.10, Git
2.56.1, Linux amd64 and a warm filesystem.

## Measured results (v0.1.0)

From `BENCH_50K=1 scripts/bench.sh`:

| Fixture | Wall time | Git calls | Files | Reused | Regenerated | Output bytes | Peak RSS |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 100 files, 1 commit | 94 ms | 9 | 240 | 0 | 240 | 955,360 | 21.4 MiB |
| 500 files, 1 commit, no README | 197 ms | 9 | 1,038 | 0 | 1,038 | 3,769,094 | 25.7 MiB |
| 500 files, 1 commit, README | 185 ms | 9 | 1,040 | 0 | 1,040 | 3,775,361 | 25.1 MiB |
| 1,000 files, 1 commit | 327 ms | 9 | 2,040 | 0 | 2,040 | 7,300,362 | 30.1 MiB |
| 10,000 files, 1 commit | 1,677 ms | 9 | 20,040 | 0 | 20,040 | 64,137,028 | 70.7 MiB |
| 500 files, 5,000 commits, no README | 862 ms | 9 | 6,136 | 0 | 6,136 | 28,083,276 | 34.4 MiB |
| 500 files, 5,000 commits, README | 891 ms | 9 | 6,138 | 0 | 6,138 | 28,089,570 | 36.9 MiB |
| 1,000 files, 10,000 commits | 1,689 ms | 9 | 12,236 | 0 | 12,236 | 55,939,693 | 48.5 MiB |
| 100 files, 50,000 commits | 7,115 ms | 9 | 51,236 | 0 | 51,236 | 247,046,495 | 204.6 MiB |
| Deep directories (depth 20) | 97 ms | 9 | 240 | 0 | 240 | 1,290,404 | 22.4 MiB |
| Large binary (5 MiB) | 70 ms | 9 | 28 | 0 | 28 | 5,480,615 | 17.5 MiB |
| Large source (2 MiB) | 71 ms | 9 | 28 | 0 | 28 | 2,310,353 | 24.2 MiB |
| Long history (100 commits) | 72 ms | 9 | 148 | 0 | 148 | 752,993 | 18.8 MiB |
| Multiple repositories, mixed histories | 320 ms | 36 (9/repo) | 2,105 | 0 | 2,105 | 9,030,268 | 30.0 MiB |
| Incremental unchanged (500) | 174 ms | 6 | 1,038 | 1,038 | 0 | 3,769,094 | 21.5 MiB |
| Incremental single-file update | 173 ms | 9 | 1,039 | 1,029 | 10 | 3,773,944 | 21.5 MiB |
| Incremental tag-only | 153 ms | 6 | 1,038 | 1,037 | 1 | 3,769,398 | 20.4 MiB |
| Incremental branch-only | 191 ms | 7 | 1,038 | 513 | 525 | 3,775,155 | 25.1 MiB |
| Incremental clone-URL-only | 149 ms | 6 | 1,038 | 1,037 | 1 | 3,769,354 | 21.1 MiB |

Output bytes are apparent file sizes, not allocated disk usage. The 10,000-file
fixture generates 20,040 output files in ~1.7 s with 9 Git subprocesses; output
volume and page rendering, not Git invocation, dominate at that scale. The
optional 50,000-commit fixture (100 files) completed in ~7.1 s with 51,236
output files, 247 MB apparent output and ~205 MiB peak RSS in this environment.
The branch-only incremental run regenerates pages whose branch navigation
changes; tag-only and clone-URL-only runs regenerate only the affected pages.

Incremental runs reuse unchanged pages via dependency-aware manifest keys,
verifying each old file's size and SHA-256 digest before copying it into
staging; unchanged blobs are not re-read or re-highlighted and existing commit
diffs are not regenerated. Unchanged incremental builds still resolve
repository metadata, verify cached file digests and copy staging files; this
dominates their small remaining runtime. SHA-256 verification and safe copying
instead of hardlinking keep staging writes from mutating the previous published
site.

## Remaining bottlenecks and trade-offs

- HTML pages are intentionally self-contained and line-addressable, so each
  source page carries per-line anchors and token markup; output volume is
  larger than raw source size. Compression by a static host mitigates transfer
  size.
- The incremental manifest tracks page-level keys; an unchanged build still
  reads repository metadata (tree, history metadata, references) to detect
  changes rather than trusting only a directory timestamp.
- Very large histories are still parsed in one streaming pass; use
  `--max-commits` and `--commit-page-size` to bound rendered history.
- Optional per-file history (`--file-history`) adds one page per touched current
  file; it is off by default. Tag archives similarly cost one archive process
  per tag when requested.
- Syntax highlighting and README Markdown rendering run inside bounded worker
  pools (`--jobs`); increasing concurrency can help large repositories but is
  intentionally capped by default.
