# Device detection (Gate G4)

Oarfish finds out, read-only, what it runs on: the **hardware** (board, SoC family, architecture, memory), the **operating system** (from `/etc/os-release`, plus the kernel) and the **capabilities** of the running system. The three are separate. The result is cached at startup, served at `GET /api/v1/device` and shown on the "Gerät" (Device) page.

Normative sources: Pflichtenheft 3.4 to 3.7, 6.2, 7.2, 8.3, 8.4, 12.4. Decisions: [ADR 0002](adr/0002-hardware-and-os-separation.md) (accepted) and [ADR 0007](adr/0007-detection-and-profiles.md) (accepted).

**Status.** Tested against synthetic fixtures, and confirmed on **one** real Raspberry Pi Zero 2 W with Raspberry Pi OS on 2026-10-27 (release `v0.1.0-alpha.3`). Nothing else has run on real hardware: not Ubuntu, not other boards (see [Verification status](#verification-status)).

## Scope

In: read-only detection, the profile registry, the support tier, the read-only API and the Gerät page.

Not in G4: dashboard, metrics and charts (G5); authentication, accounts and audit (G5.1, D-C27, [`AUTH.md`](AUTH.md); since then `GET /api/v1/device` needs a session); self-update with its update helper (G6, D-C28); the privilege broker (G7) and its capability check (G8, D-C28); systemd and journal management (G7); plugins; package, network and service adapters; signed profile packages; any Ubuntu-specific behaviour; running any external program. The API stays on loopback (`127.0.0.1:8484`, D-C11); there is no login yet, so it must not be exposed.

## Architecture

```text
backend/internal/platform/
  source/            read-only, bounded file access; the only package that touches the host
  hardware/          generic_board.go, raspberry_pi.go   (device tree, cpuinfo, meminfo, DMI)
  operating_system/  debian_family.go, raspberry_pi_os.go, ubuntu.go   (os-release, kernel)
  capabilities/      procfs, sysfs, systemd, journald, cgroup v2, CPU temperature, boot medium
  profiles/          registry, schema validation, embedded data/ (JSON)
  detector/          combines the four above and computes the support tier
  platformtest/      test helpers (fixtures, read recorder); only imported by tests
  testdata/          synthetic fixture trees (see testdata/README.md)
internal/server/     GET /api/v1/device (wire format and errors)
```

```text
              ┌─ hardware ──────┐
 file source ─┼─ operating_system ├─▶ detector ─▶ Result (cached) ─▶ server ─▶ /api/v1/device ─▶ GUI
 (fs.FS)      ├─ capabilities ──┤        ▲
              └─ profiles ──────┘        │ CPU temperature only: read again per request
```

Rules, each enforced by a test (`architecture_test.go`):

- `hardware` and `operating_system` never import each other, directly or through another package, and neither imports the HTTP server (ORB-HW-002, ORB-HW-010). Only `detector` knows both.
- No detection package imports `os/exec`, `net/http` or `syscall`. Detection reads files and nothing else (ORB-HW-006).
- Only `source` imports `os`. Everything else reads through an `fs.FS`: `os.DirFS("/")` in production, a fixture directory in tests. File names are slash paths without leading slash (`proc/cpuinfo`). `source.Host()` works with `CGO_ENABLED=0`.
- No detection file name ends in a platform suffix (`_arm64`, `_linux`, ...): Go would read it as a build constraint and leave the file out of builds on other platforms. That is why spec 8.3's example name `generic_arm64.go` is `generic_board.go` here (`TestArchitectureNoPlatformConstrainedFileNames`).
- Detection code contains no `pi` user name, no `/home`, no `/boot/config.txt`, no `raspi-config`, no `vcgencmd`.

An OS adapter (`operating_system.Adapter`) in G4 only *recognises* its system and reports a status. It carries no behaviour. `ubuntu.go` is that boundary for Ubuntu Server LTS ARM64: recognised. Ubuntu 26.04 has the status `qualified` (D-C168, [`UBUNTU_QUALIFICATION.md`](UBUNTU_QUALIFICATION.md)), every other release `not-yet-qualified`. The rest of the qualification stays in Gate G12.

## What is read

Every file detection may open, and why. A test (`TestDetectionOpensOnlyAllowListedFiles`) records every access on every fixture and fails on anything else.

| File | Used for | Limit |
|---|---|---|
| `/proc/device-tree/model`, `/proc/device-tree/compatible` | board model; compatible strings (NUL-separated, most specific first) | 8 KiB |
| `/proc/cpuinfo` | the fields `Hardware`, `Revision`, `Model` only | 1 MiB |
| `/proc/meminfo` | `MemTotal` | 64 KiB |
| `/sys/class/dmi/id/sys_vendor`, `product_name` | vendor and model of ACPI systems without a device tree | 512 B |
| `/etc/os-release`, else `/usr/lib/os-release` | OS identity | 64 KiB |
| `/etc/rpi-issue` | tells Raspberry Pi OS from plain Debian | 1 KiB |
| `/proc/sys/kernel/osrelease` | kernel release | 256 B |
| `/run/systemd/system`, `/run/systemd/journal/socket`, `/sys/fs/cgroup/cgroup.controllers`, `/proc/meminfo`, `/sys/class` | existence probes for the capabilities | exists only |
| `/sys/module/tun`, `/sys/class/misc/tun`, `/sys/module` | whether the kernel has `tun` loaded or built in | exists only |
| `/run/tmpfiles.d/static-nodes.conf` | whether `tun` can be loaded: the list of static device nodes that the system builds from the modules of the running kernel | 64 KiB |
| `/sys/class/thermal/thermal_zone*/{type,temp}`, `/sys/class/hwmon/hwmon*/{name,temp1_input}` | CPU temperature sensor | 64 B / 32 B |
| `/proc/self/mountinfo`, `/sys/dev/block/<major>:<minor>/uevent` (and its link) | boot medium | 1 MiB / 1 KiB |

### Raspberry Pi OS and `/etc/rpi-issue`

`/etc/os-release` alone cannot tell Raspberry Pi OS from Debian: the 64-bit images report `ID=debian` (older 32-bit images `ID=raspbian`). The Raspberry Pi OS adapter therefore matches `ID=raspbian`, or `ID=debian` together with an `/etc/rpi-issue` file that starts with `Raspberry Pi `. This is an OS fact, not hardware knowledge: a Raspberry Pi running Ubuntu or plain Debian has no such file and is still recognised as a Raspberry Pi by the hardware detector. Confirmed on one real image reported as Raspberry Pi OS Lite 64-bit (2026-10-27); other images and versions are not confirmed, see [Verification status](#verification-status).

## Privacy

The API, logs, tests, fixtures and documentation must not contain or expose: CPU or board serial number, MAC addresses, machine-id, host name, user names, IP addresses, SSH data, environment variables.

- **Never read:** `/etc/machine-id`, `/etc/hostname`, `/sys/class/net/*/address`, `/proc/*/environ`, `/home`, anything SSH, `/etc/passwd`. The `Serial` line of `/proc/cpuinfo` is inside a file that must be read, so the parser keeps only three named fields and skips every other line; nothing in the result type could hold it. Tests plant such values in memory and check that they neither reach the API nor are opened (`TestDeviceEndpointNeverExposesIdentifyingData`).
- **Fixtures** are synthetic and are scanned for these patterns (`TestFixturesContainNoPrivateData`). Values needed to prove non-leakage are created in memory by the tests.
- **Untrusted input.** All file content is untrusted: every read is bounded, text is cleaned (invalid UTF-8 replaced, control characters removed, length capped), identifiers are validated against strict patterns, and file content is never used as a path or command. Paths for the boot medium are built from two integers (major, minor), and sensor paths from directory names that match `thermal_zone<digits>` or `hwmon<digits>`.
- The host name belongs to the dashboard (G5, ORB-DASH-001) and is not shown now.

## Hardware detection

`hardware.Detect(fsys, env)` returns `Info`: class, architecture, vendor, model, SoC family, compatible strings, revision code, total memory.

- Architecture comes from `runtime.GOARCH`/`GOOS` (injectable as `Env` for tests). Board knowledge is applied to ARM64 only.
- **Raspberry Pi** (`raspberry_pi.go`): recognised by a `raspberrypi,*` compatible string, or a model starting with `Raspberry Pi `. Vendor is "Raspberry Pi", model is the device-tree model, SoC family comes from the `brcm,bcmNNNN` compatible string (`/proc/cpuinfo` `Hardware` says BCM2835 on most models and is not used), and the revision code is the `Revision` field of cpuinfo. All of this from files; no Raspberry Pi tool is run.
- **Generic ARM64** (`generic_board.go`): model from the device tree, or from DMI on ACPI systems; no revision code, no SoC family.
- The same Raspberry Pi gives an identical `Info` under Raspberry Pi OS and under Ubuntu (`TestSameHardwareUnderRaspberryPiOSAndUbuntu`).

## Operating system detection

`operating_system.Detect(fsys)` returns `Info`: ID, ID_LIKE, VERSION_ID, PRETTY_NAME, adapter, adapter status, kernel release.

The `os-release` parser is strict about quoting and tolerant about everything else: a line that is not a well-formed `KEY=value` assignment is ignored as a whole; unknown keys are skipped; double-quoted values accept only the escapes `\\ \" \$ \``; single-quoted values take no escapes; bare values may not contain blanks, quotes, backslash, `$` or backtick; `$` and backticks in double quotes, NUL, control characters and invalid UTF-8 reject the value; lines over 4096 bytes and files over 64 KiB are ignored; `ID` and `ID_LIKE` must be lowercase identifiers. The fallback to `/usr/lib/os-release` happens when the primary file is missing, too large or has no usable `ID`.

| Adapter | Matches | Status |
|---|---|---|
| `raspberry_pi_os` | `ID=raspbian`, or `ID=debian` plus `/etc/rpi-issue` | `initial-target` (the first target; matched on one real device, support status still Compatible, not Verified) |
| `ubuntu` | `ID=ubuntu` or `ID_LIKE` contains `ubuntu` | `qualified` for `ID=ubuntu` with `VERSION_ID=26.04` (D-C168), else `not-yet-qualified` |
| `debian_family` | `ID=debian` or `ID_LIKE` contains `debian` | `generic` |
| `generic_linux` | anything else, including no usable os-release | `unrecognised` |

## Capabilities

Found by probing standard interfaces, never by looking at the distribution name. Each has an `id`, `available`, `source` (the path or pattern that was probed, never file content) and, when unavailable, a machine-readable `reason`.

| id | Available when | Reasons |
|---|---|---|
| `procfs` | `/proc/meminfo` exists | `not_found` |
| `sysfs` | `/sys/class` is a directory | `not_found` |
| `systemd` | `/run/systemd/system` is a directory (the test of `sd_booted(3)`) | `not_found` |
| `journald` | `/run/systemd/journal/socket` exists | `not_found` |
| `cgroup_v2` | `/sys/fs/cgroup/cgroup.controllers` exists | `not_found` |
| `cpu_temperature` | a thermal zone or hwmon device with a plausible reading (−40 to 150 °C); a CPU-named sensor is preferred, then the lowest-numbered one | `no_sensor` |
| `boot_medium` | the root device is recognised (see below) | `no_root_mount`, `unrecognised_device` |
| `tun` | the value is `present` or `loadable` (see below) | `not_found`, `unreadable` |

**`tun`** has four values (ADR 0016 T6). `present`: `/sys/module/tun` or `/sys/class/misc/tun` exists. `loadable`: the list of static device nodes names `/dev/net/tun`. `absent`: the list can be read, names other device nodes and not this one (`not_found`). `unknown`: there is no such list, or it names no device node (`unreadable`); unknown is not absent. The module folder `/lib/modules` is not used, because the service does not see it (`ProtectKernelModules=yes`). Nothing under `/dev` is opened and nothing loads a module. The capability list says available or not; the host inventory shows the four values.

**Boot medium** is the device under `/`. `/proc/mounts` is not enough (Raspberry Pi OS often shows `/dev/root`), so the topmost mount at `/` is read from `/proc/self/mountinfo`, its device name from `/sys/dev/block/<major>:<minor>/uevent` (or from the mount source for file systems without a block major, such as btrfs). `mmcblk*` is `mmc`, `nvme*` is `nvme`, `sd*` is `usb` if its sysfs link has a `usbN` component, anything else is `unknown`. The API reports `unknown` as an unavailable capability.

**Minimum capabilities** are `procfs`, `sysfs` and `systemd` (systemd because the installer and the service model require it, spec 3.3). Without them the tier is Unsupported.

**Sensors.** The CPU temperature is the only value read per request. Everything else is read once at startup.

## Profiles

A profile is a JSON file under `backend/internal/platform/profiles/data/{soc,boards,generic}/`, embedded with `go:embed`. JSON is decoded strictly (`DisallowUnknownFields`, no trailing data, 64 KiB limit) and then checked by `Profile.Validate`. The registry loads at startup; an invalid embedded profile fails startup, and `TestShippedProfilesValidate` makes that a CI failure.

**Profiles contain no commands (ORB-HW-008).** An unknown field such as `command` or `script` is a decode error. Text fields may not contain shell metacharacters. Sensor bindings name a **handler** from a compiled-in allow-list (`sensor.thermal_zone.v1`, `sensor.hwmon.v1`); anything else is rejected. G4 ships no handler that writes anything. The bindings are validated and carried, but the CPU sensor itself is found generically; consuming bindings starts with the dashboard (G5).

| Field | Kinds | Meaning |
|---|---|---|
| `schema_version` | all | must be `1` |
| `kind` | all | `soc_family`, `board` or `generic` |
| `profile_id`, `version` | all | id (`[a-z0-9._-]`, unique) and `major.minor.patch` |
| `vendor` | all | plain text |
| `model` | board, generic | the model name; also matches the device-tree model with an optional ` Rev x.y` suffix (secondary match) |
| `soc_family` | soc_family, board | display name for a SoC family; a board names the SoC profile it belongs to |
| `compatible_patterns` | soc_family, board | device-tree compatible strings, exact or with one trailing `*`; the primary match |
| `os_constraints.adapters` | board | OS adapters the profile applies to; on any other the board is recognised but runs in Generic Mode |
| `kernel_constraints.min_release` | board (optional) | `major.minor`; an older kernel means Generic Mode |
| `support_tier` | board, generic | `verified`, `compatible`, `community`, `experimental` (board) or `generic` (generic profile); never `unsupported` |
| `maintainers` | all | plain text |
| `tested_combinations` | board | `os_adapter`, `os_version_id` (optional), `oarfish_version`, `functions_tested`, `evidence_ref` |
| `capabilities` | board (optional) | capability ids the board is expected to have; a missing one adds the limitation `expected_capability_missing` |
| `sensor_bindings` | soc_family, board (optional) | `{sensor, handler}` with a known sensor and an allow-listed handler |
| `storage_hints.boot_media` | board (optional) | usual boot media (`mmc`, `nvme`, `usb`) |
| `installed_memory_mib` | board (optional) | the memory on the board in MiB, 1 to 1048576, only for a board that exists with one size (task N0; the Raspberry Pi Zero 2 W: 512). It is never derived from `MemTotal` |
| `supply_required_milliamps` | board (optional) | the current a power supply has to offer for the full power of the board, 1 to 20000 (step HW1; the Raspberry Pi 5: 5000) |
| `known_limitations` | all (optional) | limitation **keys** (`memory_512mb`), not text; the GUI translates them |
| `documentation_links` | all (optional) | a path under `docs/` or a `swingstate/oarfish` URL |

**The Verified rule (spec 12.4).** The validator rejects `support_tier: "verified"` unless a tested combination lists *every* core function (`install`, `dashboard`, `system_functions`, `self_update`, `rollback`, `plugins`) and carries an evidence reference. At runtime Verified is only returned for the exact tested combination (OS adapter and, if the entry names one, OS version); any other combination of the same board is Compatible. **No shipped profile claims Verified**, and a test fails if one does.

**Matching.** `compatible_patterns` are tried against the device-tree compatible list (most specific first); only if no board matches is the model string tried. A SoC profile is attached by compatible string. No board match means the built-in generic profile.

Shipped: `soc-bcm2837` (`brcm,bcm2837`), `raspberry-pi-zero-2-w` (`raspberrypi,model-zero-2-w`, tier `compatible`, partial evidence: the G3 install test only), `generic-arm64`.

### How to add a board profile

1. Capture the device's `compatible` strings from the board itself: `tr '\0' '\n' < /proc/device-tree/compatible`. Do not guess them. They contain no personal data.
2. Add `data/boards/<id>.json` (and a `data/soc/<family>.json` if the SoC family is new). Start from `raspberry-pi-zero-2-w.json`. Use only fields from the table above; keep text plain; list limitations as keys.
3. Pick the tier honestly: `compatible` unless every core function was tested on that hardware, in which case add the `tested_combinations` entry with `evidence_ref` pointing to a document that holds the evidence, then `verified`. Add a `community` profile only with a named maintainer.
4. Add the limitation keys you used to `frontend/src/lib/locales/de.ts` and `en.ts` (`limitation.<key>`). `TestEveryAPIValueHasATranslation` fails until you do.
5. Add a fixture under `testdata/` for the board (synthetic, no identifiers) and a case to the detector tests. Run `make test lint`.
6. A new handler is code, not data: it needs its own review and an entry in `KnownHandlers`.

## Support tier

| Tier | When | Reason (machine-readable) |
|---|---|---|
| Unsupported | not Linux | `not_linux` |
| Unsupported | not ARM64 | `not_arm64` |
| Unsupported | `procfs`, `sysfs` or `systemd` missing | `missing_minimum_capabilities` (limitations name the missing ones) |
| Generic | no board profile matched | `no_board_profile` |
| Generic | board matched, but its profile does not list this OS adapter | `os_not_covered_by_profile` |
| Generic | board matched, kernel older than `min_release` | `kernel_too_old` |
| Compatible | board profile matched, declared `compatible` | `profile_not_verified` |
| Compatible | profile `verified`, but this OS adapter/version was not the tested one | `verified_combination_not_matched` |
| Community / Experimental | profile declares it | `profile_community` / `profile_experimental` |
| Verified | profile `verified` and this exact combination was tested | `verified_combination` |

The user-facing explanation key is `support.<tier>.<reason>`; the translation files have a German and an English text for each. Additional limitations: `os_adapter_not_qualified` (Ubuntu releases that are not qualified), `os_unrecognised`, `generic_mode`, `raspberry_pi_no_board_profile`, `expected_capability_missing`, and the profile's own.

`support.board_actions_allowed` is true only when a board profile matched and the tier is not Generic or Unsupported. **Every future board-specific action must check it** (ORB-HW-007, ORB-NFR-015). G4 has no such action.

Results for the fixtures: Pi Zero 2 W + Raspberry Pi OS → Compatible; the same hardware + Ubuntu → Compatible with the limitation `os_adapter_not_qualified`; Pi Zero 2 W + plain Debian → Generic; Pi 5 + Ubuntu 26.04 → Compatible (step HW0, profile `raspberry-pi-5`; no limitation since D-C168); Pi 4 + Raspberry Pi OS → Generic (hardware recognised as a Raspberry Pi, no board profile ships for it; a Raspberry Pi model without a shipped board profile is Generic in the MVP until a board or family profile exists, decision D-C26, and then becomes Compatible by a data change); unknown ARM64 → Generic; x86_64 → Unsupported.

## API: `GET /api/v1/device`

Read-only: only `GET`; any other method (including `HEAD`) is `405` with `Allow: GET`; a request body is `400`; `Cache-Control: no-store`. Unknown paths under `/api/` are a typed `404`. Errors have the form `{"error":{"code","message","recovery"}}` (spec 8.7). Unknown values are `null`, lists are never `null`. `schema_version` changes only when a field is changed or removed, not when one is added.

| Field | Meaning |
|---|---|
| `schema_version` | `1` |
| `hardware` | `vendor`, `model`, `soc_family`, `arch`, `revision_code`, `memory_total_bytes` (`MemTotal`, what the kernel can use), `memory_installed_bytes` (task N0: `installed_memory_mib` of the matched board profile, also when the board runs in Generic Mode on an operating system the profile does not cover; `null` without a board profile or when the profile does not name it) |
| `os` | `id`, `id_like[]`, `version_id`, `pretty_name`, `adapter`, `adapter_status` |
| `kernel.release` | kernel release string |
| `profile` | `id`, `version`, `matched_by` (`compatible`, `model`, `generic_fallback`) |
| `support` | `tier`, `reason`, `explanation_key`, `limitations[]`, `board_actions_allowed` |
| `capabilities[]` | `id`, `available`, `source`, `reason` (only when unavailable) |
| `sensors.cpu_temperature_celsius` | number (0.1 °C) or `null`; read on every request |
| `boot_medium.type` | `mmc`, `nvme`, `usb`, `unknown` |

Example for the synthetic fixture `pi-zero-2w-raspios` (not a real device; the response of the real Raspberry Pi Zero 2 W agreed with it in profile, tier, reason, limitations and in which capabilities are available; memory size and temperature are the device's own):

```json
{
  "schema_version": 1,
  "hardware": {
    "vendor": "Raspberry Pi",
    "model": "Raspberry Pi Zero 2 W Rev 1.0",
    "soc_family": "BCM2837",
    "arch": "arm64",
    "revision_code": "902120",
    "memory_total_bytes": 425373696,
    "memory_installed_bytes": 536870912
  },
  "os": {
    "id": "debian",
    "id_like": [],
    "version_id": "13",
    "pretty_name": "Debian GNU/Linux 13 (trixie)",
    "adapter": "raspberry_pi_os",
    "adapter_status": "initial-target"
  },
  "kernel": { "release": "6.18.50+rpt-rpi-v8" },
  "profile": { "id": "raspberry-pi-zero-2-w", "version": "1.2.0", "matched_by": "compatible" },
  "support": {
    "tier": "compatible",
    "reason": "profile_not_verified",
    "explanation_key": "support.compatible.profile_not_verified",
    "limitations": ["memory_512mb", "evidence_one_device"],
    "board_actions_allowed": true
  },
  "capabilities": [
    { "id": "procfs", "available": true, "source": "/proc/meminfo" },
    { "id": "sysfs", "available": true, "source": "/sys/class" },
    { "id": "systemd", "available": true, "source": "/run/systemd/system" },
    { "id": "journald", "available": true, "source": "/run/systemd/journal/socket" },
    { "id": "cgroup_v2", "available": true, "source": "/sys/fs/cgroup/cgroup.controllers" },
    { "id": "cpu_temperature", "available": true, "source": "/sys/class/thermal/thermal_zone0/temp" },
    { "id": "boot_medium", "available": true, "source": "/proc/self/mountinfo, /sys/dev/block" }
  ],
  "sensors": { "cpu_temperature_celsius": 43.3 },
  "boot_medium": { "type": "mmc" }
}
```

And the relevant part for the unknown-ARM64 fixture `generic-arm64-debian`:

```json
{
  "hardware": { "vendor": null, "model": "Synthetic Board A1", "soc_family": null, "arch": "arm64", "revision_code": null, "memory_total_bytes": 8356864000, "memory_installed_bytes": null },
  "os": { "id": "debian", "id_like": [], "version_id": "12", "pretty_name": "Debian GNU/Linux 12 (bookworm)", "adapter": "debian_family", "adapter_status": "generic" },
  "profile": { "id": "generic-arm64", "version": "1.0.0", "matched_by": "generic_fallback" },
  "support": {
    "tier": "generic",
    "reason": "no_board_profile",
    "explanation_key": "support.generic.no_board_profile",
    "limitations": ["generic_mode"],
    "board_actions_allowed": false
  },
  "sensors": { "cpu_temperature_celsius": 45.3 },
  "boot_medium": { "type": "nvme" }
}
```

## The Gerät page

Since D-C135 the page is called Hardware and has the address `#/hardware`; the text below describes it as it was built in G4. Navigation had two entries, "Status" (the existing health view) and "Gerät" (`#/device`). The page shows the support status first (tier, explanation, profile, limitations), then hardware, operating system, sensors and boot medium, and the capability list with the probe source behind a disclosure. All texts come from `frontend/src/lib/locales/de.ts` (default) and `en.ts` (prepared, same keys).

| State | What the page shows |
|---|---|
| Compatible (Pi Zero 2 W + Raspberry Pi OS) | tier "Kompatibel" in the positive colour, its explanation (not fully tested on real hardware), limitations (about 512 MiB, only the install was tested) |
| Generic | tier "Generisch" in the warning colour and the notice "Generischer Modus" with the explanation; unknown values labelled "Unbekannt"; no board-specific action |
| Unsupported | tier "Nicht unterstützt" in the error colour and a notice with a diagnostic hint (for example, install a 64-bit ARM system) |
| API unreachable | an error message and a "reload" button |

The only control on the page is "reload". There is nothing to change on the device in G4.

## Host inventory (G8.2)

`backend/internal/host` says what else is set up on the host (ADR 0015 P10 H1, H2; amendment A4). It follows the rules of this document: typed facts of a closed set of kinds, files only, bounded reads, no program, no generic query, no shell; it never reads `/etc/passwd`, a host name or a hardware address. Unit facts come through the read path of the service list (ADR 0011-current section 6), which is the one place that runs `systemctl`. A unit that the list does not name is looked up among the unit files below `systemd/system` in `/etc`, `/run`, `/usr/lib` and `/lib` before it is called absent: while the unit-file states are still being read, an installed unit that is not loaded is not in the list; a link to `/dev/null` is a masked unit. It is not under `internal/plugin`: the service imports no plugin package.

**On demand only.** Nothing is read at start and nothing on a timer. A kind is read when `GET /api/v1/host` asks, kept for 10 s, and one read per kind runs at a time: whoever asks while it runs gets the same answer. The kinds of one request are read side by side. The first request after a start can wait up to about 4 s for the unit-file states of the service list. A root read (60 s) is not built in G8.2.

| Kind | Facts | Read from |
|---|---|---|
| `unit` | Each unit of the software table: `present`, `absent` or `unknown`, its active word and start mode | The service list, then the unit files |
| `package` | Each ref of the software table: `installed` (`package` with its version, `binary`, `snap`) or `not_installed` | `/var/lib/dpkg/status` (at most 32 MiB, only when the table names a package), the existence of the table's binaries and `/snap/bin/<name>` |
| `interface` | Each virtual interface with its kind: `wireguard`, `tun`, `bridge`, `veth`, `vlan` | `/sys/class/net/<if>/uevent`, `tun_flags`, `bridge/`, `device` |
| `kernel_feature` | `wireguard`, `bridge`, `nf_tables`, `overlay`: `present` or `not_loaded`. `tun`: `present`, `loadable`, `absent` or `unknown` (see [Capabilities](#capabilities)) | `/sys/module/<name>`, `/sys/class/misc/tun`, `/run/tmpfiles.d/static-nodes.conf`, `/proc/filesystems` |
| `network_backend` | NetworkManager, systemd-networkd, dhcpcd, ifupdown, Netplan: `active`, `inactive`, `present` or `absent`, and whether the configuration exists; more than one may be active | The service list, then the unit files; the existence of the configuration |
| `resolver` | Who owns `/etc/resolv.conf`: `systemd_resolved`, `network_manager`, `resolvconf`, `plain_file`, `other`, `missing` | The link's target; for a plain file the stub rule of ADR 0008 N0. No server address |
| `listener` | Each listening TCP port and bound UDP port: family, port, scope (`loopback`, `all`, `specific`) and owner (`root`, `oarfish`, `other`) | `/proc/net/tcp`, `tcp6`, `udp`, `udp6` (at most 1 MiB each). No address and no user name |
| `route` | The default route of IPv4 and IPv6: `present` with its interface, `absent` or `unknown` | `/proc/net/route`, `/proc/net/ipv6_route` |
| `firewall_backend` | nftables, UFW, firewalld, iptables with saved rules: `active`, `inactive` or `absent` | The service list, then the unit files |
| `container_engine` | The entries of the software table of the domain `containers`: `present` or `absent`. A socket is checked for existence only and never opened | The service list, then the unit files; existence |
| `manager` | Cockpit, Webmin, PackageKit, unattended-upgrades, snapd: `active`, `inactive` or `absent` | The service list, then the unit files |

**Software table.** `host.Product` is compiled in. It holds Tailscale (G9.1, [ADR 0016](adr/0016-tailscale-plugin.md) T5): unit, package, binaries, snap, socket, interface names, state folder and the known package source files; the engines come with G10. `host.ObjectOf` derives the state of ADR 0015 P10 H3 from these facts and from the ledger; an interface or a snap alone is `foreign` and cannot be confirmed. The mechanism is tested with a table of visibly fake refs. The small tables of network backends, firewall backends and managers are not plugin products; they name tools that manage a domain of the host.

**Unknown is not absent.** A source that cannot be read makes its kind `unknown` with no facts; a single fact may be `unknown` (a route table, the overlay entry). One unreadable listener table makes the whole kind unknown, so that a missing port is never reported as free.

**Bounds.** At most 64 facts per kind (`truncated` says when the list was cut); the largest possible answer stays below 256 KiB (`TestHostAnswerIsBounded`).

**Plugins.** `host.ForPlugin` keeps the kinds that a granted `host.read:<domain>` covers (`network`: interface, kernel feature, network backend, resolver, route, firewall backend; `containers`: container engine; `packages`: package, manager; `listeners`: listener) and of `unit`, `package` and `container_engine` only the plugin's own refs. It has no caller before G8.3.

**Preflight id.** `host.PreflightID(kind, ref, state)` is the id of ADR 0015 P10 H4 rule 3. The worker computes the same id for `host.probe`; the vector of the diagnostic object in state `absent` is held by the tests of the worker, the broker and this package.

### API: `GET /api/v1/host`

Session required, GET only, no body, `Cache-Control: no-store`; `503 host_unavailable` in a build without the inventory. A kind that is not ready within 8 s is `unknown` in that answer.

```json
{
  "schema_version": 1,
  "kinds": [
    { "kind": "network_backend", "status": "ok", "truncated": false,
      "facts": [ { "ref": "network_manager", "state": "active", "active": "active", "start_mode": "enabled", "config": "present" } ] },
    { "kind": "listener", "status": "ok", "truncated": false,
      "facts": [ { "ref": "tcp4:22", "state": "listening", "family": "tcp4", "port": 22, "scope": "all", "owner": "root" } ] },
    { "kind": "manager", "status": "unknown", "truncated": false, "facts": [] }
  ]
}
```

Every kind is always in the list, in the order of the table above. Fields that do not apply to a kind are left out. The Gerät page shows it as the card "Host" ([`UI.md`](UI.md#host-card-on-the-gerät-page-g82)).

**Tests** (`backend/internal/host`): the facts of a fixture host; the closed words; unknown never absent; the empty product table reads no package database; the table forms; the kinds equal the audit's host kinds; the preflight vector; the cache, the coalescing and nothing read without a request; the read recorder (only allow-listed paths are opened); privacy (a host name, a user name, a hardware address and a name server in the fixture never reach the answer); the bound of 64; the filter for plugins. Fuzz targets `FuzzParseSockets` and `FuzzParseDpkgStatus` are in `make fuzz`.

## Resource use

Detection reads about a dozen small files once at startup; the profile data is three small JSON files in the binary. The only per-request work is one sysfs read. ORB-NFR-001 asks for at most 35 MB idle RSS on the Zero 2 W: one idle reading on the device (`v0.1.0-alpha.3`) was `VmRSS` 9212 kB, see [Verification status](#verification-status). It is a single reading, not a measurement under load or over time. The binary-size change was reported in the G4 pull request.

## Requirement to test

Each MUST requirement in scope maps to at least one test (spec 12.4). `TestTraceabilityTableIsComplete` parses this table: every in-scope requirement must be listed, and every named Go test or frontend test must exist.

| Requirement | Tests |
|---|---|
| ORB-HW-001 board, vendor, SoC, architecture, OS, kernel in API and GUI | `TestDetectPiZero2W`, `TestDetectPi4`, `TestPiZero2WWithRaspberryPiOSIsCompatible`, `TestDeviceEndpointPiZero2W`, `Device.test.ts "shows model, SoC, OS, kernel"` |
| ORB-HW-002 hardware and OS detection separate; same Pi under both OS | `TestSameHardwareUnderRaspberryPiOSAndUbuntu`, `TestSameHardwareUnderUbuntu`, `TestHardwareDetectionNeverReadsOSFiles`, `TestOSDetectionNeverReadsHardwareFiles`, `TestOSDetectionIsIndependentOfHardware`, `TestArchitectureHardwareAndOperatingSystemAreSeparate` |
| ORB-HW-003 OS from `/etc/os-release` (ID, ID_LIKE, VERSION_ID, PRETTY_NAME) | `TestParseOSReleaseFields`, `TestParseOSReleaseQuoting`, `TestParseOSReleaseBounds`, `TestDetectRaspberryPiOS`, `TestDetectFallsBackToUsrLibOSRelease`, `FuzzParseOSRelease` |
| ORB-HW-004 functions follow real capabilities | `TestEveryCapabilityIsReportedWithSourceAndReason`, `TestPiZero2WCapabilities`, `TestMinimalSystem`, `TestEmptyFileSource`, `TestExpectedCapabilityMissingIsALimitation` |
| ORB-HW-005 no `pi` user, no `/home/pi`, no fixed network backend | `TestNoUserNameOrHomeDirectoryDependency`, `TestArchitectureNoHardcodedUserHomeOrPiTools` |
| ORB-HW-006 standard interfaces first, no Pi tool | `TestArchitectureDetectionRunsNoProgramsAndOnlySourceTouchesTheHost`, `TestDetectionOpensOnlyAllowListedFiles`, `TestDetectPiZero2W` |
| ORB-HW-007 unknown ARM64 starts in Generic Mode | `TestUnknownARM64IsGenericMode`, `TestDeviceEndpointGenericARM64`, `TestDetectUnknownARM64Minimal`, `Device.test.ts "shows Generic Mode"` |
| ORB-HW-008 schema-validated, data-only profiles | `TestShippedProfilesValidate`, `TestParseRejects`, `TestKindSpecificRules`, `TestRegistryRelationChecks`, `TestMatch` |
| ORB-HW-009 support status and limitations visible; no unearned Verified | `TestNoShippedProfileClaimsVerified`, `TestVerifiedRule`, `TestVerifiedOnlyForTestedCombination`, `TestShippedProfilesNeverProduceVerified`, `TestUnsupportedSystems`, `TestEveryAPIValueHasATranslation`, `Device.test.ts "shows model, SoC, OS, kernel"` |
| ORB-HW-010 Ubuntu as its own OS adapter, proven by architecture test | `TestDetectUbuntuAdapterBoundary`, `TestAdapterNamesIncludeUbuntu`, `TestSameHardwareUnderUbuntu`, `TestArchitectureHardwareAndOperatingSystemAreSeparate`, `TestArchitectureDetectionDoesNotImportTheServer` |
| ORB-GEN-004 offer functions by detected capabilities | `TestUnknownARM64IsGenericMode`, `TestRaspberryPi4HasNoBoardProfile`, `TestBoardOnUncoveredOSFallsBackToGenericMode`, `Device.test.ts "lists every capability"` |
| ORB-GEN-006 UI text from translation resources | `i18n.test.ts "English has exactly the keys of German"`, `TestEveryAPIValueHasATranslation` |
| ORB-NFR-015 Generic Mode is safe on unknown ARM64 | `TestUnknownARM64IsGenericMode`, `TestDeviceEndpointGenericARM64`, `TestUnsupportedSystems`, `Device.test.ts "shows Generic Mode"` |
| Privacy rules | `TestFixturesContainNoPrivateData`, `TestDetectionOpensOnlyAllowListedFiles`, `TestDeviceEndpointNeverExposesIdentifyingData`, `TestDeviceResponsesContainNoPrivatePatterns`, `TestCPUInfoSerialIsNeverKept` |
| API is read-only | `TestDeviceEndpointAcceptsOnlyGet`, `TestDeviceEndpointRejectsARequestBody`, `TestUnknownAPIPathsGetATypedNotFound` |

Acceptance tests: AT-002 `TestDetectRaspberryPiOS`; AT-003 `TestDetectPiZero2W`, `TestPiZero2WCapabilities`; AT-004 `TestSameHardwareUnderRaspberryPiOSAndUbuntu`; AT-005 `TestUnknownARM64IsGenericMode`; AT-027 `TestArchitectureHardwareAndOperatingSystemAreSeparate`, `TestSameHardwareUnderUbuntu`. These are fixture tests; AT-002 and AT-003 were also run on one real device (see [Verification status](#verification-status)).

## Verification status

**Verified by tests (no hardware, no network, no root):** everything above, against synthetic fixtures; the fuzz targets for the `os-release` parser and the compatible parser run for a few seconds in CI (`make fuzz`).

`TestDetectOnTheRealHost` additionally runs detection against the real `/proc` and `/sys` of the machine running the tests (skipped when it is not Linux), so real files are parsed in CI on a generic x86_64 runner. It asserts completeness and cleanliness only, nothing about what the machine is.

**Confirmed on a real device (2026-10-27):** one Raspberry Pi Zero 2 W Rev 1.0 (revision code 902120), an image reported as Raspberry Pi OS Lite 64-bit (Debian GNU/Linux 13, kernel `6.18.50+rpt-rpi-v8`), release `v0.1.0-alpha.3`, commit `b793b1069659f9ed85412b01523cc1f87e61df4f`, upgraded in place from `v0.1.0-alpha.2` with the stamped `install.sh` (its SHA-256 matched the signed `checksums.txt`). The full record is in [INSTALL.md](INSTALL.md#gate-g4-detection). Method: `GET /api/v1/device` on the device, the journal line `platform detected`, the "Gerät" page in a browser through an SSH tunnel, `VmRSS` from `/proc/<pid>/status`.

- Profile `raspberry-pi-zero-2-w` 1.0.0, `matched_by` `compatible`; SoC family `BCM2837`; OS adapter `raspberry_pi_os`, status `initial-target`.
- Tier `compatible`, reason `profile_not_verified`, limitations `memory_512mb` and `evidence_install_only`, `board_actions_allowed` true.
- All seven capabilities available (`procfs`, `sysfs`, `systemd`, `journald`, `cgroup_v2`, `cpu_temperature`, `boot_medium`); boot medium `mmc`; CPU temperature read, plausible value; `memory_total_bytes` 435318784 (415 MiB).
- The journal line `platform detected` showed `arch=arm64`, `os_adapter=raspberry_pi_os`, `profile=raspberry-pi-zero-2-w`, `tier=compatible`, `reason=profile_not_verified`.
- The Gerät page showed support status, explanation, limitations, hardware, OS, kernel, sensor, boot medium and capabilities; the technical details were collapsed.
- This confirms the device-tree compatible string `raspberrypi,model-zero-2-w` and a `/etc/rpi-issue` starting with `Raspberry Pi ` for that image. It also confirms that the service sandbox of the unchanged unit file leaves `/proc`, `/sys` and `/run/systemd` readable for detection (the unit needed no change).
- Idle memory: `VmRSS` 9212 kB about 6 minutes after the service restart, after the pages had been opened a few times (`v0.1.0-alpha.2` measured 7020 kB). ORB-NFR-001 asks for at most 35 MB, tolerated 45 MB. One reading, not a measurement under load.

AT-002 and AT-003 have therefore been run on this one device. They have not been run on any other device or image.

**Not verified:**

- **Ubuntu** in this check of G4: only fixtures and the architecture test. Later device results are in [`UBUNTU_PROBE.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UBUNTU_PROBE.md) and [`UBUNTU_QUALIFICATION.md`](UBUNTU_QUALIFICATION.md).
- **Other boards and other Raspberry Pi models**, and other images or versions of Raspberry Pi OS. A different image might lack `/etc/rpi-issue` or use other compatible strings; the effect would then be a lower tier (`debian_family` or Generic), not an unsafe one.
- **USB boot** classification has only been tested with a synthetic sysfs link; the real device boots from `mmc`.
- **Long-term memory use** and the service **under load**. The idle reading above is a single data point.

### Checking a device after the release

Run on the device, with the service running (the output has no serial number, address or host name by design; look through it before sharing anyway):

```bash
curl -s http://127.0.0.1:8484/api/v1/device
journalctl -u oarfish -n 30 --no-pager | grep 'platform detected'
tr '\0' '\n' < /proc/device-tree/compatible     # to compare with the fixture
head -n 1 /etc/rpi-issue                         # confirms the Raspberry Pi OS marker
grep VmRSS /proc/$(systemctl show -p MainPID --value oarfish)/status   # memory, a manual step
```

Expected for a Pi Zero 2 W with Raspberry Pi OS: model `Raspberry Pi Zero 2 W Rev 1.0`, SoC `BCM2837`, adapter `raspberry_pi_os`, tier `compatible`, boot medium `mmc`, all capabilities available (journald depends on the image).

## Installed board lists (ADR 0026)

Besides the built-in profiles, Oarfish takes a signed list of board and SoC profiles from `release/boards/` of the default branch or as an upload (`POST /api/v1/boards/check`, `POST /api/v1/boards/upload`). `GET /api/v1/device` names it in `profile_list` (`number`, 0 for built-in only; `skipped`). See [ADR 0026](adr/0026-board-profile-lists.md).
