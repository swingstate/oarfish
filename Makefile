SHELL := /bin/bash

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
# The commit time (Unix seconds): the build date of the binary for the clock rule of the LAN certificate (ADR 0012 N3).
BUILD_TIME ?= $(shell git log -1 --format=%ct 2>/dev/null || echo 0)
LDFLAGS := -s -w \
	-X github.com/swingstate/oarfish/backend/internal/version.Version=$(VERSION) \
	-X github.com/swingstate/oarfish/backend/internal/version.Commit=$(COMMIT) \
	-X github.com/swingstate/oarfish/backend/internal/version.BuildTime=$(BUILD_TIME)

LISTEN ?= 127.0.0.1:8484
# The development backend keeps its account, setup token and audit here
# (git-ignored). The service on a device uses $STATE_DIRECTORY from systemd.
DEV_STATE ?= $(CURDIR)/.dev-state
FUZZTIME ?= 10s

.DEFAULT_GOAL := help
.PHONY: help dev dev-backend dev-frontend deps test test-backend test-frontend test-release-tools \
	lint lint-backend lint-frontend fuzz frontend-build build build-arm64 bench-arm64 \
	release-bundle check-reproducible test-signing test-installer lint-shell clean \
	build-helper test-helper check-helper test-relverify-producer \
	build-broker test-broker check-broker check-release-history test-release-history

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

deps: ## Install frontend dependencies from the lockfile
	cd frontend && npm ci

dev: ## Run the Go backend and the Vite dev server (UI on http://localhost:5173)
	$(MAKE) -j2 dev-backend dev-frontend

dev-backend:
	mkdir -p -m 0700 $(DEV_STATE)
	cd backend && go run ./cmd/oarfish -listen $(LISTEN) -state-dir $(DEV_STATE)

dev-frontend:
	cd frontend && npm run dev

test: test-backend test-frontend test-release-tools ## Run backend, frontend and release-tool tests

test-backend:
	cd backend && go test ./...

test-release-tools:
	cd scripts/bundlegen && go test ./...
	scripts/test-release-history.sh

test-frontend:
	cd frontend && npm test

lint: lint-backend lint-frontend ## gofmt, go vet and frontend type checks

lint-backend:
	@unformatted="$$(cd backend && gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	cd backend && go vet ./...
	@unformatted="$$(cd scripts/bundlegen && gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	cd scripts/bundlegen && go vet ./...

lint-frontend:
	cd frontend && npm run check

fuzz: ## Fuzz the os-release, device-tree, metrics, password-hash, device-cookie, update-helper request, broker request, service list, unit name, update service, release-verification, key-list, roots, settings, LAN address and certificate-memory parsers, the plugin manifest decoder, the plugin answer decoder, the plugin host's line and provider decoders, the plugin registry, the host ledger, the Tailscale status, the login address, the package simulation, the device name rule and its request, the look at the drives and their health and the host inventory's socket and package parsers (FUZZTIME=10s each)
	cd backend && go test -run '^$$' -fuzz '^FuzzParseOSRelease$$' -fuzztime $(FUZZTIME) ./internal/platform/operating_system
	cd backend && go test -run '^$$' -fuzz '^FuzzParseCompatible$$' -fuzztime $(FUZZTIME) ./internal/platform/hardware
	@for f in FuzzParseStat FuzzParseMeminfo FuzzParseFibTrie FuzzParseInet6 FuzzParseMountinfo FuzzParseRoutes FuzzParseDefaultRoute4 FuzzParseDefaultRoute6 FuzzParseResolvConf FuzzParseWireless; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/metrics/parse) || exit 1; \
	done
	@for f in FuzzParsePHC FuzzParseDeviceCookie FuzzParseDeviceKey; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/auth) || exit 1; \
	done
	@for f in FuzzDecodeRequest FuzzDecodeActivate FuzzDecodeAck FuzzDecodeState FuzzHealthzBody FuzzUnitLint FuzzParseGrantDeadline FuzzParseLANReport; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./cmd/oarfish-update-helper) || exit 1; \
	done
	@for f in FuzzDecodeRequest FuzzDecodeResult FuzzDecodeStatusResult FuzzParseShow FuzzUnitName FuzzHelperPhase FuzzDecodeLedger FuzzDecodeRegistry; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./cmd/oarfish-broker) || exit 1; \
	done
	cd backend && go test -run '^$$' -fuzz '^FuzzReadRequest$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzCheckPath$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzKeyLines$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	@for f in FuzzParseMountTable FuzzParseProbe FuzzHealth FuzzReadUnit; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./cmd/oarfish-worker) || exit 1; \
	done
	cd backend && go test -run '^$$' -fuzz '^FuzzStorageResult$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-broker
	cd backend && go test -run '^$$' -fuzz '^FuzzParseStatus$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzParseSimulation$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzLoginURL$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzSetName$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-worker
	cd backend && go test -run '^$$' -fuzz '^FuzzHostnameRequest$$' -fuzztime $(FUZZTIME) ./cmd/oarfish-broker
	cd backend && go test -run '^$$' -fuzz '^FuzzValid$$' -fuzztime $(FUZZTIME) ./internal/hostname
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeAdminAnswer$$' -fuzztime $(FUZZTIME) ./internal/brokerclient
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeTailscale$$' -fuzztime $(FUZZTIME) ./internal/brokerclient
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeOperation$$' -fuzztime $(FUZZTIME) ./internal/brokerclient
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeStorage$$' -fuzztime $(FUZZTIME) ./internal/brokerclient
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeHostnameAnswer$$' -fuzztime $(FUZZTIME) ./internal/brokerclient
	@for f in FuzzParseListUnits FuzzParseListUnitFiles; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/services) || exit 1; \
	done
	cd backend && go test -run '^$$' -fuzz '^FuzzValid$$' -fuzztime $(FUZZTIME) ./internal/unitname
	@for f in FuzzParseSockets FuzzParseDpkgStatus; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/host) || exit 1; \
	done
	@for f in FuzzHelperResponse FuzzReleaseList FuzzPlainNotes; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/updater) || exit 1; \
	done
	@for f in FuzzParseSignature FuzzParseChecksums FuzzParseManifest FuzzVersion FuzzInspectTar FuzzParseKeyList FuzzParseRootChange FuzzVerifyKeyList; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/relverify) || exit 1; \
	done
	cd backend && go test -run '^$$' -fuzz '^FuzzParseRoots$$' -fuzztime $(FUZZTIME) ./internal/trustkey
	cd backend && go test -run '^$$' -fuzz '^FuzzDecode$$' -fuzztime $(FUZZTIME) ./internal/settings
	cd backend && go test -run '^$$' -fuzz '^FuzzRead$$' -fuzztime $(FUZZTIME) ./internal/lanaddr
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeRemembered$$' -fuzztime $(FUZZTIME) ./internal/tlscert
	cd backend && go test -run '^$$' -fuzz '^FuzzDecode$$' -fuzztime $(FUZZTIME) ./internal/plugin/manifest
	cd backend && go test -run '^$$' -fuzz '^FuzzDecodeAnswer$$' -fuzztime $(FUZZTIME) ./internal/plugin/contract
	@for f in FuzzDecodeLine FuzzProviderAnswer; do \
		(cd backend && go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $(FUZZTIME) ./internal/pluginhost) || exit 1; \
	done

frontend-build:
	cd frontend && VERSION="$(VERSION)" npm run build

build: frontend-build ## Build the host binary with embedded frontend into bin/oarfish
	cd backend && go build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/oarfish ./cmd/oarfish

build-arm64: frontend-build ## Cross-build bin/oarfish-linux-arm64 (CGO_ENABLED=0)
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/oarfish-linux-arm64 ./cmd/oarfish

bench-arm64: ## Cross-build the Argon2id benchmark test binary to build/bench/ (not part of any release)
	mkdir -p build/bench
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -trimpath -o ../build/bench/oarfish-auth-bench.test ./internal/auth
	@echo "Copy build/bench/oarfish-auth-bench.test to the device; docs/AUTH.md, \"Measurements on the device\", has the commands."

release-bundle: frontend-build ## Build the unsigned release bundle + manifest into dist/release (same script as CI)
	scripts/release-bundle.sh

check-release-history: ## Release checks of D-C92 (no older component set) and of the two-step rule against dist/release (make release-bundle first; needs every tag; downloads the earlier manifests anonymously)
	scripts/check-component-history.sh --exceptions release/release-exceptions.txt dist/release
	scripts/check-unit-forms.sh --exceptions release/release-exceptions.txt dist/release

test-release-history: ## Fixture tests of the two release history checks (throwaway repositories, nothing downloaded)
	scripts/test-release-history.sh

check-reproducible: ## Build the bundle twice from scratch and compare SHA-256 (rebuilds the frontend)
	scripts/check-reproducible.sh --rebuild-frontend

test-signing: ## Sign/verify tests with throwaway keys, incl. tamper rejection (needs minisign)
	scripts/test-signing.sh

test-installer: ## Installer tests against a fake root (needs minisign and OpenSSL 3; OARFISH_TEST_OPENSSL=... on macOS)
	scripts/test-installer.sh

lint-shell: ## shellcheck the installer (POSIX sh, all severities) and the repository scripts (warnings)
	shellcheck -s sh install/install.sh scripts/installer-container/run.sh scripts/installer-container/systemctl-stub.sh
	shellcheck -x -S warning scripts/*.sh

build-helper: ## Cross-build the update helper stub, reproducibly, to bin/oarfish-update-helper-linux-arm64 (part of the default release bundle since G6.3b)
	scripts/build-helper.sh --twice

test-helper: ## Update helper and its key package: vet (also linux/arm64, linux/amd64 and the faulthooks test build) and tests with -race
	cd backend && go vet ./cmd/oarfish-update-helper ./internal/trustkey
	cd backend && GOOS=linux GOARCH=arm64 go vet ./cmd/oarfish-update-helper ./internal/trustkey
	cd backend && GOOS=linux GOARCH=amd64 go vet ./cmd/oarfish-update-helper ./internal/trustkey
	cd backend && go vet -tags faulthooks ./cmd/oarfish-update-helper
	cd backend && go test -race -count=1 ./cmd/oarfish-update-helper ./internal/trustkey
	cd backend && go test -count=1 -tags faulthooks -run '^TestFaultHooks' ./cmd/oarfish-update-helper

check-helper: test-helper build-helper ## Everything CI checks for the update helper (tests, key copy, no fault hooks in the release binary, unit texts and their mutation test, reproducible build, bytes independent of the release version)
	scripts/check-helper-independent.sh
	scripts/check-helper-key.sh
	scripts/check-helper-hooks.sh bin/oarfish-update-helper-linux-arm64
	scripts/check-units.sh
	scripts/check-units.sh --self-test

build-broker: ## Cross-build the privilege broker, reproducibly, to bin/oarfish-broker-linux-arm64 (part of the default release bundle since G7.3a)
	scripts/build-broker.sh --twice

test-broker: ## Privilege broker: vet (host, linux/arm64, linux/amd64) and tests with -race
	cd backend && go vet ./cmd/oarfish-broker
	cd backend && GOOS=linux GOARCH=arm64 go vet ./cmd/oarfish-broker
	cd backend && GOOS=linux GOARCH=amd64 go vet ./cmd/oarfish-broker
	cd backend && go test -race -count=1 ./cmd/oarfish-broker

check-broker: test-broker build-broker ## Everything CI checks for the privilege broker (tests, reproducible build, bytes independent of the release version, unit texts and their mutation test)
	scripts/check-broker-independent.sh
	scripts/check-units.sh
	scripts/check-units.sh --self-test

test-relverify-producer: ## relverify accepts what scripts/bundlegen produces, both bundle shapes, signed with a throwaway minisign key (needs minisign and bash; the signing job of CI runs it)
	cd backend && OARFISH_RELVERIFY_PRODUCER=1 go test -race -count=1 -run '^TestProducerCompatibility$$' -v ./internal/relverify

clean: ## Remove build outputs (keeps the tracked embed placeholder)
	rm -rf bin dist build
	find backend/internal/web/dist -mindepth 1 ! -name .gitkeep -delete
