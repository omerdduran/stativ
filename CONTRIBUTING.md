# Contributing

Thanks for considering a contribution to stativ. Keep changes small, focused
and idiomatic Go.

1. Open an issue or short discussion first for larger behavioral changes.
2. Keep stativ a single static-binary static-site tool: no application server,
   database, authentication, frontend build pipeline or mandatory runtime
   dependency.
3. Use the Go standard library where practical. Justify any new dependency.
4. Preserve existing CLI flags and generated URL behavior unless a change is
   necessary and documented.
5. Add or update tests for behavior changes and run:

```sh
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
go build ./...
```

`make check` runs formatting, vet, tests and build together. Browser tests are
development-only under `tests/browser/` and can be run with `make browser-test`
after installing the Node dependencies documented in
[docs/development.md](docs/development.md).

The test suite requires Git and Go 1.26+ and uses temporary synthetic
repositories only. Do not modify real user repositories or global Git
configuration in tests.

For security issues, do not open a public issue; follow
[SECURITY.md](SECURITY.md).
