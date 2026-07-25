SHELL := /usr/bin/env bash

GO ?= go
BUN ?= bun
CONFIG ?=
DIST_DIR ?= dist

.PHONY: dev web-install format lint test check build e2e package

dev:
	CONFIG="$(CONFIG)" GO="$(GO)" BUN="$(BUN)" ./scripts/dev.sh

web-install:
	cd web && $(BUN) install --frozen-lockfile

format:
	$(GO) fmt ./...
	cd web && $(BUN) run format

lint:
	$(GO) vet ./...
	cd web && $(BUN) run format:check && $(BUN) run lint && $(BUN) run typecheck

test:
	$(GO) test ./...
	cd web && $(BUN) run test

check: lint test build

build:
	cd web && $(BUN) run build
	mkdir -p $(DIST_DIR)
	$(GO) build -trimpath -ldflags "-s -w" -o $(DIST_DIR)/gitviewer ./cmd/gitviewer

e2e: build
	cd web && $(BUN) run test:e2e

package: build
	./scripts/package-release.sh $(DIST_DIR)/gitviewer $(DIST_DIR)
