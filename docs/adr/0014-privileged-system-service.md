# ADR 0014: The privileged system service: two processes with one pattern, short-lived workers, a signed catalogue, the administration mode at the root side, and OS updates

- Status: **Accepted** (2026-11-28, accepted by the owner in chat with the changes of the second review of 2026-11-28; D-C108, [amendment A1](#amendment-a1-owner-decisions)). Implemented in part: the administration mode at the root side ([A3](#amendment-a3-tr1b-1-as-implemented)), the worker mechanism with the diagnostic `worker.probe` ([A4](#amendment-a4-tr1b-2-as-implemented)) and the password change order ([A5](#amendment-a5-password-change-order)), released since `v0.1.0-alpha.18`; no operating-system operation and no OS update (S6) is implemented.
- Rests on D-C101 items 1 to 3, D-C103 item 4 and D-C105 items 5 and 6. Amends [ADR 0010](0010-update-helper.md) and [ADR 0011](0011-privilege-broker.md) when TR1 implements it
- Written against: `main` at commit `7da4e2678c3b74ccb9b859497f96a0203276cfc5` (merge of PR #76), release `v0.1.0-alpha.17`
- The root-level part is implemented by TR1 (S5), the unit generator and the `sysusers` step by G8, the operations of OSU1, F2, G9 and G10 by their own steps

Labels as in [ADR 0012](0012-lan-access-https.md#how-to-read-this-adr); since the acceptance a proposal is decided design that is not implemented yet. Findings "F-n" are those of the interim assessment of 2026-11-27 (private, not in the repository).

## Context

| # | Statement | Source |
|---|---|---|
| P1 | Two root programs, socket-activated, standard library only, empty capability set: the update helper (writes below `/opt/oarfish`) and the broker (no writable path, no network) | **Fact** ADR 0010 and 0011, "Current state" |
| P2 | The broker's limits: 16 MiB soft memory limit, `MemoryMax=32M`, `RuntimeMaxSec=300`, 100 s per operation, one mutating operation at a time, 256 KiB output | **Fact** `backend/cmd/oarfish-broker/main.go:48-57`, `systemctl.go:23`, `install/oarfish-broker.service` |
| P3 | The password and every confirmation are checked only in the unprivileged service; a process that runs as `oarfish` can do everything the broker and the helper offer | **Fact** ADR 0011 B4, TB1; ADR 0010 T1 |
| P4 | One power operation per broker lifetime, kept in memory, so once per boot, every boot (F-12) | **Fact** `backend/cmd/oarfish-broker/broker.go:21`, `:350-365`; ADR 0011 "Risks" |
| P5 | A new root file, unit or user needs an installer run: two bundle shapes, links made by the installer only (F-3) | **Fact** `backend/internal/relverify/manifest.go:167-173`, ADR 0010 U15 rule 3 and 8 |
| P6 | `apt-get -s upgrade` as an unprivileged user takes 6.7 s (`apt list --upgradable` 5.4 s); `apt-get -s dist-upgrade` peaks at 111 MB resident; the device has 415 MB | **Device observation (DB1)** |
| P7 | The package lists are from 2026-10-22, about five weeks old, and the simulation says "0 upgraded". `apt-daily.timer` and `apt-daily-upgrade.timer` are active, but no `APT::Periodic` setting exists and `unattended-upgrades` is not installed, so nothing refreshes the lists | **Device observation (DB1)**. It confirms the assumption of [`UBUNTU_PROBE.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UBUNTU_PROBE.md) U6 for this image |
| P8 | Kernel, boot and firmware packages here: `linux-image-rpi-v8`, `linux-image-rpi-2712` and their versioned packages, `linux-base-*`, `raspi-firmware`, `rpi-eeprom`, `firmware-*`, `initramfs-tools*`. No `/run/reboot-required`, no `needrestart` | **Device observation (DB1)** |
| P9 | The origins in the package lists name the security archive (`l=Debian-Security`) | **Device observation (DB1)** |
| P10 | Ubuntu: security updates daily by unattended-upgrades, `needrestart` installed, kernel `linux-raspi`, no swap | [`UBUNTU_PROBE.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UBUNTU_PROBE.md) U5, U6 |
| P11 | The helper may manage Oarfish releases only, without package access (ORB-UPD-007); the helper and the web process are strictly apart (10.1 item 7) | **Fact** specification 6.12, 10.1 |

A package installation needs the network, almost every path, real capabilities, minutes and more than 100 MB (P6). The broker's sandbox (P2) forbids all of it, on purpose (F-4).

## Decisions proposed

### S1. One service or two

**Two processes stay, with one pattern, and the heavy work moves into short-lived workers.** "The privileged system service" of D-C101 is the name for all three parts together.

| Part | Role | Changes |
|---|---|---|
| **Update helper** | Oarfish releases and the component set, recovery at boot | Keys (ADR 0013), LAN health (ADR 0012), reads the grant of S3 |
| **Broker** | The only door for every other root operation: peer check, catalogue, grant, limits, journal line. Does small operations itself (systemd calls), starts a worker for the rest | Catalogue (S2), grant (S3), workers |
| **Workers** | One transient systemd unit per running operation, one program per class, with the sandbox of that class; ends when the operation ends | New |

- **Why not one process.** The helper must be able to repair a broken broker and must not depend on it at boot (ADR 0010 U7); ORB-UPD-007 keeps package access out of it (P11); and one process would need the union of all sandboxes. **Why not one program per feature,** which D-C101 item 1 rejects: the broker is the single door with one protocol, one catalogue, one authentication and one audit shape. A worker has no socket and no protocol; it gets its typed request from the broker on standard input and writes a typed result.
- **How a worker starts.** The broker runs `/usr/bin/systemd-run` with a fixed argument list per class, compiled in: unit name `oarfish-op-<class>.service`, the program `/opt/oarfish/components/active/oarfish-worker <class>`, `--property=` lines for the sandbox, memory, time and `Nice`. No part of it comes from a request. A worker lives in its own control group, so it survives the broker's idle exit and a restart of the service, and `dpkg` is not cut off by either.
- **Classes at the start:** `packages` (network, writes the system, package capabilities; `RuntimeMaxSec` 60 min), `hostread` (no network, everything read-only, the host's mounts visible), `netread` (`AF_NETLINK` only). Later: `files` (F2), `tailscale` (G9), `containers` (G10), each with its own design stop. **A worker that only reads runs without root where it can** (`DynamicUser=yes`, no capability): `os.plan` and `os.auto_status` (the simulation works unprivileged, P6) and `network.wifi` (**Assumption**: the nl80211 read needs no capability; checked by the step that builds it). `storage.mounts` stays root, because it reads the mount table of another process. **`MemoryMax=` does not take effect on the reference image** (ADR 0011 A4), so the memory bounds of the workers are text there; the bound that works is one package operation at a time and the memory check before it (S6).
- The pattern both root programs share stays a pattern, not shared request code (ADR 0010 U2 rule 5): socket and peer check, one JSON line, closed codes, fixed argument shapes, a test that compares the lists with the ADR.

Alternatives: *one always-running daemon* (resident memory, ADR 0010 U1); *widening the broker's sandbox* (every small operation would then run with package rights); *a unit file per worker class in `/etc`* (S5 makes it possible, but a transient unit needs no file); *PackageKit* (not installed, P8; a resident D-Bus service with its own policy); *polkit rules for the service* (rejected by ADR 0011).

### S2. The catalogue

- **Operations are code.** An operation is a name, a typed argument struct with validators, a class, a risk level, the proof it needs (S3) and its fixed programs. It is compiled into the broker and the worker. **No file, plugin, model or server can define one**; there is no field for a command, a program or a free path (ORB-SEC-012, AGENT_RULES 5.1).
- **`catalogue.json`** in the component set is the readable description of the same table: `catalogue_version`, and per operation name, version, class, risk and proof. A test keeps it equal to the code. The broker's `status` answers with the version and the names.
- **It grows with a component update:** signed by the component key (ADR 0013 R1), second confirmation, `known-good` and rollback as today. No installer run, because the workers are one program in the set and the sandboxes are compiled in.
- **Unknown is refused.** An unknown operation is `operation_unknown`, an unknown argument or version `bad_request`. The service shows a function only when the running broker names its operation (ORB-GEN-004), so an older broker after a rollback hides it instead of failing.
- **Plugins** (G8) get operations through the capability check of ADR 0011 B7. It is a boundary only if plugins run under their own uid (F-6); that is G8's decision. An assistant plugin never gets an operation that changes something (ORB-SEC-012).

### S3. The administration mode (D-C105 item 5)

**Where the 15 minutes are kept: at the root side.** With LAN access on, the process that faces the network should not be the only place that decides whether a root action is allowed (P3). What that buys, and what it does not, is said after the table below.

1. The person enters the password once. The service passes it to the broker (`admin.open`); the broker checks it against a **root-owned verifier** `/var/lib/oarfish-broker/verifier` (0600, an Argon2id PHC string of its own).
2. On success the broker makes a 256-bit **grant**, stores its SHA-256 and the deadline (`CLOCK_BOOTTIME`, now + 15 minutes) in `/run/oarfish-broker/grants/` (root-owned, tmpfs, and kept when the broker exits; a `RuntimeDirectory=` is removed at stop, so this needs another way, checked by the spike of S5) and returns the grant. The service keeps it in the memory of that session only, never in the browser.
3. Every operation that changes something carries the grant. The broker checks it; **the helper checks the same file** before `activate`. At most 8 grants (the session maximum).
4. **15 minutes from the password, not extended by use** (since A15 the person chooses the time). Afterwards the page asks again when the next action needs it. A running operation is not interrupted.

| Ends it early | How |
|---|---|
| Sign-out, session expiry, eviction | The service sends `admin.close`; even if it did not, the grant is gone with the session memory |
| Password change | The broker deletes **all** grants when it replaces the verifier |
| Restart of the service (also by an update) | Session memory is gone; the service sends `admin.close_all` at start |
| Reboot | `/run` is empty |
| The person | Button "Administrationsmodus beenden" |

- **The verifier.** Written by `admin.enroll` when none exists (first setup, and once on a device that already has an account, at the next password entry). Replaced only by `admin.change` with the old password. Lost password: the documented recovery as root deletes both files ([`AUTH.md`](../AUTH.md#lost-password)). First enrolment trusts the service of that moment; stated.
- **Cost.** The broker links `golang.org/x/crypto/argon2`, the module that is already reviewed for the service (D-C49); that is **a third-party package in a root program**, which ADR 0011 B1 excluded, so it needs the owner's word. The hash needs 19 MiB for about 0.45 s; the soft limit of 16 MiB (P2) is raised for it, and the memory is returned. Only one of the two sides hashes for one password entry.
- **Limiter at the root side:** from the 5th consecutive wrong password 1 s, doubling to 1 minute, in `/run`. The LAN cannot reach it without a session; the lanes of [ADR 0012 N6](0012-lan-access-https.md#n6-the-login-limiter) come before it.
- **What the page shows.** In the header, while it is open, "Administrationsmodus, noch 12 Min." with the button to end it. An action that needs it opens the password dialog once and then goes on with the action. Reading a state never needs it.

**Which actions need what**

| Level | Actions | Proof |
|---|---|---|
| State | operations without arguments that only report a state (`os.plan`, `os.auto_status`, `storage.mounts`, `network.wifi`, plugin status and lists) | session |
| Content | reading content as root (`files.*`, `containers.inspect`, `.logs`) | administration mode |
| Change | start, stop, restart of a service; refresh of the package lists; OS updates of the ordinary groups; Oarfish update; plugin installation | administration mode, and one click on a dialog that says what happens |
| Extra | shutdown; component update (the existing second dialog); kernel, boot and firmware updates | administration mode, and a second, separate dialog that names the consequence |
| Commit-confirmed | network and certificate settings | administration mode, and the confirmation within 3 minutes ([ADR 0012 N8](0012-lan-access-https.md#n8-the-setting-and-commit-confirmed-changes)) |

**This changes accepted rules:** the fresh password for reboot and shutdown (D-C87 item 7) and for the Oarfish update (ADR 0010 Q3, D-C55) becomes the administration mode; service actions, today one click without a password (D-C87 item 7), need it. A reboot is a click within it (D-C105 item 6). The level "State" reads ORB-SEC-012 so that a report without arguments is not a root **action**; the specification does not say this, so it is part of D-DRAFT-DB1-29 and needs a sentence in ORB-SEC-012 if accepted.

**What the root side protects against, and what not (second review, H3).** The password of the mode is the password of the sign-in. A service that is taken over sees it at the person's next sign-in, can keep it, and can then call `admin.open` itself at any time, at night and after every boot. The root side therefore does **not** protect against a service that has captured the password. It does protect: against a logic error of the service that would run a root action without the mode; against a stolen or left-open session; and in the window between a takeover and the person's next sign-in, in which the attacker has no grant. TB1 and T1 shrink by that, not more. The price: third-party code in a root program, a second password store, and TP6. The owner accepted it with this knowledge (A1). The remedy after a takeover is a new installation. With a user of the hardware that can become root, such a service gains more: Amendment A14.

Alternatives: *the 15 minutes in the service's session* (simple, no new code as root, but P3 stays, now with LAN exposure; the fallback if the owner does not want Argon2id in a root program); *a password per dangerous action* (D-C105 decided otherwise); *a sliding window* (an open tab would keep it open).

### S4. First list of operations

Names are proposals; each step fixes its own in its amendment. Risk: **L** reads, **M** changes something that can be undone, **H** can cut access, or is close to root.

| Operation | Step | Class | Arguments | Risk | Note |
|---|---|---|---|---|---|
| `admin.enroll`, `.open`, `.close`, `.close_all`, `.change` | TR1 | broker | password(s), grant | H | S3 |
| `service.start`, `.stop`, `.restart`, `system.reboot`, `system.poweroff` | exist | broker | as ADR 0011 | M, H | now with a grant |
| `os.refresh` | OSU1 | `packages` | none | M | `apt-get update` |
| `os.plan` | OSU1 | `packages` (read-only variant) | none | L | simulation, writes the plan file |
| `os.apply` | OSU1 | `packages` | plan id, group (`security`, `regular`, `system`) | H | S6 |
| `os.repair` | OSU1 | `packages` | none | M | `dpkg --configure -a` after an interruption |
| `os.auto_status` | OSU1 | `hostread` | none | L | the system's own automatic updates |
| `storage.mounts` | after TR1 | `hostread` | none | L | S7 |
| `network.wifi` | after TR1 | `netread` | none | L | SSID, one nl80211 read (ADR 0012 N10) |
| `mdns.install` | later | `packages` | none | M | one fixed responder package per OS adapter, where none answers (ADR 0012 N2) |
| `system.hostname_set`, `.hostname_revert`, `.hostname_confirm` | ONB2 | `hostname`, `hostname`, `broker` | `.hostname_set`: the name (one DNS label); the others none | H, M, L | The device name through the system's own interface, with a kept previous name and a way back ([A9](#amendment-a9-the-device-name-as-a-typed-operation-onb2)) |
| `files.list`, `files.read` | F2 | `files` | root id from a compiled-in list, relative path, offset | **H** | The only operations with a path (F-10): resolved beneath the root without following links out, block list, size limit, masking (ORB-FIL-001 to -004). F1 decides the roots |
| `tailscale.plan`, `.install`, `.remove` | G9.2 | `packages` | the install: the id of the plan; install and remove: the preflight id (both 64 hex digits) | M, H, H | One pinned source and key, compiled in ([ADR 0016](0016-tailscale-plugin.md) T1, T2) |
| `tailscale.status`, `.use` | G9.1 | `tailscale` | `.use`: the preflight id | L, M | `.use` is the confirmation of a foreign installation (ADR 0016 [A2](0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented)) |
| `tailscale.login_start`, `.up`, `.down`, `.logout` | G9.2 | `tailscale` | none | H, M, M, M | The service never becomes an operator of the daemon; a login into a foreign network is a way in (F-4): the login address is shown and confirmed |
| `op.status` | G9.2 | `broker` | the id of the operation (64 hex digits) | L | The phase and the result of a package operation |
| `containers.list`, `.inspect`, `.logs` | G10 | `containers` | engine, container id | M | environment values are never returned (F-4, secrets) |
| `containers.start`, `.stop`, `.restart` | G10 | `containers` | engine, container id | M | |
| `containers.deploy` | G10 | `containers` | template id, typed values | **H** | The engine socket is root (R-09): fixed templates only, no mounts, privileges or host network from a request |

**Never in the catalogue:** a shell, a command line, a program name, an environment, a free path, a unit file, a package name chosen by the request, a package source from a request (ORB-SEC-012). The web terminal of D-C101 item 1 would be a plugin with its own decision, not an operation.

### S5. What TR1 puts in place at root level

So that no device needs the installer again (D-C101 item 1, F-3). With the open set form and `systemd-run`, a later component update can bring every further root-level piece itself, so TR1 puts in place only what cannot come later:

| Item | What | Why |
|---|---|---|
| Root public keys, threshold, list | ADR 0013 R6 | cannot be added later |
| Component set, open form | The manifest lists the files of the set; the helper accepts every name of the pattern `oarfish-*` and `catalogue.json`, at most 16 files, modes 0644 and 0755, with the set hash and the number of ADR 0013 R1 (name, mode and SHA-256 of every file). The closed list of seven goes | new programs without a new bundle shape |
| Workers through `systemd-run` | `oarfish-worker` in the set; the sandbox tables in the broker | S1 |
| Existing links | The six unit links, the two in `/usr/libexec` and the wants links stay as they are | nothing else needs `/etc` in TR1 |
| Directories | `/var/lib/oarfish-broker/` (root, 0700), the grant directory (root, tmpfs, kept across the broker's exit), `/var/lib/oarfish-broker/public/` (0750 `root:oarfish`, result files the service may read), the workers' request and result directory (root, 0700) | S3, S6 |
| Helper unit | `IPAddressAllow=` for the private ranges | ADR 0012 N9 |
| Broker unit | state directory, memory for Argon2id, permission to start transient units | S1, S3 |
| Service | settings file, TLS directory | ADR 0012 |

**Moved to G8, with a spike of their own:** the unit generator and the `sysusers` step. TR1 has no user for either, and the generator would run early as root at every boot.

**How a later component update adds a persistent unit or a system user without the installer.** A later set brings a worker class `setup` whose sandbox (compiled into the broker of that set, signed by the component key) has write access to **exactly one target**: for a unit, the link names of a compiled-in list in `/etc/systemd/system`, pointing into `components/known-good`; for a user, the one file `/etc/sysusers.d/oarfish.conf`, after which it runs `/usr/bin/systemd-sysusers` on that file only (names with the prefix `oarfish-`, no login shell, no fixed id). The helper starts it through the broker after the component commit, like any worker. If G8 prefers the generator, it writes only unit texts compiled into itself and reads no unit file; then it can stay below 200 lines.

**Device spike before TR1 is built** (as G6.1 and G7.1 were), for systemd 257 and 255:

1. `systemd-run` works for root under the broker's sandbox, and which capability it needs.
2. The grant directory survives the end of the broker (idle exit, `RuntimeMaxSec`); a `RuntimeDirectory=` is removed at stop, so it needs another place or `RuntimeDirectoryPreserve=` (second review, M7).
3. A worker's request and result do not depend on a living broker: the request is a file the broker writes before the start, the result a file the worker writes; broker and service read the result later (M7).
4. A worker of 60 minutes is not ended by the broker's `RuntimeMaxSec=300`, because it is its own unit.

If one fails, TR1 stops for an owner decision; the answer must not silently become a capability (ADR 0010 U10). **Results for systemd 257** (Raspberry Pi OS card): [amendment A2](#amendment-a2-spike-before-tr1-spk1-findings); all four hold, and the spike found that `/run` is writable in the broker's sandbox. systemd 255 (Ubuntu card) is still open.

### S6. OS and kernel updates (OSU1; D-C105 item 6, ORB-OSU-001 to -003)

**Nothing happens by itself.** Oarfish has no timer for it; looking, refreshing and installing are clicks.

- **How the service gets the list without running a program.** The worker runs the simulation and writes `os-plan.json` into `/var/lib/oarfish-broker/public/`; the service reads that file. The plan holds: a plan id (SHA-256 of the sorted package changes), the time, **the age of the package lists**, per package name, installed and new version, origin, group and download size, the sums, the disk space needed and free, packages held back, and whether a reboot is expected.
- **Age first.** P7 shows why: five-week-old lists say "0 updates". The page never says "up to date" from old lists. It says when the lists were refreshed and, beyond 24 hours, "Stand unbekannt" with the button to refresh (`os.refresh`).
- **Shapes (Assumption, from memory; OSU1 checks them on the device before it builds).** `apt-get update`; the simulation `apt-get -s --with-new-pkgs upgrade` (the `Inst` lines carry the origin, P9); `apt-get --print-uris` for the sizes. `upgrade` cannot be limited to the packages of a plan or a group (second review, M8), so the installation is likely `apt-get -y --no-remove install <package>=<version> ...` with exactly the packages and versions of the plan and the group, cleared environment, `DEBIAN_FRONTEND=noninteractive`, `--force-confdef` and `--force-confold`. "Never removes a package" must then be shown by `--no-remove` and by the re-simulation, not by the verb. A new kernel is a new package (P8) and is named in the plan. `dist-upgrade`, release upgrades, removing and choosing packages are not offered.
- **Plan before the click (ORB-OSU-002).** The page shows groups, packages, download size and the reboot need. `os.apply` takes the plan id and a group; the worker simulates again, and a different result is `plan_changed` with nothing installed.
- **Groups.** `security`: origin of the security archive (Debian-Security; on Ubuntu the `-security` pocket and ESM). `regular`: the rest. `system`: kernel, boot loader and firmware, by compiled-in name patterns **per OS adapter**, whatever the origin, also when it is a security update, and marked as such:

  | OS adapter | `system` patterns |
  |---|---|
  | Raspberry Pi OS | `linux-image-*`, `linux-base*`, `linux-headers-*`, `raspi-firmware`, `rpi-eeprom*`, `firmware-*`, `initramfs-tools*` |
  | Ubuntu | `linux-raspi*`, `linux-image-*`, `linux-modules-*`, `linux-headers-*`, `linux-firmware*`, `flash-kernel`, `u-boot-*`, `rpi-eeprom*`, `initramfs-tools*` |

- **`system` apart (ORB-OSU-003).** Own section, own extra dialog, installed alone. Offered only when the board profile and OS adapter allow it (a new profile capability; at first the reference profile with Raspberry Pi OS); elsewhere it is shown **read-only** with the reason. **The worker checks it itself**, because the profiles live in the service binary: it reads the board model from the device tree and the OS from `/etc/os-release` and compares them with a compiled-in list of allowed combinations. Checks before: free space on `/boot/firmware` and `/`, no under-voltage flag where one can be read, no Oarfish update. An EEPROM boot loader is never flashed by an Oarfish action; where the package does it at the next boot, the dialog says so.
- **Memory (P6, ORB-NFR-002).** `apt` and `dpkg` are programs of the operating system that a worker starts; the proposal is that they do **not** count against the 80 MB of the Oarfish process set (ORB-NFR-002), like other system programs (the idea of ORB-NFR-017). The specification does not say so, and ORB-OSU-001 asks for the display "innerhalb des Speicherbudgets"; both places are in the list of amendments and are decided with OSU1. One package operation device-wide; refused during an Oarfish update and the other way round (the same shared lock as ADR 0011 B6; since G9.2 the installation and removal of Tailscale take it, ADR 0016 T9). `Nice` and idle I/O class. On a device without swap (P10) the plan step checks the available memory first and says "not enough memory" instead of starting. *Estimate:* an installation needs no more than the simulation plus `dpkg`; OSU1 measures it.
- **While it runs.** The service shows phases and package counts from a progress file, no raw output. A lost browser, a restart of the service or the end of the administration mode does not stop it. Inputs for OSU1: `needrestart` on Ubuntu can restart services during the run, and a hard end after 60 minutes (`RuntimeMaxSec`) would stop `dpkg` in the middle of its work; OSU1 decides the limit and what happens at it. Output of `apt` is untrusted text: bounded, never shown as it is, kept as a file only root reads for the last run.
- **Result check.** After the run the worker simulates again and compares installed versions with the plan: `success`, `partial` (with the packages), `failed`, `interrupted`. After a power cut `dpkg --audit` finds half-configured packages; the page offers `os.repair`. **There is no rollback of packages**, and the dialog says so before the click (specification 4.1: "Rollback-Hinweis"): what helps is a backup, and for a kernel the previous one, if it stays installed (**Assumption**, checked by OSU1).
- **Reboot.** Needed when the running kernel is not the newest installed one of its flavour, when `/run/reboot-required` exists (Ubuntu, P10), or after a change of group `system`. On Raspberry Pi OS nothing writes that file (P8), so the first rule carries it. After library updates the page recommends a reboot. The reboot is a click of its own (D-C105 item 6).
- **The system's own automatic updates.** `os.auto_status` reads `apt-config dump` (periodic and unattended-upgrades settings), whether the package is installed and the time stamps of its last run. The page shows one of: "Das System installiert Sicherheitsupdates selbst" with the last run (Ubuntu, P10), or "Das System installiert nichts selbst" (Raspberry Pi OS, P7). **Oarfish neither switches them on or off nor changes their files in the MVP.** It respects them: when the package lock is held, it waits up to 60 s and then answers `os_busy` ("Das System installiert gerade selbst Updates"); it never removes a lock or ends a process. A plan made before an automatic run ends as `plan_changed`.

Alternatives: *reading `/var/lib/apt/lists` and the `dpkg` status in the service* (world-readable, **Device observation (DB1)**, but more than 100 MB of text and a resolver of one's own; S1 of ADR 0008 judged it the same way); *running the simulation in the service* (possible unprivileged, P6, but 111 MB inside the service's budget and a program in the web process); *switching on unattended-upgrades for the person* (Oarfish installs nothing by itself in the MVP).

### S7. The host view of mounts

`storage.mounts` (class `hostread`: root, no network, `ProtectSystem=strict`, no `ProtectHome` and no private `/tmp`, so the host's mounts are visible and read-only) reads `mountinfo` and calls `statfs` for real file systems, and returns device, mount point, type, size and use. It closes the open point of SF1 (a real partition under a path that the service's sandbox hides, ADR 0008 "SF1 open"). The service keeps its own reading as the normal path and asks the broker only when `mountinfo` shows a real file system under such a path, at most once per 60 s and only while the page is open. Not part of TR1; the reference image has no such mount.

### S8. The reboot loop

Finding F-12, ADR 0011 "Risks" (P4). With S3 a power operation needs a grant, a grant needs the password, and a reboot deletes all grants. In addition: **no power operation in the first 180 s after boot** (`CLOCK_BOOTTIME`), so that the person always has a window to sign in. For a logic error of the service, a stolen session, or a takeover before the next sign-in, that closes the loop.

**Residual risk, said plainly (second review, H3):** a taken-over service that has captured the password (S3) can open a grant after every boot and keep rebooting the device, with 180 s between the reboots. The remedy is a new installation. No persistent counter is added: it would slow the loop, not stop it, and it costs SD writes.

### S9. The configuration file of 8.2

**Fact:** no code reads `/etc/oarfish/config.json` (F-5 item 8). **Recommendation: 8.2 names the settings store of H1** (`/var/lib/oarfish/settings.json`, written by the service, validated and atomic, ORB-NFR-013), and the row `/etc/oarfish/config.json` is removed when TR1 lands. Reason: the settings are the service's own behaviour (language, update notice, LAN); a root write for each of them would add an operation without adding protection, because a compromised service can ignore any file. Settings that change the **system** are typed operations, not entries of a file. `/etc/oarfish/secrets/` stays (D-C47). Alternative: the privileged service writes `/etc/oarfish/config.json`; rejected for the reason above.

### S10. Audit

- The service stays the only writer of the audit file (ADR 0009 E7, ADR 0011 B5), one entry per root action with user, action, target, result and correlation ID. New actions: `admin_opened`, `admin_closed`, `admin_failed` (aggregated), `os_refresh`, `os_update_started`, `os_update_finished`; new targets: `admin`, `os/<group>`. Package names are not audited one by one; the entry carries the count, and the plan id links to the result file.
- **New: a record at the root side.** Because the journal is volatile on the reference image (ADR 0010 A6) and the service is the part that may be compromised, the broker appends one line per changing operation to `/var/lib/oarfish-broker/operations.jsonl` (root, 0600, 2 files of 256 KiB): time, operation, typed target, result, correlation ID, the first 8 hexadecimal digits of the grant's hash. The service shows it read-only through `status`-like paging and marks operations without a matching audit entry. *Estimate:* below 5 KB per day.
- Never recorded: passwords, grants, output of programs, host names, addresses (ORB-SEC-007).

## Threats

| # | Threat | Answer | Residual |
|---|---|---|---|
| TP1 | Code execution in the service | Closed catalogue; every change needs a grant, made at the root side from the password | Until the next sign-in the attacker has no grant. After it the attacker has the password (it is the sign-in password) and can open grants at will, reboots included (S8); the remedy is a new installation |
| TP2 | A worker class is wider than its operation | One class per kind of work, sandbox compiled in, signed by the component key | `packages` is root by nature: maintainer scripts of the distribution run |
| TP3 | Hostile package source | Only the sources the system already has; the request names no source or package | A source an administrator added |
| TP4 | Interrupted installation | Transient unit of its own, result check, `os.repair` | A power cut during a kernel update on one SD card |
| TP5 | The generator breaks the boot (G8, if it comes) | Runs from `known-good`, ends with success, no links on error | systemd behaviour until the spike |
| TP6 | The root verifier and the account disagree | Changed in one flow, the root side first; a mismatch is shown with the recovery | A crash between the two writes: the old password opens one, the new one the other, until the change is repeated |
| TP7 | Plugin reaches the broker | Peer uid and capability (G8) | Root side built in G8.2 (A6); the core side in G8.3 (A7) |

## Amendments this ADR needs when accepted

ADR 0011 (B1, B2, B4, B5 and D-C87 item 9: the broker also writes `operations.jsonl`, B6: a worker takes the shared lock, B7, B8, TB1, "Risks"), ADR 0010 (U2 lists and rule 5 as a pattern, U5 bundle shape, U9 and Q3, U15 rules 2 and 3, A20), ADR 0009 (A7, new values), D-C49 (the argon2 package in the broker), D-C55 and D-C87 items 7 and 8, specification 6.11 (ORB-SEC-012, state reports: made in 0.4.8 with D-C108), 8.1, 8.2, 8.6, 6.4 (ORB-OSU-001: the condition "ohne Programmaufruf" is met for the service only, and "innerhalb des Speicherbudgets") and 11 (ORB-NFR-002: whether `apt` counts). None except the ORB-SEC-012 sentence is made by DB1; TR1, G8 and OSU1 make them with the code.

## Draft decisions for the owner (as proposed; decided in A1)

| # | Draft decision | Recommendation |
|---|---|---|
| D-DRAFT-DB1-25 | One service or two | Helper and broker stay two with one pattern; heavy work in transient workers that the broker starts |
| D-DRAFT-DB1-26 | Catalogue | Operations are compiled code, described in a signed `catalogue.json`, grow with a component update, unknown is refused |
| D-DRAFT-DB1-27 | Where the administration mode is kept | At the root side: verifier and grants of the broker, 15 minutes fixed; the helper checks the same grant |
| D-DRAFT-DB1-28 | Argon2id in the broker | Allow `golang.org/x/crypto/argon2` in this root program (needed for 27) |
| D-DRAFT-DB1-29 | Which actions need what | The table of S3: a state report needs the session only, reading content as root and service actions need the mode, reboot is a click within it, shutdown, component and kernel updates have an extra dialog |
| D-DRAFT-DB1-30 | First list of operations | The table of S4 as the frame; each step fixes its own |
| D-DRAFT-DB1-31 | Root level of TR1 | The table of S5: open component shape, unit generator from `known-good`, `sysusers` step, directories; a device spike before the build |
| D-DRAFT-DB1-32 | OS updates: list and plan | Worker simulates and writes a plan file; list age shown first; only the packages of the plan; never a removal |
| D-DRAFT-DB1-33 | Kernel, boot loader, firmware | Own group by name patterns per OS adapter, own dialog, only where the profile allows, otherwise read-only |
| D-DRAFT-DB1-34 | The system's automatic updates | Show and respect, never change; wait 60 s for the lock |
| D-DRAFT-DB1-35 | Host view of mounts | Read operation `storage.mounts` after TR1, only when needed |
| D-DRAFT-DB1-36 | Reboot loop | Closed by the grant, plus no power operation in the first 180 s after boot |
| D-DRAFT-DB1-37 | `/etc/oarfish/config.json` | 8.2 names the settings store; the row goes with TR1 |
| D-DRAFT-DB1-38 | Audit | Service audit as today, plus a small root-owned record of changing operations |

## Not decided here

- The plugin process model and the uid of plugins (G8), the design stops of F1, G9 and G10 and their final operation lists.
- Network changes through the GUI (Wi-Fi is behind the MVP, 4.3); the commit-confirmed pattern with the timer at the root side is named in ADR 0012 N8 only.
- Switching the system's automatic updates on or off, release upgrades, choosing or removing packages.
- A kernel update on boards other than the reference profile; Ubuntu execution before G12 (shown read-only until then is the likely answer of OSU1).
- The wording of texts and the place of the pages (OSU1, VR1).
- Everything marked as an assumption in S5 and the memory of a real installation: the spike before TR1, and OSU1.

## Amendment A1: owner decisions

Accepted by the owner in chat on 2026-11-28 after the review in chat and the second review of 2026-11-28 (private, not in the repository), recorded as **D-C108**. The body above already carries the changes.

- **As recommended:** D-DRAFT-DB1-25, 26, 29, 30, 34, 35, 37, 38. With 29 the level "State" is part of ORB-SEC-012 (specification 0.4.8).
- **With changes:**
  - **27, 28:** the administration mode stays at the root side with Argon2id in the broker; S3, S8 and TP1 now say what it protects against and what not; the lifetime of grants and workers is on the spike list (S3, S5; second review H3, M7).
  - **31:** split. TR1 puts in place the root keys, the open set form with the hash of ADR 0013 R1, `systemd-run` for workers and the directories; the unit generator and the `sysusers` step move to G8 with their own spike; S5 shows how a later component update adds a persistent unit or a system user (M6, M1, M7).
  - **32:** the `apt` shapes are assumptions to be checked on the device in OSU1 (install of the plan's packages with versions and no removal); one sentence on ORB-NFR-002, and both places in the list of amendments (S6; M8, M9).
  - **33:** the worker checks that the combination allows the group `system` (S6; N10).
  - **36:** 180 s after boot stays; the claim is corrected and the residual risk named (S8; H3).
- **Also applied:** reading workers without root where possible (S1; N2); the operation `mdns.install` as a later entry (S4; N3); the missing amendments of ADR 0011 B5, B6 and D-C87 item 9 (N4); `MemoryMax=` not effective on the reference image, and `needrestart` and the 60-minute limit as inputs for OSU1.
- **Not adopted:** PBKDF2 instead of Argon2id for the verifier (second review, hint).

Nothing of this is implemented. Nothing is Verified.

## Amendment A2: spike before TR1 (SPK1) findings

**A2 (SPK1, written 2026-11-29).** The spike of S5 ran on the reference device with the Raspberry Pi OS card, with throwaway programs and units, as G6.1 and G7.1 did. This amendment records what was observed. **It takes no decision** and changes no sentence of the body; the changes in A2.4 are proposals.

**Evidence label.** Every result is a *Device observation (SPK1)*: throwaway units, one device, one image, one moment, 2026-11-29. It is not the production path: no worker, grant or catalogue code exists, and the real helper and broker were not touched. Nothing is Verified.

### A2.1 Read this first

| # | Finding (device observation, SPK1) | Affects | What it means |
|---|---|---|---|
| X1 | **`/run` is writable in the broker's sandbox.** A unit with the `[Service]` lines of `install/oarfish-broker.service` verbatim (root, empty capability set) sees `/run` mounted `rw` and created a file in `/run/systemd/system/` (removed at once). Without `ProtectKernelTunables=yes` and `ProtectControlGroups=yes`, `ProtectSystem=strict` mounts `/run` `ro`; with either of the two it is `rw`. `oarfish.service` also has `/run` mounted `rw`. | P1, ADR 0011 B8 | The broker has a writable path, which P1 and ADR 0011 say it has not. **How much it matters:** the broker can already have systemd start units as root (A1 below), so it gains little beyond the sandbox. `oarfish.service` does not run as root, and file modes still bound what it may write in `/run`. `ReadOnlyPaths=/run` closes it (A2.4). |
| X2 | `ExecPaths=` on a directory also mounts it `rw` | the spike's method | `/run` is `noexec` on this image, so the throwaway program needed `ExecPaths=`. On a directory it made the directory writable in spite of `ProtectSystem=strict`; on the program file only, the directory stays `ro`. The test units therefore name the program file. |
| X3 | A unit ended by `RuntimeMaxSec=` is `failed` with `Result=timeout` and stays in `systemctl --failed` until `reset-failed` | S1, S5, ADR 0011 B8 | A worker or broker that reaches its limit shows as a failed unit. |
| X4 | With `--collect`, a worker that failed is unloaded at once; its `Result=` cannot be read afterwards | S1, S6 | The result file is the only record of a worker's end; a missing file has to mean "ended without a result". |
| X5 | `DynamicUser=yes` puts `RuntimeDirectory=` under `/run/private/` (root, 0700) with a link in its place | S1 (reading workers without root) | The service user cannot read a result there. |

### A2.2 Device and method

- **Device.** The reference Raspberry Pi Zero 2 W with the Raspberry Pi OS card, release `v0.1.0-alpha.17`; systemd 257 (`257.13-1~deb13u1`); `cgroup_disable=memory` on the kernel command line, so `MemoryMax=` is not enforced (ADR 0011 A4); `/run` is a tmpfs mounted `noexec`; four cores, 425,116 kB `MemTotal`.
- **Method.** A throwaway Go program (cross-compiled on the development computer, copied to `/run/oarfish-spike/`), throwaway units in `/run/systemd/system/` with the prefix `oarfish-spike-`, folders made by `systemd-tmpfiles --create` with one configuration file in `/run/oarfish-spike/` and no other. The workers were transient units started with `/usr/bin/systemd-run` with a fixed argument list compiled into the program: unit name, `Type=exec`, the broker's hardening lines, `ExecPaths=` for the program file, `ReadOnlyPaths=/run`, `UMask=0027`, `MemoryMax=64M`, `TasksMax=16`, `RuntimeMaxSec=`, `Nice=10`, `IOSchedulingClass=idle`, `--collect`, and for some cases one `ReadWritePaths=`.
- **The broker test units** are the text of `install/oarfish-broker.service` with only these lines changed, checked with `diff`: `Description=`, `ExecStart=`, `ExecPaths=<program file>` (needed only because `/run` is `noexec`; the real programs are under `/opt` and `/usr/libexec`), and per case `ReadWritePaths=`, `RuntimeDirectory=` with `RuntimeDirectoryMode=0700` and `RuntimeDirectoryPreserve=`, `RuntimeMaxSec=30` instead of 300. Every unit except the one for A1 also had `ReadOnlyPaths=/run` (X1), so that writing depended on the line of the case.
- **The service-user probe** is the `[Service]` part of `install/oarfish.service` with `User=oarfish`, without `StateDirectory=`, `CacheDirectory=`, `RuntimeDirectory=` and `Restart=` (they would have touched the real folders of the service).
- **Not in the spike list, added:** one reading worker with `DynamicUser=yes` that got its request through `LoadCredential=` (A2.3, extra).
- **End state.** No `oarfish-spike` unit or file, `/run/oarfish-spike` absent, 0 failed units, `/healthz` reports `0.1.0-alpha.17` with the same process as before.

### A2.3 Verdicts

| Item of S5 | Verdict (SPK1, systemd 257) | Evidence (device observation, SPK1) |
|---|---|---|
| 1. `systemd-run` from the broker's sandbox | **Holds, without a relaxation** | From the verbatim sandbox (`Uid` 0, `CapEff` and `CapBnd` 0, `NoNewPrivs` 1, `Seccomp` 2): `systemd-run` exit 0, "Running as unit: oarfish-spike-w-plain.service", 318 to 352 ms, `ru_maxrss` of the `systemd-run` child 7,400 to 7,504 kB. No capability, address family, path or D-Bus change was needed, as for `systemctl` in G7.1 (ADR 0011 A2.3, A-09, A-10). The worker is `Transient=yes` with its own control group, `/system.slice/oarfish-spike-w-plain.service`; it ran with `Uid` 0 and an empty capability set. |
| 2. Grant directory across the broker's end | **Holds, both ways** | `RuntimeDirectory=` with `RuntimeDirectoryPreserve=yes`: the folder (root, 0700) and its grant files remain after an exit with success and after the stop by `RuntimeMaxSec=30` (`Result=timeout`, signal 15), and a later start keeps the files and adds its own. The control without `RuntimeDirectoryPreserve=` was removed at the exit, as M7 expected. A folder made by `systemd-tmpfiles` (root, 0700) with `ReadWritePaths=`: the same results. The service user can see that both folders exist (their parent is 0755) but cannot list them ("permission denied"). |
| 3. Request and result without a living broker | **Holds** | The broker unit wrote the request (`-rw------- root:root`, in a folder root 0700), started the worker and exited (`Deactivated successfully` 4 ms after `systemd-run` returned). The worker read the request after that, wrote its result into a folder `2750 root:oarfish` (`-rw-r----- root:oarfish`; the group comes from the setgid folder, without a capability), and ended. A new start of the broker unit read the result. The service user could list and read the result folder; it could not enter the request folder ("permission denied"). |
| 4. A worker longer than the broker's `RuntimeMaxSec` | **Holds** | The broker unit (`RuntimeMaxSec=30`) started a worker of 60 s and one of 150 s (both `RuntimeMaxSec=90`) and blocked. At 30 s systemd stopped the broker unit only ("reached runtime time limit", `Result=timeout`). The first worker ran on and wrote its result at 60 s; the second was stopped by its own limit at 90 s (`Result=timeout`) and wrote none (X4). The end of the starting unit does nothing to its workers. |
| Memory of a worker | One reading | The throwaway worker (a Go program that only reads, waits and writes) peaked at 2,692 to 2,876 kB `VmHWM`; `MemoryCurrent` is not available (`cgroup_disable=memory`). The memory of a real worker, for example `apt`, is OSU1's. |
| Extra: reading worker with `DynamicUser=yes` | **Works, with X5** | Started by the broker unit like the others: the worker ran as a dynamic uid with no capability, read the request from `$CREDENTIALS_DIRECTORY/req` (`LoadCredential=` of the root-only request file, given to it as `-r--r----- root:root`), and wrote its result into its `RuntimeDirectory=`, which systemd put under `/run/private/` (root, 0700) with `RuntimeDirectoryPreserve=yes`. The service user cannot read it there. |

### A2.4 Proposed changes (proposal, not applied)

- **P-SPK1-1 (X1).** TR1 adds `ReadOnlyPaths=/run` to the broker's unit and to every worker's argument list, and names the writable paths under `/run` with `ReadWritePaths=` or `RuntimeDirectory=`. Observed: with it, `/run` is `ro`, a named folder stays `rw`, and `systemd-run` works from inside. Whether the same line goes into `oarfish.service` and the helper's unit is a question for the owner. The service's `RuntimeDirectory=oarfish` would stay writable, as `RuntimeDirectory=` did in this spike; that is not checked for the service.
- **P-SPK1-2 (S3 item 2, S5).** The grant directory is a `RuntimeDirectory=oarfish-broker/grants` of the broker with `RuntimeDirectoryMode=0700` and `RuntimeDirectoryPreserve=yes`. It needs no tmpfiles file and no new root-level file. A reboot still empties it, as S3 requires.
- **P-SPK1-3 (S1, S6).** A worker's result is a file in a setgid folder `root:oarfish` 2750, written with `UMask=0027`; a missing file after the end of the unit means "ended without a result" (X4). The unit's `Result=` is not relied on.
- **P-SPK1-4 (S1, reading workers without root).** A worker with `DynamicUser=yes` gets its request through `LoadCredential=` and writes its result to standard output or to a path its broker reads, not to its `RuntimeDirectory=` (X5). Alternative: such workers stay root with an empty capability set, as the spike's other workers did.
- **P-SPK1-5 (X3).** The broker exits before its `RuntimeMaxSec=` when it is idle, so a broker that reaches the limit is an error that shows as a failed unit; the page of the service list then shows it as failed, which is intended.

### A2.5 What was not verified

- systemd 255 (Ubuntu card): none of the items. It stays open before TR1 is merged.
- The production path: no broker with workers, no grant code, no catalogue, no real worker class, no `apt` worker and its memory.
- `MemoryMax=` of a worker (not enforced on this image), `systemd-analyze security` of a worker.
- The behaviour at a reboot (grants gone) was not observed; `/run` is a tmpfs, so it is expected.
- Whether `ReadOnlyPaths=/run` changes anything else in the broker or in the service.

## Amendment A3: TR1b-1 as implemented

**A3 (TR1b-1, written 2026-11-29).** Implements S3, S8 and S10 and the P-SPK1-1 and P-SPK1-2 lines for the broker. Decision [D-C110](../DECISIONS.md): TR1b is two pull requests, this one untagged; workers, `catalogue.json`, `oarfish-worker` and `ReadOnlyPaths=/run` for `oarfish.service` and the helper's unit are TR1b-2. Class C only: tests, no device run. Nothing is Verified.

- **As S3, S8, S10 say.** Root-only verifier (Argon2id `m=19456,t=2,p=1`), grants of 15 minutes from `CLOCK_BOOTTIME`, not extended, at most 8, only the SHA-256 and the deadline stored as files of the broker's `RuntimeDirectory=oarfish-broker/grants` (mode 0700, preserved), `admin.open`, `admin.close`, `admin.close_all`, `admin.change`, `admin.enroll`, the limiter from the 5th wrong password (1 s, doubling to 1 minute, in a file of the grants directory), the grant checked on every changing operation by the broker and before `activate` by the helper, no reboot or shutdown in the first 180 s, `operations.jsonl` (two files of 256 KiB) without passwords, grants, output, host names or addresses. The service keeps the grant in the session's memory, closes it when the session ends and sends `admin.close_all` at start. The current text: [ADR 0011 current](0011-current.md) section 3a, [ADR 0010 current](0010-current.md) sections 3 and 8.
- **Choices the text left open.** The unit gets `StateDirectory=oarfish-broker` (mode 0700) for the verifier and the record, so the directory exists whenever the broker starts; the installer makes it as well and `--purge` removes it. The memory: soft limit 16 to 40 MiB (24 MiB for one hash), `MemoryMax=` 32M to 64M. The helper takes protocol 3 for the grant (`activate` from `v` 3); its answers carry its own highest `v`, which the service now reads (it accepted only `v` 1 before). The service asks `status` once more before `activate` to learn that protocol. Passwords travel in the request line (up to 2 KiB, the passwords as typed, no escaping of `<`, `>` and `&`). A password change hashes twice (the service's account, then the broker); one entry hashes once.
- **Changed rules (S3).** D-C87 item 7, ADR 0010 Q3 and D-C55 are amended where now true: reboot, shutdown, the service actions, the Oarfish update and the second confirmation of a component update need the administration mode instead of one click or a fresh password. "Shutdown and component update = mode plus the second dialog" and "Oarfish update = mode plus one click" are the page's existing dialogs. Not implemented because the actions do not exist yet: content level, the other rows of the table.
- **The two-step rule.** The helper now lints the broker's unit text of TR1b-1 and the one before it (`unitrules.go`). A release built from this text still has to pass `check-unit-forms.sh` against the preceding release's helper, which knows only the old text: the owner's exception for it, or two releases, is TR1d's question.
- **Not done.** The read-only view of the operations record in the page (a later step). The device: `ReadOnlyPaths=/run` with `RuntimeDirectory=`, the grants directory across the broker's exit, the `StateDirectory=` mode, `MemoryMax=` (not enforced there) and the hash on the Raspberry Pi are not checked; Ubuntu (systemd 255) not checked.

## Amendment A4: TR1b-2 as implemented

**A4 (TR1b-2, written 2026-11-30).** Implements S1 and S2 and the P-SPK1-1 and P-SPK1-3 lines for the workers. Decision [D-C112](../DECISIONS.md): one diagnostic operation, no real operating-system operation, every class runs as root with an empty capability set (P-SPK1-4, the alternative), `ReadOnlyPaths=/run` also for `oarfish.service` and the helper's unit. Class C only: tests, no device run. Nothing is Verified. The current text: [ADR 0011 current](0011-current.md) sections 3a and 4.4.

- **The program.** `/usr/bin/systemd-run`, by absolute path, directly, no shell, a cleared environment (the same as `systemctl`), one of the three fixed argument lists below. Nothing in a list comes from a request, not even the unit name; `TestWorkerArgvMatchesTheADR` compares the blocks with the code and `TestOnlyTheFixedVectorsStart` refuses any other list. `packages` is the only class that writes the system and has the network; it has no `ProtectSystem=`, no `MemoryDenyWriteExecute=` and `RuntimeMaxSec=3600`; the other two have 60 s. Their capability set is empty in all three (D-C112 item 2): OSU1 decides what `apt` needs.
- **One worker per class.** The broker reads the state of `oarfish-op-<class>.service` before it starts one and holds a slot per class in its own process; a second start is `busy`. A worker is its own unit and survives the broker's exit; the broker never stops one.
- **Request and result files** (P-SPK1-3), below `/var/lib/oarfish-broker/`: `requests/<cid>.json` (root, 0600, in a root 0700 folder; written by the broker before the start, atomically: temporary name, `fsync`, rename, `fsync` of the folder) and `results/<cid>.json` (written by the worker with `UMask=0027`, in a folder `root:oarfish` 2750, also atomic). Both are one JSON object of at most 4 KiB, named by the correlation id, and a correlation id is used once (a second use is `bad_request`). The result has exactly the members `v`, `correlation_id`, `op`, `class`, `code` (`success` or `failed`), `catalogue_version` and `worker_version`; anything else, or an oversize or linked file, is `result_invalid`. The unit has ended and there is no result file: `ended_without_result`; the unit's `Result=` is never read (X4). The worker picks the newest request of its class that has no result; the broker lets only one run.
- **Retention.** At every start the broker removes entries older than 24 hours and then all but the newest 32, in each of the two folders; only names of the forms `<cid>.json` and `.<cid>.tmp` are touched.
- **The folders.** The broker makes `requests/` itself. It cannot set a group (empty capability set), so `results/` is made by the installer and checked at every start (owner root, the group of `oarfish`, mode 2750); a folder that is not as required is `internal` and nothing starts. **Finding for the owner:** `/var/lib/oarfish-broker/` is 0700, so the service user cannot enter it and cannot read a result file there; today the broker is the only reader and answers with the typed result. A reader in the service needs the parent traversable (for example 0710 `root:oarfish`), which S3's root-only verifier does not rule out but which is a decision for the step that adds a service reader (the plan file of S6).
- **The catalogue** is `catalogue.go` and, as a file of the component set, `install/catalogue.json` (`go test ./cmd/oarfish-broker -run TestCatalogueFileEqualsCode -update-catalogue` rewrites it; the test fails when it differs). `worker.probe`: no arguments, class `hostread`, risk L, proof session only; answers `class`, `catalogue_version` and `worker_version` from the result. `status` answers `catalogue_version` and `operations`. A well-formed name that is not in the table is `operation_unknown`; an unknown member or version is `bad_request`. The service has no function that uses the catalogue yet, so it reads neither field.
- **Record** (S10): one line when a worker is started (`result` is `started`, `target` is `worker/<class>`) and one when it ends (the code); a refused start is one line with its code. Never a request body or the worker's output.
- **Units.** `ReadOnlyPaths=/run` in `oarfish.service` (an optional extra of its lint, with the value `/run` only) and in the helper's service (the new text and the one before it are accepted; the recover unit is unchanged). Nothing else of the service writes under `/run`: its runtime directory is the one place, as for the broker's grants.
- **The second dialog** names the files the new set adds, removes or changes in mode (`set_changes` in the helper's `stage` answer: name, change, mode; ADR 0010 U15 rule 6). The service and the page check every name against the pattern of ADR 0013 R1 again.

The program, then its argument list (one argument per line):

```
/usr/bin/systemd-run
```

The class `packages` has had its first operations since G9.2 ([ADR 0016](0016-tailscale-plugin.md) T2). Its `MemoryMax=` is 512M instead of the 64M of the other classes: `apt` does not fit into 64M where the kernel enforces the limit. The reference image does not enforce it. Its capability set stays empty; every `apt` call therefore adds `APT::Sandbox::User=root` ([ADR 0016 A2](0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented)).

```worker-argv packages
--unit=oarfish-op-packages.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_FSETID CAP_SETGID CAP_SETUID CAP_SETFCAP CAP_MAC_ADMIN
--property=AmbientCapabilities=
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=512M
--property=RuntimeMaxSec=3600
--
/opt/oarfish/components/active/oarfish-worker
packages
```

```worker-argv hostread
--unit=oarfish-op-hostread.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
hostread
```

```worker-argv netread
--unit=oarfish-op-netread.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_NETLINK
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
netread
```

The class `tailscale` (G9.1, [ADR 0016](0016-tailscale-plugin.md) T2) has the lines of `hostread` and names the vendor's program as a second file it may execute. It reaches the daemon's local socket and no network:

```worker-argv tailscale
--unit=oarfish-op-tailscale.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=ExecPaths=/usr/bin/tailscale
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
tailscale
```

The classes `files` and `files-transfer` (F2, [ADR 0017](0017-files.md) F-4) see an empty folder with the four roots in it and nothing else of the system. They have one capability, reading without regard to a file's mode, and get the service's socket from systemd. They differ in the time only:

```worker-argv files
--unit=oarfish-op-files.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_DAC_READ_SEARCH
--property=AmbientCapabilities=
--property=RootDirectory=/var/lib/oarfish-broker/empty
--property=MountAPIVFS=no
--property=ProtectSystem=strict
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=BindReadOnlyPaths=-/home
--property=BindReadOnlyPaths=-/media
--property=BindReadOnlyPaths=-/mnt
--property=BindReadOnlyPaths=-/srv
--property=BindReadOnlyPaths=/opt/oarfish/components/active/oarfish-worker
--property=BindReadOnlyPaths=/var/lib/oarfish-broker/requests
--property=BindPaths=/var/lib/oarfish-broker/results
--property=ProtectProc=invisible
--property=ProcSubset=pid
--property=BindReadOnlyPaths=/proc/self/mountinfo
--property=PrivateDevices=yes
--property=DevicePolicy=closed
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallFilter=~open_by_handle_at
--property=SystemCallErrorNumber=EPERM
--property=NoExecPaths=/
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=OpenFile=/run/oarfish/files/stream.sock:stream
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=20
--
/opt/oarfish/components/active/oarfish-worker
files
```

```worker-argv files-transfer
--unit=oarfish-op-files-transfer.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_DAC_READ_SEARCH
--property=AmbientCapabilities=
--property=RootDirectory=/var/lib/oarfish-broker/empty
--property=MountAPIVFS=no
--property=ProtectSystem=strict
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=BindReadOnlyPaths=-/home
--property=BindReadOnlyPaths=-/media
--property=BindReadOnlyPaths=-/mnt
--property=BindReadOnlyPaths=-/srv
--property=BindReadOnlyPaths=/opt/oarfish/components/active/oarfish-worker
--property=BindReadOnlyPaths=/var/lib/oarfish-broker/requests
--property=BindPaths=/var/lib/oarfish-broker/results
--property=ProtectProc=invisible
--property=ProcSubset=pid
--property=BindReadOnlyPaths=/proc/self/mountinfo
--property=PrivateDevices=yes
--property=DevicePolicy=closed
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallFilter=~open_by_handle_at
--property=SystemCallErrorNumber=EPERM
--property=NoExecPaths=/
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=OpenFile=/run/oarfish/files/stream.sock:stream
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=1800
--
/opt/oarfish/components/active/oarfish-worker
files-transfer
```

The class `files-write` (F3, [ADR 0017 A3](0017-files.md)) is the writing side of Files. It is the vector of `files-transfer` with three differences: the roots are bound read-write (`BindPaths=` and `ReadWritePaths=`), the capability set also holds `CAP_SETUID` and `CAP_SETGID` so that the worker can become the owner of the folder it changes, and `NoNewPrivileges=yes` is not set in the unit, because with the system call filter it takes the capability to change the user away; the worker sets it itself, once it has become the owner (A3.15). It never works as root: a folder of root is refused. It writes no result file, because it ends as the owner of the folder; its end is on the stream. `MemoryMax=` is 128M and the worker drops the page cache of a copy as it goes, because the cache counts against the limit where the kernel enforces it.

```worker-argv files-write
--unit=oarfish-op-files-write.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=CapabilityBoundingSet=CAP_DAC_READ_SEARCH CAP_SETUID CAP_SETGID
--property=AmbientCapabilities=
--property=RootDirectory=/var/lib/oarfish-broker/empty
--property=MountAPIVFS=no
--property=ProtectSystem=strict
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=BindPaths=-/home
--property=ReadWritePaths=-/home
--property=BindPaths=-/media
--property=ReadWritePaths=-/media
--property=BindPaths=-/mnt
--property=ReadWritePaths=-/mnt
--property=BindPaths=-/srv
--property=ReadWritePaths=-/srv
--property=BindReadOnlyPaths=/opt/oarfish/components/active/oarfish-worker
--property=BindReadOnlyPaths=/var/lib/oarfish-broker/requests
--property=BindPaths=/var/lib/oarfish-broker/results
--property=ProtectProc=invisible
--property=ProcSubset=pid
--property=BindReadOnlyPaths=/proc/self/mountinfo
--property=PrivateDevices=yes
--property=DevicePolicy=closed
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallFilter=~open_by_handle_at
--property=SystemCallErrorNumber=EPERM
--property=NoExecPaths=/
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=OpenFile=/run/oarfish/files/stream.sock:stream
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=128M
--property=RuntimeMaxSec=1800
--
/opt/oarfish/components/active/oarfish-worker
files-write
```

**What the device has to check in TR1d** (class C here): `systemd-run` from the broker's sandbox starts these lists (the spike used a different list); `ExecPaths=` with the link `components/active`; the modes and owners of `requests/` and `results/` and the group of a result file; a worker that outlives the broker's exit; the probe's answer; the helper's service and `oarfish.service` start and work with `ReadOnlyPaths=/run`; the installer on an installed device makes `results/`; the two-step rule (the dry run names the helper's unit and the service unit, TR1d carries the exception line). Ubuntu (systemd 255) is not checked.

**TR1d-4 (device).** Parts of the checks of A3 and A4 were observed on one device, class D, not Verified: [AUTH.md](../AUTH.md#observations-on-the-reference-device-tr1d-4).

## Amendment A5: password change order

**A5 (TR1-FIX1).** The order "the service's account, then the broker" of A3 is replaced by the order of TP6: the root side first, then the account, and the root side is changed back when the account cannot be stored.

The marker for the change-back in the broker's open window is D-C117 ([DECISIONS](../DECISIONS.md)): one use, 60 s, in memory, with 2 or 3 free places.

## Amendment A6: pointers of G8.2

**A6 (G8.2, 2026-12-13).** The lines that [ADR 0015](0015-plugin-system.md) says are due here "when built":

- **S2, plugins: answered.** Plugins run under their own dynamic user (ADR 0015 P1, A2 K1), so the capability check of B7 is a boundary. The broker takes the plugin from the request member `plugin` and checks it in the order of ADR 0015 P4; the catalogue grew to version 2 (`host.probe`, `host.ledger` and eleven plugin operations, [ADR 0011 current](0011-current.md) section 4.4). No plugin can define an operation.
- **TP7: answered for the root side.** A plugin never reaches the broker's socket; the core is the only caller and names the plugin. The check runs at the broker; the core's side (the plugin host) is G8.3.
- **S5 and D-C108 item 31:** the generator and `sysusers` are not needed for plugins: the channel is K1, not K3 (ADR 0015 A2).
- **Next to the operations record (S10):** the ledger `/var/lib/oarfish-broker/managed.json` of what Oarfish set up (ADR 0015 P10 H3, A4) and the plugin registry `/var/lib/oarfish-broker/plugins/`. Both root 0600, strict, bounded, never reset when broken.

## Amendment A7: pointer of G8.3

**A7 (G8.3, 2026-12-13).** **TP7: answered for the core side.** The plugin host of the service checks each peer of a plugin socket (uid 0 and `MainPID` of the plugin's unit), checks the granted capabilities before any call, and is the only caller of the broker for a plugin; a plugin never receives a grant ([ADR 0015 A5](0015-plugin-system.md#amendment-a5-g83-as-implemented)). The transient plugin unit gets `NoExecPaths=/` with `ExecPaths=` naming the one program; no unit file in `install/` changed. Nothing else here changes.

## Amendment A8: pointer of F1

**A8 (F1, 2026-12-22).** [ADR 0017](0017-files.md) (Accepted, D-C136) decides Files. It changes two lines here:

- **S2, level "Content":** reading in Files (`files.list`, `files.view`, `files.read`, inside the fixed roots) needs the session only, by the owner's decision. `containers.inspect` and `.logs` stay at the administration mode. The write functions of Files are level "Change".
- **S4, the row `files.list`, `files.read`:** the operations are `files.roots`, `files.list`, `files.view` and `files.read` in F2, with a root id and a relative path and no offset and no masking; the write operations follow with the amendment before F3. **S1:** the class `files` has one capability (`CAP_DAC_READ_SEARCH`); a second class writes with the rights of the target directory's owner, never as root.

The reading half is built with F2, as two classes, `files` and `files-transfer`, with the same rights ([ADR 0017 A2](0017-files.md#amendment-a2-f2-as-implemented)). Writing is not built.

## Amendment A9: the device name as a typed operation (ONB2)

**A9 (ONB2 design stop, written 2026-12-22; proposed, accepted with D-C137 when its pull request is merged).** The first-start assistant shows the device name, which is the host name of the system. ONB2 lets the person change it there and on the page Einstellungen (specification ORB-ONB-006). The name in the local network, the certificate and the Host check are in [ADR 0012 A7](0012-lan-access-https.md#amendment-a7-a-new-device-name-onb2). Nothing here is Verified.

**A9.1 Facts from both cards** (read-only, 2026-12-22, class D, release `v0.1.0-alpha.27`; the Raspberry Pi Zero 2 W with Raspberry Pi OS, Debian 13, systemd 257, and the Raspberry Pi 5 with Ubuntu 26.04, systemd 259; no name or address was recorded).

| Question | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| `systemd-hostnamed` | present, started through the bus, not running when idle; its own unit may write `/etc` | the same |
| Static name, running name, `/etc/hostname` | all equal; one valid lower-case label; no pretty name | the same |
| Who answers mDNS | `avahi-daemon`, active, no name of its own in its configuration | nobody: no avahi, `systemd-resolved` with mDNS off on every link |
| `/etc/hosts` | one line `127.0.1.1` with the name; the file carries the marker of cloud-init | the same |
| `hosts:` in `/etc/nsswitch.conf` | `files mdns4_minimal [NOTFOUND=return] dns`, no `myhostname` | `files dns`, no `myhostname` |
| cloud-init | present, `preserve_hostname: false`, a host name in the seed, a `previous-hostname` record, no `manage_etc_hosts` line | the same |
| Network manager | NetworkManager, no line about the DHCP name | systemd-networkd, no line about the DHCP name |
| `oarfish.service` | its own UTS namespace (`ProtectHostname=yes`): it does not see a later change of the name | the same |
| Tailscale daemon | set up by Oarfish, running, node name equal to the host name, no name in its preferences | the same |

**What follows.** (1) Both cards have the system's own interface for the name. (2) Without `myhostname`, the name resolves on the device only through its line in `/etc/hosts`; a name that is missing there makes `sudo` and other programs complain, so that line must follow. (3) The service reads the name in a namespace that is a copy from its start (ADR 0012 A7 says how it learns the new one). (4) On the Ubuntu card no `<name>.local` exists today, with or without this step. (5) **Assumptions, checked on the cards after the release:** `avahi-daemon` does not follow a new name by itself; cloud-init leaves a name alone that differs from its record; the network manager sends the new name with the next DHCP lease.

**A9.2 The operations.** Three rows of the catalogue; `catalogue_version` rises by one.

| Operation | Class | Arguments | Risk | Proof | What it does |
|---|---|---|---|---|---|
| `system.hostname_set` | `hostname` | `name` | H | the grant of the administration mode | keeps the previous name, then sets the new one |
| `system.hostname_revert` | `hostname` | none | M | the core's own, no grant | sets the kept previous name again and drops the record |
| `system.hostname_confirm` | `broker` | none | L | the core's own, no grant | drops the record of the previous name |

- **The name rule,** one definition (`internal/hostname.Valid`) for the service, a copy each in the broker and the worker (root programs import nothing of the module), and the page's check; one shared test vector (`internal/hostname/testdata/names.json`) tests all four: one DNS label of 1 to 63 characters from `a` to `z`, `0` to `9` and the hyphen, no hyphen at the start or the end, no dot, **not all digits** (such a name reads like a part of an address), **not `localhost`**. Upper case is not accepted at the root side; the page writes what the person types in lower case. The name the device already has is `already_in_state`.
- **The kept previous name.** Before the worker starts, the broker reads the static name from `/etc/hostname` (the broker's own running name is a copy from its start and may be old), checks it with the rule, and writes it to `hostname-previous` in its state folder (root, 0600, written atomically). While that file exists, a second `system.hostname_set` is `hostname_pending`. A previous name that does not pass the rule (a system set up with a name of another form) is `hostname_unsupported`: Oarfish could not set it again, so it does not start. `system.hostname_revert` without the file is `already_in_state`. The file is the only place besides the system's own files that holds a name.
- **Why revert and confirm need no grant.** Revert sets a name the device had minutes ago and takes nothing from the request; the service sends it when the 3 minutes are over, at its start, and the grant of the person may be gone by then. It is the same shape as `tailscale.shields_up` ([ADR 0012 A6](0012-lan-access-https.md#amendment-a6-reachability-through-the-tailnet-g94) T-7).
- **Limits.** One worker of the class at a time; `system.hostname_set` at most 6 times per hour and not within 30 s of the last one; the worker ends after 60 s at the latest.
- **Codes.** `success`, `already_in_state`, `hostname_invalid`, `hostname_pending`, `hostname_unsupported` (the system's interface is missing or the previous name cannot be kept), `hostname_failed` (the system refused or the name read afterwards is not the one asked for), and the existing `rate_limited`, `busy`, `admin_required`, `bad_request`, `internal`. No answer and no error text carries a name.
- **A plugin never gets them:** they are core operations and have no capability (ADR 0015 P4).

**A9.3 The class `hostname` and what the worker does.** The vector of `systemd-run` is the one of the class `tailscale` (root, no capability, `ProtectSystem=strict`, `PrivateNetwork=yes`, `RestrictAddressFamilies=AF_UNIX`, `ReadOnlyPaths=/run`, 60 s, 64M) with two differences: the one other program it may execute is `/usr/bin/hostnamectl`, and `ReadWritePaths=` also names the single file `/etc/hosts`. `ProtectHostname=yes` stays: the worker never sets the name itself.

```worker-argv hostname
--unit=oarfish-op-hostname.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/etc/hosts
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=ExecPaths=/usr/bin/hostnamectl
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
hostname
```

1. Check the name with the rule again. Refuse when `/usr/bin/hostnamectl` is missing (`hostname_unsupported`).
2. Run `/usr/bin/hostnamectl --no-ask-password hostname <name>`: a fixed argument list with the checked name as its last element, no shell, an empty environment except `LC_ALL=C`, no standard input, output discarded, 15 s. `systemd-hostnamed` writes `/etc/hostname` and sets the running name; root needs no polkit question. The pretty name is not set.
3. Read `/etc/hostname` again; it must be the name asked for, otherwise `hostname_failed` (specification 7.4: the state is read again).
4. `/etc/hosts`: when exactly one line starts with `127.0.1.1` and carries the previous name as a whole word, that word is replaced by the new name, in place, with one write and a sync, in a file of at most 64 KiB. Any other form of the file is left alone; the name is set either way. No other line is touched. *Why in place:* replacing the file needs write access to the whole of `/etc`. *What an interruption can leave:* a short file; the write is one call of a few hundred bytes, and the content is in memory of the worker until the sync returned. cloud-init does not rewrite the file on these cards (no `manage_etc_hosts`).
5. The broker then restarts the responder when it runs: it reads the state of `avahi-daemon.service` and, only when that is active, runs the existing restart shape of its one program for that fixed unit. A failure of this step does not fail the operation; the broker's journal line says `mdns=restarted`, `not_active` or `failed`.

Alternatives: *the broker runs `hostnamectl` itself* (a second program in the broker, whose rule is one program, ADR 0011 B2); *writing `/etc/hostname` and calling `sethostname`* (the worker would need `CAP_SYS_ADMIN` and its own way around `ProtectHostname`, and it would bypass the system's interface); *`raspi-config`* (a board tool, not on Ubuntu; platform principle); *leaving `/etc/hosts` alone* (the name would not resolve on the device on both cards, A9.1); *a unit file change that takes `ProtectHostname=yes` from the service* (two-step rule, and the service still would not learn the moment of the change).

**A9.4 Audit and record (S10).** The operations record of the broker and the audit file of the service name the operation, the fixed target `system/hostname`, the result code and the correlation id. **Neither the old nor the new name is ever written** to a record, a journal line, an error text or a result that is kept; the request file holds the new name while the worker runs, and the broker removes it when the operation has ended.

**A9.5 Threats.**

| Threat | Answer |
|---|---|
| A name with a space, a quote, a semicolon, a control character or a line break | The rule allows 37 characters; the name is one argument element and never passes a shell |
| An over-long name or one with other letters | Length and alphabet of the rule, at four places |
| A name another device in the network has | The system's responder publishes another form (`<name>-2.local`), which Oarfish does not learn (ADR 0012 N2); every address keeps working, the dialog names them, and without a confirmation the previous name comes back |
| A request without the administration mode, or from a plugin | `admin_required`; the member `plugin` is not part of the request, so a request that names one is `bad_request` |
| A core that is taken over | It can set a valid name 6 times per hour and revert; it cannot choose a path, a program or another file |
| A rename while an update or a reboot runs | The service refuses while an update is active; a reboot while a change waits ends it by the rollback at the next start |
| An interrupted write of the record or of `/etc/hosts` | The record is written atomically before anything changes; `/etc/hosts` as in A9.3 item 4 |
| A link in place of `/etc/hosts` or of the record | Both are opened without following a link; a link in place of the record ends the operation, a link in place of `/etc/hosts` is left alone and the name is set |
| The previous-name record left behind | The service ends every waiting change with `system.hostname_confirm` or `system.hostname_revert`, also at its start; both remove it |

**A9.6 Tests the code brings (class C).** Every row of the rule and of the threat table; the fixed argument lists of the worker and of the broker's new shape; refusal without grant and for a plugin; the rate limit; the record (interrupted write, a foreign form, a link); revert with and without a record; the worker against a fake `hostnamectl` and a fake `/etc/hosts` in every form; a fuzz target for the rule and the request decoder; the catalogue file equal to the code.

**A9.7 As implemented (class C, 2026-12-22).** Catalogue 8, `worker-8`, `broker-5`; the build needs a new component set. The code is `cmd/oarfish-broker/hostname.go`, `cmd/oarfish-worker/hostname.go` and `internal/hostname`. The service sends the operations with `brokerclient.HostnameSet`, `HostnameRevert` and `HostnameConfirm` (40 s each). When an answer does not say whether the name was set (no answer in time, a failed worker), the service sends `system.hostname_revert` at once and follows what the system holds. When the broker still keeps a record from a change that was confirmed but whose confirmation it did not hear, the next change sends `system.hostname_confirm` first, once. Fuzz targets: the rule, the request, the worker's argument list and the client's answer decoder. Not run on a device.

## Amendment A10: pointer of ST2.0

**A10 (ST2.0, 2026-12-22).** [ADR 0018](0018-storage-management.md) (Accepted, D-C138) decides storage management. It changes three lines here; none of it is built.

- **S1:** three worker classes come with ST2, `storage-read`, `storage-health` and `storage`. For `storage` the broker adds one `DeviceAllow=` line for each chosen drive, made from a kernel name that the broker found itself; no text of a request reaches the argument list.
- **S3:** formatting and every change of a mirror are level "Extra"; mounting and unmounting are level "Change".
- **S4, S7:** `storage.drives` replaces the planned `storage.mounts`. The open point of SF1 (a real partition under a path that the sandbox hides) is answered with it.

## Amendment A11: the classes of storage (ST2)

**A11 (ST2, 2026-12-22).** The decisions are in [ADR 0018](0018-storage-management.md) (ST-4, ST-7). Catalogue 9, `worker-9`, `broker-6`; the build needs a new component set.

**A11.1 `storage-read`** carries `storage.drives`. No capability, no network, block devices to read only.

```worker-argv storage-read
--unit=oarfish-op-storage-read.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=read-only
--property=PrivateTmp=yes
--property=DevicePolicy=closed
--property=DeviceAllow=block-* r
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=128M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
storage-read
```

**A11.2 `storage-health`** carries `storage.health`. The two capabilities are what the kernel asks for a request to a drive.

```worker-argv storage-health
--unit=oarfish-op-storage-health.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_SYS_ADMIN CAP_SYS_RAWIO
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=read-only
--property=PrivateTmp=yes
--property=DevicePolicy=closed
--property=DeviceAllow=block-* r
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
storage-health
```

**A11.3 `storage`** carries the changes. The broker puts one line per chosen device before the last three lines, `--property=DeviceAllow=/dev/<name> r` or `rw`, and for a new mirror `--property=DeviceAllow=/dev/block/9:<number> rwm`. The names come from its own look at the drives and pass one fixed pattern (`deviceRule`); a start without such a line is refused.

```worker-argv storage
--unit=oarfish-op-storage.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_SYS_ADMIN CAP_CHOWN CAP_MKNOD
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=read-only
--property=PrivateTmp=yes
--property=DevicePolicy=closed
--property=PrivateNetwork=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/etc/systemd/system
--property=ReadWritePaths=/mnt
--property=ReadWritePaths=-/run/mdadm
--property=RuntimeDirectory=mdadm
--property=RuntimeDirectoryPreserve=yes
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=256M
--property=RuntimeMaxSec=3600
--
/opt/oarfish/components/active/oarfish-worker
storage
```

Two lines of the other classes are missing on purpose. `ProtectHome=yes` would hide a drive that is mounted below `/home` from the look at the mount table; `read-only` keeps it visible. `ProtectKernelModules=yes` hides the list of file systems the kernel can load. In `storage`, `ProtectKernelTunables=yes` is missing too, because `mdadm` makes a mirror through `/sys`.

In `storage`, `RuntimeDirectory=mdadm` makes the folder in which `mdadm` keeps udev away while it works; it stays afterwards, because the system's own watcher uses it too. `CAP_MKNOD` is needed for the node of a new mirror; the device rule allows it for that one number only (both class D, both cards).

**A11.4 `storage-tools`** carries `storage.tool_install`. It installs one of two packages compiled in, `mdadm` or `smartmontools`, from the sources the system has, without recommended packages, and only when the simulation removes and upgrades nothing.

The package `mdadm` has the system build its start image anew. Under the vector of `packages` that ended with an error on Raspberry Pi OS and left `initramfs-tools` half configured (the old image stayed). So this class sees the kernel's modules, may read block devices, may copy a program with its set-user-id bit, writes files that are readable for all, and may have 256 tasks: with 16 the scripts of the image could not fork. An image built with this vector has the same files, modes, owners and sizes as one the system built itself (class D, both cards, 2026-12-22).

```worker-argv storage-tools
--unit=oarfish-op-storage-tools.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectHome=read-only
--property=PrivateTmp=yes
--property=DevicePolicy=closed
--property=DeviceAllow=block-* r
--property=ProtectKernelLogs=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=256
--property=MemoryMax=512M
--property=RuntimeMaxSec=3600
--
/opt/oarfish/components/active/oarfish-worker
storage-tools
```

## Amendment A11: the worker class containers ([ADR 0019](0019-containers-plugin.md) A5)

The broker runs `/usr/bin/systemd-run` for the class `containers` with the vector below. The worker stays root, reads its request and starts `/usr/bin/podman` as the user `oarfish-containers`. Unlike the other classes it has no `NoNewPrivileges` (`newuidmap` is set-user-id), keeps the two capabilities that change the user, writes the user's home and runtime folder, and may reach the network of the host, which a container's port needs. It has no `ProtectHostname` either: with it the start of a container fails (`sethostname: Operation not permitted`, device test).

```worker-argv containers
--unit=oarfish-op-containers.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE
--property=AmbientCapabilities=
--property=SystemCallArchitectures=native
--property=TasksMax=256
--property=MemoryMax=256M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
containers
```

The class `containers-deploy` ([ADR 0019](0019-containers-plugin.md) A8) is the class `containers` with the time and memory of a download, and `CAP_CHOWN` to give the app's folders to the engine's user (A10).

```worker-argv containers-deploy
--unit=oarfish-op-containers-deploy.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE CAP_CHOWN
--property=AmbientCapabilities=
--property=SystemCallArchitectures=native
--property=TasksMax=256
--property=MemoryMax=512M
--property=RuntimeMaxSec=900
--
/opt/oarfish/components/active/oarfish-worker
containers-deploy
```

The class `containers-own` ([ADR 0023](0023-app-list-and-own-containers.md) D and E) gets what a person wrote, or the token of a registry, from the service on its socket, as the class `backup` does. It asks the registry and keeps a plan or a sign-in; it creates no container.

```worker-argv containers-own
--unit=oarfish-op-containers-own.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE CAP_CHOWN
--property=AmbientCapabilities=
--property=SystemCallArchitectures=native
--property=OpenFile=/run/oarfish/containers/stream.sock:stream
--property=TasksMax=256
--property=MemoryMax=256M
--property=RuntimeMaxSec=120
--
/opt/oarfish/components/active/oarfish-worker
containers-own
```

The class `containers-sizes` ([ADR 0019](0019-containers-plugin.md) A16) is the class `containers` a second time: adding up the folders of the apps takes time and must not hold up the list or a step.

```worker-argv containers-sizes
--unit=oarfish-op-containers-sizes.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE
--property=AmbientCapabilities=
--property=SystemCallArchitectures=native
--property=TasksMax=256
--property=MemoryMax=256M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
containers-sizes
```

The class `apps-list` ([ADR 0023](0023-app-list-and-own-containers.md) A2, `apps.list_accept`) reads the downloaded app list and writes the accepted one below the broker's state directory: no network, no capability, nothing executed but the worker.

```worker-argv apps-list
--unit=oarfish-op-apps-list.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/var/lib/oarfish-broker/apps
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
apps-list
```

The class `monitor` ([ADR 0031](0031-monitoring-plugin.md) M13, `monitor.place_set`, `monitor.history_store`) copies the history of the monitoring plugin to a drive. It writes below `/mnt` and in the results folder, has no network, and has the one capability `CAP_DAC_OVERRIDE`, to read the file of the service and to pass the modes of a drive. The request holds the name of a drive and of a folder, never a path and never data.

```worker-argv monitor
--unit=oarfish-op-monitor.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_DAC_OVERRIDE
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/mnt
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
monitor
```

The class `containers-root` ([ADR 0019](0019-containers-plugin.md) A6) is as strict as `tailscale`: no network but the local socket of Docker, no capabilities.

```worker-argv containers-root
--unit=oarfish-op-containers-root.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=ExecPaths=/usr/bin/docker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=256M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
containers-root
```

## Amendment A12: what an installation and the engine's user need (ADR 0019 A7)

On both reference devices with v0.1.0-alpha.29 the installation of Podman ended as partial and no container command worked. The earlier device tests had run the worker without its unit.

- **Class `packages`.** A distribution's maintainer scripts need more than an empty bounding set: `uidmap` sets set-user-id bits, the engine's user gets a home of its own. The class now has `CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_FSETID CAP_SETGID CAP_SETUID CAP_SETFCAP CAP_MAC_ADMIN`, `UMask=0022` and no `RestrictSUIDSGID`. It is root running the package manager; the narrower set protected nothing the manager cannot do.
- **Class `containers`.** Rootless Podman keeps one process that holds the namespaces of the first command for all later ones. File system restrictions of the unit therefore stayed on the containers (a read-only `/var/tmp`, a read-only runtime folder). The class now has no file system or system call restriction; the engine's program runs as the unprivileged engine user. The bounding set holds `CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE` for `newuidmap`.


## Amendment A13: the worker class shares ([ADR 0020](0020-files-network-shares.md) A1)

The broker runs `/usr/bin/systemd-run` for the class `shares` with the vector below. It has no capability; it writes a mount unit of a network share and has systemd mount it. Its network is the private address ranges, to look a server up and to try its port.

```worker-argv shares
--unit=oarfish-op-shares.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
--property=IPAddressDeny=any
--property=IPAddressAllow=10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 169.254.0.0/16 fc00::/7 fe80::/10 127.0.0.0/8 ::1/128
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/etc/systemd/system
--property=ReadWritePaths=/mnt
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
shares
```

## Amendment A14: the worker classes accounts and account-keys ([ADR 0021](0021-hardware-user.md) A1)

The broker runs `/usr/bin/systemd-run` for the two classes of the user of the hardware with the vectors below.

- **`accounts`** makes an ordinary user with `/usr/sbin/useradd`. That program writes the user files in `/etc`, makes the home directory and gives it away, so the class may write `/etc` and `/home` and has `CAP_CHOWN` and `CAP_FOWNER`, nothing else.
- **`account-keys`** reads the list of users and the settings of the SSH server, and reads and writes `authorized_keys`. It has `CAP_SETUID` and `CAP_SETGID` only, to become the user on the one thread that touches the home directory; root without other capabilities cannot look into a home directory of mode 0700. It has no `NoNewPrivileges=`, for the reason of the writing class of Files (with the filter of system calls it takes the change of user away); the thread sets it itself after the change and checks what it holds.

S3 said what a service that was taken over gains with a captured password: narrow, typed operations. `account.key_add` for a user that can become root is more than that; the owner accepted it (D-C149, ADR 0021 section 5).

```worker-argv accounts
--unit=oarfish-op-accounts.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_CHOWN CAP_FOWNER
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/etc
--property=ReadWritePaths=/home
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
accounts
```

```worker-argv account-keys
--unit=oarfish-op-account-keys.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=/home
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
account-keys
```

## Amendment: a replaced broker ends at once

- The broker reads at its start what `components/active` names. While it runs it looks every 2 s; when the link names another set it exits as soon as no connection is served, no operation runs and no power operation was accepted, without waiting for the idle time or the rate windows. The next request starts the new broker through the socket.
- Why: after an update the new service asked the old broker what it can do, and apps were set up with the old broker's limits. The update helper is unchanged.
- It works from the update after the one that brings it: the broker it replaces does not have it yet.

## Amendment A15: the person chooses how long the mode lasts

Accepted by the owner on 2026-12-25 (D-C155). Changes S3 items 2 and 4 and D-DRAFT-DB1-27 ("15 minutes fixed"); everything else of S3 stays.

- **Request.** `admin.open` takes an optional whole number `minutes`: 5 to 60, or exactly 720. Any other value is `bad_request`, before the password is hashed. Without it the grant lives 15 minutes, as before. No other operation takes the member.
- **Root side.** The broker writes the deadline of the grant (`CLOCK_BOOTTIME`, now + `minutes`). The deadline counts from the password and is not extended by use. The update helper compares the deadline only and is unchanged.
- **Until sign-out** is 720 minutes, the longest life of a session (`auth.AbsoluteTimeout`). The service closes the grant when the session ends: sign-out, 1 hour without use, 12 hours, a password change, a restart.
- **Where the choice is kept.** In `auth/profile.json` (`admin_minutes`), not at the root side: the right password is the proof, and a service that has captured it could open the mode again and again under the old rule as well. Changing the choice needs the open mode, so a stolen session alone cannot prepare a longer one. It applies from the next opening.
- **Older component set.** A broker before catalogue 23 does not know the member. The service reads `catalogue_version` from the status, then does not send it, and the page hides the choice (ORB-GEN-004). The catalogue number is raised for this although the table is unchanged; 17 is left to a change that was open at the same time.
- **Risk, accepted.** With a long choice an unattended browser can change things for up to 12 hours; the person sees one sentence about it at the setting, and the header shows that the mode is on, with the button to end it.
- **Evidence.** Unit tests of the broker, the client and the service with a simulated clock. Not tried on hardware.

## Amendment: the class backup ([ADR 0022](0022-backup-plugin.md) A1)

The vector of the class `backup`, under the rules of this ADR:

```worker-argv backup
--unit=oarfish-op-backup.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=OpenFile=/run/oarfish/backup/stream.sock:stream
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=192M
--property=RuntimeMaxSec=120
--
/opt/oarfish/components/active/oarfish-worker
backup
```

## Amendment: the class os (OSU1, first part; D-C160, D-C162)

Four operations (catalogue 31) bring the updates of the operating system, without kernel, boot loader and firmware, which are listed only (ORB-OSU-003; their installation is `v0.1.0-alpha.36`).

| Operation | Proof | Does |
|---|---|---|
| `os.state` | session | the broker itself: the plan as last seen (`os-plan.json` in its state directory) and the operation that runs |
| `os.refresh` | admin | `apt-get update` on the system's own lists, then the simulation of `upgrade --with-new-pkgs`, which writes the plan |
| `os.apply` | admin | a plan id and a group (`security`, `all`, `tailscale`): installs exactly the planned versions with `apt-get --no-remove install`, and gives packages installed as a dependency their mark back |
| `os.repair` | admin | `dpkg --configure -a` after an interrupted installation |

They differ from S4 and S6 as written above, on purpose:

- **No `os.plan` and no `os.auto_status`.** The plan is made by the operation that changes what it is made from (`refresh`, `apply`, `repair`); `os.apply` simulates again before it installs and refuses a plan that no longer holds. The system's own automatic updates are not read yet.
- **The plan is not in `public/`.** The broker's state directory is closed to the service; the broker reads the file and answers it, bounded to 64 KiB and 300 packages (the security updates are kept first).
- **The system kind is one list for every adapter**, the union of both rows of S6 and a few more (`grub*`, `shim*`, `linux-kbuild-*`): holding back too much is the safe side. A group whose simulation would pull such a package in is refused (`os_needs_system`).
- **The class has no sandbox.** An update runs the maintainer scripts of whatever it updates: they write anywhere, build the start image, make users and restart services. A script stopped by a sandbox leaves the system half configured, and an initramfs built without the kernel's modules does not start. What bounds the operation is its request: a plan id and a group, never a package name or an argument. There is no `MemoryMax=`, because a kill in the middle of `dpkg` is the worse outcome; `apt` is a program of the operating system and does not count against ORB-NFR-002.

```worker-argv os
--unit=oarfish-op-os.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=Nice=10
--property=IOSchedulingClass=idle
--property=RuntimeMaxSec=7200
--
/opt/oarfish/components/active/oarfish-worker
os
```

## Amendment: kernel and firmware (OSU1, second part; D-C173)

The group `kernel` of `os.apply` (catalogue 35) installs what the amendment above holds back, on two kinds of hardware and nowhere else. The worker decides it itself, from the hardware, when it makes the plan and again before it installs; the request names nothing but the plan and the group. A package is then of the kind `kernel` instead of `system`, and the plan carries `boot`: `""` (shown only), `ready`, `waiting`, `failed` or `direct`.

| Hardware | Way back | What the group installs |
|---|---|---|
| Raspberry Pi 5, Ubuntu 26.04 with `piboot-try` | the system's own: the new kernel is tried once, the previous one starts again (`current/`, `new/` on the boot partition) | kernel, modules, headers, initramfs tools, `linux-firmware-raspi`; other `linux-firmware*` only with a route over a cable. Never EEPROM, boot loader or `piboot-try` itself |
| Raspberry Pi Zero 2 W, Raspberry Pi OS | **none** (`direct`) | every package of the system kind, as `apt full-upgrade` would |
| every other | | nothing |

- **Ubuntu.** The check of `piboot-try` (`/etc/flash-kernel/piboot-validate`) accepts every start. Before the first kernel update the worker writes its own, unless somebody wrote one: the new kernel is kept only if within three minutes there is a default route and `oarfish.service` runs. A hardware without any default route therefore always returns to the previous kernel. No kernel is installed while one waits for its restart. **Not covered:** a kernel that freezes before the watchdog runs needs the power switched off and on.
- **Raspberry Pi OS (decision of the owner against S6 and ORB-OSU-003 as written, D-C173).** The start files are overwritten in place. Before installing, the worker copies the files in the root of `/boot/firmware` and `overlays/` to `oarfish-previous/`, only if they start the running kernel. After an installation that failed, or left a kernel and start image that do not belong to the newest unpacked kernel, it copies them back (`os_boot_restored`). That guards against a half-written update, **not** against a kernel that is complete and does not start: then the card has to go into a computer and the files of `oarfish-previous/` back into the root. The page says so before the click. `tryboot` on this board is not used; whether it works there is not tested.
- Nothing restarts by itself. Neither path is tested on hardware.

## Amendment: the class journal ([ADR 0027](0027-journal-view.md))

The vector of the class `journal`, under the rules of this ADR:

```worker-argv journal
--unit=oarfish-op-journal.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=ExecPaths=/usr/bin/journalctl
--property=OpenFile=/run/oarfish/journal/stream.sock:stream
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=128M
--property=RuntimeMaxSec=20
--
/opt/oarfish/components/active/oarfish-worker
journal
```

## Amendment: the classes ssh and ssh-install (SSH1; [ADR 0028](0028-network-settings.md) W7)

Catalogue 36 adds `ssh.state`, `ssh.install`, `ssh.enable`, `ssh.disable` and `ssh.password_set`, all with the proof of the administration mode. `ssh.install`, `ssh.enable` and allowing passwords ask for the password again, which the broker checks. No request names a unit, a file, a package or a line of configuration: the only argument is `on` or `off` for password sign-in.

**ssh** writes one file, `/etc/ssh/sshd_config.d/00-oarfish.conf`, with fixed content. It starts and stops `ssh.service` and `ssh.socket`; enabling and disabling is asked of systemd over the bus, because `systemctl enable` would also run the old start scripts of Debian, which write where the class may not. It may become the linked user, to see whether that user has a key. `RuntimeDirectory=sshd` is there because `sshd` checks its configuration only when that folder exists; for the same reason the class `account-keys` has it now too.

```worker-argv ssh
--unit=oarfish-op-ssh.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=CapabilityBoundingSet=CAP_SETUID CAP_SETGID
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=PrivateNetwork=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_NETLINK
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=RuntimeDirectory=sshd
--property=RuntimeDirectoryPreserve=yes
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=-/etc/ssh/sshd_config.d
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
ssh
```

**ssh-install** is the vector of the class `packages` with that folder. It installs `openssh-server` from the sources the system has and nothing named by a request; with it only `openssh-client` and `openssh-sftp-server` may be upgraded, and nothing may be removed. It writes the file about password sign-in before the installation. The broker does not wait for it: `ssh.state` says whether it still runs and how it ended. While it runs, no other package operation and no update of the system starts.

```worker-argv ssh-install
--unit=oarfish-op-ssh-install.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0022
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_FSETID CAP_SETGID CAP_SETUID CAP_SETFCAP CAP_MAC_ADMIN
--property=AmbientCapabilities=
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=LockPersonality=yes
--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=RuntimeDirectory=sshd
--property=RuntimeDirectoryPreserve=yes
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ExecPaths=/opt/oarfish/components/active/oarfish-worker
--property=Nice=10
--property=IOSchedulingClass=idle
--property=TasksMax=16
--property=MemoryMax=512M
--property=RuntimeMaxSec=3600
--
/opt/oarfish/components/active/oarfish-worker
ssh-install
```

### Amendment: the network settings (ADR 0028 W3, NET2)

**network** changes the DNS servers or the IPv4 address of one interface, starts and ends "Wi-Fi off with cable", and adds or removes a further Wi-Fi network (`/etc/netplan` or the connections of NetworkManager). **network-radio** is the same program, repeated every 15 seconds by a timer while "Wi-Fi off with cable" is chosen. NetworkManager or networkd is asked over the bus, so the class needs only `CAP_NET_ADMIN`, for `networkctl down` and `up`, which set the link over netlink themselves; it writes its result and the drop-ins of networkd. **network-revert** is the same vector with a timer: the broker sets it before anything is applied, and it takes the change back after 180 seconds unless the change was confirmed. It depends on neither the broker, the service nor the browser.

```worker-argv network
--unit=oarfish-op-network.service
--collect
--quiet
--no-ask-password
--service-type=exec
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_NET_ADMIN
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_NETLINK
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=-/run/systemd/network
--property=ReadWritePaths=-/etc/systemd/network
--property=ReadWritePaths=-/etc/netplan
--property=ReadWritePaths=-/etc/NetworkManager/system-connections
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
network
```

```worker-argv network-revert
--unit=oarfish-op-network-revert.service
--collect
--quiet
--no-ask-password
--service-type=exec
--on-active=180
--timer-property=AccuracySec=1s
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_NET_ADMIN
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_NETLINK
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=-/run/systemd/network
--property=ReadWritePaths=-/etc/systemd/network
--property=ReadWritePaths=-/etc/netplan
--property=ReadWritePaths=-/etc/NetworkManager/system-connections
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
network-revert
```

```worker-argv network-radio
--unit=oarfish-op-network-radio.service
--collect
--quiet
--no-ask-password
--service-type=exec
--on-active=15
--on-unit-active=15
--timer-property=AccuracySec=1s
--property=User=root
--property=Group=root
--property=UMask=0027
--property=NoNewPrivileges=yes
--property=CapabilityBoundingSet=CAP_NET_ADMIN
--property=AmbientCapabilities=
--property=ProtectSystem=strict
--property=ProtectHome=yes
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ProtectKernelTunables=yes
--property=ProtectKernelModules=yes
--property=ProtectKernelLogs=yes
--property=ProtectControlGroups=yes
--property=ProtectClock=yes
--property=ProtectHostname=yes
--property=RestrictNamespaces=yes
--property=RestrictRealtime=yes
--property=RestrictSUIDSGID=yes
--property=LockPersonality=yes
--property=MemoryDenyWriteExecute=yes
--property=RestrictAddressFamilies=AF_UNIX AF_NETLINK
--property=IPAddressDeny=any
--property=SystemCallArchitectures=native
--property=SystemCallFilter=@system-service
--property=SystemCallErrorNumber=EPERM
--property=ReadOnlyPaths=/run
--property=ReadWritePaths=/var/lib/oarfish-broker/results
--property=ReadWritePaths=-/run/systemd/network
--property=ReadWritePaths=-/etc/systemd/network
--property=ReadWritePaths=-/etc/netplan
--property=ReadWritePaths=-/etc/NetworkManager/system-connections
--property=TasksMax=16
--property=MemoryMax=64M
--property=RuntimeMaxSec=60
--
/opt/oarfish/components/active/oarfish-worker
network-radio
```
