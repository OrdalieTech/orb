UPSTREAM_REPO := $(shell sed -n 's/.*"repo": "\([^"]*\)".*/\1/p' UPSTREAM.lock)
UPSTREAM_COMMIT := $(shell sed -n 's/.*"commit": "\([^"]*\)".*/\1/p' UPSTREAM.lock)
UPSTREAM_DIR ?= $(CURDIR)/.upstream
UPSTREAM_READONLY ?= 0
GOLANGCI_LINT_VERSION ?= v2.14.0
GOLANGCI_LINT := $(CURDIR)/.tools/bin/golangci-lint
# Use Go's shared caches instead of duplicating artifacts and modules per worktree.
GO_ENV ?=

.PHONY: check build test lint portability nightly-live upstream fixtures fixtures-tui fixtures-check ensure-upstream-fixture-tools upstream-rpc-tests sdk-surface

# The canonical gate (upstream's `npm run check` norm): run after any code change.
check: build lint test portability

include platforms/worker/worker.mk

BROWSER_PORT ?= 8787
.PHONY: browser-build browser-serve browser-dist browser-bench web-test desktop-test
web-test:
	cd platforms/browser/web && (test -d node_modules || npm ci --no-audit --no-fund --loglevel=error) && npm test && npm run build

desktop-test:
	cd platforms/desktop && $(GO_ENV) go vet ./... && $(GO_ENV) CGO_ENABLED=1 go test -race ./...
browser-build:
	rm -rf .tools/browser && mkdir -p .tools/browser
	# Build the static Svelte 5 web app (flat assets into .tools/browser).
	cd platforms/browser/web && (test -d node_modules || npm ci --no-audit --no-fund --loglevel=error) && npx vite build --outDir "$(CURDIR)/.tools/browser" --emptyOutDir=false
	# The tab as a full Mitosis peer (peer.js) runs the Worker runtime.
	$(GO_ENV) CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -ldflags=-s -o .tools/browser/peer.wasm ./cmd/orb-worker
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" platforms/worker/deploy/helpers.js platforms/browser/web/peer.js .tools/browser/
	cp platforms/desktop/assets/raw/iosevka_license.txt platforms/desktop/ordalie.svg .tools/browser/
	# Gzipped, as the page fetches them: peer.wasm is over the 25 MiB a static host such as Cloudflare Pages takes.
	gzip -9n .tools/browser/*.wasm

# The page a release ships (orb_<version>_browser.tar.gz, in the signed checksums.txt): its files sit
# in a directory named by version and digest, so a cache never mixes two releases' JavaScript and
# wasm, and only index.html, which points there, changes in place.
VERSION ?= $(shell git describe --tags --always)
browser-dist: browser-build
	cd .tools && dir="$(VERSION)-$$(find browser -type f | sort | xargs cat | shasum -a 256 | cut -c1-12)" && rm -rf browser-dist && \
	mkdir -p "browser-dist/$$dir" && cp -R browser/. "browser-dist/$$dir/" && \
	cp browser/CNAME browser/sw.js browser/manifest.webmanifest browser/icon-192.png browser/icon-512.png browser/apple-touch-icon.png browser/privacy.html browser/support.html browser-dist/ && \
	mkdir -p browser-dist/privacy browser-dist/support && \
	cp browser/privacy.html browser-dist/privacy/index.html && \
	cp browser/support.html browser-dist/support/index.html && \
	sed "s|<head>|&<base href=\"$$dir/\">|" browser/index.html > browser-dist/index.html && \
	tar -czf "orb_$(VERSION)_browser.tar.gz" -C browser-dist .

browser-serve: browser-build
	python3 -m http.server $(BROWSER_PORT) --bind 127.0.0.1 --directory .tools/browser

browser-bench: browser-build
	node platforms/browser/web/bench/bench.mjs --dir .tools/browser

build:
	$(GO_ENV) CGO_ENABLED=0 go build ./...

WAZERO_VERSION ?= v1.12.0
WAZERO := $(CURDIR)/.tools/bin/wazero

# P2 tier-1 targets: cross builds, vet, browser bundle budget, Wasm suites.
portability: $(WAZERO)
	$(GO_ENV) PATH="$(CURDIR)/.tools/bin:$$PATH" scripts/portability.sh

$(WAZERO): Makefile
	mkdir -p $(dir $@)
	$(GO_ENV) GOBIN=$(dir $@) go install github.com/tetratelabs/wazero/cmd/wazero@$(WAZERO_VERSION)

test: $(WAZERO)
	$(GO_ENV) PATH="$(CURDIR)/.tools/bin:$$PATH" CGO_ENABLED=1 go test -race ./...
	# Race instrumentation suppresses arm64 FMA contraction, so a -race-only gate
	# cannot see wire-format drift in the shipped CGO_ENABLED=0 build. Re-run the
	# byte-compared surfaces in the shape users actually get.
	$(GO_ENV) CGO_ENABLED=0 go test ./ai/... ./conformance/runner/...

lint: $(GOLANGCI_LINT)
	# internal/chromalexers is vendored chroma/v2/lexers kept byte-close to
	# upstream; its unkeyed Rule literals trip vet's composites check. Same
	# exclusion as .golangci.yml (which plain `go vet` cannot read).
	$(GO_ENV) go vet $$($(GO_ENV) go list ./... | grep -v /internal/chromalexers)
	$(GO_ENV) $(GOLANGCI_LINT) run

nightly-live:
	$(GO_ENV) CGO_ENABLED=0 ORB_NIGHTLY_LIVE=1 go test -v -count=1 -timeout=20m ./agent -run '^TestNightlyLiveSuite$$'

$(GOLANGCI_LINT): Makefile go.mod
	mkdir -p $(dir $@)
	$(GO_ENV) GOBIN=$(dir $@) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

upstream:
	@if [ "$(UPSTREAM_READONLY)" != "1" ]; then \
		if [ ! -d "$(UPSTREAM_DIR)/.git" ]; then git clone $(UPSTREAM_REPO) "$(UPSTREAM_DIR)"; fi; \
		if ! git -C "$(UPSTREAM_DIR)" cat-file -e '$(UPSTREAM_COMMIT)^{commit}' 2>/dev/null; then git -C "$(UPSTREAM_DIR)" fetch origin $(UPSTREAM_COMMIT); fi; \
		git -C "$(UPSTREAM_DIR)" checkout --detach $(UPSTREAM_COMMIT); \
	fi
	@test "$$(git -C "$(UPSTREAM_DIR)" rev-parse HEAD)" = "$(UPSTREAM_COMMIT)"

ensure-upstream-fixture-tools: upstream
	@if [ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/tsx/package.json").version' 2>/dev/null)" != "4.22.1" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/vitest/package.json").version' 2>/dev/null)" != "4.1.12" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@xterm/headless/package.json").version' 2>/dev/null)" != "5.5.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/partial-json/package.json").version' 2>/dev/null)" != "0.1.7" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/typebox/package.json").version' 2>/dev/null)" != "1.3.27" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/openai/package.json").version' 2>/dev/null)" != "7.59.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@anthropic-ai/sdk/package.json").version' 2>/dev/null)" != "0.129.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@aws-sdk/client-bedrock-runtime/package.json").version' 2>/dev/null)" != "3.1127.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@smithy/node-http-handler/package.json").version' 2>/dev/null)" != "4.12.1" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/http-proxy-agent/package.json").version' 2>/dev/null)" != "9.1.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/https-proxy-agent/package.json").version' 2>/dev/null)" != "9.1.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@google/genai/package.json").version' 2>/dev/null)" != "3.6.1" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/diff/package.json").version' 2>/dev/null)" != "8.0.4" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/cross-spawn/package.json").version' 2>/dev/null)" != "7.0.6" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/chalk/package.json").version' 2>/dev/null)" != "6.0.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/get-east-asian-width/package.json").version' 2>/dev/null)" != "1.6.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/highlight.js/package.json").version' 2>/dev/null)" != "10.7.3" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/hosted-git-info/package.json").version' 2>/dev/null)" != "9.0.3" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/ignore/package.json").version' 2>/dev/null)" != "7.0.8" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/jiti/package.json").version' 2>/dev/null)" != "2.7.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/marked/package.json").version' 2>/dev/null)" != "18.0.11" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/marked-cjk-friendly/package.json").version' 2>/dev/null)" != "0.1.2" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/minimatch/package.json").version' 2>/dev/null)" != "11.0.3" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/proper-lockfile/package.json").version' 2>/dev/null)" != "4.1.2" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/semver/package.json").version' 2>/dev/null)" != "7.8.5" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/yaml/package.json").version' 2>/dev/null)" != "2.9.0" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/@silvia-odwyer/photon-node/package.json").version' 2>/dev/null)" != "0.3.4" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/undici/package.json").version' 2>/dev/null)" != "8.12.4" ] || \
		[ "$$(node -p 'require("$(UPSTREAM_DIR)/node_modules/typescript/package.json").version' 2>/dev/null)" != "5.9.3" ]; then \
		if [ "$(UPSTREAM_READONLY)" = "1" ]; then \
			echo "upstream fixture tools are missing from read-only $(UPSTREAM_DIR)" >&2; exit 1; \
		fi; \
		cd "$(UPSTREAM_DIR)" && npm install --ignore-scripts --no-save --workspaces=false \
			tsx@4.22.1 vitest@4.1.12 @xterm/headless@5.5.0 partial-json@0.1.7 typebox@1.3.27 openai@7.59.0 @anthropic-ai/sdk@0.129.0 \
			@aws-sdk/client-bedrock-runtime@3.1127.0 @smithy/node-http-handler@4.12.1 http-proxy-agent@9.1.0 https-proxy-agent@9.1.0 \
			@google/genai@3.6.1 diff@8.0.4 cross-spawn@7.0.6 chalk@6.0.0 get-east-asian-width@1.6.0 \
			highlight.js@10.7.3 hosted-git-info@9.0.3 ignore@7.0.8 jiti@2.7.0 marked@18.0.11 marked-cjk-friendly@0.1.2 minimatch@11.0.3 \
			proper-lockfile@4.1.2 semver@7.8.5 @silvia-odwyer/photon-node@0.3.4 undici@8.12.4 yaml@2.9.0 typescript@5.9.3; \
	fi

fixtures: ensure-upstream-fixture-tools
	@cd "$(UPSTREAM_DIR)" && node --import tsx "$(CURDIR)/conformance/extract/generate.ts" "$(CURDIR)/conformance/fixtures" $(UPSTREAM_COMMIT)

# Re-declare the embedded extension SDK's export surface from the pinned
# upstream sources: new names become stubs, removed names drop out.
sdk-surface: ensure-upstream-fixture-tools
	@cd "$(UPSTREAM_DIR)" && node "$(CURDIR)/conformance/extract/sdk-surface.mjs" "$(CURDIR)/agent/extensions/host/sdk" $(UPSTREAM_COMMIT)

# Regenerate the Orb-owned TUI render snapshots (P6): the F12* families and
# the WP450 replay/UI-demo render files rewrite from Orb's own renderer, then
# a comparison pass proves the tree is self-consistent. Behavior-shaped values
# in those files are frozen upstream captures and are never rewritten.
fixtures-tui:
	@ORB_UPDATE_F12=1 $(GO_ENV) CGO_ENABLED=0 go test -count=1 ./conformance/runner -run 'TestF12'
	@ORB_UPDATE_F12=1 $(GO_ENV) CGO_ENABLED=0 go test -count=1 ./agent/modes -run 'TestF12|TestWP450'
	@$(GO_ENV) CGO_ENABLED=0 go test -count=1 ./conformance/runner ./agent/modes ./agent -run 'TestF12|TestWP450|TestSnapshotCodec'

# The reciprocal TS-reads-Go gates run first: as the last command of its recipe
# line, a fixture diff aborts the target, which previously skipped them silently.
# Linux-only in practice (as in CI): F9 writes AGENTS.md and AGENTS.MD as
# distinct files, which a case-insensitive macOS volume collapses.
# The Orb-owned render snapshots (P6) are excluded from the upstream
# extraction diff and guarded by their Go comparison tests instead: snapshot
# drift fails here, regeneration is the explicit `make fixtures-tui`.
fixtures-check: ensure-upstream-fixture-tools
	@ORB_F6_TS_VERIFY=1 $(GO_ENV) CGO_ENABLED=1 go test -race ./conformance/runner -run TestF6SessionWriteAndProjectionMatchUpstream
	@ORB_AUTH_TS_VERIFY=1 $(GO_ENV) CGO_ENABLED=1 go test -race ./agent/config -run TestAuthStorageConformance
	@$(GO_ENV) CGO_ENABLED=0 go test -count=1 ./conformance/runner -run 'TestF12|TestSnapshotCodec'
	@$(GO_ENV) CGO_ENABLED=0 go test -count=1 ./agent/modes -run 'TestF12|TestWP450'
	@$(GO_ENV) CGO_ENABLED=0 go test -count=1 ./agent -run 'TestF12'
	@fixture_tmp=$$(mktemp -d); \
		trap 'rm -rf "$$fixture_tmp"' EXIT; \
		cd "$(UPSTREAM_DIR)" && node --import tsx "$(CURDIR)/conformance/extract/generate.ts" "$$fixture_tmp" $(UPSTREAM_COMMIT); \
		diff -ru -x 'F12*' -x 'WP450*' "$(CURDIR)/conformance/fixtures" "$$fixture_tmp"

upstream-rpc-tests: ensure-upstream-fixture-tools
	@mkdir -p .tools/bin
	@$(GO_ENV) CGO_ENABLED=0 go build -o .tools/bin/orb-rpc-test ./cmd/orb
	@cd "$(UPSTREAM_DIR)" && node --import tsx "$(CURDIR)/conformance/extract/run-upstream-rpc-tests.ts" "$(CURDIR)/.tools/bin/orb-rpc-test"
