# rift build, test and release tasks. Run `make help` for the list.

BINARY  := rift
MODULE  := github.com/LoneWolf38/rift
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null)

GO      ?= go
BIN_DIR := bin
DIST    := dist
LDFLAGS := -s -w -X $(MODULE)/cmd.version=$(VERSION)
BUILD   := $(GO) build -trimpath -ldflags "$(LDFLAGS)"

# Platforms for `make release`, as GOOS/GOARCH.
PLATFORMS ?= darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

# Extra flags for `go test`, e.g. make test TESTFLAGS='-run TestMerge -v'.
TESTFLAGS ?=
COVERAGE  := coverage.out

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

## Build

.PHONY: build
build: ## Build bin/rift for this system
	$(BUILD) -o $(BIN_DIR)/$(BINARY)$(shell $(GO) env GOEXE) .

.PHONY: install
install: ## Install rift into Go's bin directory
	$(GO) install -trimpath -ldflags "$(LDFLAGS)" .

.PHONY: run
run: ## Run rift from source, e.g. make run ARGS='diff --cached'
	$(GO) run . $(ARGS)

## Checks

.PHONY: test
test: ## Run the unit tests
	$(GO) test -count=1 $(TESTFLAGS) ./...

.PHONY: test-race
test-race: ## Run the unit tests with the race detector
	$(GO) test -count=1 -race $(TESTFLAGS) ./...

.PHONY: cover
cover: ## Run the tests with coverage and print a summary
	$(GO) test -count=1 -coverprofile=$(COVERAGE) ./...
	$(GO) tool cover -func=$(COVERAGE) | tail -1

.PHONY: cover-html
cover-html: cover ## Open the coverage report in a browser
	$(GO) tool cover -html=$(COVERAGE)

.PHONY: fmt
fmt: ## Format the code
	$(GO) fmt ./...

.PHONY: fmt-check
fmt-check: ## Fail if any file needs formatting
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi

.PHONY: vet
vet: ## Run go vet
	$(GO) vet ./...

.PHONY: lint
lint: vet ## Run go vet, and staticcheck if it is installed
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; else echo "staticcheck not installed; skipped"; fi

.PHONY: tidy
tidy: ## Tidy go.mod and go.sum
	$(GO) mod tidy

.PHONY: check
check: fmt-check lint test ## Everything CI should run: format check, lint, tests

## Release

.PHONY: release
release: check dist ## Run the checks, then build archives and checksums into dist/

.PHONY: release-snapshot
release-snapshot: dist ## Build the release archives without running the checks

.PHONY: dist
dist: clean-dist
	@set -e; for platform in $(PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		name=$(BINARY)_$(VERSION)_$${os}_$${arch}; \
		ext=; [ "$$os" = windows ] && ext=.exe; \
		echo "building $$name"; \
		mkdir -p $(DIST)/$$name; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(BUILD) -o $(DIST)/$$name/$(BINARY)$$ext .; \
		cp README.md LICENSE $(DIST)/$$name/; \
		if [ "$$os" = windows ]; then \
			(cd $(DIST) && zip -qr $$name.zip $$name); \
		else \
			tar -C $(DIST) -czf $(DIST)/$$name.tar.gz $$name; \
		fi; \
		rm -rf $(DIST)/$$name; \
	done
	@cd $(DIST) && if command -v sha256sum >/dev/null 2>&1; then sha256sum *.tar.gz *.zip; else shasum -a 256 *.tar.gz *.zip; fi > checksums.txt
	@echo "release $(VERSION) ($(COMMIT)) is in $(DIST)/"

.PHONY: version
version: ## Print the version the build would embed
	@echo $(VERSION)

## Cleanup

.PHONY: clean
clean: clean-dist ## Remove build output and coverage files
	rm -rf $(BIN_DIR) $(COVERAGE)

.PHONY: clean-dist
clean-dist:
	rm -rf $(DIST)
