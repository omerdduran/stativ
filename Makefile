GO ?= go
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS ?= -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
GO_FILES := $(shell find . -path ./.git -prune -o -path './_build' -prune -o -path './tests/browser/node_modules' -prune -o -name '*.go' -print)

.PHONY: build test race vet fmt fmt-check check bench coverage demo browser-site browser-test screenshots clean release-snapshot

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o stativ .

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w $(GO_FILES)

fmt-check:
	@test -z "$$(gofmt -l $(GO_FILES))" || (gofmt -l $(GO_FILES); echo 'gofmt needed' >&2; exit 1)

check: fmt-check vet test build

bench: build
	./scripts/bench.sh $(BENCH_ARGS)

coverage:
	$(GO) test -coverpkg=./... -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

demo: build
	./scripts/demo.sh

browser-site: build
	./scripts/browser-site.sh

browser-test: browser-site
	cd tests/browser && { [ -x node_modules/.bin/playwright ] || npm ci --no-audit --no-fund; }
	cd tests/browser && if [ -z "$$CHROMIUM_PATH" ]; then npx playwright install chromium; fi
	cd tests/browser && STATIV_ROOT=$(CURDIR) npm test

screenshots: browser-site
	cd tests/browser && { [ -x node_modules/.bin/playwright ] || npm ci --no-audit --no-fund; }
	cd tests/browser && if [ -z "$$CHROMIUM_PATH" ]; then npx playwright install chromium; fi
	cd tests/browser && STATIV_ROOT=$(CURDIR) npm run screenshots

clean:
	rm -f stativ coverage.out
	rm -rf _build dist
	rm -f www.stativ-manifest.json

release-snapshot:
	@command -v goreleaser >/dev/null 2>&1 || { echo 'goreleaser is not installed; see docs/development.md' >&2; exit 1; }
	goreleaser release --snapshot --clean
