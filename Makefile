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

# Memory and cold-start benchmark (ticket #16, docs/benchmarks.md). Linux only;
# needs xdotool, ImageMagick and xvfb-run. Full: 3 runs, 10 min idle (about 40 min).
bench-memory:
	$(GO) build -o bin/membench ./tools/membench
	./scripts/bench-memory.sh

# Smoke version: 1 run, 30 s idle.
bench-memory-quick:
	$(GO) build -o bin/membench ./tools/membench
	BENCH_RUNS=1 BENCH_IDLE_SECS=30 ./scripts/bench-memory.sh

# Contact photos in the list (#21 T5): the same benchmark twice, list photos
# off (what release ships) and on. Only these bench builds set the flag; the
# release target never does, so config.AvatarsInList stays false there.
AVATARS_IN_LIST_LDFLAGS := -X messages-native/internal/config.avatarsInListFlag=true
bench-memory-avatars:
	BENCH_BIN=bin/membench-list-photos-off BENCH_OUT=bench-results/list-photos-off ./scripts/bench-memory.sh
	BENCH_BIN=bin/membench-list-photos-on BENCH_OUT=bench-results/list-photos-on \
		BENCH_LDFLAGS='$(AVATARS_IN_LIST_LDFLAGS)' ./scripts/bench-memory.sh
