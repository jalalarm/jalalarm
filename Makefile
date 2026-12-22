.PHONY: build install install-global test e2e vet gui gui-dev gui-preview gui-test

# jm --version shows the commit it was built from (with -dirty for uncommitted changes).
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/jalalarm/jalalarm/pkg/jm.Version=$(VERSION)

# ./jm in the repo
build:
	go build -ldflags "$(LDFLAGS)" -o jm ./cmd/jm

# ~/go/bin/jm (put ~/go/bin on PATH)
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/jm

# For every user of this computer: jm in /usr/local/bin, and the desktop app.
# Only copies what is already built, so root never compiles:
#   make build gui && sudo make install-global
PREFIX ?= /usr/local
APPDIR ?= /Applications
install-global:
	@test -f jm || { echo "run 'make build gui' first (without sudo)"; exit 1; }
ifeq ($(shell uname -s),Darwin)
	@test -d cmd/jm-gui/build/bin/jm.app || { echo "run 'make build gui' first (without sudo)"; exit 1; }
	mkdir -p $(DESTDIR)$(PREFIX)/bin $(DESTDIR)$(APPDIR)
	install -m 755 jm $(DESTDIR)$(PREFIX)/bin/jm
	rm -rf $(DESTDIR)$(APPDIR)/jm.app
	cp -R cmd/jm-gui/build/bin/jm.app $(DESTDIR)$(APPDIR)/jm.app
	chmod -R a+rX $(DESTDIR)$(APPDIR)/jm.app
else
	@test -f cmd/jm-gui/build/bin/jm-gui || { echo "run 'make build gui' first (without sudo)"; exit 1; }
	mkdir -p $(DESTDIR)$(PREFIX)/bin
	install -m 755 jm cmd/jm-gui/build/bin/jm-gui $(DESTDIR)$(PREFIX)/bin/
endif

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
# wails build runs the app once to generate bindings, so it gets a home of its
# own: opening your real one could migrate it.
gui:
	mkdir -p cmd/jm-gui/build/home
	cd cmd/jm-gui && JALALARM_HOME="$(CURDIR)/cmd/jm-gui/build/home" wails build -clean $(GUI_TAGS) -ldflags "$(LDFLAGS)"

gui-dev:
	cd cmd/jm-gui && wails dev $(GUI_TAGS)

# The page in a browser with sample data, at http://127.0.0.1:5199
gui-preview:
	cd cmd/jm-gui/frontend && npm install --no-audit --no-fund && npm run preview:mock

gui-test:
	cd cmd/jm-gui && go vet . && go test ./...
	cd cmd/jm-gui/frontend && npm install --no-audit --no-fund && npx tsc && npm test
