# Version metadata is injected at link time (the Go equivalent of the
# original's scripts/gen-version.ts). Local builds are "dev", so they never
# check for or install releases; the release workflow passes VERSION=<tag>.
VERSION ?= dev
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILT_AT := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG := github.com/fritogotlayed/steamy/internal/version
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).BuiltAt=$(BUILT_AT)

# CGO off gives fully static binaries that run on any Linux distro. (Only for
# builds: the race detector in `make test` needs cgo.)
GOBUILD := CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)'

.PHONY: help build build-all install test cover lint fmt qa clean

# A bare `make` lists the targets. Each target documents itself with a
# "## name: description" comment line above it, which help prints.
.DEFAULT_GOAL := help

## help: show this list of targets
help:
	@echo "Usage: make <target>"
	@echo
	@awk '/^## [a-z-]+: / { line = substr($$0, 4); i = index(line, ": "); \
		printf "  \033[36m%-10s\033[0m %s\n", substr(line, 1, i - 1), substr(line, i + 2) }' $(MAKEFILE_LIST)

## build: build bin/steamy for this machine
build:
	$(GOBUILD) -o bin/steamy ./cmd/steamy

# Release asset names match the Deno build's, which its self-updater downloads.
## build-all: cross-compile all release binaries and SHA256SUMS into bin/
build-all:
	GOOS=linux  GOARCH=amd64 $(GOBUILD) -o bin/steamy-linux-x86_64 ./cmd/steamy
	GOOS=linux  GOARCH=arm64 $(GOBUILD) -o bin/steamy-linux-arm64  ./cmd/steamy
	GOOS=darwin GOARCH=amd64 $(GOBUILD) -o bin/steamy-mac-x86_64   ./cmd/steamy
	GOOS=darwin GOARCH=arm64 $(GOBUILD) -o bin/steamy-mac-arm64    ./cmd/steamy
	GOOS=windows GOARCH=amd64 $(GOBUILD) -o bin/steamy-windows-x86_64.exe ./cmd/steamy
	cd bin && sha256sum steamy-* > SHA256SUMS

## install: build and install bin/steamy to BINDIR (default ~/.local/bin)
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
install: build
	install -D -m 755 bin/steamy $(BINDIR)/steamy
	@echo "Installed $$($(BINDIR)/steamy --version) to $(BINDIR)/steamy"

## test: run all tests with the race detector
test:
	go test -race ./...

## cover: show test coverage per function
cover:
	go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out

## lint: run golangci-lint (config in .golangci.yml)
lint:
	golangci-lint run ./...

## fmt: format all code
fmt:
	golangci-lint fmt ./...

## qa: everything CI checks (tests, lint, and the cross-compiled release build)
qa: test lint build-all

## clean: remove build output and coverage files
clean:
	rm -rf bin coverage.out
