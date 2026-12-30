# Development

## Requirements

- Go 1.26+
- Git 2.31+
- GNU make (optional convenience)
- GNU time (optional, for peak RSS in benchmarks)

CGO is not required. Run tests with an isolated Git configuration if your
personal Git configuration enforces signing or hooks:

```sh
export GIT_CONFIG_GLOBAL=/dev/null
export GIT_CONFIG_NOSYSTEM=1
export CGO_ENABLED=0
```

The test suite itself sets isolated Git environment variables and creates
temporary repositories with deterministic identities and timestamps. It never
modifies real user repositories.

## Project layout

```text
main.go                     thin CLI entry, build-time version variables
internal/cli/               flag parsing, CLI behavior, exit codes
internal/config/            TSV/scan loading, validation, path safety
internal/git/               centralized Git execution, batch/snapshot/log/diff/archive
internal/output/            safe writer, transactional publishing, incremental manifest/sink
internal/render/            HTML templates, CSS/JS/fonts, Markdown/highlighting, pages
docs/                       user, deployment, security and performance documentation
scripts/                    demo generator, reproducible benchmarks and browser fixture builder
```

There is no frontend build pipeline and no Node.js runtime requirement. Assets
are embedded from `internal/render/assets/` and `internal/render/templates/`
with `go:embed`.

## Common commands

```sh
gofmt -l .                  # should print nothing
go build ./...
go vet ./...
go test ./...
go test -race ./...         # requires a C compiler for the race runtime
go test -cover ./...
go test -coverpkg=./... -coverprofile=coverage.out ./...
go mod verify
```

Use `make check` to run formatting, vet, tests and build together. Optional
static analysis tools (`staticcheck`, `govulncheck`) are not required for normal
development:

```sh
go install honnef.co/go/tools/cmd/staticcheck@latest
go install golang.org/x/vuln/cmd/govulncheck@latest
staticcheck ./...
govulncheck ./...
```

## Demo and screenshots

```sh
make demo
```

This creates synthetic repositories under `_build/demo/repos` (never scanning
your home or project directories) and writes `_build/demo/site`. The directory
starts with `_` so the Go tool ignores generated source files inside it.

## Browser tests and screenshots

Playwright is a development-only dependency under `tests/browser/`; it is not
required to build or run stativ. The tests use an actual generated demo site
and a subdirectory-prefixed copy of that site.

```sh
make browser-site           # build stativ, demo site and base-prefixed copy
cd tests/browser
npm ci
# On a normal desktop/CI environment install Playwright's Chromium:
npx playwright install chromium
cd ../..
make browser-test           # runs Playwright interaction/accessibility tests
make screenshots            # regenerates docs/screenshots with Playwright
```

If a system/Nix Chromium is available instead, set `CHROMIUM_PATH` to its
executable and skip `npx playwright install`. `tests/browser` tests include
repository filtering, real file finder with `files.json`, line selection and
ranges, clipboard success/failure, themes, Markdown navigation, pagination,
branches/tags/archives, base-prefixed deployment, JavaScript-disabled
navigation, network/console monitoring, responsive overflow checks, broken
image detection and axe accessibility scans in light and dark themes.

## Benchmarks

```sh
make bench
scripts/bench.sh --quick
```

Benchmarks write under `_build/bench`. Results and methodology are documented
in [performance.md](performance.md).

## Release snapshots

GoReleaser is optional for local development. When installed:

```sh
goreleaser release --snapshot --clean
```

The configuration builds Linux/macOS/Windows binaries with `CGO_ENABLED=0`,
packages ZIP/tar.gz archives, includes LICENSE/README/third-party notices/example
config and produces checksums. A snapshot does not publish anything.

## Nix

```sh
nix build
nix develop
nix run . -- --help
```

If Nix cannot be used in an environment, use the Go commands above; the flake
mirrors the same `go build` inputs.
