# VibeValley (MyGo + macOS Island) task runner.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := help

export CGO_ENABLED := 0

TOOLS_DIR := build/tools
MYGO_VER := $(shell awk '/^\tgithub\.com\/egoist\/mygo /{print $$2; exit}' go.mod)
MYGO_BIN := $(TOOLS_DIR)/mygo-$(MYGO_VER)
WARD_BIN := $(TOOLS_DIR)/ward
WARD_SRCS := $(wildcard cmd/ward/*.go)

DEVICE ?= iPhone Duo
CHANNEL ?= release
VERSION ?=
UPDATE_FEED ?=
ARGS ?=

.PHONY: help lint check setup doctor i18n-gen i18n-check mygo-vet lint-ui \
        test race race-changed race-all smoke-alpha ward sqlc fmt fmt-check clean-tools \
        build dev dev-story dev-server \
        mobile-build-sim mobile-dev \
        island-build island-test \
        package-mac install-mac alpha

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*##"} \
		/^##@/ {printf "\n\033[1m%s\033[0m\n", substr($$0, 5)} \
		/^[a-zA-Z0-9_-]+:.*##/ {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

$(MYGO_BIN):
	@mkdir -p $(TOOLS_DIR)
	@tmp="$$(mktemp -d)"; \
		trap 'rm -rf "$$tmp"' EXIT; \
		GOBIN="$$tmp" go install "github.com/egoist/mygo/cmd/mygo@$(MYGO_VER)"; \
		mv "$$tmp/mygo" "$@"

$(WARD_BIN): $(WARD_SRCS) go.mod
	@mkdir -p $(TOOLS_DIR)
	go build -o "$@" ./cmd/ward

##@ Check / Lint / Test

lint: $(MYGO_BIN) $(WARD_BIN) ## Run all static checks (go vet + mygo i18n/vet + ward all --strict)
	go vet ./...
	$(MYGO_BIN) i18n check -generated .
	$(MYGO_BIN) vet .
	$(MYGO_BIN) vet cmd/vibevalley-mobile
	$(WARD_BIN) all --strict

check: lint ## Full local gate (lint + go test)
	go test -vet=off ./...

setup: ## Download Go modules and verify local toolchain
	go mod download
	go version
	@command -v swift >/dev/null && swift --version | head -n 1 || echo "swift: not installed (macOS island skipped)"

doctor: $(WARD_BIN) ## Run ward doctor hotspot report (pass ARGS=...)
	$(WARD_BIN) doctor $(ARGS)

i18n-gen: $(MYGO_BIN) ## Regenerate locales/catalog_gen.go from locales/*.json
	$(MYGO_BIN) generate .

i18n-check: $(MYGO_BIN) ## Verify generated i18n catalog matches locales/*.json
	$(MYGO_BIN) i18n check -generated .

mygo-vet: $(MYGO_BIN) ## Run mygo vet on desktop and mobile targets
	$(MYGO_BIN) vet .
	$(MYGO_BIN) vet cmd/vibevalley-mobile

lint-ui: $(WARD_BIN) mygo-vet ## Fast UI & architecture lint (ward all --strict + mygo vet)
	$(WARD_BIN) all --strict

test: ## Run Go unit tests (pass ARGS=...)
	go test $(ARGS) ./...

RACE_PKGS ?= ./internal/... ./pkg/oar/... ./pkg/agent/... ./pkg/db/... ./pkg/crdt/... ./pkg/cache/... ./pkg/net/... ./gui/state/... ./gui/host/...
GORACE ?= atexit_sleep_ms=0

race: ## Run Go race detector on concurrency & storage packages (CGO_ENABLED=1, pass ARGS=... or RACE_PKGS=...)
	GORACE="$(GORACE)" CGO_ENABLED=1 go test -race $(ARGS) $(RACE_PKGS)

race-changed: ## Run Go race detector only on packages changed vs origin/main
	@set -euo pipefail; \
	pkgs="$$(git diff --name-only origin/main...HEAD -- '*.go' | awk -F/ 'NF>1{sub(/\/[^\/]+$$/, ""); print "./"$$0} NF==1{print "."}' | sort -u | tr '\n' ' ')"; \
	if [ -z "$${pkgs// }" ]; then \
		echo "No Go packages changed vs origin/main"; \
	else \
		echo "GORACE=$(GORACE) CGO_ENABLED=1 go test -race $(ARGS) $$pkgs"; \
		GORACE="$(GORACE)" CGO_ENABLED=1 go test -race $(ARGS) $$pkgs; \
	fi

race-all: ## Run Go race detector across every package (CGO_ENABLED=1, pass ARGS=...)
	GORACE="$(GORACE)" CGO_ENABLED=1 go test -race $(ARGS) ./...

smoke-alpha: ## Run real-app automation smoke test against dist/VibeValley-Alpha.app
	@bin="$$(pwd)/dist/VibeValley-Alpha.app/Contents/MacOS/vibevalley"; \
	if [ ! -x "$$bin" ]; then \
		echo "Missing $$bin — run 'make alpha' first."; \
		exit 1; \
	fi; \
	VV_AUTOMATION_APP="$$bin" go test -v -count=1 -run TestAutomationAlphaSmoke ./tests/compat/...

ward: $(WARD_BIN) ## Run cmd/ward with arbitrary arguments (pass ARGS=...)
	$(WARD_BIN) $(ARGS)

sqlc: ## Regenerate internal/store/sqlite generated sqlc code
	sqlc generate

fmt: ## Format Go source files with gofmt
	gofmt -w cmd gui internal kit pkg assets tests

fmt-check: ## Check Go formatting without modifying files
	@unformatted="$$(gofmt -l cmd gui internal kit pkg assets tests)"; \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

clean-tools: ## Remove cached local tool binaries in build/tools
	rm -rf $(TOOLS_DIR)

##@ Build / Run

build: ## Build all pure-Go binaries (CGO_ENABLED=0)
	go build ./cmd/vibevalley ./cmd/vibevalley-mobile ./cmd/vibevalley-server ./cmd/vibevalley-cli ./cmd/ward

dev: ## Launch MyGo desktop app (embedded server)
	go run ./cmd/vibevalley

dev-story: ## Launch Storyboard workbench directly on /story (zero backend, pure mock)
	go run ./cmd/vibevalley --fake --route /story

dev-server: ## Launch standalone server
	go run ./cmd/vibevalley-server

##@ Mobile (MyGo iOS / Android)

mobile-build-sim: $(MYGO_BIN) ## Build iOS Simulator .app bundle
	$(MYGO_BIN) build -platform ios/simulator cmd/vibevalley-mobile

mobile-dev: $(MYGO_BIN) ## Run mobile app on iOS Simulator (DEVICE="iPhone Duo")
	$(MYGO_BIN) dev -platform ios -device "$(DEVICE)" cmd/vibevalley-mobile

##@ macOS Island (Swift)

island-build: ## Build macOS Swift notch island helper (release)
	swift build -c release --package-path apps/island

island-test: ## Run macOS Swift island unit tests
	swift test --package-path apps/island

##@ Release / macOS Packaging

package-mac: $(WARD_BIN) ## Package macOS .app bundle (CHANNEL=release|beta|alpha|dev VERSION= UPDATE_FEED=)
	WARD_BIN="$(WARD_BIN)" ./scripts/package-mac.sh "$(CHANNEL)" "$(VERSION)" "$(UPDATE_FEED)"

install-mac: $(WARD_BIN) ## Package and install macOS .app into /Applications (CHANNEL=release|beta|alpha|dev)
	@set -euo pipefail; \
	read -r bundle_name _ _ < <($(WARD_BIN) pkg channel-meta -mygo-json mygo.json -channel "$(CHANNEL)"); \
	feed="$(UPDATE_FEED)"; \
	if [ "$(CHANNEL)" = "alpha" ] && [ -z "$$feed" ]; then \
		feed="file://$${HOME}/.vibevalley-alpha/updates/release.json"; \
	fi; \
	WARD_BIN="$(WARD_BIN)" ./scripts/package-mac.sh "$(CHANNEL)" "$(VERSION)" "$$feed"; \
	rm -rf "/Applications/$${bundle_name}.app"; \
	ditto "dist/$${bundle_name}.app" "/Applications/$${bundle_name}.app"; \
	echo "==> Installed /Applications/$${bundle_name}.app (launch via: open /Applications/$${bundle_name}.app)"

alpha: $(WARD_BIN) ## Build local alpha .app, zip archive, and ~/.vibevalley-alpha/updates/release.json
	@set -euo pipefail; \
	out_dir="$${HOME}/.vibevalley-alpha/updates"; \
	feed="file://$${out_dir}/release.json"; \
	ver="$(VERSION)"; \
	if [ -z "$$ver" ]; then \
		ver="$$($(WARD_BIN) pkg next-alpha -feed "$${out_dir}/release.json")"; \
	fi; \
	WARD_BIN="$(WARD_BIN)" ./scripts/package-mac.sh alpha "$$ver" "$$feed"; \
	mkdir -p "$$out_dir"; \
	arch="$$(uname -m)"; \
	zip_name="VibeValley-$${ver}-$${arch}.zip"; \
	zip_path="$${out_dir}/$${zip_name}"; \
	rm -f "$$zip_path"; \
	echo "==> Archiving dist/VibeValley-Alpha.app -> $${zip_path}..."; \
	ditto -c -k --sequesterRsrc --keepParent "dist/VibeValley-Alpha.app" "$$zip_path"; \
	$(WARD_BIN) pkg release-manifest -out "$$out_dir" -version "$$ver" -arch "$$arch" -zip "$$zip_name"; \
	echo "==> Built $${ver}:"; \
	echo "    App:  dist/VibeValley-Alpha.app"; \
	echo "    Feed: $${out_dir}/release.json"
