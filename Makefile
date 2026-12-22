.PHONY: check vet lint test terms web web-check web-browser web-e2e build binary-budget mount-test api docs image seed

VERSION ?= dev
OUT ?= fluyo
ARCH ?= $(shell go env GOARCH)

# The web app is built first: the Go packages embed web/dist. Every check CI runs is in here.
check: web vet lint test terms web-check web-e2e binary-budget mount-test

# The contract tag brings contract/ into vet and lint; its tests run only against an instance.
vet:
	go vet -tags contract ./...

lint:
	golangci-lint run --build-tags contract ./...

# The race detector needs cgo; only the test run uses it, the release build stays CGO_ENABLED=0.
test:
	@command -v "$$(go env CC)" >/dev/null || { echo "make test runs go test -race, which needs cgo and a C compiler (gcc or clang)"; exit 1; }
	CGO_ENABLED=1 go test -race ./...

# Fluyo names its streams itself; the script holds the list of names it does not use.
terms:
	sh scripts/check-terms.sh

# The web app (web/): dependencies from the lockfile, then the static build in web/dist that the
# binary embeds. Node's version is in web/.nvmrc. --include=dev overrides an npm config with
# omit=dev (or NODE_ENV=production): the build and the checks need the dev dependencies.
web/node_modules/.package-lock.json: web/package-lock.json
	npm --prefix web ci --include=dev

web: web/node_modules/.package-lock.json
	npm --prefix web run build

# Lint, type check, unit tests, the token check (no design value outside tokens.json) and the
# page-load budget of the built app (the Inbox load, gzipped).
web-check: web
	npm --prefix web run check
	npm --prefix web run budget

# Chromium for the browser test, in Playwright's cache; a no-op once it is there. CI installs it
# with --with-deps (the system libraries, as root) before make check.
web-browser: web/node_modules/.package-lock.json
	npx --prefix web playwright install chromium

# The browser test (Playwright, Chromium) against the built app with the API stubbed. The preview
# server takes a free port (or E2E_PORT when set), so gates in several worktrees run side by side.
FREE_PORT = node -e "const s = require('net').createServer().listen(0, '127.0.0.1', () => { console.log(s.address().port); s.close(); })"
web-e2e: web web-browser
	E2E_PORT=$${E2E_PORT:-$$($(FREE_PORT))} npm --prefix web run e2e

# Regenerates docs/api/openapi.json from the handlers; `make test` fails while it is stale.
api:
	go test ./internal/server -run TestOpenAPIUpToDate -update

# Regenerates every generated doc: the API spec, docs/mcp.md and docs/cli-reference.md. `make test`
# fails while one is stale.
docs: api
	go test ./internal/mcp -run TestDocUpToDate -update
	go test ./internal/cli -run TestCLIReferenceUpToDate -update

# Recreates account demo on the local instance and fills every stream with mail from testdata/seed
# (docs/deploy.md). It refuses a context that is not a local one unless FLUYO_SEED_FORCE=1.
SEED_CONTEXT ?= rancher-desktop
seed:
	FLUYO_SEED=1 FLUYO_CONTEXT=$(SEED_CONTEXT) go test -tags contract ./contract -run '^TestSeed$$' -count=1 -v -timeout 15m

# The release build: static and stripped, with the version stamped in. GOOS and GOARCH pick the target.
# The tag cmount builds rclone's WinFsp mount into the Windows binary (cgofuse needs no cgo there);
# on Linux and macOS it changes nothing, as their mounts are FUSE and NFS.
GO_BUILD = CGO_ENABLED=0 go build -tags cmount -trimpath -ldflags "-s -w -X github.com/felixfaassen/fluyo/internal/cli.Version=$(VERSION)"
build: web
	$(GO_BUILD) -o $(OUT) ./cmd/fluyo

# The binary budget: the release binary of each operating system is at most BINARY_BUDGET_BYTES
# (40 MB). It carries the drive mount (rclone, about 12 MB), so fluyo drive mount needs no second
# build (docs/prd.md, P16).
BINARY_BUDGET_BYTES ?= 40000000
BUDGET_TARGETS = linux/amd64 darwin/arm64 windows/amd64
binary-budget: web
	@for target in $(BUDGET_TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; out=dist/budget/fluyo-$$os-$$arch; \
		GOOS=$$os GOARCH=$$arch $(GO_BUILD) -o $$out ./cmd/fluyo || exit 1; \
		size=$$(wc -c < $$out | tr -d ' '); \
		echo "fluyo $$target: $$size bytes (budget BINARY_BUDGET_BYTES=$(BINARY_BUDGET_BYTES))"; \
		if [ "$$size" -gt "$(BINARY_BUDGET_BYTES)" ]; then \
			echo "$${GITHUB_ACTIONS:+::error::}budget BINARY_BUDGET_BYTES exceeded: fluyo $$target is $$size bytes, budget $(BINARY_BUDGET_BYTES) bytes"; \
			exit 1; \
		fi; \
	done

# The drive mount through FUSE on Linux (internal/drive, TestMountLinux): it needs /dev/fuse and
# fusermount3 (package fuse3). Elsewhere the test does not exist and this passes.
mount-test:
	FLUYO_MOUNT_TEST=1 go test ./internal/drive -run '^TestMountLinux$$' -count=1 -v

# The API image for this machine's architecture, tagged with VERSION; deploy/install.sh runs a dev
# image from the local image store (docs/deploy.md).
image:
	$(MAKE) build GOOS=linux GOARCH=$(ARCH) OUT=dist/fluyo-linux-$(ARCH)
	docker build --platform linux/$(ARCH) -t ghcr.io/felixfaassen/fluyo:$(VERSION) .
