.PHONY: build install test e2e vet gui gui-dev gui-test

# jm --version shows the commit it was built from (with -dirty for uncommitted changes).
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/jalalarm/jalalarm/pkg/jm.Version=$(VERSION)

# ./jm in the repo
build:
	go build -ldflags "$(LDFLAGS)" -o jm ./cmd/jm

# ~/go/bin/jm (put ~/go/bin on PATH)
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/jm

vet:
	gofmt -l pkg internal cmd e2e | (! grep .) && go vet ./... && go vet -tags e2e ./e2e

# Unit and CLI tests: no Docker needed. A local git server stands in for GitHub.
test:
	go test ./...

# Whole chain against real Docker Sandboxes (needs `sbx login`).
e2e:
	go test -tags e2e -count=1 -v -timeout 20m ./e2e

# Desktop app (needs the wails CLI, Node; on Linux libgtk-3-dev and libwebkit2gtk-4.1-dev).
GUI_TAGS := $(if $(filter Linux,$(shell uname -s)),-tags webkit2_41,)
gui:
	cd cmd/jm-gui && wails build -clean $(GUI_TAGS) -ldflags "$(LDFLAGS)"

gui-dev:
	cd cmd/jm-gui && wails dev $(GUI_TAGS)

gui-test:
	cd cmd/jm-gui && go vet . && go test ./...
	cd cmd/jm-gui/frontend && npm install --no-audit --no-fund && npx tsc && npm test
