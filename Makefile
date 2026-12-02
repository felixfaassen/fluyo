.PHONY: check vet lint test terms build api

VERSION ?= dev
OUT ?= fluyo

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

# The release build: static and stripped, with the version stamped in. GOOS and GOARCH pick the target.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/felixfaassen/fluyo/internal/cli.Version=$(VERSION)" -o $(OUT) ./cmd/fluyo
