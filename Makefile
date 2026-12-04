# Messages Native: single entry point for building, running and checking.
# Every Go command runs with -mod=readonly so go.mod/go.sum are never rewritten
# silently (docs/security.md R-SC-1).

GO        ?= go
# Pinned tool versions (R-SC-2, R-SC-4).
GOVULNCHECK_VERSION := v1.10.0
GITLEAKS_VERSION    := v8.30.1
GOFLAGS   := -mod=readonly
BINARY    := bin/messages-native
MAIN_PKG  := ./cmd/messages-native
# Packages that do not import Fyne, so they build without GL/X11 headers.
CORE_PKGS = $(shell $(GO) list ./... | grep -v -e '/internal/ui' -e '/cmd/' -e '/tools/')

export GOFLAGS

.PHONY: run build release test test-core vet core check-rules vuln secrets bench-memory bench-memory-quick bench-memory-avatars

run:
	$(GO) run $(MAIN_PKG)

build:
	$(GO) build -o $(BINARY) $(MAIN_PKG)

# Release build: no local paths embedded, symbols stripped (R-SC-3).
release:
	$(GO) build -trimpath -ldflags='-s -w' -o $(BINARY) $(MAIN_PKG)

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

# Build and test only the non-UI packages; works on a host without Fyne headers.
core:
	$(GO) build $(CORE_PKGS)

test-core:
	$(GO) test -race $(CORE_PKGS)

# Forbidden patterns (docs/security.md R-TR-1, R-KC-2, R-IN-1).
check-rules:
	./scripts/check-rules.sh

vuln:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

# Scan the working tree and git history for committed secrets (R-SC-4).
secrets:
	$(GO) run github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION) git --redact --verbose .

# Accepted Linux memory workload: exact-main prebuilt artifact and real GPU only.
# See docs/linux-gpu-rebench-plan.md for the required environment and approval.
bench-memory:
	./scripts/bench-memory.sh

# The acceptance method has no shortened run; use the synthetic proof fixtures.
bench-memory-quick:
	bash scripts/bench-memory-score-test.sh

# The historical #21 avatar comparison is not a valid row under this method.
bench-memory-avatars:
	@echo 'Avatar variants require a separate reviewed benchmark method and artifact.' >&2; exit 2
