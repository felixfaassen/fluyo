.PHONY: check vet lint test api

check: vet lint test

# Regenerates docs/api/openapi.json from the handlers; `make test` fails while it is stale.
api:
	go test ./internal/server -run TestOpenAPIUpToDate -update

vet:
	go vet ./...

lint:
	golangci-lint run ./...

test:
	go test ./...
