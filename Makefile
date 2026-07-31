SHELL := /usr/bin/env bash

GO ?= go
BUN ?= bun
CONFIG ?=
DIST_DIR ?= dist
VERSION := $(shell tr -d '[:space:]' < VERSION)
GO_LDFLAGS ?= -s -w -buildid=

.PHONY: dev web-install version-check version-bump format lint test check build e2e package container-build container-smoke

dev:
	CONFIG="$(CONFIG)" GO="$(GO)" BUN="$(BUN)" ./scripts/dev.sh

web-install:
	cd web && $(BUN) install --frozen-lockfile

version-check:
	./scripts/check-version.sh

version-bump:
	./scripts/bump-version.sh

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

build: version-check
	cd web && $(BUN) run build
	mkdir -p $(DIST_DIR)
	$(GO) build -trimpath -buildvcs=false \
		-ldflags "$(GO_LDFLAGS) -X main.version=$(VERSION)" \
		-o $(DIST_DIR)/gitviewer ./cmd/gitviewer

e2e: build
	cd web && $(BUN) run test:e2e

package: build
	./scripts/package-release.sh $(DIST_DIR)/gitviewer $(DIST_DIR)

container-build:
	docker build --build-arg VERSION=$(VERSION) -t gitviewer:dev .

container-smoke: container-build
	bash scripts/smoke-container.sh gitviewer:dev $(VERSION)
