BUILD_TAGS := sqlite_fts5 sqlite_foreign_keys sqlite_json
CONTAINER_CLI ?= $(shell command -v podman || command -v docker)
VERSION ?= dev
IMAGE_TAG ?= armarito:latest
HA_IMAGE_TAG ?= armarito-ha:latest

.PHONY: all build test test-js bench vet audit image ha-image run-demo clean

all: build

build:
	CGO_ENABLED=1 go build -tags "$(BUILD_TAGS)" -ldflags="-s -w -X github.com/DamiaPoquet/armarito/internal/api.Version=$(VERSION)" -o bin/armarito ./cmd/armarito

test: test-js
	CGO_ENABLED=1 go test -race -tags "$(BUILD_TAGS)" -v ./...

test-js:
	node tests/barcode1d.test.mjs

bench:
	CGO_ENABLED=1 go test -tags "$(BUILD_TAGS)" -bench=. -benchmem ./internal/domain/... ./internal/api/...

vet:
	CGO_ENABLED=1 go vet -tags "$(BUILD_TAGS)" ./...

audit:
	@echo "=== Direct & Indirect Go Modules ==="
	@go list -m all

image:
	$(CONTAINER_CLI) build --format docker --build-arg BUILD_VERSION=$(VERSION) -t $(IMAGE_TAG) .

ha-image:
	$(CONTAINER_CLI) build --format docker --target ha-app --build-arg BUILD_VERSION=$(VERSION) -t $(HA_IMAGE_TAG) .

run-demo: build
	./bin/armarito serve --demo --addr 127.0.0.1:8080

clean:
	rm -rf bin/
