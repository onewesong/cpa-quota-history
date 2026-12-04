.DEFAULT_GOAL := build

GO ?= go
NODE ?= node
CPA ?= cliproxyapi
BUILD_DIR ?= dist/local

HOST_OS := $(shell $(GO) env GOHOSTOS)
HOST_ARCH := $(shell $(GO) env GOHOSTARCH)
TARGET_OS ?= $(HOST_OS)
TARGET_ARCH ?= $(HOST_ARCH)

EXT_linux := so
EXT_darwin := dylib
EXT_windows := dll
LIBRARY_NAME := cpa-quota-history.$(EXT_$(HOST_OS))
LIBRARY := $(BUILD_DIR)/$(LIBRARY_NAME)
NATIVE_GO = CGO_ENABLED=1 GOOS=$(HOST_OS) GOARCH=$(HOST_ARCH) $(GO)

.PHONY: build test test-go test-ui smoke release-asset help

build:
	@test -n "$(EXT_$(HOST_OS))" || { echo "Unsupported build platform: $(HOST_OS)" >&2; exit 1; }
	mkdir -p "$(BUILD_DIR)"
	$(NATIVE_GO) build -buildvcs=false -trimpath -buildmode=c-shared \
		-ldflags="-s -w" -o "$(LIBRARY)" .
	@cd "$(BUILD_DIR)" && echo "$$(pwd -P)/$(LIBRARY_NAME)"

test: test-go test-ui

test-go:
	$(NATIVE_GO) test -buildvcs=false ./...

test-ui:
	"$(NODE)" verify-ui.mjs

smoke: build
	@cpa=$$(command -v "$(CPA)") || { echo 'Set CPA to the path of a CLIProxyAPI executable.' >&2; exit 1; }; \
		bash smoke.sh "$$cpa" "$(LIBRARY)"

release-asset:
	@test -n "$(VERSION)" || { echo 'Set VERSION to a numeric version such as 0.1.1.' >&2; exit 1; }
	bash scripts/build-release-asset.sh "$(VERSION)" "$(TARGET_OS)" "$(TARGET_ARCH)"

help:
	@printf '%s\n' \
		'make build                         Build the native plugin in dist/local' \
		'make test                          Run the Go and dashboard tests' \
		'make smoke CPA=/path/to/cliproxyapi Build and load the plugin in an isolated CPA instance' \
		'make release-asset VERSION=0.1.1   Build and verify one release ZIP' \
		'                                    Override TARGET_OS and TARGET_ARCH for a different release target'
