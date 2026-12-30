# Installation

## Requirements

- **Git 2.31 or newer** on `PATH` to generate a website. stativ uses modern
  options such as `rev-parse --end-of-options`, `for-each-ref --format` field
  formatting and `log --diff-merges=first-parent`. Older Git versions are not
  tested.
- **Go 1.26 or newer** only when installing with `go install` or building from
  source (`go.mod` declares Go 1.26). CGO is not required; release artifacts
  are built with `CGO_ENABLED=0`.
- No Node.js, Python, browser or frontend toolchain is required to build or
  run stativ. Serving the generated website requires only a static file server.

The generated website is plain HTML, CSS, JavaScript, fonts and downloadable
files. Visitors do not need Git or any application runtime.

## GitHub release downloads

Prebuilt archives are published on the
[latest release page](https://github.com/omerdduran/stativ/releases/latest).
Archives are named:

- Linux: `stativ_0.1.0_linux_amd64.tar.gz`,
  `stativ_0.1.0_linux_arm64.tar.gz`
- macOS: `stativ_0.1.0_darwin_amd64.tar.gz`,
  `stativ_0.1.0_darwin_arm64.tar.gz`
- Windows: `stativ_0.1.0_windows_amd64.zip`

Release archives contain the executable (`stativ`, or `stativ.exe` on
Windows), `LICENSE`, `README.md`, `THIRD_PARTY_NOTICES.md` and
`repos.example.tsv`. Download `checksums.txt` from the same release and verify
the archive before extracting it:

```sh
# Linux example
sha256sum -c checksums.txt --ignore-missing
tar -xzf stativ_0.1.0_linux_amd64.tar.gz
./stativ --version
```

```sh
# macOS example
shasum -a 256 -c checksums.txt
tar -xzf stativ_0.1.0_darwin_arm64.tar.gz
./stativ --version
```

On Windows, extract `stativ_0.1.0_windows_amd64.zip` and run `stativ.exe` from
PowerShell or `cmd.exe`; verify checksums with `Get-FileHash` or `certutil`.
Place the executable in a directory on your `PATH` (for example
`~/.local/bin` on Unix-like systems) to invoke `stativ` directly. Git 2.31+
must be available on `PATH` when generating a site. The default output
directory is `www/`.

## Install with Go

Install the latest tagged release:

```sh
go install github.com/omerdduran/stativ@latest
```

Install a specific version:

```sh
go install github.com/omerdduran/stativ@v0.1.0
```

Ensure `$(go env GOBIN)` or `$(go env GOPATH)/bin` is on your `PATH`.

## Build from source

```sh
git clone https://github.com/omerdduran/stativ.git
cd stativ
go build -trimpath -o stativ .
./stativ --version
```

Or install into `GOBIN` from a source checkout:

```sh
go install .
```

From a checkout you can also preview the generated demo site:

```sh
make demo
```

`stativ --version` reports the binary version, commit and compilation date;
site generation timestamps are separate and can be fixed with
`SOURCE_DATE_EPOCH` (see [configuration.md](configuration.md)).

## Nix

A flake is provided for reproducible builds and a development shell:

```sh
nix build
nix run . -- --help
nix develop
```

The public repository can be used directly:

```sh
nix run github:omerdduran/stativ -- --version
nix build github:omerdduran/stativ
```

The flake package uses the repository's Go module dependencies and metadata.
If Nix is unavailable in your environment, build with the standard Go commands
above.
