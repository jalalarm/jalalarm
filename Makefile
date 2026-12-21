.PHONY: build install test e2e vet

build:
	go build -o jm ./cmd/jm

install:
	go install ./cmd/jm

vet:
	gofmt -l . | (! grep .) && go vet ./... && go vet -tags e2e ./e2e

# Unit and CLI tests: no Docker needed. A local git server stands in for GitHub.
test:
	go test ./...

# Whole chain against real Docker Sandboxes (needs `sbx login`).
e2e:
	go test -tags e2e -count=1 -v -timeout 20m ./e2e
