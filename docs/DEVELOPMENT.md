# Development

Development happens on macOS (or any machine with the toolchain). Nothing is built on the target device.

## Prerequisites

| Tool | Version |
|---|---|
| Go | the version in `backend/go.mod` (CI reads it from there) |
| Node.js | 22 LTS or newer (`frontend/.node-version`, `engines` in `package.json`) |
| npm | bundled with Node.js |
| make | any recent version |
| minisign | only for `make test-signing`, `make test-installer` and for signing keys (`brew install minisign`); CI installs a pinned release |
| OpenSSL 3.x | only for `make test-installer`. macOS ships LibreSSL as `/usr/bin/openssl`, which cannot verify the signatures; use Homebrew's (`brew install openssl@3`, `/opt/homebrew/bin/openssl`). The test refuses any other implementation |
| shellcheck | `make lint-shell` (`brew install shellcheck`); CI runs it |

Node.js is a build-time tool only. The Oarfish binary and the target device do not need it.

## Make targets

| Target | What it does |
|---|---|
| `make deps` | `npm ci` in `frontend/` (installs exactly the lockfile) |
| `make dev` | Go backend on `127.0.0.1:8484` plus the Vite dev server; open <http://localhost:5173>. Vite proxies `/healthz` and `/api` to the backend. The backend keeps its account, setup token and audit in `.dev-state/` (`DEV_STATE=<dir>` changes it; git-ignored); the setup page asks for the token in `.dev-state/setup-token`, and deleting `.dev-state/auth/account.json` returns to setup mode. `LISTEN=<addr>` changes the backend address (also update the proxy target in `frontend/vite.config.ts`); it must be a loopback IP address with a port, the binary refuses anything else (D-C29, D-C48). |
| `make test` | `go test ./...` (backend and `scripts/bundlegen`), `vitest run` and the fixture tests of the release history checks (`scripts/test-release-history.sh`, part of `make test-release-tools`) |
| `make lint` | gofmt check, `go vet` (backend and `scripts/bundlegen`), `svelte-check` (TypeScript and Svelte type check) |
| `make fuzz` | native Go fuzzing of the os-release parser, the device-tree compatible parser, the nine metrics parsers (`/proc/stat`, `/proc/meminfo`, `fib_trie`, `if_inet6`, `mountinfo`, `route`, and since task N0 the default rows of `route` and `ipv6_route` and `resolv.conf`; the CI step runs the first six, the seeds of all nine run as ordinary tests), the password-hash (PHC) parser, the update helper's decoders (`FuzzDecodeRequest`, `FuzzDecodeActivate` with the grant of protocol 3, `FuzzDecodeAck`, `FuzzDecodeState`, and since TR1b-1 the reader of a grant file, `FuzzParseGrantDeadline`), its health-body reader (`FuzzHealthzBody`), its reader of the `lan` member of `/healthz` (`FuzzParseLANReport`) and unit lint (`FuzzUnitLint`, G6.10 step a), the privilege broker's request decoder, result decoder, `show` parser, unit-name rule and reader of the helper's state (`FuzzDecodeRequest`, `FuzzDecodeResult`, `FuzzParseShow`, `FuzzUnitName`, `FuzzHelperPhase` in `cmd/oarfish-broker`, G7.2, TR1b-2), the worker's request reader (`FuzzReadRequest` in `cmd/oarfish-worker`, TR1b-2), the service's parsers of the two `systemctl` read shapes and its copy of the unit-name rule (`FuzzParseListUnits`, `FuzzParseListUnitFiles` in `internal/services`, `FuzzValid` in `internal/unitname`, G7.4), the update service's readers of the helper answer, the GitHub release list and the release notes (`FuzzHelperResponse`, `FuzzReleaseList`, `FuzzPlainNotes`) and the five release-verification targets (`FuzzParseSignature`, `FuzzParseChecksums`, `FuzzParseManifest`, `FuzzVersion`, `FuzzInspectTar`), 28 targets, `FUZZTIME=10s` each (CI runs 5 s each of the 23 targets before G7.4; the three of G7.4 run in `make fuzz` only, because G7.4 does not change the workflows, and their seeds run in `make test`; the seed corpora, committed in `testdata/fuzz/`, also run in `make test`; `FUZZTIME=60s make fuzz` is the length asked for at the review of G6.5). Since TR1c-1 it also runs `FuzzDecode` (settings file), `FuzzRead` (LAN address reader) and `FuzzDecodeRemembered` (certificate memory), and CI runs these three and the broker's `FuzzDecodeResult`. Since TR1c-2 it also runs `FuzzParseDeviceCookie` and `FuzzParseDeviceKey` (`internal/auth`), and CI runs them and the targets that were in the Makefile but not in the CI step (`FuzzReadRequest`, `FuzzParseGrantDeadline`, `FuzzDecodeAdminAnswer`, `FuzzParseListUnits`, `FuzzParseListUnitFiles`). Since G8.1 it also runs `FuzzDecode` of the plugin manifest decoder (`internal/plugin/manifest`); its seeds run in `make test`, CI does not fuzz it because G8.1 does not change the workflows |
| `make bench-arm64` | cross-builds the Argon2id benchmark test binary for linux/arm64 to `build/bench/oarfish-auth-bench.test` (git-ignored, never part of a release); the commands for the device are in [`AUTH.md`](AUTH.md#measurements-and-checks-on-the-device) |
| `make build` | frontend production build, then host binary `bin/oarfish` with the frontend embedded |
| `make build-arm64` | same, cross-compiled with `CGO_ENABLED=0 GOOS=linux GOARCH=arm64` to `bin/oarfish-linux-arm64` |
| `make build-helper` | `scripts/build-helper.sh --twice`: cross-builds the update helper stub to `bin/oarfish-update-helper-linux-arm64` with the flags of the main binary and fails unless two builds from an empty Go cache are identical. The helper is part of the default (components) bundle since G6.3b; this target builds the standalone file ([`ARCHITECTURE.md`](ARCHITECTURE.md#the-update-helper-stub-gate-g6-step-g63a)) |
| `make test-helper` | `go vet` (host, linux/arm64, linux/amd64 and the `faulthooks` test build) and `go test -race -count=1` for `cmd/oarfish-update-helper` and `internal/trustkey`, then the fault-hook tests with `-tags faulthooks` (the helper's tests include the crash sweep and take about a minute under `-race`) |
| `make check-helper` | `test-helper`, `build-helper`, the check that the helper's bytes do not depend on the release version (`scripts/check-helper-independent.sh`), the key copy check, the check that the release helper has no fault hooks, the unit check and its mutation self-test: what the CI jobs for the helper run, except `systemd-analyze` and the qemu smoke test, which need Linux |
| `make build-broker` | `scripts/build-broker.sh --twice`: cross-builds the privilege broker (ADR 0011) to `bin/oarfish-broker-linux-arm64` with the flags of the helper (no `-X` flag) and fails unless two builds from an empty Go cache are identical. The broker is part of the components bundle since G7.3a and linked by the installer since G7.3b |
| `make test-broker` | `go vet` (host, linux/arm64, linux/amd64) and `go test -race -count=1` for `cmd/oarfish-broker` (class C tests against a fake `systemctl` and a fake root; ADR 0011 B9, A4) |
| `make check-broker` | `test-broker`, `build-broker`, the check that the broker's bytes do not depend on the release version (`scripts/check-broker-independent.sh`), the unit check and its mutation self-test. The broker has no build tag and no fault hooks, so there is no hook check. What the CI job `broker` runs, except `systemd-analyze`, which needs Linux |
| `make release-bundle` | frontend build, then `scripts/release-bundle.sh`: unsigned `dist/release/oarfish_<version>_linux_arm64.tar.gz` and `manifest.json`, the same script CI and the release workflow use |
| `make check-release-history` | the two release checks against `dist/release` (run `make release-bundle` first, and `git fetch --tags`): `scripts/check-component-history.sh` (D-C92, no older component set; downloads the manifests of the earlier releases anonymously) and `scripts/check-unit-forms.sh` (the two-step rule: the units against the unit lint of the preceding release's helper, built offline from the repository history), both with `--exceptions release/release-exceptions.txt`. The release workflow runs the same before signing ([`RELEASING.md`](RELEASING.md#release-checks-d-c92-and-the-two-step-rule)) |
| `make test-release-history` | `scripts/test-release-history.sh`: the fixture tests of the two shell checks (throwaway git repositories, fake manifests and a fake helper package; nothing is downloaded except one attempt against a closed local port, which must fail). The rule of D-C92 itself is tested by `scripts/bundlegen/history_test.go` |
| `make check-reproducible` | builds the bundle twice from scratch (frontend rebuilt, empty Go cache) and compares SHA-256; then checks that the helper, its units and `oarfish.service` do not depend on the release version (D-C80) |
| `make test-relverify-producer` | `TestProducerCompatibility` with `OARFISH_RELVERIFY_PRODUCER=1`: builds `scripts/bundlegen`, makes a legacy and a components release with the real scripts, signs each with a throwaway minisign key and verifies them with `internal/relverify` (needs `bash` and `minisign`; without the variable the test is skipped; the signing job of CI runs it) |
| `make test-signing` | sign, verify and tamper-rejection tests with throwaway keys (needs `minisign`) |
| `make test-installer` | `scripts/test-installer.sh`: the installer against a fake root with a throwaway key, 310 checks on Linux and on macOS (G7.3b; Linux adds the `systemd-analyze` check of the installed layout, macOS the refusal of its LibreSSL) including every refusal and tamper case (needs `minisign` and OpenSSL 3). `OARFISH_TEST_OPENSSL=<path>` selects the OpenSSL, `OARFISH_TEST_SH=<shell>` the shell that runs the installer (default `dash`) |
| `make lint-shell` | shellcheck: `install/install.sh` and the container scripts as POSIX sh at every severity, `scripts/*.sh` at warning level |
| `make clean` | removes `bin/`, `dist/` and the generated frontend build (keeps `dist/.gitkeep`) |

`make release-bundle` also writes the stamped `install.sh` next to the bundle. `make build` injects `Version` (from `git describe`) and `Commit` via `-ldflags`; `bin/oarfish -version` prints them.

## Running without make

```bash
cd frontend && npm ci && npm run build   # writes backend/internal/web/dist
cd ../backend && go run ./cmd/oarfish      # http://127.0.0.1:8484
```

## Working on the backend only

`go vet`, `go test` and `go build` work without a frontend build, because `backend/internal/web/dist/.gitkeep` is tracked. UI requests then return `503`.

## Detection code and its tests (Gate G4)

`backend/internal/platform/` is read-only detection ([`DETECTION.md`](DETECTION.md)). Working on it:

- Detection takes an `fs.FS`. Tests give it a fixture directory from `backend/internal/platform/testdata/` (synthetic, see its README) or an in-memory `fstest.MapFS` built with `platformtest.Clone`. Never read an absolute path in detection code; only `platform/source` touches the host.
- `platformtest.Recording` records which files a detector opens. `TestDetectionOpensOnlyAllowListedFiles` is the list of files detection may read; adding a new file is a privacy decision and needs a line in that list and in `DETECTION.md`.
- `architecture_test.go` checks the import graph of the detection packages. It parses imports with `go/parser`; it needs no network and no `go list`.
- Fixtures must stay synthetic: no serial numbers, MAC addresses, machine ids, host names, user names or IP addresses (`TestFixturesContainNoPrivateData`). Tests that need such values create them in memory.
- UI texts for values coming from the API must be added to `frontend/src/lib/locales/de.ts` and `en.ts`; `TestEveryAPIValueHasATranslation` (backend) and `i18n.test.ts` (frontend) check that.
- `TestTraceabilityTableIsComplete` checks the requirement-to-test table in `DETECTION.md`. When you rename a test, update the table.

## Metrics code and its tests (Gate G5)

`backend/internal/metrics/` is the live dashboard's backend ([`DASHBOARD.md`](DASHBOARD.md)). Working on it:

- Like detection, it takes an `fs.FS`, never an absolute path. Tests use the synthetic trees in `backend/internal/metrics/testdata/` (see its README) through `metricstest.Fixture`, or `metricstest.NewLive` for a copy that a test can change while a sampler reads it. Hostile content that would be large (huge files, thousands of mounts, sensors and interfaces) is generated in memory, not committed.
- The sampler takes a `Clock`. `metricstest.Clock` (and the equivalent in the package's own tests) fires timers only when the test advances it, so tests never wait. A test that expects *no* timer or goroutine checks `Pending()` and the goroutine count.
- `TestMetricsOpenOnlyAllowListedFiles` (`internal/platform/privacy_test.go`) is the list of files the collector may open. Adding a file is a privacy decision and needs a line in that list and in `DASHBOARD.md`. The hardware address of an interface stays off it.
- `TestFixturesContainNoPrivateData` allows exactly two things in the metrics fixtures: the host name `oarfish-test` and IP addresses from the documentation ranges (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`). Link-local and loopback IPv6 lines are added in memory by the tests that need them.
- New parsers go in `metrics/parse` (pure, bounded, fuzzed). Add a `Fuzz` target, add it to `make fuzz` and to the CI step. `architecture_test.go` checks that `parse` touches nothing, that only `statfs.go` makes a system call, and that no product code imports `os/exec`.
- Task N0 added `/proc/net/ipv6_route` and `/etc/resolv.conf` to the allow-list (ADR 0008, amendment "N0 as implemented"). The fixtures hold documentation addresses only; the loopback stub and link-local next hops are inline inputs of `parse/routing_test.go` and `routing_test.go`. The private-data scanner accepts 32 zeros (the address `::` as `ipv6_route` prints it), nothing else.
- Tasks N1 and ST1 added `/proc/net/wireless`, `/run/systemd/resolve/resolv.conf`, the link `/sys/dev/block/<major>:<minor>` and `/sys/block/<disk>/removable` (ADR 0008, amendment "N1 and ST1 as implemented"). The fixture `ubuntu-stub` has the resolver stub `127.0.0.53` in `etc/resolv.conf`, the one exception `TestFixturesContainNoPrivateData` allows besides the documentation ranges. The on-disk fixtures hold no symbolic links (every copy of them reads plain files); tests add the sysfs links in memory (`storage_test.go`, `TestMetricsOpenOnlyAllowListedFiles`).
- Alert thresholds are constants in `internal/metrics/alerts.go`; a new alert needs translation keys in `AlertKeys()`, both locale files, a row in `DASHBOARD.md`, and table-driven tests at every threshold edge.
- `TestDashboardTraceabilityTableIsComplete` checks the requirement-to-test table in `DASHBOARD.md`. When you rename a test, update the table.
- Frontend: `pages/Dashboard.svelte` is driven by `lib/stream.ts` (the `EventSource` lifecycle) and `lib/metrics.ts` (validation and derived values). Tests use `lib/eventsource.fake.ts`, `lib/harness.fake.ts` and `lib/metrics.fixtures.ts`. Appearance goes through the tokens in `styles/tokens.css`: no literal colour in a component (a test checks), a new colour pair goes into `styles/contrast-pairs.ts`, and `docs/UI.md` must list every token, component and state text (`docs.test.ts` checks). How to add a page or a card: [`UI.md`](UI.md#add-a-page). `BenchmarkCollect` gives the work of one sample (`go test -run '^$' -bench Collect ./internal/metrics`).

## Dependencies

- Backend: the standard library and one module, `golang.org/x/crypto` (`v0.58.0`, a released tag), of which the packages `argon2` (for the Argon2id password hash, ADR 0009, E1) and, since PUB1, `bcrypt` (the worker only, for the hash of the extra login, ADR 0030 V6, D-C184) are imported. It brings `golang.org/x/sys` (`v0.49.0`) as a module; the linux/arm64 binary links `argon2` and its `blake2b` and not `x/sys/cpu` (amd64 only). Justification: PBKDF2 from the standard library needs almost no memory and is therefore weaker against GPU attacks, and would need an estimated 1 to 2 s per login on the Pi for comparable cost (ADR 0009, alternatives). Since TR1b-1 the privilege broker links it too, for the verifier of the administration mode (D-C108, ADR 0014 S3); its `TestImports` allows exactly `argon2`, `blake2b` and `x/sys/cpu`. `TestArchitectureOnlyArgon2FromXCrypto` fails on any other third-party import in the service, and a CI step lists the non-standard packages of the linux/arm64 build and runs `go mod verify`. No vendoring: `go.sum` pins the hashes, release builds use `GOFLAGS=-mod=readonly`, and `govulncheck` and the SBOM job see the module.
- Frontend (all dev dependencies, pinned exactly in `package.json`, locked in `package-lock.json`): `svelte`, `vite`, `@sveltejs/vite-plugin-svelte`, `typescript`, `svelte-check`, `@tsconfig/svelte`, `vitest`, `jsdom`, `@testing-library/svelte`, `@types/node`, `qrcode-generator`. They are build and test tooling and do not ship to the device, except the Svelte runtime and `qrcode-generator` (the QR code of the second factor, ADR 0024; no dependencies of its own), which are bundled into the frontend.

Adding a dependency should be justified in the change that adds it.

`THIRD_PARTY_NOTICES.txt` (repository root, shipped in the release bundle) holds the verbatim licence texts of the third-party code that ends up inside the binary: the Svelte runtime and a small Vite helper in the frontend bundle, the Go standard library, and `golang.org/x/crypto` (argon2, blake2b; copied from the module's `LICENSE`, which is identical to that of `golang.org/x/sys`). The production build strips source comments, so the licence notices do not survive in the minified JavaScript. When `svelte` or `vite` is upgraded or a new dependency ships code into the bundle, update the file from the packages' licence files; do not type holder names by hand.

## CI

`.github/workflows/ci.yml` runs on pull requests and pushes to `main`, and is also called by the release workflow (`workflow_call`):

1. **backend**: gofmt, `go vet`, `go test -race`, an explicit vet, build (linux/arm64 and linux/amd64) and `-race -count=1` test of the update helper stub, a 5-second fuzz run of each detection, metrics, password-hash and update-helper request parser and of the update helper's unit lint, plus gofmt, vet and test for `scripts/bundlegen` and a check that both modules declare the same Go version (the 5-second fuzz runs include the five targets of `internal/relverify` and, since task C1, the three parsers of task N0: default route IPv4 and IPv6, `resolv.conf`)
2. **frontend**: `npm ci`, `svelte-check`, `vitest`, `vite build`, upload of the built assets
3. **build** (needs both): host build; the ARM64 release bundle via `scripts/release-bundle.sh`; aarch64 ELF check; the update helper stub built reproducibly (`scripts/build-helper.sh --twice`, not part of the bundle); size budgets (below, the helper's size is only reported); ARM64 smoke test under `qemu-user`, which also checks that the helper's `recover` exits 0 and its `serve` without socket activation exits non-zero
4. **reproducibility**: `scripts/check-reproducible.sh --rebuild-frontend`, which also runs `scripts/check-helper-independent.sh` and `scripts/check-broker-independent.sh` and compares the ten compared files (the eight and, since TR1b-2, `oarfish-worker` and `catalogue.json`) of a bundle of another version (D-C80, ADR 0010 A20)
5. **signing**: installs the pinned minisign and runs `scripts/test-signing.sh` (positive cases plus rejection cases for tampering, wrong key, replay and wrong signature format, including a tampered, replaced or wrongly stamped `install.sh`; throwaway keys only), then `make test-relverify-producer` (the release verification package accepts what `bundlegen` produces, in both bundle shapes, signed with a throwaway key), then `scripts/test-release-history.sh` (the fixture tests of the release history checks, R-check)
6. **installer**: shellcheck, the check that `install.sh` embeds the committed release key, `systemd-analyze verify` of the unit, and `scripts/test-installer.sh` twice (installer run by `dash`, then by `bash`) with the runner's OpenSSL 3.0
7. **installer-containers** (matrix `debian:12`, `debian:13`, `ubuntu:24.04`; `debian:13` since task C1, because the reference device runs Debian 13): builds the real release bundle, signs it with a throwaway key, and runs the test copy of the installer end to end in a plain **arm64** container under qemu-user (`scripts/test-installer-container.sh`). The job summary lists which tools the minimal image already had. There is no systemd in the container: a stand-in starts the binary as the `oarfish` user. This is not a Raspberry Pi OS or Ubuntu Server test
8. **helper-units**: the embedded roots equal `release/oarfish-roots.pub`, `scripts/check-units.sh` (and its mutation self-test), and `scripts/verify-units.sh` (`systemd-analyze verify` of the three units and of the boot transaction of `multi-user.target` against a temporary root, plus `systemd-analyze security --offline` printed for information, no threshold). Since G7.2 both scripts also cover the two privilege-broker units (ADR 0011 B8); the boot transaction includes the wants link of the broker socket
9. **broker** (G7.2; the job name still says "not shipped": the broker is in the bundle since G7.3a and in every release since `v0.1.0-alpha.13`): `make check-broker` (vet for three targets, tests with `-race`, two clean builds, two builds with different `VERSION` and `COMMIT`, unit texts and their mutation test), the broker's process tests again with `-v`, a 5-second fuzz run of each broker fuzz target, and `scripts/verify-units.sh --cycle-self-test` (the boot-transaction check must fail on an ordering cycle injected through the broker socket)
10. **security** (ORB-SEC-009, SOLL): `govulncheck` (pinned), `npm audit --audit-level=high`, and a trial SBOM generation

`.github/workflows/release.yml` (tag `v*`, or manual dry run) is described in [`RELEASING.md`](RELEASING.md). Its job `build` runs `scripts/check-component-history.sh` and `scripts/check-unit-forms.sh` after the bundle is built and before anything is signed, also in a dry run (R-check); it checks out with `fetch-depth: 0`, which the two checks need for the tags.

### Release scripts (`scripts/`)

| Script | Role |
|---|---|
| `release-bundle.sh` | the one place that builds and packages the bundle |
| `bundlegen/` | stdlib-only Go: writes tar.gz, `manifest.json`, `checksums.txt`; `check` validates a release directory; `history` is the rule of D-C92 (`history.go`). Own module so it can be tested and cannot leak into the product binary |
| `check-component-history.sh` | D-C92, path A: lists the earlier release tags (creation order), downloads their `manifest.json` anonymously and runs `bundlegen history`; fails closed on a read failure |
| `check-unit-forms.sh` | the two-step rule: extracts `backend/` at the preceding release tag, adds one test that runs that helper's `lintUnit` over the unit files of the bundle, and runs it offline with this repository's Go toolchain |
| `test-release-history.sh` | fixture tests of the two scripts above |
| `make-checksums.sh`, `make-sbom.sh` | `checksums.txt` for all release files; CycloneDX SBOMs |
| `sign-release.sh`, `verify-release.sh`, `test-signing.sh`, `install-minisign.sh` | signing (ADR 0005); since TR1a `verify-release.sh DIR ROOTS` checks the key list with the roots first (ADR 0013) |
| `sign-dry-run.sh`, `make-test-release.sh` | the dry run's signing path, and a release of the commit, with throwaway roots, key list, release key and component key only (`throwaway_*` in `lib.sh`) |
| `build-component-set.sh` | builds the component set (helper, broker, worker, their units, `catalogue.json`) into a directory and prints its set hash, or with `--number N` the line `component-set N <hash>` to sign (the owner's procedure in `RELEASING.md`) |
| `check-release-keys.sh` | the release-key check of the release workflow: roots in `install.sh`, the key list of `release/keys/` with two roots and the installer's minimum, the floor, the set signature and its number; `--dry-run` reports a missing list or an unsigned set instead of failing |
| `stamp-installer.sh` | writes `install.sh` for a release: `install/install.sh` with the one line `OARFISH_STAMPED_VERSION='@@OARFISH_VERSION@@'` replaced by the version. Deterministic, replaces exactly one line |
| `check-installer-key.sh` | `install.sh` must embed the roots of `release/oarfish-roots.pub` (run in CI and in the release `sign` job) |
| `check-helper-hooks.sh` | the release helper contains none of the strings of the fault hooks, and a build with the tag `faulthooks` contains all of them (so the check can fail); `make check-helper` runs it on the built helper |
| `check-helper-key.sh` | the embedded copy of the roots (`trustkey/oarfish-roots.pub`) must be byte-identical to `release/oarfish-roots.pub` (run in CI) |
| `check-units.sh` | the three update-helper units (the helper service has `IPAddressAllow=` for loopback and the private ranges of ADR 0012 N1, the recover unit loopback only) and the two privilege-broker units (every line of ADR 0011 B8; no writable path, directory, `Before=`, `OnFailure=`, `IPAddressAllow=` or `[Install]` in the broker service, no ordering in the broker socket) keep the directives of ADR 0010 U2/U10/A1 and gain no forbidden one (dependencies, `Environment=`, extra `Exec*`, any mention of `oarfish.service` except the recover unit's `Before=`; the recover unit keeps `DefaultDependencies=no` and `After=local-fs.target`); `--self-test` removes, changes and adds lines in a copy and requires the check to fail every time |
| `verify-units.sh` | `systemd-analyze verify` of those units against a temporary root that holds the paths they name, then of `multi-user.target` with the wants links of the installer and the wants link of the broker socket, which fails on an ordering cycle (ADR 0010 A14, ADR 0011 B8); prints `systemd-analyze security --offline` for the helper, recover and broker services for information; `--cycle-self-test` injects an ordering cycle through the broker socket into a copy and requires the check to fail (needs `systemd-analyze`, so Linux) |
| `build-helper.sh` | builds the update helper for linux/arm64 with the flags of the main binary except its `-X` flags (the helper carries no release version, D-C80); `--twice` checks that the build is reproducible |
| `build-broker.sh` | builds the privilege broker for linux/arm64 with the flags of the helper (the broker carries no release version, D-C80 applied to it; D-C89); `--twice` checks that the build is reproducible |
| `build-worker.sh` | builds the worker program (`cmd/oarfish-worker`, ADR 0014 A4) for linux/arm64 with the flags of the broker (no `-X` flag, standard library only); `--twice` checks that the build is reproducible. `build-component-set.sh` calls it and copies `install/catalogue.json` (the readable form of the broker's operation table; `go test ./cmd/oarfish-broker -run TestCatalogueFileEqualsCode -update-catalogue` rewrites it) |
| `check-broker-independent.sh` | builds the broker with two different `VERSION` and `COMMIT` values and fails unless both builds are identical |
| `check-helper-independent.sh` | builds the helper with two different `VERSION` and `COMMIT` values and fails unless both builds are identical (D-C80) |
| `make-test-installer.sh` | test copy of `install.sh` with a throwaway key; the production script has no way to swap its key, so tests need a copy. Never published |
| `test-installer.sh` | installer tests against a fake root |
| `test-installer-container.sh`, `installer-container/` | installer end to end in an arm64 container under qemu |
| `check-budgets.sh` | enforces and reports the size budgets; with a second argument it also reports the update helper's size (no budget of its own; the bundle has carried one since G6.3b) |
| `smoke-test-arm64.sh` | extracts the bundle, starts the binary, checks `/healthz` and `/`; with a second argument also runs the update helper stub (`recover` on a machine without `/var/lib/oarfish-update` exits 1 with its fixed message, `serve` without socket activation exits 1, an unknown subcommand exits 2) |
| `check-reproducible.sh` | double build and SHA-256 comparison, then the helper and broker checks (`check-helper-independent.sh`, `check-broker-independent.sh`) and a bundle of another version whose compared component files (ADR 0010 A20; ten since TR1b-2) must be identical |

### Size budgets

`scripts/check-budgets.sh` fails the job and writes a table to the job summary when:

- the release bundle exceeds 35,000,000 bytes (ORB-NFR-005, SOLL, enforced by decision of Gate G2), or
- the initial frontend (`index.html` plus the scripts and stylesheets it references, each `gzip -9`) exceeds 750,000 bytes (ORB-NFR-006, SOLL, enforced as above), or
- `install.sh` next to the bundle exceeds 80,000 bytes (Gate G3: the installer must stay small enough to read before running it as root; 50,000 bytes until D-C89 item 1).

Limits use decimal units, the stricter reading of "MB" and "KB".

### Supply chain status (SOLL items marked)

| Item | Status |
|---|---|
| Actions pinned to commit SHAs (ORB-SEC-008, MUST) | done; no third-party action is added beyond checkout, setup-go, setup-node, upload/download-artifact |
| Minimal `permissions` (MUST) | `contents: read` everywhere; `contents: write` only in the `publish` job |
| `govulncheck`, `npm audit` (ORB-SEC-009, SOLL) | in CI, pinned `govulncheck@v1.9.0`; results depend on the live vulnerability databases, so a green run can turn red without a code change |
| SBOM per release (ORB-SEC-009, SOLL) | `cyclonedx-gomod` v1.12.0 for the Go side, `npm sbom` for the frontend. Gaps: two files instead of one merged SBOM; the frontend SBOM lists all packages from the lockfile (all are devDependencies, only the Svelte runtime ships inside the JS) without separating build tooling from shipped code; no SBOM signature beyond `checksums.txt`; no provenance attestation |
| Third-party tools fetched in CI | minisign (version and SHA-256 pinned), `govulncheck` and `cyclonedx-gomod` (version pinned, verified by the Go checksum database, not hash-pinned in this repository), `qemu-user` from the Ubuntu archive (version follows the runner image) |

Rules for editing workflows:

- Pin every third-party action to a full commit SHA with the version as a comment (ORB-SEC-008).
- Keep `permissions` minimal.
- Never add SSH keys, device hostnames, Tailscale access, or a self-hosted runner (ADR 0003).

## Local-only information

The standing rules for the implementation agent are tracked in [`AGENT_RULES.md`](AGENT_RULES.md) (D-C79); gate prompts, hand-over notes, package manifests and device notes stay outside the repository (D-C65). The entry file of the development tool is local and untracked, listed in `.git/info/exclude`, and only points to `AGENT_RULES.md`. Device hostnames, usernames, endpoints and credentials belong in an untracked `*.local.md` file (git-ignored) or an untracked `.env`. Never copy such values into a tracked file, a commit message or a pull request text.

## The installer and its tests

`install/install.sh` is POSIX `sh` (checked with `shellcheck -s sh`, run by `dash` in the tests), `set -eu`, no bashisms. It is a release artifact: the release build copies it and writes the version into the stamped line. A copy without a stamped version refuses to run without `--version`.

The tests need to run the installer without root, without systemd and without the network. That works through one switch: when the environment variable `OARFISH_TEST_ROOT` is set, every path lives below that directory, root and a running systemd are not required, and these variables are honoured: `OARFISH_RELEASE_BASE_URL` (a `file://` URL), `OARFISH_OPENSSL`, `OARFISH_SYSTEMCTL`, `OARFISH_HEALTH_URL`, `OARFISH_HEALTH_TIMEOUT`, `OARFISH_HEALTHCHECK=skip`, and `OARFISH_TEST_USERS=1` (do the user and ownership steps as if root, which the tests combine with stub `useradd`, `userdel`, `getent`, `id` and `chown` on `PATH`). Since G6.3b `OARFISH_LOCK_WAIT` (seconds to wait for the lock) and `OARFISH_TEST_ROOT_UID`/`OARFISH_TEST_ROOT_GID` (the ids that stand for root when the owner of `/var/lib/oarfish-update` is checked, default: the caller's) are honoured too. Without `OARFISH_TEST_ROOT` all of them are ignored, so a production run cannot be redirected by the environment, and it cannot swap its signing key at all (tests use a copy with another key). Only run the test hooks against a scratch directory.

The tests of the components shape (`scripts/test-installer.sh`, section "Components shape") use a stub `systemctl` that keeps state per unit, refuses to start or restart the helper socket while the helper service is "active" (as ADR 0010 A9 describes systemd) and can hold `daemon-reload` open so that a second installer meets the lock of a running one. A host without util-linux `flock` (macOS) gets a small perl stand-in with the same `flock -x -w SECONDS FD` interface; it needs a real OpenSSL 3 (`OARFISH_TEST_OPENSSL`). `scripts/verify-units.sh --installed ROOT` runs `systemd-analyze verify` on the installed link layout of such a root; the test calls it when `systemd-analyze` exists (CI), and skips it with a message otherwise.

The installer must stay under 80,000 bytes (`scripts/check-budgets.sh`, G3). The limit is 80,000 bytes since D-C89 item 1 (it was 50,000); raising it again needs an owner decision.

Rules when changing the installer: keep it dependency-light (only tools Raspberry Pi OS Lite and Ubuntu Server carry), keep every check before the first change to the system, keep the negative control, add a test for every new refusal, and keep the file under the size budget.

## LAN transport code and its tests (TR1c-1)

`internal/settings`, `internal/lanaddr`, `internal/tlscert` and in `internal/server` `listener.go`, `gate.go`, `lan.go` ([ADR 0012 A3](adr/0012-lan-access-https.md#amendment-a3-tr1c-1-as-implemented)). Working on them:

- No test binds a real LAN address. `lanaddr` reads an injected `fs.FS` (a `fstest.MapFS` of the files under `proc/` and `sys/`); the supervisor takes an injected `Listen`, and the tests hand out sockets on loopback while the code believes it bound `192.168.0.7`. Addresses in tests are documentation or private example addresses, names are fake.
- The tests of the Host, Origin, cookie, `/healthz` and `/readyz` rules are tables (`lan_n5_test.go`); a new rule is a new row. A fake listener with chosen source addresses tests the gate and the handshake limits without a network (`lan_conn_test.go`).
- `OARFISH_MEASURE=1 go test -run '^TestLANMeasure$' -v ./internal/server` prints the memory with 16 and 64 idle TLS connections and the CPU time per handshake of a server in a child process. The numbers are those of the machine it runs on.
- The build date for the clock rule of the certificate is `version.BuildTime` (the commit time, set by `make` and `scripts/release-bundle.sh`); a plain `go build` uses the floor date in `internal/version`.

## Access-control code and its tests (Gate G5.1)

`backend/internal/auth/` and `backend/internal/audit/` ([`AUTH.md`](AUTH.md)). Working on them:

- Time comes from `internal/clock`. Tests use `clocktest.Fake`, whose timers run inside `Advance`; a test that expects no background work checks `Pending() == 0` (no session, no unwritten audit entry, no timer).
- Tests use cheap Argon2 parameters (`auth.NewHasherWithParams`); `TestProductionParametersAreTheADRValues` checks the real ones and runs one real hash (skipped with `-short`).
- Credentials in tests are synthetic sentinels (`Sentinel-Pw-…`); `TestRedactionOfSecrets` searches the audit file, the journal messages and every response body for them and for the tokens. Add any new secret-carrying field to that test.
- Server tests use `newRequest` (Host `127.0.0.1:8484`); `httptest.NewRequest`'s default host `example.com` is refused by the Host guard. The read-only API tests run through `signedIn`, a wrapper that adds a session cookie; the access-control matrix (`access_test.go`) talks to the bare handler.
- A new audit action, target or result goes into the closed sets in `audit.go` and the table in `AUTH.md`. A new state-changing route needs an entry in `TestStateChangingRequestsMatrix`.
- `TestAuthTraceabilityTableIsComplete` checks the requirement-to-test table in `AUTH.md`.
- The benchmark: `go test -run '^$' -bench LoginVerify ./internal/auth` on the development machine; `make bench-arm64` for the device.

## Release verification code and its tests (Gate G6, step G6.4)

`backend/internal/relverify` ([`ARCHITECTURE.md`](ARCHITECTURE.md#the-release-verification-package-gate-g6-step-g64)) is not imported by any binary yet. `make test-backend`, `make lint` and the Go job of CI cover it like every other package (`go test -race ./...`); `cd backend && go test -race -count=1 ./internal/relverify` runs just this package. Working on it:

- Every key in a test is a throwaway key derived from a label (`newTestKey`). The embedded release key appears only in `golden_test.go`, which verifies the three public files of the published release `v0.1.0-alpha.6` in `testdata/v0.1.0-alpha.6/` (`testdata/README.md` has their SHA-256 and the URLs they were downloaded from; `TestGoldenFilesMatchRecordedHashes` fails if a copy is edited). The bundle is not committed.
- Test releases are built in memory (`newRelease`, `helpers_test.go`): a manifest as a map that tests edit by path (`setPath`, `delPath`), a real tar.gz, `checksums.txt`, and a signature file of the minisign layout. A test that needs a signature for changed bytes builds it again.
- `signature_test.go` ports the cases of `scripts/test-signing.sh` (tampered file and signature, another key, replay, prehashed `ED`) and adds the container format, every byte of the 74-byte payload flipped, every strict prefix, CRLF and base64 variants. `release_test.go` has mix-and-match and replay. `tar_test.go` has one test per rejected entry type and path form, the size, hash, shape and ELF cases, a decompression bomb and a 24 MiB file with a measured allocation bound (`runtime.MemStats.TotalAlloc`).
- `version_test.go` holds the shared table of accepted and rejected version strings. `TestVersionSyntaxEqualsInstaller` extracts `valid_version` from `install/install.sh`, runs it with `sh` over the table and compares; the table lists exactly where `relverify` is narrower (the 64-character and `..` bounds of ADR 0010 U2). It is skipped if `sh` is missing.
- The fuzz targets run their seeds in `go test`. `go test -run '^$' -fuzz '^FuzzInspectTar$' -fuzztime 60s ./internal/relverify` (in `backend/`) fuzzes one of them. A crash input goes into `testdata/fuzz/<target>/` and stays as a regression test.
- `architecture_test.go` checks the imports (`go list -deps` for linux/arm64, linux/amd64 and the host, and the direct imports against a list), that the source has no goroutine, no package-level variable and no `panic`, that every error code is in the list of ADR 0010 U2 (it reads the ADR), and that every error detail is a string literal.
- `TestProducerCompatibility` needs `OARFISH_RELVERIFY_PRODUCER=1`; see `make test-relverify-producer` above.
- A new error code needs the ADR first. A new file in the bundle needs the allow-list in `layout.go`, `scripts/bundlegen` and the installer to change together.

## Update helper core and its tests (Gate G6, step G6.5)

The helper core ([`ARCHITECTURE.md`](ARCHITECTURE.md#the-update-helper-core-gate-g6-step-g65)) is privileged code and is tested harder than the rest. **At the time of this step none of it had run on a device (the G6.9 device run later observed it on one device, see [`UPDATE.md`](UPDATE.md#results-on-the-reference-device)).** From `backend/`:

- `go test -race -count=1 ./cmd/oarfish-update-helper` runs everything (about a minute under `-race`; the crash sweep is the longest part). `-short` skips the test that stages a bundle of more than 32 MiB. The Linux-only parts (`CLOCK_BOOTTIME`, `SO_PEERCRED`) run on the Linux CI job; on a Mac, `GOOS=linux GOARCH=arm64 go vet ./cmd/oarfish-update-helper` at least compiles them.
- Fuzz: `go test -run '^$' -fuzz '^FuzzDecodeRequest$' -fuzztime 60s ./cmd/oarfish-update-helper`, the same for `FuzzDecodeState`; `make fuzz FUZZTIME=60s` runs these and all other targets. Seeds are in `cmd/oarfish-update-helper/testdata/fuzz/`.
- The crash sweep (`crash_test.go`) runs a scenario once to count its mutating file system calls, then for every k twice: once with "error at k" (that call fails) and once with "stop at k" (nothing is executed from k on, which simulates power loss). After each run it checks that `current` is unchanged, `releases/<version>` is absent or the fully verified tree, `state.json` parses, nothing outside the write-target table changed, and that the staging recovery leaves a clean, usable system. `sweepCrashes` takes a `crashScenario`, so G6.6 can add the activation phases to it.
- The file system seam: `fsfake_test.go` has `testFS`, which records every mutating call and can fail or stop at the k-th, or run a hook before each call (to pause a request, to change a file at a chosen instant, to fail a call by predicate). `TestNoMutationOutsideFsops` scans the sources.
- `tenv` (`env_test.go`) builds a complete environment in temporary directories: an installed release `1.0.0` with a component set, a state directory, a cache, a throwaway key, and fake clocks (`uptime`, `mono`). Releases come from `fixture_test.go` (a small copy of the builder in `internal/relverify`'s tests: throwaway Ed25519 key, minisign legacy signature, both bundle shapes, hostile variants). Requests go to `tenv.request` or over a socket (`serveEnv`).
- Three seams exist in the code for tests and are `nil` in production: `handler.wrapFS` (replace the file system), `handler.onChunk` (run between two chunks of a copy, used to grow, shorten or replace a cache file at an exact point) and the package variable `hookAfterLstat` of `openreg.go` (run between the `Lstat` and the open of a file, used to swap a name for a FIFO, a link or another file at that instant). A swap test must not assume that a replacement has another inode: on ext4 a file created right after a removal usually gets the inode of the removed one, on APFS it usually does not, and the same-file check cannot see the difference. `TestCacheFileSwappedBetweenLstatAndOpen` therefore keeps the original alive (renamed to a side name) and checks that the identity differs before it expects `not_found`; `TestCacheFileSwappedForOtherContent` swaps by remove and create and asserts only that the other bytes are never staged (the verification of the bytes read is the integrity boundary, the `Lstat` and same-file checks are defence in depth); `TestCacheLinkToTheCheckedFileIsAccepted` documents that a link to the very file that was checked is accepted by design. Everything else the tests replace (clocks, ids, free space) is a field of `handler`.
- **The helper carries no release version** (D-C80, ADR 0010 A13). `stage` answers `installer_required` when the helper's bytes differ from the installed one, so nothing in the helper may depend on the release version or the commit: it does not import `internal/version` (`TestImports` forbids it), `helper_version` is the constant `helperID` (`"protocol-1"`, kept equal to `protocolMax` by `TestHelperID`), and `scripts/build-helper.sh` passes no `-X` flag. Tests use `helperID` and no release version for the helper. Check it with `scripts/check-helper-independent.sh` (part of `make check-helper`); `make check-reproducible` also compares the five files across two bundles of different versions. A change of the helper code, a package it links, the Go version or a unit text changes the bytes and needs the installer until G6.10; that is intended.
- A change to a privileged function should be tried against the tests by hand first: break it on purpose (drop `O_NONBLOCK`, skip the `Lstat`, skip a `fsync`, skip the lock release on one path, accept another uid) and check that a test fails. The fault-injection run of G6.5 (more than 30 deliberate faults, one at a time) was reported at the review and is not kept in the repository.

## Update helper activation and its tests (Gate G6, step G6.6)

The transaction, the health check, the rollback and the recovery ([`ARCHITECTURE.md`](ARCHITECTURE.md#the-release-transaction-and-the-recovery-gate-g6-step-g66)) are privileged code. **At the time of this step none of it had run on a device (observed on one device in G6.9, see [`UPDATE.md`](UPDATE.md#results-on-the-reference-device)); the tests use a fake `systemctl`, a fake health client and a fake clock, and what they prove is the order of the writes and calls and the invariant of U7, not the behaviour of systemd.**

- `txnenv_test.go` is the harness: `fakeSystemd` knows which release `current` names and behaves per version (`bOK`, `bCrash`, `bHang`, `bWrongVersion`, `bNoVersion`, `bLoop`, `bNeverUp`); its `sleep` advances the fake clocks, so the 45 s deadline costs nothing. `faultGate` numbers every mutating file system call and every `systemctl` call of a run.
- `crashsweep_test.go` runs a scenario once to count the numbered calls and then, for every k, once with "error at k" and once with "stop at k". After each run it checks the invariant of U7 on the disk (`current` names a complete release with the bytes of that version; no directory under a version name is incomplete; `state.json` parses), then runs the next start (`recover` after "stop", the start-up recovery of `serve` after "error") and checks it again: a clean tree, `current` on the new version only after a committed update, and that a second recovery changes nothing. Scenarios: activate with success, activate with a rollback, `recover` from `verifying`, `switching` and `rolling_back`, the live recovery, pruning, and a staged release at boot. `recover_test.go` has one test per row of the U7 table.
- `TestLinuxRecoverSubcommandAsAProcess` and its sibling re-execute the test binary (`os.Args[0]`) and run the real `recover` subcommand with real `flock`, links and renames; they exist only in `*_linux_test.go`, so the CI log (`go test -v`) names them.
- Fuzz: `FuzzDecodeActivate` and `FuzzDecodeAck` (and `FuzzDecodeRequest`, which now covers all five ops): `go test -run '^$' -fuzz '^FuzzDecodeActivate$' -fuzztime 60s ./cmd/oarfish-update-helper`. Both are in the helper list of `make fuzz` and of the CI fuzz step.
- Fault hooks: `go test -tags faulthooks -run '^TestFaultHooks' ./cmd/oarfish-update-helper` (part of `make test-helper`). See "The test build of the update helper" below.
- Cross-building the Linux tests on a Mac for a VM: `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o ../bin/linux-tests/helper.test ./cmd/oarfish-update-helper`, then run it by its absolute path (the activation and recovery tests start the binary through `os.Args[0]`).
- A change to a privileged function should be tried against the tests by hand first (the 60 deliberate faults of G6.6 were reported at the review and are not kept in the repository).

## The unit lint and its tests (Gate G6, step G6.10a)

The unit lint (ADR 0010 U15 rule 3 and amendment A15, [`UPDATE.md`](UPDATE.md#what-is-checked-and-in-which-order)) is `unitlint.go` (the parser, the one function `lintUnit` and the call from `stage`) and `unitrules.go` (the compiled-in tables: the accepted forms of the three helper units and the baseline and extras of `oarfish.service`). **At the time of this step none of it had run on a device (F25 was observed on one device in the G6.10 closeout, class T, see [`UPDATE.md`](UPDATE.md#phase-6-class-t)).** From `backend/`:

- `go test -race -count=1 -run 'Lint|Unit|Service' ./cmd/oarfish-update-helper` runs its tests (`unitlint_test.go`). They read the four unit files of `install/` from the repository (`../../../install/`), so they need the source tree.
- `TestInstallUnitsPassTheLint` and `TestInstallUnitsAreTheFirstForms`: every unit in `install/` passes, and each helper unit normalises to the first accepted form of its list. `TestServiceRulesMatchTheInstallUnit`: the baseline of the table is the set of directives of `install/oarfish.service` minus the named extras. A change of a unit in `install/` without the matching change of the tables fails here, and a change of the tables is the two-step rule of [`RELEASING.md`](RELEASING.md#release-procedure), with an ADR amendment or a decision.
- `TestLintParsing` (one rejected case per forbidden construct, for each of the four units), `TestLintHelperUnits` (every line of a form removed, changed, reordered; added directives; accepted comments, `Description=` and `Documentation=`), `TestLintServiceBaseline` (every baseline directive removed, changed and moved to another section; the weakened values; the `ExecStart` shapes), `TestLintServiceUnlistedDirectives`, `TestLintServiceExtras` (each extra at and outside its bounds), `TestLintReasonsAreClosed`.
- `TestStageUnitRejected`, `TestStageUnitLintOrder` and `TestLintJournalLineShape` run `stage` with signed bundles: a bad unit answers `unit_rejected`, nothing is left behind, the journal names the unit and the reason and nothing of the text. `TestRedaction` has a flow for it.
- The fixtures of the other helper tests (`fixture_test.go`: `baseComponents`, `baseServiceUnit`, `changedUnit`) are unit texts that pass the lint, built from the compiled-in forms and not from `install/`. A test that needs a release with a differing unit uses `changedUnit` (one more comment line), because any other difference of a helper unit is `unit_rejected` before the comparison.
- Fuzz: `go test -run '^$' -fuzz '^FuzzUnitLint$' -fuzztime 60s ./cmd/oarfish-update-helper`. The seeds are the units of `install/` and one mutation per rule; the target checks that the lint does not panic, is deterministic, gives only reasons of the closed set, and that an accepted text has the properties the rules promise. It is in the helper list of `make fuzz` and of the CI fuzz step.
- A new reason goes into the constants and into `lintReasons` in `unitlint.go` and into ADR 0010 A15.3. No reason and no part of a unit text may reach an answer.

## The component transaction and its tests (Gate G6, step G6.10b)

The component transaction (ADR 0010 U15 rule 4 and amendment A16, [`ARCHITECTURE.md`](ARCHITECTURE.md#the-component-transaction-gate-g6-step-g610b), [`UPDATE.md`](UPDATE.md#the-steps-of-an-update-with-components)) is `components.go` (the links, the set digest, the hand-over, the self-check, the rollback and the recovery of the component phases) plus the changes in `stage.go`, `compare.go`, `txn.go`, `recover.go`, `cleanup.go` and `main.go`. It is privileged code. **At the time of this step none of it had run on a device (observed on one device in the G6.10 closeout, class D and T, see [`UPDATE.md`](UPDATE.md#results-on-the-reference-device)); the tests use the fake root and a fake systemd, and what they prove is the order of the writes and calls and the invariant of U7, not the behaviour of systemd.** From `backend/`:

- `go test -race -count=1 ./cmd/oarfish-update-helper` runs everything; with the sweeps of this step it takes about two minutes under `-race` on a Mac. For a higher `-count`, raise `-timeout` above the default of 10 minutes.
- **The process boundary.** The transaction runs in two processes of the helper: the one that receives `activate` ends with exit code 75, and systemd starts the binary that `components/active` names. `componentenv_test.go` has `supervisor`, which plays that part of systemd: `process(link)` is a new `handler` whose own executable image (`handler.selfImage`, the seam for `/proc/self/exe`) is the helper file that the link names at that instant; `settle` starts the service again while the last process ended with 75; `serveStart` runs the recover unit (`recover(true)`, the known-good image, `onFailure` set) when the active image is one of `crash`; `reboot` is the recover unit and then the first start of `serve`; `mutate` changes a new process (another key id, another protocol range, another image). `countRestart` fails a test at the third restart within 10 s of the fake uptime, the start limit of the helper service (A1). `tenv.newHandler` builds a process; the fakes, the fault gate and the file system wrapper are copied from the last process, so a fault outlives the process that hit it.
- `fakeSystemd` (`txnenv_test.go`) answers `daemon-reload` and `reset-failed oarfish-update-helper.service`; both are numbered calls of the fault gate, and `reloadFail` fails the n-th reload. `acting()` lists the calls without `show`.
- `components_test.go`: the success path with the exact order of the `systemctl` calls and of the journal lines (`TestComponentTransactionSuccess`), the write-ahead order and the write targets (`TestComponentWriteAheadOrder`), the retention, the confirmation (D6), `oarfish.service` alone, `stage` with a set and its refusals, the second lint at `activate`, the reference hash (E2), the self-check with one case per reason, the failed first start with its two restarts, a helper that does not start, the release that fails behind committed components, the socket flag (D4), one test per row c1 to c9, the hand-over on a real socket (`TestHandOverExitsAfterTheAnswer`) and the retry of a start-up recovery that found the lock held. [`UPDATE.md`](UPDATE.md#failure-matrix-f1-to-f32) maps the rows F24 and F26 to F32 to the test names.
- `componentsweep_test.go` is the crash sweep across the process boundary. A scenario runs once to count the numbered calls of every process that takes part; then, for every k, once with "error at k" and once with "stop at k". After each run `checkComponentDisk` checks the invariant of U7 with the component part (`current` names a complete release, both component links name complete sets, no release or component directory under a version name is incomplete). Then the next start runs (a reboot after "stop", the next start of `serve` after "error") and `checkSettled` requires a final state: both links on one set, `current` on the new version only after a committed update, the reference hash of the set that is known-good, nothing left behind; and a second recovery that changes nothing. Scenarios: the whole transaction, the rollback by the new helper, a release that fails behind committed components, a new helper that does not start, the recover unit from each component phase, and `stage` with a component set (through `sweepCrashes` of `crash_test.go`).
- `compat_test.go`: `status` for every `v`, and the state round trip. `oldDecodeState` is the decoder of the code before this step, with a **copy** of its member lists; it must read a state of this step, and this decoder must read `oldStateFile`. A new state member is added to `fullState` (`state_test.go`), to the list in `TestStateRoundTripWithThePreviousDecoder` and to ADR 0010; it must be additive, and it must not differ from an old name only in letter case.
- The service: `internal/updater/followups_test.go` (G6.10 step c, ADR 0010 A17) has the follow-ups F1 to F4: the installer view for each installer code of `stage` and none for the same code from `activate`; the discard after every refusal of `activate` that leaves a release staged, with a stateful fake (`stagingHelper`) whose `stage` answers `busy` while a release is staged; no discard after a failed call; the accepted and refused last results of a rebuilt state on the wire; and the bound of the hand-over on both sides with the fake clock (`handOverLimit`). `internal/updater/components_test.go` runs the whole flow against the fake helper (stage with components, the pause, the second confirmation, activate, the restart of the helper, the restart of the service, the finished result), the flow that ends in `components_rolled_back`, the one of F31, and a request that waits on the socket while no process accepts.
- A new reason of `components_rolled_back` goes into `componentRollbackReasons` (`state.go`) and into ADR 0010 A16.2; the set is closed.
- A change to this code should be tried against the tests by hand first: break it on purpose (skip the write of `c_switched`, switch `known-good` before `c_verified`, skip a directory `fsync`, hand over before the reload, drop one condition of the self-check, do not hand back) and check that a test fails. The two defects that the sweep found while this step was written (a release continued after its directory was removed by an interrupted abort; a staged set left behind by the staging recovery) are covered by `TestCrashSweepRecoverComponentPhases` and `TestCrashSweepStageWithAComponentSet`.

## The test build of the update helper (class T, Gate G6, step G6.9)

The evidence class T of ADR 0010 U13 (D-C56) uses a test build of the helper on the reference device. It differs from the release build in two ways only: the embedded public key (`backend/internal/trustkey/oarfish-release.pub` replaced by a throwaway key, in a copy of the tree, never in the repository; since TR1a the roots file `oarfish-roots.pub` and the floor list are what a test build replaces) and the build tag `faulthooks`:

```bash
cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -tags faulthooks -ldflags "-s -w" -o ../bin/test-helper ./cmd/oarfish-update-helper
```

With the tag, `faults_on.go` numbers every mutating file system call (write, `fsync`, directory sync, link, rename, removal, mkdir, chmod) and every `systemctl` call of the process, counted from its start. Three environment variables select a fault; without `OARFISH_FAULT_AT` nothing happens:

| Variable | Meaning |
|---|---|
| `OARFISH_FAULT_AT` | the number of the call (from 1) |
| `OARFISH_FAULT_MODE` | `error`: the call fails and does nothing, every other call runs (also any unknown value). `stop`: the process kills itself with `SIGKILL` before the call, which is what a power loss looks like to the files. `hold`: the call never returns; one line on standard error (the journal) names the call (`fault hook: holding at call N (kind)`), the rest of the process keeps running, and power can be removed at a known point. A held helper keeps its transaction, so it does not exit on its idle timer; `RuntimeMaxSec=900` of the unit ends it after 15 minutes. |
| `OARFISH_FAULT_PROC` | (since G6.10 step b) the process the fault applies to, as `<subcommand>:<phase>`: the subcommand is `serve` or `recover`, the phase is the one `state.json` named when the process started (any phase name; `invalid` for an unusable file; for `serve` also `locked` when the lock was held at its start, and `unknown`). Every process counts its own calls from 1; a process that is not named counts and is left alone. Without the variable the fault applies to every process, as before. |

**The processes of a component transaction, and their call numbers.** A component transaction runs in two processes of the helper, and a failed one in a third:

| `OARFISH_FAULT_PROC` | The process |
|---|---|
| `serve:staged` | the helper that receives `activate`, when it was started for that request (the helper has exited on its 30 s idle timer since `stage`). A helper that received `stage` and `activate` in one process is `serve:idle`, and its counter includes the calls of `stage` |
| `serve:c_switched` | the new helper at its first start (the self-check, the commit of the components, the release phases) |
| `recover:c_switched` | the recover unit that finds the new set active: at boot after a power loss, or started by `OnFailure=` when the new helper failed |

A journal line `phase=<name>` is written when the state write of that phase is complete (five calls: create, write, `fsync`, rename, directory `fsync`), so the action that the phase announces starts with the next call. The numbers below are the calls of a process that started in the named phase, for a release whose helper binary differs, with a service that is healthy at every poll (each `systemctl show` is a numbered call, so a slow service moves the numbers after the first poll), without an older component set to prune and without a difference of `oarfish.service`. `TestFaultHooksCallNumbersOfTheComponentTransaction` (test build) fails when they change.

| Process | Calls | What they are |
|---|---|---|
| `serve:staged` | 1 to 2 | the pre-check (`systemctl show`, two polls) |
| | 3 to 7 | the write of `c_switching` (the journal line follows call 7) |
| | 8 to 10 | the switch of `components/active`: link, rename, directory `fsync` (`hold` or `stop` at 8: F29 "at `c_switching`"; at 10 or 11: "after the link switch") |
| | 11 to 15 | the write of `c_switched` |
| | 16 | `daemon-reload`; the process then ends with exit code 75 |
| `serve:c_switched` | (none) | the self-check reads only |
| | 1 to 5 | the write of `c_verified` (`hold` or `stop` at 1: F29 "in the new helper's first start") |
| | 6 to 8 | the switch of `components/known-good` (at 6: before it; at 9: after it, F29 "around the known-good switch") |
| | 9 | `daemon-reload` (D2) |
| | 10 to 17 | since TR1a the store of the set number in `keys/` (ADR 0013 R1): the directory with its mode and the `fsync` of the state directory, the temporary file, its rename and the directory `fsync` |
| | 18 to 22 | the write of `c_committed` |
| | 23 | `systemctl show` (MainPID and NRestarts, E3) |
| | 24 to 28 | the write of `switching` |
| | 29 to 31 | the switch of `current` |
| | 32 to 36 | the write of `verifying` |
| | 37 | `systemctl restart oarfish.service` |
| | 38 to 48 | the health polls |
| | 49 to 53 | the write of `committed`; 54 to 58 the write of `idle` |
| `recover:c_switched` | 1 to 5 | the write of `c_rolling_back` |
| | 6 to 8 | the switch of `components/active` back to the known-good set |
| | 9 | `daemon-reload`; when `OnFailure=` started the unit, 10 is `reset-failed oarfish-update-helper.service` and the following numbers are one higher |
| | 10 to 13 | the removal of the staged release and of the failed set (two calls each) |
| | 14 to 18 | the write of the result `components_rolled_back` |

On the device the variables are given to the helper service by a runtime drop-in below `/run/systemd/system/oarfish-update-helper.service.d/`, which is gone after a reboot or a power loss. A fault in the recover unit needs the same drop-in for `oarfish-update-recover.service`. The device session reads the helper's journal line and `state.json` to confirm the phase that was hit before power is removed.

**Why a release build must not contain the hooks.** An environment variable must never be able to make the production helper fail, stop or hang in the middle of a transaction, and the release helper's bytes are compared on every device (A13). `faults_off.go` (the default, no tag) turns every hook into a no-op that the compiler removes. `TestReleaseBuildHasNoFaultHooks` and `scripts/check-helper-hooks.sh` (part of `make check-helper` and CI) build the helper without and with the tag. They fail unless the release binary contains none of the hook strings (`OARFISH_FAULT_AT`, `OARFISH_FAULT_MODE`, `OARFISH_FAULT_PROC`, `injected fault`) and the hooked binary contains all of them, so that the check itself can fail. Test releases for class T are signed with a throwaway key and never published; a test copy of `install.sh` (`scripts/make-test-installer.sh` plus the device session's own changes) installs them. Class T is never presented as evidence about the production key path.

## A test build on a device (class T, Gate G9.3)

To try a commit on a real device before a release, build the release files with a throwaway key list (`throwaway_trust`, `throwaway_list` and `throwaway_sign` of `scripts/lib.sh`, `scripts/build-component-set.sh --number N`, `scripts/release-bundle.sh`), run `make frontend-build` first (a stale `backend/internal/web/dist` ships an old interface), and make the installer with `scripts/make-test-installer.sh`. The installer only accepts another download base in test mode with the throwaway roots, so the copy is edited by hand to read the release from a folder on the device. This is a class T chain: it proves the commit on the device and says nothing about the production key path. The set hash of a commit does not depend on the version string or the frontend build. A device that took the throwaway key list goes back to production trust only with `--uninstall --purge` and a new installation (the administrator account is lost). The update page of such a device cannot reach a test release; for the update with a plugin active, check after the release (class D).

## Update page and its scenario mode (Gate G6, step G6.8)

The update controls ([`UI.md`](UI.md#update-page-step-g68), the area Update of the page Einstellungen since D-C135) are `frontend/src/pages/Update.svelte` with its client `lib/update.ts`, the code sentences `lib/updateErrors.ts` and the fixtures `lib/update.fixtures.ts`. `npm test` in `frontend/` runs its tests (`pages/Update.test.ts`, `lib/update.test.ts`); they use fake timers for the polling, the 60-second lock and the 3-minute restart limit, and a fake server with plain response objects. **At the time of this step nothing of the page had run against a real update service or on a device; the G6.9 device run exercised it through the GUI update and its GUI texts on one device** ([`UPDATE.md`](UPDATE.md#results-on-the-reference-device)).

**Scenario mode.** To see every state of the page without a device, start the Vite development server and add `?mock=<scenario>` before the `#`:

```bash
cd frontend && npm run dev     # or make dev
# then open http://localhost:5173/?mock=available#/settings/update
```

With `?mock=…` a fake fetch layer answers `/api/v1/session` (signed in as the synthetic user `admin-test`, with a CSRF token) and the four update routes from the fixtures; every other request goes on unchanged (the Dashboard and `/healthz` still need the backend). It exists only in the development server: `main.ts` imports `src/dev/updateMock.ts` in a branch that is `false` in a production build, and `vite.config.ts` fails `npm run build` if the marker string `oarfish-dev-mock` appears in any output file. An unknown scenario prints the list in the browser console and changes nothing. The proxy problem of `make dev` is not touched by this mode.

Scenarios: `no-helper`, `never`, `up-to-date`, `available`, `available-stable`, `available-unverified`, `check-running`, `check-running-then-done`, `check-failed`, `check-rate-limited`, `throttled`, `apply-downloading`, `apply-activating`, `apply-flow`, `awaiting-confirmation`, `installer-required`, `apply-failed`, `result-success`, `result-rolled-back`, `result-components-rolled-back`, `result-rollback-failed`, `result-aborted`, `cooldown`, `needs-attention`, `staged`, `loading`, `load-error`, `restart-timeout`.

Added in G6.10 step c (ADR 0010 A17; synthetic data only): `awaiting-confirmation` now names the files of the component set (four in G6.10, seven with the broker's since G7.3a) and `oarfish.service`; `awaiting-service-only` (D6, `oarfish.service` alone); `stage-expired` (the release expired while the dialog waited); `apply-components-phase` and `apply-handing-over` (F4: a component phase, and the helper between its two processes); `components-flow` (the dialog, then after "Bestätigen und aktualisieren" the component phases, the hand-over, the release phases, the restart and the result with components); `result-success-components` (with the socket notice), `result-rolled-back-components` (F31), `result-known-good-damaged` (E5), `result-rebuilt` (F3); `installer-key-changed`, `installer-unit-rejected`, `installer-requirements-not-met` (F1). The tests of step c are in the block "component update" of `pages/Update.test.ts`.

Some of them move on their own, two seconds per read: `check-running-then-done` ends in an available version; `apply-flow` (and `apply-downloading`, `apply-activating`) runs through the steps, then three reads without an answer (the restart), then a 401, so the login page appears; sign in with any password and the page shows the successful result; `restart-timeout` stays without an answer and shows the 3-minute failure. In the confirmation, the password `falsch` (or `wrong`) answers `wrong_password`, `viele` answers `rate_limited` with 8 seconds and `busy` answers `busy`; any other password starts the update. "Verwerfen" in `staged` and `awaiting-confirmation` removes the staged release.

## The service side of the privilege broker and its tests (Gate G7, step G7.4)

Four backend packages carry the service side ([ADR 0011 amendment A5](adr/0011-privilege-broker.md#amendment-a5-g74-service-side-and-activity-page-as-implemented)). `go test ./...` runs their tests; `make test` and CI run them with the rest. They are class C evidence only: nothing in them ran against a real `systemctl`, a real broker or a device.

- `internal/unitname`: rule 1 of ADR 0011 B3 for the service process (the route, the read path, the client and the audit target). `TestPatternMatchesTheBroker` reads `cmd/oarfish-broker/unit.go` and fails when the broker's pattern differs; `FuzzValid` (`make fuzz`).
- `internal/services`: the read path R1 and the action job. `systemctl.go` is the only file of the service that imports `os/exec` (`TestOnlySystemctlExecutes` here, `TestArchitectureNoProductCodeRunsAProgram` in `internal/platform` for the whole module). The tests run a fake `systemctl` (a shell script in a temporary directory that records its arguments, environment and working directory and prints fixture output) through the production runner: the two shapes, the environment, the deadline, the 256 KiB bound and a missing program. The parsers have table tests with the shapes of ADR 0011 A2 and hostile output, and two fuzz targets (`FuzzParseListUnits`, `FuzzParseListUnitFiles`, in `make fuzz`). `TestListsMatchTheBroker` parses `cmd/oarfish-broker/unit.go` with `go/parser` and compares its `denyList` and `restartOnly` with the service's copies, so the two cannot drift; a new field in the broker's list type fails the test until it is compared by hand. The cache and the single flight use the fake clock (`clocktest`); the job uses a fake broker client.
- `internal/brokerclient`: the client of the broker's socket. Its tests run a scripted server on a real Unix socket in a short temporary directory (`os.MkdirTemp`, because socket paths are short): every code, malformed answers, an oversize line, a reset, a refused connection, a timeout, that a failure is never sent twice, and that `Available` is a stat and never connects.
- `internal/server/services.go`: the three routes; `services_test.go` covers the CSRF and Origin layers, the 1 KiB body, unknown members, the session and the activity flag, the routes without `WithServices`, and a job that outlives its request (a real `services.Manager` with a fake broker and the real audit log).

The audit values of ADR 0009 A7 for service actions are in `internal/audit` (`service_test.go`: the closed sets written out in full, the target pattern, the mapping of every code).

## Plugin foundations and their tests (G8.1)

Before G8.3 nothing here was imported by the running service; since G8.3 see the next sections. `internal/plugin/architecture` checks that `cmd/oarfish`, the broker, the helper, the worker and `internal/server` do not import a plugin package, and that the plugin packages import no `os/exec`, `net/http`, `plugin`, `unsafe` and no server package.

- `internal/plugin/contract`: the tables of [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md) in Go. `contract_test.go` reads every table marked "machine-checked" from the document and compares it with the code in both directions; a changed limit in either place fails, and a negative control mutates the document to show that the comparison catches it.
- `internal/plugin/strictjson`: a JSON reader without maps that refuses duplicate members, `null`, trailing data, invalid UTF-8 and nesting deeper than asked.
- `internal/plugin/vocab`: the capability, effect, touch and platform vocabularies. `Product()` is what this release knows; ids of G9 to G11 are not in it. Tests that decode the examples of ADR 0015 add them in a test vocabulary.
- `internal/plugin/manifest`: the strict decoder with one typed code per refusal; `TestEveryCodeHasATest` fails when a code has no case in `TestRefusals`. Fuzz: `go test -run '^$' -fuzz '^FuzzDecode$' -fuzztime 60s ./internal/plugin/manifest` (in `backend/`), also in `make fuzz`.
- `internal/plugin/sdk`: the plugin side of protocol 1, fixed as built by G8.3. The tests run a fake core over a socket pair.
- `internal/plugin/probe`: the example plugin; its manifest must equal the one in [`PLUGIN_AUTHORING.md`](PLUGIN_AUTHORING.md).

## Root side of plugins and the host inventory, and their tests (G8.2)

Nothing here starts a plugin in the product: no core code asks for `plugin.run` or `host.probe` before G8.3.

- `cmd/oarfish-broker`: `plugins.go` (the compiled-in table, the check order of ADR 0015 P4, the operations, the argument lists), `registry.go`, `ledger.go`. `TestCheckOrderOfP4` has a case per check and pairs of failing checks; `TestPluginArgvMatchesTheADR` compares the three `plugin-argv` and `plugin-purge` blocks of [ADR 0015 A4](adr/0015-plugin-system.md#amendment-a4-g82-as-implemented) with the code; `TestPluginTableFileEqualsCode` keeps `testdata/plugin-table.json` equal to the table, and `TestBrokerTableEqualsManifest` in `internal/plugin` compares that file with the vocabulary and the manifest of `probe`. `TestCodesMatchTheDocument` and `TestCatalogueFileEqualsCode` as before (`go test ./cmd/oarfish-broker -run TestCatalogueFileEqualsCode -update-catalogue` rewrites `install/catalogue.json`; review the diff).
- `cmd/oarfish-worker`: `hostprobe.go`, the preflight of `host.probe`; its test holds the vector of the preflight id.
- `internal/host`: the host inventory ([`DETECTION.md`](DETECTION.md#host-inventory-g82)); the read recorder, privacy, bounds, cache and coalescing tests are in `host_test.go`.
- `internal/server/host.go`: `GET /api/v1/host`; `TestHostRoute`, `TestHostAnswerIsBounded`.
- Frontend: `lib/host.ts`, `components/HostCard.svelte` and their tests.
- Fuzz targets, also in `make fuzz`: `FuzzDecodeLedger` and `FuzzDecodeRegistry` (`./cmd/oarfish-broker`), `FuzzParseSockets` and `FuzzParseDpkgStatus` (`./internal/host`), for example `go test -run '^$' -fuzz '^FuzzParseSockets$' -fuzztime 60s ./internal/host` in `backend/`.
- Size budgets before and after: see the report of the step and [ADR 0015 A4](adr/0015-plugin-system.md#amendment-a4-g82-as-implemented).

## Core side of plugins and their tests (G8.3)

The plugin host runs in the service; [ADR 0015 A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented) has the design as built.

- `internal/pluginhost`: the host (`host.go`), the session over one stream (`session.go`), the peer check (`peer_linux.go`, `SO_PEERCRED` and `MainPID`), states, failures, cache and coalescing. The tests run fake plugins with the real SDK over socket pairs and a fake broker; they cover the deadlines, a crash, a hang, a line over the limit, a foreign peer, three failures in 10 minutes and "Erneut versuchen", the limit of two processes, the emergency switch, the check of calls and capabilities, coalescing, the card served stale, and every state and reason. Run them with `go test -race ./internal/pluginhost` as well.
- `internal/plugin/architecture`: `TestServiceDoesNotImportPluginCode` keeps the service path free of plugin code except `contract`, `strictjson`, `vocab` and `manifest`; only `cmd/oarfish/plugin.go` imports `sdk` and `probe`.
- `cmd/oarfish/plugin.go`: the plugin mode `oarfish plugin <id>`; `plugin_test.go` runs `probe` through it.
- `internal/server/plugins.go`: the routes; `plugins_test.go` with a fake host (lists, detail, manage with its audit entries, view and action with every error code).
- Frontend: `lib/plugins.svelte.ts`, `components/plugin/` and the tests `Renderer.test.ts`, `Points.test.ts`, `PluginsPage.test.ts` ([`UI.md`](UI.md#plugins-renderer-extension-points-and-the-page-erweiterungen-g83)); fixtures in `lib/plugins.fixtures.ts`.
- Fuzz targets, also in `make fuzz`: `FuzzDecodeAnswer` (`./internal/plugin/contract`), `FuzzDecodeLine` and `FuzzProviderAnswer` (`./internal/pluginhost`), for example `go test -run '^$' -fuzz '^FuzzDecodeLine$' -fuzztime 60s ./internal/pluginhost` in `backend/`.
- Since G9.1 and G9.2 `make fuzz` also runs the readers of the vendor's output and of the login address: `FuzzParseStatus`, `FuzzParseSimulation`, `FuzzLoginURL` (`./cmd/oarfish-worker`) and `FuzzDecodeStatusResult` (`./cmd/oarfish-broker`), for example `go test -run '^$' -fuzz '^FuzzParseStatus$' -fuzztime 60s ./cmd/oarfish-worker` in `backend/`. CI does not fuzz them because this step does not change the workflows; their seeds run in `make test`. The tests of the package and control operations run fake `apt-get`, `dpkg` and `tailscale` programs; no test touches the machine's packages or a real daemon.
- Size budgets before and after: see the report of the step and [`UI.md`](UI.md#size-and-performance).

## The root side of publishing, and its tests (PUB1)

The root side of publishing apps ([ADR 0030](adr/0030-publishing-apps.md), accepted with D-C183) is built in PUB1; the plugin, its page and the service routes come in PUB2. Nothing of it is reachable until PUB2 wires the plugin: the capability `publish.manage` is in the vocabulary, but no entry of the broker's compiled-in plugin table holds it yet, so `checkForPlugin` refuses every publish operation with `plugin_unknown`.

- `cmd/oarfish-broker/publish.go`: the operations of V7 (`publish.status`, `.setup`, `.add`, `.change`, `.remove`, `.off`, `.unlock`, `.update`), the class table of V5 (`publishClasses`; an app the table does not name is "never", an own container `oarfish-own-<name>` is "forced"), the forms of V6/V7, the account rules (at least 12 characters, at most 72 bytes because bcrypt truncates there, never the Oarfish password — the broker refuses a match with its verifier, ADR 0029 H3). The password of a setup is written to the grants directory (a tmpfs) by `admin.writePublishPW` and removed in every case (D-C184); the request to the worker never carries it and never a path.
- `cmd/oarfish-worker/publish.go`: the fixed template of V4 (`renderCaddyfile`, direct way only), the two hidden containers pinned by digest (`publishProxyArgs`, `publishLoginArgs`; host networking for the proxy only, all capabilities dropped plus `net_bind_service`, `no-new-privileges`, memory and log limits, a higher out-of-memory score than Oarfish), the record `apps/publish.json`, the bcrypt hash of V6 (`golang.org/x/crypto/bcrypt`, D-C184), and the rows of V11: the name follows the app and not the port (`publishBeforeChange`, `syncPublish`), "off" removes the containers, changes are validated and applied with stop and start (never `podman restart`) and a way back, the update check compares the running images with the pinned ones, and a port of a published app is not handed to another one (`publishPortHeld`, checked in `deploy`).
- The two hidden containers carry the label `oarfish.publish` instead of `oarfish.template`: they are filtered out of the answer of `containers.list`, and `containers.start`, `.stop`, `.restart` and `.remove` refuse them (V1). `plugin.stop_all` also removes them (V7, V11; unlike ADR 0019 C8, because this one is open to the internet).
- The tests: `publish_test.go` in both programs. The broker's cover every refusal of V5/V6/V7, the class table against the app list, the password file in every case (success, error, crash, reboot) and the decoder of the answer; the worker's cover the template, the argv, the setup with its way back, every refusal, "off", "unlock", the update check with its way back, the hidden containers and the name-follows-app rows. The worker's tests run on the Linux runners of CI (the package builds for linux only).
- The free-memory minimum of V11 (`publishMinFreeMB` = 128 MB) is measured, not estimated: on the Zero 2 W the available memory went from 201 MB before the stack to 190 MB idle and 181 MB at the lowest under load with a real app of the list (board checks of PUB1, see the ADR section "Result of PUB1").

## The page of publishing and its scenario mode (PUB2)

The frontend of publishing apps ([ADR 0030](adr/0030-publishing-apps.md) V8, PUB2) is the core's own compiled page, like the page Apps of the containers plugin (D-C141, D-C193): `frontend/src/components/plugin/lazy/PublishPage.svelte`, wired into `PluginPage.svelte` as a special case for `plugin.id === 'publish'`, and the dashboard card `PublishCard.svelte`, wired into `pages/Dashboard.svelte` the same way (state, update warning, link; no actions on the Dashboard, ORB-DASH-007). The client is `frontend/src/lib/publish.ts` (the two routes of `internal/server/publish.go`, the class rule of V5 with the own-container prefix, the plain text of every refusal code); the fixtures are `frontend/src/lib/publish.fixtures.ts`. All texts are in `lib/locales/de.ts` and `en.ts` with identical keys (`pub*` for the page and the card, `publishErr.*` for the refusal codes, `plgCap.publish.manage` for the capability). The page never claims that a name is reachable from outside (contract section 8, point 11): the state of an app says only whether the worker sees its container.

The one-time provisioning URI of a second factor travels only on the page's explicit ask (`GET ...?provisioning=1`): a plain read never carries it, so the dashboard card cannot consume it; the service answers it only to the session that started the operation and only while the administration mode is open, and keeps it until it is confirmed, discarded or replaced. While a confirmation is pending, the page offers two actions beside the note: set up again (a new URI) and discard. The confirmation dialog shows the URI as the card "Anmeldung" does (`MfaCard.svelte`): a QR code, a link that opens the authenticator app, and the key alone as text. When a reload failed while a name was removed, the proxy is stopped (fail-closed, V11): the page says that publishing is halted and offers the switch-on.

**Scenario mode.** `?mock=publish-<name>` before `#/x/publish/start`, with `<name>` one of `not-setup`, `setup`, `off`, `pending`, `provisioning`, `update`, `lock`, `error`, `refusal`, `working`, `halted`. `src/dev/publishMock.ts` answers `/api/v1/session` (the synthetic user `admin-test`, with a CSRF token), the plugins overview with the publish plugin, the publish routes and the containers list from the fixtures; every other request goes on unchanged. A followed operation ends after two reads (in `working` it keeps running), the one-time URI is answered only on the explicit ask and only while kept (`provisioning` keeps one), `refusal` answers every change with `publish_app_not_up`, `error` answers the state read with `publish_engine_missing`, `halted` shows the stopped proxy of the fail-closed case. Development server only, with the same build check as the other scenario modes (`vite.config.ts` fails `npm run build` on the marker `oarfish-dev-mock` and on `installPublishMock`). The tests are `lib/publish.test.ts`, `components/plugin/lazy/PublishPage.test.ts` (every scenario once, and the flows, among them "dialog closed, then recover") and `PublishCard.test.ts` (among them that the card's read never carries the URI).

## Files page and its scenario mode (F2)

`?mock=account` before `#/account` shows the page Konto with a linked user of the hardware (`src/dev/accountMock.ts`); `?mock=account-made` with one that Oarfish made, `?mock=account-none` without a link. The same rules apply as for the next one.

`?mock=files` before `#/files` shows the page with synthetic folders (`src/dev/filesMock.ts`, data in `lib/files.fixtures.ts`); `?mock=files-admin` does so with the administration mode open, `?mock=files-shares` also with two shares; `?mock=files-error` answers every listing with `busy`. A download saves nothing useful. Development server only, with the same build check as the other scenario modes. `make fuzz` and the CI step also run `FuzzCheckPath` (`./cmd/oarfish-worker`), the path rule of the reader, and `FuzzKeyLines`, the reader of SSH keys.

`?mock=drives-empty`, `drives-stick`, `drives-raid`, `drives-sync`, `drives-degraded`, `drives-lost`, `drives-broken` and `drives-no-tools` before `#/storage` show the managed page Speicher with synthetic drives (`src/dev/storageMock.ts`, data in `lib/drives.fixtures.ts`); a change runs for two questions and then ends. The administration mode opens with any password.

## Settings page and its scenario mode (SET1)

`?mock=settings-<name>` before `#/settings`, with `<name>` one of `off`, `on`, `from-lan`, `pending`, `rolled-back`, and since G9.4 `tailnet-off`, `tailnet-on`, `tailnet-pending`, `tailnet-later`. `src/dev/settingsMock.ts` answers every request of the page from `lib/settings.fixtures.ts`; a change answers with the state it started with. Development server only, with the same build check as the other scenario modes.

## Activity page and its scenario mode (Gate G7, step G7.4)

The Activity page ([`UI.md`](UI.md#activity-page-step-g74)) is `frontend/src/pages/Activity.svelte` with its client `lib/services.ts`, the code sentences `lib/serviceErrors.ts` and the fixtures `lib/services.fixtures.ts`. `npm test` in `frontend/` runs its tests (`pages/Activity.test.ts`, `lib/services.test.ts`) with fake timers for the polling and a fake server with plain response objects. **Nothing of the page has run against a real service, broker or device; the owner reviews it in the scenario mode.**

**Scenario mode.** Start the Vite development server and add `?mock=<scenario>` before the `#`:

```bash
cd frontend && npm run dev
# then open http://localhost:5173/?mock=list#/activity
```

With a scenario of the Activity page, a fake fetch layer (`src/dev/servicesMock.ts`) answers `/api/v1/session` (the synthetic user `admin-test`) and the three services routes from the fixtures; every other request goes on unchanged. A name that both pages know (`loading`, `load-error`) installs both mocks, and each answers only its own routes. The same build check as for the update page applies: `vite.config.ts` fails `npm run build` if the marker `oarfish-dev-mock` or the name `installServicesMock` appears in any output file. The data is synthetic: invented unit names for ordinary rows, and the list names of ADR 0011 B3 rules 10 and 11 (for example `ssh.service`, `dbus.service`) for the critical and restricted rows.

Scenarios: `loading`, `load-error`, `systemd-unavailable`, `list`, `list-long` (250 rows, for "Mehr anzeigen"), `list-filtered-empty` (no failed service: choose "Fehlgeschlagen"), `list-with-failed`, `list-in-transition` (one activating row: the count line ends with "und 1 im Übergang", and the filter "Im Übergang" shows that row; G7-FIX1), `broker-unavailable`, `start-modes-pending` (two pending answers, then the full list: the note, the re-read every 3 s; ADR 0011 A9), `start-modes-pending-long` (pending on every read: the re-read stops after 10), `start-modes-unavailable`, `action-flow`, `action-timeout`, `action-rate-limited`, `action-oneshot-refused`, `action-restart-only-note`, `action-denied-row`, `session-lost`. In the `action-*` scenarios any action button starts the course: three reads with "läuft …", then the result of the scenario (`action-flow`: success; `action-timeout`: `timeout`; `action-rate-limited`: `rate_limited` with 37 seconds; `action-oneshot-refused`: `unit_oneshot`), then one new read of the list. A second action while one runs answers `busy`. `pages/Activity.test.ts` renders every scenario once ("activity scenario mode").

## Reboot and shutdown, service side, and their tests (Gate G7, step G7.5)

The service side of reboot and shutdown ([ADR 0011 amendment A6](adr/0011-privilege-broker.md#amendment-a6-g75-reboot-and-shutdown-as-implemented)) adds to five packages. `go test ./...`, `make test` and CI run the tests. They are class C evidence only: nothing in them ran against the real broker, a real helper or a device, and no real reboot or shutdown happened.

- `internal/brokerclient`: `Power` for `system.reboot` and `system.poweroff` with its own closed code set `PowerCodes` and `PowerDeadline` (20 s). The tests use the scripted server on a real Unix socket of G7.4: the request shape, refusals before sending, every power code, the service-only codes and unknown words as `internal` (and the G7.4 mirror test), malformed and oversize answers, a reset, a refused connection, the deadline (shortened by a field, not a fake clock, because the client uses the real socket deadline), a cancelled context, no retry. `TestNoOtherOperation` now allows exactly the five operations and still forbids `status`.
- `internal/audit`: `power_test.go` (the closed sets after A7 in `service_test.go`, `PowerResult`, the target `system`, and `RecordDurable` with a fake file that records the order open, write, sync, close and one whose sync fails).
- `internal/updater`: `Activity` (`power_test.go`: every job step and helper phase, the hand-over, no audit entry and no helper call other than `status`).
- `internal/services`: `ActionRunning` (`TestActionRunning`).
- `internal/server/power.go`: the two routes; `power_test.go` covers the session and the CSRF and Origin layers, the 1 KiB body and unknown members, the closed set of the action, the wrong password and the limiter with zero broker calls, the order of the checks, every broker code to its status, body and audit result, the entry written after the broker answered and before the answer, a failed audit write that keeps `accepted`, a broker call that outlives a closed request, the waiting list for each kind and the empty case, the other-sessions count, the activity flag, the routes without `WithPower`, and a marker password that appears in no answer, audit line or broker call.

## Reboot and shutdown scenarios (Gate G7, step G7.5)

The restart and shutdown part of the Activity page ([`UI.md`](UI.md#restart-and-shutdown-step-g75)) is `frontend/src/pages/ActivityPower.svelte` (the card and the dialog) and `pages/PowerStatus.svelte` (the status view), with the client `lib/power.ts`, the sentences `lib/powerErrors.ts` and the fixtures `lib/power.fixtures.ts`. `npm test` runs `pages/ActivityPower.test.ts` and `lib/power.test.ts` with fake timers and a fake server; jsdom has no `showModal`, so the dialog tests use a stand-in that sets the `open` attribute. **Nothing of it has run against a real service, broker or device, and no real restart or shutdown happened; the owner reviews it in the scenario mode.**

The scenarios are part of `src/dev/servicesMock.ts`, on the Activity page:

```bash
cd frontend && npm run dev
# then open http://localhost:5173/?mock=power-reboot-flow#/activity
```

In these scenarios the mock answers the power routes and `GET /healthz` itself as well, so no restart or shutdown is sent anywhere and the status view never reaches a device. Any text in the password field stands for the right password; the mock neither checks nor keeps it.

| Scenario | What to look at |
|---|---|
| `power-dialog-reboot` | "Neu starten": the dialog with title, body, tunnel sentence, "Keine wartenden Aktionen", the password field; Abbrechen and Escape |
| `power-dialog-shutdown` | "Herunterfahren": the shutdown title and body (power supply sentence) |
| `power-waiting-list` | The waiting list with every kind, two sessions, three live views and an unknown kind |
| `power-admin-closed` | The administration mode starts closed: the confirm button opens the password dialog of the mode first ("falsch" or "wrong" is refused, "viele" is rate limited, any other text opens it), then the action goes on |
| `power-too-early` | The answer `too_early`: "Das Gerät ist erst vor Kurzem gestartet. …" under the buttons |
| `admin-dialog` | The same start with the mode closed, for a service action |
| `power-update-running` | The waiting list says an update runs; confirming gives the `update_running` sentence |
| `power-already-requested` | Confirming gives "Neustart oder Herunterfahren wurde bereits angefordert." |
| `power-broker-unavailable` | The notice in the card and both buttons disabled (the services list shows its own notice) |
| `power-reboot-flow` | Confirm "Neu starten": the status view "Das Gerät startet neu …", after about 30 s "wieder erreichbar" with the link and the sentence "Wenn Sie über einen SSH-Tunnel verbunden waren, bauen Sie ihn jetzt neu auf. Dann melden Sie sich an." (G7-FIX1) |
| `power-reboot-too-long` | Confirm "Neu starten": after 5 minutes without an answer "Das Gerät antwortet noch nicht. …" |
| `power-shutdown-flow` | Confirm "Herunterfahren": "Das Gerät fährt herunter …", then after about 10 s "Das Gerät antwortet nicht mehr. …" |
| `power-session-lost` | Confirming signs out: Anmelden with "Die Sitzung ist beendet. …" |

The other scenarios of the page answer the power routes too (accepted, nothing waiting) and run the course of `power-reboot-flow` after a confirmation. `pages/ActivityPower.test.ts` runs every power scenario once and checks that no request leaves the mock ("power scenario mode").

## Network card, Gerät, Netzwerk and Speicher scenarios (tasks N0, N1, ST1)

The default routes, the DNS servers ([`UI.md`](UI.md#states)), the installed-memory text of the Gerät page and the pages Netzwerk and Speicher ([`UI.md`](UI.md#network-page-task-n1)) can be seen without a device. Start the Vite development server and add `?mock=<scenario>` before the `#`:

```sh
cd frontend && npm run dev
# then open http://localhost:5173/?mock=network-route-dns#/
```

With one of these scenarios a fake fetch layer (`src/dev/metricsMock.ts`) answers `/api/v1/session` (the synthetic user `admin-test`), `/api/v1/metrics` and `/api/v1/device`, and a stand-in for `EventSource` sends a `metrics` event every 2 seconds; every other request goes on unchanged. The same build check applies: `vite.config.ts` fails `npm run build` if the marker `oarfish-dev-mock` or the name `installMetricsMock` appears in any output file. The data is synthetic (documentation addresses, the well-known stub address, a made-up link-local suffix).

Scenarios: `network-route-dns` (both default routes, one with a link-local next hop, two servers), `network-no-route` (no default route, no server: "Keine", "Keiner eingetragen"), `network-dns-stub` (only a local stub, marked "lokal" with its note), `network-hidden` (a tunnel without gateway, a gateway and a server hidden because they contain a hardware address), `network-unreadable` ("Nicht verfügbar" for all three), `device-memory-unknown` (the Gerät page of an unknown board, without an installed size; open `#/device`), `device-board-sensors` (step HW1: temperatures, a fan and the power card; open `#/device`), `device-three-drives` and `device-six-drives` (the card Laufwerke with one entry per drive, short from four drives on; open `#/hardware`). For the page Netzwerk (task N1; open `#/network`, for example `http://localhost:5173/?mock=network-wifi-signal#/network`): `network-wifi-signal` (Wi-Fi with signal and prefixes), `network-ethernet-only` (one wired interface, no signal row), `network-resolver-stub` (the servers behind a resolver stub, with the note), `network-hidden-addresses` (task SF1: Wi-Fi with two IPv6 addresses hidden, a wired interface with one hidden and no other address), `network-none` (no interface, no route). For the card "Mesh-VPN" and the tab of Tailscale (D-C132, D-C156; open `#/network` or `#/network/tailscale`): `network-tailscale` (Wi-Fi, a wired interface without link and `tailscale0`, Tailscale connected), `network-tailscale-login` (Tailscale waits for a sign-in), `network-no-remote` (a plugin fits, none is installed). These also answer the plugin routes from synthetic data (`dev/remote.fixtures.ts`). For the page Speicher (task ST1; open `#/storage`, for example `http://localhost:5173/?mock=storage-reference#/storage`): `storage-reference` (root and boot on the card, `/tmp` in memory), `storage-removable` (a USB stick, a network share and an overlay besides), `storage-nearly-full` (the root above 95 %, the boot partition above 85 %). For the states of the Dashboard (VR1a; open `#/`): `dashboard-loading`, `dashboard-error`, `dashboard-empty` (no sensor, file system or interface), `dashboard-stale` (after 7 seconds), `dashboard-lost`, `dashboard-alerts` (one alert per level). Sign-in and setup do not work through `make dev` (see the known gaps of [`UI.md`](UI.md#known-gaps)); the scenarios need none. Every Dashboard scenario shows the Gerät page of the Raspberry Pi fixture with "512 MiB (davon 406 MiB nutzbar)" on `#/device`. `pages/Dashboard.routing.test.ts` renders every scenario once ("network scenario mode").

**Cache headers of the embedded frontend (task N0).** `staticHandler` (`internal/server/server.go`) sends `Cache-Control: no-cache` for `index.html` and every name without a content hash, and `public, max-age=31536000, immutable` for an existing file under `assets/` named `<name>-<hash>.<ext>` by Vite (`TestFrontendCacheHeaders`). Error answers carry no `Cache-Control` (`http.Error` removes it).

## Known limitations at Gate G3

(Detection limits are in [`DETECTION.md`](DETECTION.md), "Verification status".)

- Real hardware: one Raspberry Pi Zero 2 W (image reported as Raspberry Pi OS Lite 64-bit) ran the installer and the service (single data point, see `INSTALL.md`, "Hardware test results"). The update helper layout and the stub's socket activation were observed once on one device with a test release (device observation, G6.3 owner stop, 2026-11-03; same section, not Verified). The GUI update, the update helper and the recover unit were observed on one device in the G6.9 run (class D and T, [`UPDATE.md`](UPDATE.md#results-on-the-reference-device); not Verified). Nothing has run on an Ubuntu Server image or another board. The release bundle's ARM64 binary is exercised under `qemu-user` (smoke test, installer container jobs), which is not a hardware test.
- The unit file was checked with `systemd-analyze verify` and started by a real systemd (257) on that one device, including a reboot (AT-007). The containers have no systemd. Other kernels and images, and the 512 MB memory budget under load, are untested.
- The installer container jobs use plain `debian:12`, `debian:13` and `ubuntu:24.04` arm64 images. They are not Raspberry Pi OS Lite or Ubuntu Server images; the results (including which tools the minimal images lacked) say nothing certain about those.
- The embedded UI was verified by fetching the served HTML and assets, and the frontend by unit tests in jsdom. The redesigned UI (UI foundation task) was also opened in headless Chrome on a developer Mac for layout checks and screenshots ([`UI.md`](UI.md#verification-status)); it has not been opened in Firefox or Safari, nor on the device.
- Reproducibility is verified for the same commit, version string, Go and Node versions. Cross-toolchain-version reproducibility is not claimed.
- Manifest `requirements` list OS, CPU architecture and libc. Kernel and memory minimums are not stated because they have not been measured.
- Signature verification exists in the installer (system `openssl`) but not inside the Oarfish binary; the update path is Gate G6. The shared Go verification package exists since G6.4 and is not imported by any binary yet.
- Two installer runs are serialised by an exclusive `flock` on `/var/lib/oarfish-update` (30 s wait) when the release carries the update helper, and when that directory already exists; on one device, installer runs were observed one at a time, with the lock directory created as specified (device observation, G6.3 owner stop, 2026-11-03; see [`INSTALL.md`](INSTALL.md#results-on-the-reference-device-g63)); two runs at the same time were tested only against the fake root (G6.3b, ADR 0010 T14). The helper takes the same lock for `stage`, `discard` and the expiry cleanup since G6.5; that side is tested against temporary directories and `flock(2)` on the CI runners (and `flock(1)` where it exists), not on a device.
