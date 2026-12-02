.PHONY: check vet lint test terms build api docs image

VERSION ?= dev
OUT ?= fluyo
ARCH ?= $(shell go env GOARCH)

check: vet lint test terms

# The contract tag brings contract/ into vet and lint; its tests run only against an instance.
vet:
	go vet -tags contract ./...

lint:
	golangci-lint run --build-tags contract ./...

test:
	go test ./...

# Fluyo names its streams itself; the script holds the list of names it does not use.
terms:
	sh scripts/check-terms.sh

# Regenerates docs/api/openapi.json from the handlers; `make test` fails while it is stale.
api:
	go test ./internal/server -run TestOpenAPIUpToDate -update

# Regenerates every generated doc: the API spec, docs/mcp.md and docs/cli-reference.md. `make test`
# fails while one is stale.
docs: api
	go test ./internal/mcp -run TestDocUpToDate -update
	go test ./internal/cli -run TestCLIReferenceUpToDate -update

# The release build: static and stripped, with the version stamped in. GOOS and GOARCH pick the target.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/felixfaassen/fluyo/internal/cli.Version=$(VERSION)" -o $(OUT) ./cmd/fluyo

# The API image for this machine's architecture, tagged with VERSION; deploy/install.sh runs a dev
# image from the local image store (docs/deploy.md).
image:
	$(MAKE) build GOOS=linux GOARCH=$(ARCH) OUT=dist/fluyo-linux-$(ARCH)
	docker build --platform linux/$(ARCH) -t ghcr.io/felixfaassen/fluyo:$(VERSION) .
