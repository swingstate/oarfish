# ADR 0016: The Tailscale plugin: the vendor's package source with a pinned key, a read-first sequence, one new worker class without arguments, a login flow that carries no secret, and reachability through the tailnet as its own step

- Status: **Accepted** (2026-12-18, the owner accepted all eight recommendations of the open questions and two changes of the build plan in chat; D-C128, [amendment A1](#amendment-a1-owner-decisions)). Nothing of it is built and nothing is Verified.
- Companion documents: [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) (contract version 1, revision 1.1; not changed here) and [ADR 0015](0015-plugin-system.md) (plugin system, Accepted).
- Rests on D-C70 (item 5), D-C75, D-C101, D-C105, D-C120 to D-C126; on [ADR 0009](0009-local-access-control-and-audit.md), [ADR 0011-current](0011-current.md), [ADR 0012](0012-lan-access-https.md), [ADR 0014](0014-privileged-system-service.md) and [ADR 0015](0015-plugin-system.md) (P4, P7, P8, P10, "Not decided here", A2 to A5).
- Written against: `main` at commit `355f25018220978de0709ec1a94a4788afba0e5b`, release `v0.1.0-alpha.23` (component set 3); release alpha.24 (component set 4) may still be in progress in another thread and is not touched.
- The design stop changed documents only: this file and one line of [`ROADMAP.md`](../ROADMAP.md). No code, unit, installer, workflow, table, key or component set is changed; Tailscale was installed and run nowhere; nothing was written on a card.

Labels as in [ADR 0015](0015-plugin-system.md): **Fact** (code or an accepted document says so), **Device observation** (class D, read-only, with the card), **Estimate**, **Assumption** (not read or observed here; the step that checks it is named), **Proposal**. Two labels are new here: **Vendor documentation** (a page of the vendor's documentation, title and date given in [Sources](#sources-read-on-2026-12-18)) and **Package contents** (the vendor's published `arm64` package, downloaded to the development machine, unpacked and read, never installed or run). Every number without a label is a proposal and an estimate.

## Read this first: findings and surprises

1. **The Raspberry Pi OS card already runs Tailscale** (Device observation, class D): package version 1.104.6 with its keyring package, `tailscaled.service` enabled and running, an interface `tailscale0`, the vendor's apt source file. It is not in the ledger (the broker's plugin table and the software table hold no entry for Tailscale), so it is `foreign` in the sense of ADR 0015 P10. As the gate prompt asks, the read of that card was to stop at this finding. **It did not stop in time:** the read script was one pass and had finished before its first lines were seen. It contained read commands only (listed in [Device facts](#device-facts-class-d)). Afterwards one more read-only pass took the resident size of the daemon, the content of the apt source file and the unit's flags, because T10 asks for a measurement "on a card that already runs it". Nothing was written, no `tailscale` command ran, no `apt` command ran.
2. **The Ubuntu card was not reachable** (the name of its alias did not resolve, twice). Every fact about it is **Assumption**, except what ADR 0015 A4 recorded on 2026-12-13 (systemd 255, UFW active, systemd-resolved, systemd-networkd, Netplan).
3. **The vendor's package starts and enables the daemon on installation** (Package contents: its post-installation script restarts `tailscaled.service`, and the removal script masks the unit). A package installation therefore is a service change, and a removal leaves a masked unit unless the plan says otherwise (T1, T9).
4. **The package depends on `iptables`** (Package contents: `Depends: iptables`). Installing Tailscale can install the firewall front end of the distribution as a dependency, with no rules loaded. The dialog must name it (ORB-NET-005).
5. **With the daemon running, `ip rule` has a rule at priority 5270 that looks up table 52 before the main table** (Device observation, Pi OS card: rules 5210, 5230, 5250, 5270, then 32766 main). A LAN that uses addresses of 100.64.0.0/10 would lose its path (**Assumption**: table 52 holds the route of that range; not read). T5 turns this into a refusal.
6. **The local socket of the daemon is world-writable** (Device observation: mode 0666, owner root). Reading needs no right; changing the daemon needs root or the operator setting (**Vendor documentation**, **Assumption** for the exact check). Oarfish never sets the operator (T2).
7. **The vendor's apt index is the same for every codename** (the four release files read for Debian bookworm and trixie, Raspberry Pi OS bookworm and trixie, and Ubuntu noble list the same index hashes) and there is **one signing key** for all of them. A table entry per codename is still needed so that an unknown release is refused, not guessed (T1).
8. **A 64-bit Raspberry Pi OS card is a Debian system** (`ID=debian`, codename `trixie` on the card). The vendor's `raspbian` path is for the 32-bit port; the Pi OS card's own source file uses the `debian` path (Device observation). The mapping of T1 therefore keys on `ID` and `VERSION_CODENAME`, not on the adapter name.
9. **The daemon uploads its operating logs to the vendor by default** and only a flag in `/etc/default/tailscaled` (a configuration file of the package) turns it off (**Vendor documentation**). Oarfish writes no configuration file of the package (T8), so the dialog says it.
10. **Tailnet names of personal accounts can be e-mail addresses** (**Assumption**, from the vendor's account model; checked by G9.1 on a real tailnet). ORB-TS-005 asks to show the name; T4 decides how.

## Context

[ADR 0015](0015-plugin-system.md) built the plugin system with the example plugin `probe`. It left the Tailscale design to this stop: the package source and key, the operations, the login flow, the `tun` probe, the listener on the tailnet (F8) and ORB-TS-007 (P4, P7, P8, "Not decided here"; [ADR 0014](0014-privileged-system-service.md) S4 holds a first guess of the rows `tailscale.*`). The broker's plugin table holds only `probe`, the host software table is empty (`host.Product`, Fact: `backend/internal/host/table.go`), the worker classes are `packages`, `hostread` and `netread` (ADR 0014 A4).

The constraints bind every proposal below: no generic privileged executor; Tailscale never required for installation, update, recovery or local administration (ORB-TS-010, ORB-UPD-008); no key and no secret in Oarfish; the local account stays required (ORB-TS-009); subnet router, exit node and Tailscale SSH stay out of the MVP (ORB-TS-007); the resource budgets of the reference device (ORB-NFR-002, -016, -017); plugin and daemon output is untrusted input.

## Requirements this design serves

| Requirement | Where |
|---|---|
| ORB-TS-001 optional plugin; ORB-TS-010 no dependency | T9, T11 (every step safe alone) |
| ORB-TS-002 absent, existing, version | T4, T5 |
| ORB-TS-003, ORB-ONB-004 explicit approval, documented source, visible packages and service changes | T1, T2, T5 |
| ORB-TS-004 browser or device flow, no stored plain-text key | T3 |
| ORB-TS-005 node state, tailnet name, addresses, connection state | T4 |
| ORB-TS-006 activate, deactivate, log out, verified and audited | T2, T3, T9 |
| ORB-TS-007 advanced functions apart, MVP optional | T8 |
| ORB-TS-008 plugin apart from package | T1, T9 |
| ORB-TS-009 tailnet is no identity | T7 |
| ORB-NET-004, -005; ORB-PLG-011, -012; ORB-SEC-003, -007, -012 | T1 to T8 |
| ORB-NFR-002, -016, -017 | T10 |
| UC-05, AT-014, AT-015, acceptance item 13, R-08 | T7, T11 |

## The proposal in ten lines

1. **T1** One package source: the vendor's apt repository, chosen by `ID` and `VERSION_CODENAME` from a compiled-in table; one signing key compiled in as bytes and checked against its fingerprint at build time; Oarfish's own two files in `/etc/apt`; no fetch of a key at run time.
2. **T2** One new worker class `tailscale` (root, empty capability set, local socket only, no network) and the class `packages` for install and remove; no operation takes a string; plan before install as in OSU1.
3. **T3** Login by the daemon's own address, shown with `link_external` and `value_copy`, with the host `login.tailscale.com`; no key, no secret in Oarfish; the address is treated as sensitive (not logged, not audited).
4. **T4** The page shows state, tailnet name, the node's own name and addresses, version and health text; peers, users and e-mail addresses never leave the worker; the provider answer and claims are defined.
5. **T5** The software table entry, the five object states, a foreign Tailscale shown and optionally steered, never removed or reconfigured; refusals for another installation kind and for CGNAT on the LAN.
6. **T6** `tun` becomes a detected capability (present, loadable, absent, unknown); userspace mode is refused.
7. **T7** Recommendation (b): reachability through the tailnet is a core function with its own ADR 0012 amendment, built as step G9.4 after the plugin; until then the daemon starts with `shields-up`.
8. **T8** Fixed argument lists: DNS, routes, firewall, SSH, exit node, subnet routes, operator, tags and auth keys all off or refused; the daemon changes neither name resolution nor firewall rules.
9. **T9** Plugin removal keeps the package; package removal only for `managed`; the daemon's own state stays; one package operation device-wide.
10. **T11** (as changed by A1) G9.1 and G9.2 are one step with four stop points and one release (set 5): read-only first, then install, login and control; then G9.3 device workflow, G9.4 tailnet reachability, G9.5 exit node after the MVP.

## What each decision does for the LAN path, name resolution and Oarfish access

| T | LAN path | Name resolution | Oarfish access |
|---|---|---|---|
| T1 | A package source and a package; no route is touched. The package installs the distribution's `iptables` as a dependency with no rules | Untouched | Untouched. Install is refused during an Oarfish update (shared lock) |
| T2 | Operations never change routes; `up` carries fixed arguments (T8) | Fixed `accept-dns=false` | The service never becomes an operator; no worker is a way in |
| T3 | None | None | A login joins a network; shown and confirmed, never a replacement for the Oarfish login |
| T4 | Reads only | Reads only | Reads only; the core page works with a failed section |
| T5 | A LAN in 100.64.0.0/10 is refused before installation, because the daemon's policy rule would shadow it | A foreign daemon's DNS handling is shown, not changed | A foreign daemon is steered only after a naming dialog |
| T6 | None | None | Without `tun` the plugin is not offered; the core is unchanged |
| T7 | The LAN listeners of ADR 0012 N1 are unchanged; a tailnet listener is additive and only in G9.4 | Unchanged | Sign-in, CSRF, limiter lanes and the administration mode apply to every path (ORB-TS-009) |
| T8 | `netfilter-mode=off`, `accept-routes=false`: no firewall rule and no foreign route is added; the daemon's own policy rules and table 52 remain (observed) | `accept-dns=false`: the daemon does not write the resolver | `shields-up`: nothing on the tailnet can reach the device until G9.4 |
| T9 | Removal leaves no rule; a masked unit is unmasked on reinstall (Package contents) | Untouched | The core never depends on the daemon; an Oarfish rollback hides the functions it does not know |

## T1. Package source and key

**Facts.** The vendor publishes one apt repository per distribution family and codename under `https://pkgs.tailscale.com/stable/<family>/<codename>`, each with a `main` component and the architectures `arm64` and `armhf` among others (**Vendor documentation**; Release files read 2026-12-18, `Date` 2026-12-17). One signing key serves all of them (Package contents of the key file as published; read 2026-12-18): RSA 4096, created 2020-02-25, primary fingerprint `2596 A99E AAB3 3821 893C 0A79 458C A832 957F 5868`, user id "Tailscale Inc. (Package repository signing key)", an encryption subkey `2F62 5B3A 774B 9468 22ED DBEE B154 7A3D DAAF 03C6`, and no expiry date shown. The binary key file `…/stable/debian/trixie.noarmor.gpg` has the SHA-256 `3e03dacf222698c60b8e2f990b809ca1b3e104de127767864284e6c228f1fb39` and is byte-identical for `debian/bookworm`, `debian/trixie`, `raspbian/bookworm`, `raspbian/trixie` and `ubuntu/noble`.

The vendor's own source line is `deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/<family> <codename> main` (the published `*.tailscale-keyring.list`). The install script of the vendor writes the same two files and runs `apt-get install tailscale`; it is not used (it is a script from the network, executed as root, and it changes with the vendor's wish).

**Options.**

| | A. Vendor repository, key bytes compiled in (recommended) | B. Key fetched at run time, checked against a compiled-in fingerprint | C. The distribution's own package where one exists | D. The vendor's install script or static binaries |
|---|---|---|---|---|
| Trust root | The component key signs the bytes that ship in the component set | The network delivers the bytes; the fingerprint decides | The distribution's archive | The network, executed as root |
| A key rotation by the vendor | A refusal until a component update carries the new key (typed `package_key_mismatch`) | Works if the fingerprint is not pinned to the old key; a pinned fingerprint breaks the same way | None | Silent |
| Offline at the moment of the click | Key is present; only the index needs the network | Fails without the network | As A | Fails |
| Moving parts | Two small files written | One more request, one more parser | None new | A shell script, no verification of its own |
| ORB-TS-003 "documented source" | Yes, named in the dialog | Yes | **Assumption:** no `tailscale` package in the Debian 12/13 or Ubuntu 24.04 archives that these adapters use; checked by G9.1 with `apt-cache policy` on both cards (the Pi OS card showed one installed version and one candidate version of the same number, the origin line was not read) | No |
| Static binaries (`pkgs.tailscale.com/stable/#static`) | | | | No package tracking, no unit, no removal |

**Recommendation: A**, and no other source. A key rotation is rare and is a component update, which is the path every other root-side change already takes (ADR 0014 S2). **What the worker writes** (all with a fixed name, all recorded in the ledger as objects of the ref `tailscale`):

| Object | Path | Content | Removal |
|---|---|---|---|
| Key file | `/etc/apt/keyrings/oarfish-tailscale.gpg` (0644, root) | the compiled-in bytes of the key | removed with the package by `tailscale.remove` when no package from this source is left |
| Source file | `/etc/apt/sources.list.d/oarfish-tailscale.list` (0644, root) | `deb [arch=arm64 signed-by=/etc/apt/keyrings/oarfish-tailscale.gpg] https://pkgs.tailscale.com/stable/<family> <codename> main`, family and codename from the table | as above |
| Preferences | none | Oarfish pins nothing; no `apt` preferences, no hold | n/a |

Oarfish's own file names, not the vendor's (`tailscale.list`, `tailscale-archive-keyring.gpg`): the vendor's names belong to the vendor's install script and its keyring package, and a second source line for the same repository makes `apt` complain that a target is configured twice. A vendor source file that already exists is a **foreign** object and makes the installation refuse (`host_foreign_present`, T5). The package `tailscale-archive-keyring` is a **recommended** package of `tailscale` (Package contents); the worker installs with `--no-install-recommends`, so it is not pulled in. The package table entry is data without commands:

```
ref: tailscale
packages: [tailscale]            # the one package the request names by ref
sources:  per (os-release ID, VERSION_CODENAME): family path and codename
          debian   bookworm | trixie   -> .../stable/debian/<codename>      (adapter raspberry_pi_os)
          ubuntu   noble               -> .../stable/ubuntu/noble           (adapter ubuntu)
key:      compiled-in bytes + fingerprint 2596A99EAAB33821893C0A79458CA832957F5868
          (a build test fails when the bytes do not have this fingerprint)
touches:  package, unit_state, interface, routes (policy rules), firewall (dependency iptables)
brings:   unit tailscaled.service (enabled and started by the package's script), binaries
          /usr/sbin/tailscaled and /usr/bin/tailscale, socket /run/tailscale/tailscaled.sock
          (mode 0666), state directory /var/lib/tailscale (0700), defaults file /etc/default/tailscaled
```

**An OS release without an entry** (for example Ubuntu 26.04, which the vendor lists, or Debian 11) is refused with the typed code `package_source_unknown` and the sentence "Für dieses System ist keine Paketquelle bekannt", before anything is written; the page "Erweiterungen" shows the plugin as `unavailable` with that reason (T6). A release is added by a table entry in a component update after it is checked on a card, not guessed from the codename. The `raspbian` path is never used: it belongs to the 32-bit port, which Oarfish does not target (arm64 only).

**How the worker uses `apt`** (**Assumption** for the exact options; G9.2 checks them on both cards): a **plan** step runs with its own state and list directories below `/var/lib/oarfish-broker/` and its own source list file, so it does not touch the system's lists, the system's source files or the lists that OSU1 will own (`-o Dir::State::lists=…`, `-o Dir::Etc::sourcelist=…`, `-o Dir::Etc::sourceparts=-`); it refreshes only this source (index of `arm64` only, about 17 KB compressed for the vendor's `arm64` index, **Package contents**: 17,202 bytes), simulates the installation (`apt-get -s install --no-install-recommends tailscale`) against the system's `dpkg` state, and writes a plan file like OSU1's: plan id, versions, download and installed sizes, the packages the simulation adds (the vendor package and, from the distribution, `iptables` with its dependencies), the free space, and the age of the index. The **install** step re-simulates, compares with the plan (`plan_changed`), writes the two files, refreshes only this source, installs with `--no-install-recommends`, and verifies by reading `dpkg` and the unit again. Neither step runs `apt-get upgrade`, `autoremove` or any other package; `iptables` and its dependencies stay on removal (they are the distribution's, and the dialog says so).

**Sizes** (Package contents, version 1.106.6 `arm64`, the newest in the vendor's index on 2026-12-18): download 37,878,594 bytes; installed size 71,926 kB; `Depends: iptables`; `Recommends: tailscale-archive-keyring (>= 1.35.181), iproute2`. The package's files are `/usr/sbin/tailscaled` (41,572,419 bytes), `/usr/bin/tailscale` (32,078,973 bytes), `tailscaled.service`, `tailscale-wait-online.service`, `tailscale-online.target` and the configuration file `/etc/default/tailscaled`. Disk needed: 38 MB for the file in the apt cache plus 72 MB installed; the plan step checks 3 times the download size is free on `/` and on `/var`, and says "nicht genug Speicherplatz" otherwise (the Pi OS card has 110 GB free; a small card may not).

## T2. Operations

**One new worker class `tailscale`; `packages` for the two package operations; no operation has an argument that is a string** (ADR 0014 S4 had a "flow id"; a flow id is not needed, because every operation checks the daemon's own state first and the viewer-bound polling of T3 is the core's, so the proposal removes it). The two plan arguments below are 64-digit hexadecimal ids (a plan id, a preflight id), not strings that name anything.

| Operation | Class | Arguments | Level and proof | Capability | Rate limit | Worker deadline | Codes besides the common ones |
|---|---|---|---|---|---|---|---|
| `tailscale.plan` | `packages` (read-only part, own directories) | none | Change (administration mode); no dialog of its own, its result is the content of the install dialog | `package.install:tailscale` | 1 per 60 s; one package operation device-wide | 120 s | `package_source_unknown`, `source_unreachable`, `platform_not_allowed`, `host_*`, `not_enough_space`, `os_busy` |
| `tailscale.install` | `packages` | plan id, preflight id | Change (administration mode and the dialog with the `plan`) | `package.install:tailscale` | as above | 15 min | `plan_changed`, `host_changed`, `package_key_mismatch`, `package_install_failed`, `partial` |
| `tailscale.remove` | `packages` | preflight id | Change | `package.remove:tailscale` | as above | 5 min | `host_not_managed`, `host_changed` |
| `tailscale.status` | `tailscale` | none | State (session) | `tailscale.read` | the core asks at most every 5 s while a page is open, every 60 s for the card; the broker refuses a second one within 2 s | 10 s | `tailscale_not_installed`, `tailscale_daemon_unreachable`, `tailscale_output_invalid`, `tailscale_cli_failed` |
| `tailscale.login_start` | `tailscale` | none | **Extra** (administration mode and a second dialog that names the consequence: this device joins a network) | `tailscale.control` | 1 per 30 s | 20 s | `tailscale_state` (not in a state that needs a login), `tailscale_login_url_invalid`, `host_not_managed` |
| `tailscale.up` | `tailscale` | none | Change | `tailscale.control` | 1 per 10 s | 30 s | `tailscale_state`, `host_not_managed` |
| `tailscale.down` | `tailscale` | none | Change | `tailscale.control` | 1 per 10 s | 30 s | `tailscale_state` |
| `tailscale.logout` | `tailscale` | none | Change | `tailscale.control` | 1 per 10 s | 30 s | `tailscale_state` |

Every operation of a plugin capability is refused without `plugin` (ADR 0015 P4) and is the core's call inside an action the person started; `tailscale.status` is a read the view may start, and it is the only operation with `tailscale.read`. Results are the closed shapes of ADR 0014 A4 (`code`, versions, plus the typed members below); nothing a worker prints is passed on.

**Why a new class and not `packages` or `hostread`.** The class `packages` has the network and writes the system (ADR 0014 A4); a worker that talks to the daemon needs neither. The class `hostread` has no capability to run a program except the worker itself and mounts `/run` read-only. The class `tailscale` is the smallest sandbox that does the job: **Proposal** for its lines (G9.1 fixes them and checks them on both cards; **Assumption** that connecting to a socket on a read-only `/run` works, because a read-only mount does not stop `connect()` on a socket):

- `User=root`, `CapabilityBoundingSet=` empty (the daemon checks the caller's user id, not a capability; root is needed because only root or the operator may change the daemon, and the service never becomes the operator);
- `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `NoNewPrivileges=yes`, `RestrictAddressFamilies=AF_UNIX`, `IPAddressDeny=any`, `SystemCallFilter=@system-service`, `ReadOnlyPaths=/run`, `ReadWritePaths=/var/lib/oarfish-broker/results`, `ExecPaths=` naming the worker and `/usr/bin/tailscale` as files (ADR 0014 A2 X2: a directory would become writable), `TasksMax=16`, `MemoryMax=64M` (text only, A4), `RuntimeMaxSec=60`;
- one worker of the class at a time (the slot of ADR 0014 A4); a status read during a control operation answers `busy`, which the core coalesces (ADR 0015 P6) and the page shows as "wird gelesen".

**How the worker talks to the daemon: the vendor's command line, by a fixed argument vector, never the local API of the daemon.** Options: (1) the command line by fixed vectors (recommended); (2) the local API over the socket in the worker's own code; (3) the vendor's Go client library. (2) and (3) bind Oarfish to an interface the vendor does not publish as a stable contract (**Assumption**; the page on the command line says the status format "may change", **Vendor documentation**) and (3) adds a large third-party module to a root program (ADR 0014 S3 needed the owner's word for one small module). With (1) the vendor's own program does the version-dependent part and Oarfish parses a bounded text. The vectors, all with a cleared environment, the program by absolute path, `--socket=/run/tailscale/tailscaled.sock`, no shell:

| Operation | Vector (after the program) |
|---|---|
| status | `status --json --peers=false` (**Assumption**: the flag `--peers` exists in the installed version; checked by G9.1; if not, a bounded stream read of at most 1 MiB that keeps only the named fields) |
| login_start | `up` with the fixed list of T8, then the worker reads the daemon's state for the login address (T3) |
| up | `up` with the fixed list of T8 for a `managed` daemon; for an `in_use` daemon the bare `up` (T5; **Assumption** that it works after `down`, checked by G9.3) |
| down | `down` |
| logout | `logout` |

**How the output is bounded and parsed (ORB-SEC-007, AGENT_RULES 5.4).** The worker reads at most 64 KiB (status: 1 MiB), with a deadline, kills the program at the deadline, and decodes the JSON into a struct that holds **only the fields of T4**; unknown members are ignored because the vendor adds fields, but a wrong type, a bad length or an unexpected state word makes the whole answer `tailscale_output_invalid`. Strings are cut, control characters removed, e-mail-like and address-like text of health messages dropped (T4). Standard error and the exit text of the vendor's program are never forwarded; they map to `tailscale_cli_failed` with a closed reason (not installed, daemon not reachable, refused, timeout). The command-line shape is **Assumption** until G9.1 and G9.2 read it on a card; the spike of T11 records the exact output of each command on both cards (class D, with a test tailnet of the owner, T11 G9.2 stop 1).

**The service never becomes an operator of the daemon** (ADR 0014 S4 row, kept): no `--operator`, no change of the socket's mode, no group membership (contract section 8 rule 9).

**Consequence for the component set and the two-step rule.** The class and its argument block are in the broker, the operations in the catalogue and the worker program: all of them are in **one** component set, set 5 (A1: G9.1 and G9.2 are one step and one release; the first part has the class and `tailscale.status` only, the second the remaining operations and the package table). It is a component update with the owner's offline signature and the second confirmation (ADR 0013 R1, ADR 0010), and an older broker after a rollback names fewer operations, so the page hides the function (ORB-GEN-004).

**Unresolved root risk, named for G9.2 (Assumption).** The class `packages` has an empty capability set (D-C112 item 2) and says "OSU1 decides what `apt` needs". The vendor package's scripts call `deb-systemd-helper` and `systemctl`, and `apt` drops to an unprivileged user for downloads, which needs capabilities it will not have. If installation fails with the empty set, the owner decides between a wider `packages` set (shared with OSU1, ADR 0014 A4) and a separate class `packages-net`. G9.2 stop 1 settles this on both cards before any other part of G9.2 is built.

## T3. Login flow

**The device flow without a key** (ORB-TS-004), as P7 assumed: the daemon prints a login address of the vendor's service; the person opens it in any browser, signs in at the vendor and approves the device; the daemon receives its node key from the vendor and stores it in its own state directory (`/var/lib/tailscale`, 0700, Package contents; **Assumption** for the file's mode, `tailscaled.state`). **No key and no secret passes through Oarfish.** Auth keys, tags and `--login-server` are not offered (T8).

1. **Start.** The person presses "Anmelden". The core opens the Extra dialog (administration mode, then the second dialog): "Dieses Gerät wird Teil eines Tailnets. Wer sich mit der folgenden Adresse anmeldet, bestimmt, zu welchem Tailnet es gehört. Geräte in diesem Tailnet können es erreichen, sobald Sie das erlauben." The dialog also shows the host inventory's facts (T5) and, as a text of the core, the arguments of T8 in words.
2. **Address.** `tailscale.login_start` runs `up` with the fixed list in the worker, reads the daemon's status for the login address (up to 10 polls, one per second; **Assumption** that the status carries it while the daemon waits for a login, **Vendor documentation** does not say; checked by G9.2), validates it, and ends the program. Whether the daemon keeps waiting after the program ended is **Assumption**; G9.2 stop 1 checks it. Fallbacks, in this order: (a) keep the program running in the worker for up to 5 minutes (the class then answers `busy` to a status read; the core shows the last answer); (b) one more fixed vector (`login`, with its own deadline) if the vendor's program offers a non-blocking form. The decision is the spike's, not a new question.
3. **Validation of the address** (in the worker, before anything leaves it): scheme `https`, host exactly `login.tailscale.com` (the **host list of the plugin's ceiling**, at most 2 entries, in the broker's table; **Assumption** that the daemon's address uses this host when no `--login-server` is given), no user information, no port, a path of the form `/a/<1 to 64 characters of [A-Za-z0-9]>` (**Assumption**, the pattern is checked on a real login by G9.2 and the check is tightened to what is observed), no query, at most 200 characters. Anything else is `tailscale_login_url_invalid`.
4. **Display.** The plugin's section shows, as elements of the contract: a `status` "Anmeldung offen", the address as `link_external` and the same address as `value_copy` (for a phone or another computer; the limit of 128 characters holds, the address is about 50), and the host as plain text. Opening it goes through the core's dialog "Sie verlassen Oarfish" with the address and the plugin's name (contract 4.4); the plugin cannot word or style it.
5. **Polling.** The core asks `tailscale.status` while the view is open: at most every 5 s (page minimum age), at most 60 polls (5 minutes), then it stops and the section shows "Die Anmeldung ist abgelaufen" with the button to start again. **Nothing is read without a viewer** (ORB-DASH-006). A login that is never completed leaves the daemon in its login state; a later `login_start` asks for a new address. There is no cancel operation: "Abbrechen" closes the view and stops the polling (**Proposal**; a cancel would be one more root operation with no effect the next start does not have).
6. **Result.** The core shows "Verbunden" only after a status read says the daemon is running and has an address (UI text rule 8, contract 8 rule 11); the audit entry `tailscale_connected` is written from that read, not from the end of the worker.
7. **A login into a foreign tailnet.** The dialog of step 1 says so before the click, and after the login the section shows the tailnet's name (T4). **Log out** (ORB-TS-006) is `tailscale.logout`: the node leaves the tailnet and its key is expired (**Vendor documentation**); the dialog says that the device stays listed in the tailnet's administration until the person removes it there (**Assumption**; checked by G9.3) and that Oarfish cannot do that for them.
8. **The address is sensitive.** It is a short-lived link that lets whoever completes it bind this device to their account. It is shown only to the signed-in person on the plugin's section, kept in memory for the view's time, never written to a log, the audit, the plugin's state, the operations record or a model context, and is not part of `ai.context.read`.

**Audit** (ADR 0009 A11, A12; the service stays the only writer). New actions: `tailscale_installed`, `tailscale_removed`, `tailscale_login_started`, `tailscale_connected`, `tailscale_disconnected`, `tailscale_logged_out`, `tailscale_failed` (aggregated like `plugin_failed`). **No new target form:** `plugin/tailscale` (the target of every plugin action, P4) with the fixed field `plugin` set; the result code is the fixed field of the existing record. Nothing of the address, the tailnet's name or an address of the device enters the record. A package operation also has the operations record of ADR 0014 S10.

## T4. Status read

**What the plugin shows** (ORB-TS-005) and where each fact comes from: the daemon, through `tailscale.status` (State, `tailscale.read`).

| Fact | Source field of the status (**Assumption** for names; G9.1 records them from a real answer) | Shown | Notes |
|---|---|---|---|
| Node state | the backend state word | `status` badge: Nicht installiert, Gestoppt, Anmeldung nötig, Verbindet, Verbunden, Fehler | A state word that is not in the closed set is `error` with the word dropped |
| Object state (P10) | the ledger and the inventory | "Von Oarfish eingerichtet", "Bereits vorhanden …" | core text |
| Tailnet name | the current tailnet's name | `key_value` on the section only; **never** on the dashboard card, never in a log, the audit or model context | Personal accounts: **Assumption** that the name is the account's e-mail address. Question D-DRAFT-G9-04 |
| Node name | the node's own host name | `key_value` | It is the device's host name, which Oarfish otherwise keeps out of its answers (DETECTION privacy); it is the person's own device on the person's own page, shown as text, not stored |
| Addresses | the node's own addresses (at most 4: one in 100.64.0.0/10, one in fd7a:115c:a1e0::/48 as **Assumption**) | `key_value` with `value_copy` for the first (since D-C156 shown by the core in the same tab and in the card "Mesh-VPN", not by the plugin) | These are tailnet addresses, not LAN addresses |
| Version | the daemon's version | `key_value`, text | |
| Update hint | **not from the daemon and not from a poll by the plugin** (T9) | a line "Update über die Paketverwaltung" only when OSU1's plan names a newer version | until OSU1, no hint |
| Health messages | the daemon's health list | at most 4 `notice` elements, 200 characters each, control characters removed, and **dropped when they contain "@" or a name of another device** | the daemon's text is untrusted |

**Dropped in the worker and never passed to the core:** the list of peers (the vendor's program is asked without them), every user name and login name, every e-mail address, the names of other devices, the domain suffix of the tailnet's names, certificate names, any key material, any address of another node. **Not even counts** of peers are shown in G9 (a count is derivable and not asked for). Decision D-DRAFT-G9-04 is only whether the tailnet's own name is shown in full.

**Age and cache.** The contract's minimum age: `section` 10 s, `page` 5 s, `dashboard.card` 60 s (contract table C-7); one privileged read per view; the core answers within the age from memory. The worker class has one slot, so the core coalesces (ADR 0015 P6). No read without a viewer.

**Where it appears.** The dashboard card (elements `status`, `key_value` with at most 4 rows: state, first address, version; `link_internal` to the Netzwerk section; no action, ORB-DASH-007). The section on the page Netzwerk (accepting page `network`): `status`, `key_value`, `notice`s, `value_copy`, `link_external` while a login is open, `progress` while a package operation runs, and `action` buttons that depend on state (Installieren, Anmelden, Verbinden, Trennen, Abmelden, Entfernen). The plan of an action is a `plan` element inside the core's dialog (contract 2.2: no `plan` in a page section).

**The provider answer** (contract 11.1, `network.connectivity` version 1; **no contract change is needed**):

| Member | Value |
|---|---|
| `state` | `not_installed` (absent), `stopped`, `needs_login`, `connecting` (starting, or waiting for approval in the tailnet's administration, with a notice), `connected`, `error` (daemon not reachable, output invalid) |
| object state | `absent`, `foreign`, `in_use`, `managed`, `drifted` from the ledger and the inventory |
| addresses | up to 4, from the node's own addresses |
| interface | `tailscale0` (as read from the daemon's own answer, validated against the pattern `^tailscale[0-9]{1,2}$`) |
| network name | the tailnet's name as data (the core shows it only where the plugin's section shows it) |
| `claims` | `interface: tailscale0`; `prefixes`: the node's own addresses as /32 and /128 (no foreign prefix: `accept-routes` is off); `default_route: no`; `dns: no`; `firewall: no` (T8 sets all three off) |

**What the core's registry does with the claims** (P10 H6): it compares them with the foreign holders the inventory sees. With these claims no conflict on the default route or name resolution can arise from this plugin; a foreign holder of the same prefix range is the CGNAT refusal of T5. A **second provider** that claims `dns` or `default_route` is refused by the core; the claims table shows the holder.

**The contract needs no revision for G9.** Two things that the contract names as "come with G9.0" are build items, not contract changes: (1) the host list for `link_external` is a member of the broker's plugin table, served to the core in the answer of `plugin.list` (G9.2); (2) the read path of `progress` is one new State operation of the broker, `op.status` (argument: a correlation id of an operation the core started; answer: phase word, counters, the code once finished; never output) built in G9.2, because D-C124 item 2a left it open. Both are additive.

## T5. Host awareness and conflicts

**The software table entry** (data without commands; the table gets three additive members: interface patterns, state directories, source files):

```
ref: tailscale   domain: network
units:      tailscaled.service
packages:   tailscale                        (kind package), tailscale-archive-keyring (shown, never managed)
binaries:   /usr/sbin/tailscaled, /usr/bin/tailscale          (kind binary when no package owns them)
snaps:      tailscale
sockets:    /run/tailscale/tailscaled.sock                     (existence only, never connected by the core)
interfaces: tailscale0   (pattern ^tailscale[0-9]{1,2}$)
state:      /var/lib/tailscale                                 (existence only, never read)
sources:    /etc/apt/sources.list.d/tailscale.list, /etc/apt/sources.list.d/tailscale.sources     (foreign)
            /etc/apt/sources.list.d/oarfish-tailscale.list, /etc/apt/keyrings/oarfish-tailscale.gpg (ours)
```

The core never connects to the daemon's socket (ORB-CNT-006's rule, applied the same way): a read of the daemon is only the worker's `tailscale.status`.

**The states and what each shows and allows** (P10 H3; the words are the core's):

| State | Page says | Allowed in G9 |
|---|---|---|
| `absent` | "Nicht installiert" | The plan and the installation (T1, T2) |
| `foreign` | "Bereits vorhanden, nicht von Oarfish eingerichtet" | Show the facts the inventory has (version, unit state, interface). **No status read of the daemon** until the person confirms the use |
| `in_use` | "Bereits vorhanden, wird von Oarfish gesteuert" | After the dialog that names the object: `tailscale.status`, and (**Proposal**, question D-DRAFT-G9-03) `up` and `down` **without** Oarfish's argument list, so nothing of the foreign settings is changed. **Never** install, remove, replace the package or the source, log out, or run the argument list of T8 |
| `managed` | "Von Oarfish eingerichtet" | Everything the capabilities allow, removal included |
| `drifted` | "Von Oarfish eingerichtet, außerhalb geändert" | As `in_use` until the person decides; a missing object drops its ledger entry with a note |

**Amended by [A3](#amendment-a3-taking-over-and-removing-an-existing-tailscale):** a foreign Tailscale installed as a package can also be taken over or removed completely.

This is the case of the Pi OS card today: it shows `foreign` with the version of the installed package, and the person may confirm its use (`host_use_confirmed`, target `host/package/tailscale`).

**Refusals** (typed, each with one sentence in both languages that names the object and the next step):

| Situation | Code |
|---|---|
| The package, binary, snap or interface exists in a kind of installation that Oarfish did not make, and an installation is asked for (a snap, a container's interface without a unit, a binary without a package, a vendor source file with no package) | `host_foreign_present` |
| A control operation on an object that is not `managed` (except `in_use` status, `up`, `down`) | `host_not_managed` |
| A foreign interface already holds an address in 100.64.0.0/10 or fd7a:115c:a1e0::/48, or a **physical** interface's address or route lies in 100.64.0.0/10 (the daemon's rule at priority 5270 would shadow it, Finding 5), or policy rules at priorities 5210 to 5270 exist without `tailscaled` | `host_provider_conflict`, naming the holder and, for a LAN in that range, "Ihr Netzwerk nutzt Adressen, die Tailscale für sich braucht" |
| UDP port 41641 (the package's default port, Package contents) is taken by another process | `host_port_in_use` (**Assumption**: the daemon would pick another port; the check is cheap and keeps the firewall hint true) |
| Another network manager conflict: more than one backend is reported and the daemon's unit orders itself after one of them | no refusal; shown in the dialog (ORB-NET-005). `host_network_manager_conflict` only if the inventory sees `tailscale0` already managed by a second backend |
| The firewall backend is active | no refusal; the dialog says: "Ihre Firewall bleibt unverändert. Tailscale legt mit den Einstellungen von Oarfish keine Regeln an. Das Paket installiert `iptables`, ohne Regeln zu laden." and, for UFW or an `nftables` set with a default drop, that the tailnet cannot reach the device (which is the intended state until G9.4) |
| A needed fact is `unknown` | `host_unknown` |
| The facts differ between dialog and action | `host_changed` (the preflight id, P10 H4 rule 3) |

A default route through a tunnel (another VPN) is **shown, not refused**: Tailscale in the mode of T8 does not touch the default route.

## T6. The `tun` probe and platforms

**Does Tailscale need `/dev/net/tun`?** Yes for the normal mode (**Vendor documentation**: the userspace mode exists "where you don't have access to create a VPN tunnel device", and the vendor's page on the device says the device is needed). The daemon on the Pi OS card works with `/dev/net/tun` (Device observation: character device 10:200, mode 0666) and the module `tun` loaded; the module file exists (`…/kernel/drivers/net/tun.ko.xz` for kernel 6.18.50+rpt-rpi-v8). Whether the daemon loads the module itself when the node is missing is **Assumption** (recalled from the vendor's code; checked by G9.2 on a card where `tun` is not loaded: the Ubuntu card, per ADR 0015 A4, had five features "not loaded", `tun` among them, so it is the natural test). **Oarfish never loads a module**; the worker has `ProtectKernelModules=yes`.

**Detection learns `tun` as a read-only kernel fact** (ADR 0015 H2 `kernel_feature`, F12; "never `/dev`", C1). The plugin's manifest asks for the platform capability `tun`; ADR 0015 A3 item 7 says detection does not report it yet. **Proposal:** G9.1 adds one capability to detection with these values, read from procfs and sysfs only:

| Value | Rule | Offered |
|---|---|---|
| `present` | `/sys/module/tun` exists (loaded or built in), or the kernel's device list names `tun` | yes |
| `loadable` | the module file for the running kernel exists below `/lib/modules/<release>/kernel/drivers/net/` (**Assumption**: readable in the core's sandbox; if not, the core reports `unknown` and the broker's `hostread` class reads it, built in G9.1 if needed) | yes, with the note "Das Modul wird beim Start geladen" only if the loading by the daemon is confirmed by G9.2; otherwise offered with "Voraussetzung wird bei der Installation geprüft" |
| `absent` | neither | **no**: `unavailable` with "Der Kernel dieses Systems bietet kein tun" |
| `unknown` | the sources cannot be read | no action offered; "Nicht prüfbar" (unknown is not absent) |

**Userspace mode is refused, not offered.** In that mode the daemon has no interface, so Oarfish cannot be reached through it (T7), and the daemon needs its flag `--tun=userspace-networking` in `/etc/default/tailscaled`, a configuration file of the package that Oarfish does not write (T8). Question D-DRAFT-G9-05.

**The platform table** (ORB-PLG-007; **Proposal** for the manifest's `platforms`): architecture `arm64`; OS adapters `raspberry_pi_os` (Debian 12 and 13 on 64-bit Pi OS: the card shows `ID=debian`, codename `trixie`) and `ubuntu` (24.04 `noble`); boards `*` (the plugin does not need a board profile, only `systemd` and `tun`). The generic adapter `debian_family` is **not** offered in G9: the support status is Generic and no card runs it. On `unavailable` the page "Erweiterungen" shows the plugin with its reason (core text: "Nicht für dieses System angeboten: <Grund>"), the Netzwerk section shows nothing of it, and the core is unchanged.

## T7. Reachability through the tailnet (F8, D-C70 item 5, UC-05)

**Fact.** LAN listeners bind only addresses of physical interfaces in private ranges (ADR 0012 N1 rule 1 requires `/sys/class/net/<if>/device`); `tailscale0` has no `device` entry (Device observation: type 65534, `device=no`), so no listener and no certificate name exists for it. D-C70 item 5 says access from outside the local network is possible **only** through the Tailscale plugin; UC-05's expected result is "Gerät ist optional über das Tailnet erreichbar"; the acceptance item 13 and AT-014 and AT-015 do not require it.

**Options.**

| | (a) No listener on the tailnet in G9 | (b) A listener and certificate for the tailnet as a core function, own ADR 0012 amendment, own step (recommended) | (c) The vendor's serve or HTTPS feature |
|---|---|---|---|
| Over the tailnet the person can | nothing of Oarfish; the plugin manages and shows the connection, outgoing use only | sign in and use Oarfish at `https://<tailnet address>:8484` with a certificate warning, as on the LAN | the same, with a vendor-issued certificate where the tailnet enables it |
| New code | none | the address reader follows the provider's interface, the certificate names the tailnet addresses, the sign-in, limiter lanes and Host/Origin checks are extended | none in Oarfish; configuration of the daemon (`serve`) |
| Front doors | one | one more listener in the same process, same checks | **a second front door and a second certificate path, owned by the daemon's configuration, outside Oarfish's catalogue**; and every request arrives from loopback (the daemon proxies to `127.0.0.1:8484`), so Oarfish sees a loopback client for every tailnet request and the twelve loopback assumptions of ADR 0012 N7 are wrong for it |
| ORB-TS-009 (tailnet is no identity) | trivially | kept: no path skips the sign-in, the CSRF check or the administration mode; the tailnet is a network, the tailnet's access rules are the person's | at risk because of the loopback appearance |
| D-C70 item 5, UC-05 | **not met**; needs an amendment of both before G13 | met | met, in a way D-C70 did not intend |

**Recommendation: (b), as its own step G9.4 after the plugin, inside the MVP, which the owner can cut.** (c) is rejected: its cost is the loopback appearance, the second certificate path and configuration of the daemon that Oarfish would not control. If the owner cuts (b) to post-MVP (a), then **D-C70 item 5 and UC-05's expected result are amended** (access from outside the local network is not part of the MVP), the Pflichtenheft and ADR 0012 "Not decided here" say so, and the plugin page tells the person plainly "Dieses Gerät ist verbunden, aber noch nicht über das Tailnet erreichbar".

**What (b) is, as its own step** (not part of G9.1 to G9.3; it needs an ADR 0012 amendment as its first stop point):

- **Listener.** One HTTPS socket per **tailnet address** of the active provider (the provider's `state` answer: interface and addresses; no new contract member), on port 8484 as for the LAN. The address reader of N1 gets one new rule for this kind: the address is one of the provider's addresses **and** lies in 100.64.0.0/10 or fd7a:115c:a1e0::/48 **and** the interface is the one the provider named. Sources are filtered to the same ranges before TLS.
- **Certificate.** The certificate of N3 gets the tailnet addresses as names; the node's DNS name from the daemon (data, untrusted) only if it is a valid name of the form `<label>.<label>.ts.net` after strict validation. One key, one fingerprint as today.
- **Sign-in and limits.** Unchanged: sign-in, CSRF, administration mode, the lanes of N6 (the tailnet is a source scope like the LAN, with its own bounds), the loopback assumptions of N7 treat a tailnet request like a LAN request.
- **Setting.** A setting `tailnet_access`, default **off**, changed in the administration mode with the **commit-confirmed** rule of N8 and the rule that "off" is offered only in a session that did not arrive over that path. The helper's health criteria of N9 do not use the tailnet path.
- **The daemon's side.** In G9.1 to G9.3 the argument list sets `shields-up` (T8), so nothing on the tailnet can reach any port of the device, and with `netfilter-mode=off` the daemon adds no firewall rule. G9.4 decides, in its first stop point and with the owner, one of: (i) `shields-up` off and `netfilter-mode=off` with a firewall that already allows `tailscale0` (the person's firewall; UFW on the Ubuntu card would block it by its default), or (ii) `netfilter-mode=on`, where the daemon inserts its own accept rule (a firewall change that ORB-NET-005 requires the dialog to name). This is a question for G9.4, not for the owner today.
- **What the person can and cannot do.** Over the tailnet, after G9.4: the same as over the LAN. Never: skip the sign-in. A person who is signed in over the tailnet and presses "Trennen" cuts their own path: that action is the plugin's, at level Change with a dialog that says so, and a setting change that would cut the path is commit-confirmed.

## T8. Advanced functions and the daemon's side effects

**The fixed argument list for `up` of a `managed` daemon** (Proposal; **Assumption** that each flag exists in the installed version and behaves as the pages describe, checked by G9.2; the list is compiled into the worker and is never taken from a request):

```
up --reset --accept-dns=false --accept-routes=false --netfilter-mode=off
   --shields-up=true --ssh=false --advertise-routes= --advertise-exit-node=false
   --exit-node= --operator= --timeout=20s
```

`--reset` makes unspecified settings default, so a setting someone changed outside Oarfish does not survive on a `managed` daemon (the vendor's page: flags are not persisted between runs and a later `up` without a flag warns, **Vendor documentation**). It is not used for an `in_use` daemon (T5).

| Function | Decision | Reason and what the person sees |
|---|---|---|
| Subnet router (`--advertise-routes`) | **Refused**: the flag is in no vector; `network.routes.write` is not grantable (P4) | ORB-TS-007, D-C75 |
| Exit node (`--advertise-exit-node`, `--exit-node`) | **Refused in G9**; a later step **G9.5 after the MVP** (A1), with its own design stop | it takes the default route and needs forwarding, firewall and route changes, so it needs a way back like the LAN setting (ORB-NET-003, commit-confirmed) and a change of the rule that Tailscale touches none of these; first the case "this device uses an exit node", then "this device is one" |
| Tailscale SSH (`--ssh`) | **Off, refused**; fixed `--ssh=false` | it is a remote shell through the daemon, which the baseline excludes as a path (no generic shell); not a later confirmed action in this ADR's scope |
| `--accept-routes` | **Off**; a later confirmed action (post-MVP) with the `plan` showing the prefixes and the claim `routes` | a foreign route could take over a LAN prefix |
| `--accept-dns` | **Off**; a later confirmed action with the claim `dns: would` and a way back | otherwise the daemon would write name resolution (**Vendor documentation**: overwrites `/etc/resolv.conf` when no manager runs; with the setting off it stops). Consequence: names of the tailnet do not resolve on this device; the page shows tailnet names as text only |
| `--shields-up` | **On** until G9.4 decides | nothing on the tailnet can reach the device (T7) |
| `--netfilter-mode` | **`off`** | no firewall rule is added by the daemon (**Assumption** that this also holds for the rules the daemon adds at start, checked by G9.2 with `nft list ruleset` and `iptables -S` on both cards before and after); G9.4 revisits for T7 |
| `--operator` | **Never** | would make a non-root user a controller of the daemon; ADR 0014 S4 |
| Tags, auth keys, `--login-server` | **Not offered** | an auth key is a secret through Oarfish (ORB-TS-004, P7); tags need keys or administration policy |
| The daemon's flags and port (`/etc/default/tailscaled`) | **Not written** | a configuration file of the package; the dialog says that the daemon's operating logs go to the vendor by default and that Oarfish cannot switch that off (Finding 9) |

**What the daemon changes on the host regardless of the flags** (Device observation, Pi OS card): an interface `tailscale0`, and the policy rules 5210, 5230, 5250 and 5270 with a table 52 (**Assumption** for its content). The main routing table, the default route and the LAN interface are not changed by these (the rule at 5270 is consulted before `main` at 32766 for destinations in table 52, which is why T5 refuses a LAN in 100.64.0.0/10). **Activated:** the interface and the rules appear when the daemon runs, which is from the package's script on (not from `up`). **Deactivated** (`down`): the interface may stay (**Assumption**); no rule of Oarfish. **Removed:** the package's removal stops the daemon, whose cleanup step (`--cleanup`, the unit's `ExecStopPost`, Package contents) removes its rules. **Daemon fails:** the unit restarts on failure (`Restart=on-failure`, Package contents); the LAN path is unaffected, because nothing in the main table or the LAN interface depends on it; the Oarfish core keeps serving, the section shows `error`.

**The emergency switch and the restart-only rule.** The file `/etc/oarfish/no-plugins` makes the broker refuse every plugin operation (P6); it does **not** stop the daemon (Oarfish never stopped it itself), so a person who needs the daemon off uses the documented root recovery (specification 13.3: `systemctl stop tailscaled`, written into `INSTALL.md` by G9.3). `tailscaled.service` is restart-only for Oarfish's `service.stop` ([ADR 0011-current](0011-current.md), restart-only units; D-C87 item 6); "Trennen" is `tailscale.down`, which keeps the daemon running (about 40 MB of resident memory, T10).

## T9. Lifecycle and removal

- **Install** (T1, T2): its own confirmed action and dialog after the plan and the preflight (ORB-TS-003); installing the plugin installs no package (P6). The package's script starts and enables the daemon at once (Finding 3); the dialog says it. **Activate** the plugin: the registry says active (P6); no daemon change. **Deactivate:** the plugin process stops, the daemon stays as it is.
- **Update of the package.** Not by the plugin and not by a poll. The update hint comes from OSU1's plan (H7); until OSU1 exists the page shows none. Oarfish's source file stays in `/etc/apt`, so a person's or the system's own `apt upgrade` sees the new version (**Assumption**: Ubuntu's unattended upgrades take only security origins and do not upgrade this source; checked by G9.3). A new daemon version restarts the daemon (the package's script restarts it), which briefly drops the tailnet connection and no Oarfish path.
- **Remove the plugin** (`plugin.remove`): stops the plugin, deletes its registry entry; **never** removes the package, the source files, the daemon or its state (ORB-TS-008). `plugin.purge` removes the plugin's own state directory only (P6).
- **Remove the package** (`tailscale.remove`): only for `managed` (`host_not_managed` otherwise). It is `apt-get remove` (not purge): the removal script **masks** the unit (Package contents), so the plan says that, and a later install unmasks it. It also removes Oarfish's key and source file when no package from the source is left, and the ledger entries. It does not remove `iptables`. **The daemon's own state** (`/var/lib/tailscale`) stays, because a purge deletes the node's identity (Package contents: purge runs `rm -rf /var/lib/tailscale`); a purge is **not offered** in the MVP. The dialog first offers "Zuerst abmelden" (`tailscale.logout`) and says that without it the device stays listed in the tailnet's administration (**Assumption**, as in T3).
- **What Oarfish keeps and deletes.** Keeps: the ledger entries while managed; the daemon's state and the iptables package. Deletes: the plugin's state (default, P6), Oarfish's two apt files and the ledger entries on package removal. It stores no key and no address of the login.
- **After an Oarfish update or rollback** (P6): the plugin follows the core's version; the registry is not rolled back; a manifest with more capabilities than granted becomes `needs_approval` and keeps running with what it has (open question 05 of ADR 0015: G9.2 widens the manifest from G9.1's, which exercises that path on a real plugin). After a rollback to a broker that does not name `tailscale.*`, the page hides the functions; the daemon keeps its connection.
- **A GUI update with the plugin active.** The core restarts; the plugin, started on demand, is stopped by `plugin.stop_all` at start; the daemon is not touched. G9.3 repeats the GUI update and the rollback with the plugin active on both cards (class D, class T for the rollback).
- **When the package source is unreachable.** The plan step ends with `source_unreachable` ("Die Paketquelle ist nicht erreichbar. Prüfen Sie die Internetverbindung."), nothing is written; the page offers "Erneut versuchen"; an installed daemon is unaffected.
- **One package operation device-wide** (S6): the plan, install and remove take the same lock as the Oarfish update (ADR 0011 B6) and OSU1's operations. A second one is `os_busy` ("Das System installiert gerade selbst Updates oder Oarfish wird aktualisiert"); it never removes a lock or ends a process. A running OS update and a Tailscale install therefore exclude each other, and a plan made before the other ran ends as `plan_changed`.

## T10. Resources and security

| Fact | Value | Label |
|---|---|---|
| Resident memory of `tailscaled` | 40,132 kB (peak 46,264 kB), 13 threads, on the Pi OS card with version 1.104.6; **whether the node was logged in is not known** (the state directory is 4 kB) | Device observation, class D, Pi OS card |
| Memory of the card | 425,116 kB total, 253,716 kB available, 424,956 kB swap, while the daemon runs | Device observation |
| Package | 37.9 MB download, 72 MB installed (version 1.106.6, `arm64`) | Package contents |
| Disk writes of the daemon | its state file on a change (login, settings); its own logs go to the journal; a **log upload to the vendor** is default | Assumption (vendor documentation for the upload; the write volume is not measured). G9.3 measures bytes written by the daemon over 1 hour idle, logged in, on the card (class D) |
| Memory of an installation | `apt`/`dpkg` for a package of this size, run niced and idle-I/O, after a free-memory check; the Pi has swap | Estimate; G9.2 measures peak |

**How the budgets are met.** ORB-NFR-002 (80 MB peak for Oarfish's process set): the plugin process is Oarfish's and is counted; the daemon is not (**ORB-NFR-002 text, D-C121**); a worker that runs `apt` or the vendor's program is a system program started for one operation (ADR 0014 S6, same proposal as for OSU1, which is still **undecided in the specification**; decided with OSU1). ORB-NFR-016: the plugin follows the core's version (the stated deviation). ORB-NFR-017: the daemon is shown on the page Aktivität in the group of external services, apart from Oarfish's own processes (the deny-list rule of P6). The device has about 250 MB available with the daemon running (Device observation), so a 40 MB daemon next to Oarfish's set fits; this is not a test of the sum under load, which G9.3 records (class D: resident sizes of the service, the broker, the plugin and the daemon, in one table).

**New threats** (the form of ADR 0015):

| # | Threat | Answer | Residual |
|---|---|---|---|
| TT1 | A hostile or compromised package source | One source only, named in the table; the key is compiled in and its fingerprint is a build test; `apt` verifies the signed index; the plan shows version and sizes; nothing installs without the click; no automatic update by Oarfish | The vendor, or its signing key, compromised: the package's scripts and the daemon run as root (as TP2 for `packages`) |
| TT2 | A hostile login address (a manipulated daemon answer, or a look-alike) | Host exactly in the plugin's ceiling, path pattern, `https`, shown in full, opened only by the click through "Sie verlassen Oarfish" | A hostile page at the allowed host |
| TT3 | The person logs the device into a tailnet that is not theirs | The Extra dialog says so before; the section shows the tailnet's name after; one-click logout; shields-up until G9.4 | A person who completes a login for someone else's account |
| TT4 | The daemon changes routes, name resolution or the firewall | Fixed vectors (T8), CGNAT refusal (T5), claims `no`; the daemon's own policy rules remain (observed) | A later vendor version that changes defaults; G9.2 checks the rule set before and after on both cards, and every version bump of the package is a card check (not a table change) |
| TT5 | A plugin tries `tailscale.control` outside an action | The core refuses a changing `call` during a view (`not_in_action`); the broker needs the plugin's registry grant and the ceiling | As TG9 and TG2 |
| TT6 | Secrets in the daemon's output | The address is sensitive and kept to the view; the status is read through an allow-list of fields; the worker forwards no raw text; nothing goes to log, audit or model context | A field the vendor adds that an old allow-list would pass: none, since only named fields are kept |
| TT7 | A peer of the tailnet attacks the device (G9.4) | `shields-up` until then; after: the sign-in, CSRF, the lanes, the same bounds as the LAN, the tailnet's own access rules | A weak password; the same as on the LAN |
| TT8 | The daemon's socket is world-writable (0666) | A write needs root or the operator (**Assumption**); Oarfish sets no operator; the core never opens the socket; a plugin process could read the daemon's status through it, but gets no more than the vendor already gives any local user | A local user reads the status |
| TT9 | A path cut by Oarfish's own action (`down`, logout, remove) while the person is on the tailnet | Only after G9.4: the actions are Change with a dialog that says so; the commit-confirmed rule of N8 for the setting | A person who confirms |
| TT10 | `apt` or the vendor's scripts as root with an empty capability set fail half way | The plan and install steps verify afterwards (`dpkg --audit`, unit state), `partial` and `failed` are typed, nothing is left running that Oarfish started; `os.repair` of OSU1 later | A half-installed package until the person repairs it; G9.2 stop 1 |

## T11. Build plan for G9

Every step is its own session, pull request and stop point (AGENT_RULES 6). **A1 joined G9.1 and G9.2 into one step** (one session, one pull request, one release, one component set, four stop points inside); the table keeps both rows as its two parts. **Each part is safe alone and none needs a later one**: a plugin without a login still reads and shows; a plugin with install still never touches a foreign daemon. The roadmap row G9 ("Realer Workflow auf Pi") and AT-014 and AT-015 are met by the sequence as marked.

| Step | Scope | Acceptance criteria (in short) | Evidence | Release and component set |
|---|---|---|---|---|
| **G9.1 Sichtbar** (read-only; part A of the one step G9.1 and G9.2) | The software table entry; the `tun` capability in detection; the class `tailscale` and `tailscale.status` only; the plugin `tailscale` (manifest, ceiling with `host.read:network` and `tailscale.read`, the section on Netzwerk, the dashboard card, the provider `network.connectivity`, the page "Erweiterungen" entry); no install, no login, no control | Tests per refusal and per fixture of the parser (a hostile and an oversize answer, an unknown state word, e-mail text in health); the host states `absent`/`foreign`/`in_use` from fixtures; `tun` per value; both languages; the core page works with the section failed; `TestCatalogueFileEqualsCode`; the unit lines of the class equal the ADR. **AT-014** (class C and D: Tailscale not installed shows the setup state, the core works). On the Pi OS card: `foreign` shown, the dialog, `in_use`, a status read (read-only; the owner's own tailnet is not changed); the vendor's output shapes of `status --json --peers=false` recorded; the class's sandbox lines work on both cards; the resident sizes recorded | C and D (both cards, if the Ubuntu card is reachable) | Yes: one release with **component set 5** (owner signs offline); the same release carries G9.2 (A1) |
| **G9.2 Installieren und anmelden** (part B of the one step) | The package table and key; `tailscale.plan`, `.install`, `.remove`; `tailscale.login_start`, `.up`, `.down`, `.logout`; `op.status`; the host list for `link_external` in `plugin.list`; the manifest widened (`package.install:tailscale`, `package.remove:tailscale`, `tailscale.control`); the dialogs, the login section, `progress`; audit actions | Stop point 1: the spike on both cards: does `apt`/`dpkg` work with the class's empty capability set; the exact `apt` options; whether the daemon waits after the program ended; the argument list of T8 accepted by the installed version; the rule set before and after. Then: tests for every code of T2, the plan id and `plan_changed`, the key's fingerprint, the refusals of T5, the dialogs' texts (Sie-form), the login address validation (fuzz target), the audit. On the cards: install on the clean card, the login with a test tailnet of the owner, `down`, `up`, `logout`, `remove`; `ip rule`, the resolver file, the firewall rules unchanged by Oarfish before and after; the dev Pi's foreign daemon stays untouched. Stop point 2 (before the login is built, if the owner wants a pause): install and remove only | C and D (class D needs an account and a test tailnet of the owner and a clean card) | Same release and **component set 5** as G9.1 (A1) |
| **G9.3 Realer Workflow** | The device workflow of the roadmap row on both cards, as one recorded session; the GUI update and the rollback with the plugin active; the daemon's write volume and resident sizes; the update hint; the documents (`INSTALL.md`, `UI.md`, `DETECTION.md`, ADR amendment "as implemented", the specification changes of T12 that belong here). **No new feature** | The path in the order: Erweiterungen → Freigabe → Installation → Anmeldung → Status → Trennen → Verbinden → Abmelden → Entfernen, all in the GUI (ORB-GEN-001), the result verified by a re-read and audited (ORB-TS-006), the core working throughout (AT-014), install and update of Oarfish without the plugin (R-08, ORB-TS-010). **AT-015** and **acceptance item 13**. Nothing is Verified except the combinations observed | D and T (rollback class T) | A small release only if a fix is needed; no new set unless the broker changes |
| **G9.4 Erreichbar im Tailnet** (core, own ADR 0012 amendment; the owner may cut it) | T7 (b): the listener, the certificate names, the setting `tailnet_access` with commit-confirmed, the daemon's argument change decided at its stop point 1, the dialog texts | Stop point 1: the ADR 0012 amendment (as a proposal, owner decisions). Then: tests for the address rule, the certificate names, the lanes; on a card with a second device on the test tailnet: sign-in over the tailnet works, the administration mode needed as on the LAN, `down` and the setting rollback (class D). **UC-05**, **D-C70 item 5** | C and D | Yes (the core only, no broker change, no new component set unless the daemon's argument list changes, then set 7) |

**Stop points of the joined step (A1):** (1) the spike on both cards, before any other code; (2) the read-only part done and tested (AT-014), as its own commits; (3) install and remove run on a card, before the login is built; (4) login and control done, the pull request open. A failure at a stop point is the owner's decision.

**G9.5 Exit node** (after the MVP, A1; not part of the MVP and not built or prepared before): its own design stop with the way back, the forwarding and the firewall questions.

If the owner cuts G9.4, the roadmap says "G9.4 post-MVP" and the amendments of D-C70 item 5 and UC-05 of T7 are made in G9.3's documents.

## T12. Changes to the specification and other documents (proposals; nothing is edited in this step)

| Document | Change, "when built" | Step |
|---|---|---|
| Specification 6.8 | ORB-TS-003: the source named is the vendor's repository with the key pinned in the component set; ORB-TS-005: tailnet name is shown only on the plugin's section, never in a log or audit; ORB-TS-006: down/up and logout are the plugin's actions, "Aktivieren" is the connection | G9.3 |
| Specification 7.3 | The installation dialog for Tailscale also shows the dependency `iptables`, the started daemon, the vendor's log upload and the daemon's side effects (T8) | G9.2 |
| Specification 13.x | The emergency path's sentence for the daemon (`systemctl stop tailscaled` as the person's recovery) | G9.3 |
| Specification 14.2 (G9 row) | The four steps of T11 and the acceptance criteria | G9.3 |
| Specification acceptance item 13, UC-05, D-C70 item 5 | Only if G9.4 is cut | G9.3 |
| ADR 0012 | An amendment for G9.4 (N1 rule for a provider's interface, N3 names, N6 scope, N8 setting); "Not decided: access through the Tailscale interface" answered | G9.4 |
| ADR 0014 | S4 rows `tailscale.*` replaced by T2's table; the class `tailscale` and its argv block (A-amendment); the question of the `packages` class's capabilities answered; S6: the shared lock names the Tailscale operations | G9.1 and G9.2 |
| ADR 0015 | Amendments "as implemented" for G9.1 to G9.3; the manifest example of P3 changes: adds `package.remove:tailscale` (a removal needs its own capability, P4's vocabulary has it) and the host list; the example's `requires` keeps `tun` | G9.1 and G9.2 |
| ADR 0009 | The seven `tailscale_*` actions (an amendment like A11/A12), no new target form | G9.2 |
| [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) | Section 11.1 loses "G9.0 completes it" and says the answer and claims of T4; section 4.4 names the broker's host list; **no revision number change** is needed (T4) | G9.2 |
| [`DETECTION.md`](../DETECTION.md) | The `tun` capability; the software table's three new members and its first entry | G9.1 |
| [`UI.md`](../UI.md) | The Tailscale section, card and dialogs with their German and English texts | G9.1 to G9.3 |
| [`INSTALL.md`](../INSTALL.md) | The recovery without the plugin; the removal behaviour of the package; the foreign daemon | G9.3 |
| Files block list (F1) | `/var/lib/tailscale` and `/run/tailscale` are never a Files root | F1 |
| [`ROADMAP.md`](../ROADMAP.md) | The row "(design stop) G9.0" says that ADR 0016 is accepted (D-C128); the row G9 lists the steps of T11 as changed by A1 | this pull request |

## Not decided here

- The answers to the questions below; the exact lines of the class `tailscale` and the exact `apt` options (G9.1 and G9.2 check them on both cards).
- Whether the `packages` class keeps an empty capability set (G9.2 stop point 1; shared with OSU1).
- What the daemon's argument list becomes when G9.4 opens the tailnet to the device (G9.4 stop point 1).
- OSU1's update hint and the memory rule for `apt` against ORB-NFR-002 (OSU1).
- The exit node (G9.5, after the MVP, own design stop; A1);
- Adoption of a foreign installation (post-MVP, P10 H5); a second connectivity provider (post-MVP); `accept-routes`, `accept-dns`, subnet router, exit node (post-MVP, ORB-TS-007).
- Verification of any combination: nothing is Verified by this ADR.

## Open questions for the owner

**All eight were decided on 2026-12-18 as recommended (D-C128, [A1](#amendment-a1-owner-decisions)).** At most eight; none repeats a baseline decision (the baseline already says: no generic shell, no key in Oarfish, Tailscale optional, GUI-first, no subnet router, exit node or Tailscale SSH in the MVP).

| # | Question | Options | Recommendation | Consequence |
|---|---|---|---|---|
| D-DRAFT-G9-01 | Package source and key (T1) | (A) The vendor's repository only, the key compiled into Oarfish's signed component set; (B) key fetched when needed; (C) a distribution package where there is one; (D) the vendor's install script | **A** | One source, one key you sign into the release; a key change by the vendor stops installations until you sign a new component set. A system that is not in the table (for example Ubuntu 26.04) is refused until a card check |
| D-DRAFT-G9-02 | Reachability through the tailnet (T7) | (a) not in G9 and not in the MVP; (b) a core function, its own step G9.4, in the MVP; (c) the vendor's own serve feature | **(b)**, built last, cuttable | In G9.1 to G9.3 the device is connected but nobody can reach it through the tailnet (the daemon is set to "shields up"). With (a), D-C70 item 5 and UC-05 must be amended. (c) is rejected because every request would look local to Oarfish |
| D-DRAFT-G9-03 | A Tailscale that is already on the device (T5), as on the Raspberry Pi OS test card | (1) only show it; (2) show it, and after a dialog that names it, read its status and connect or disconnect it, never change its settings, remove it or log it out; (3) only a fresh installation counts | **(2)** | Oarfish never removes or reconfigures what it did not install. The Raspberry Pi OS test card must be cleaned by you (log out in the tailnet's administration, remove the package) before a fresh installation can be tested there |
| D-DRAFT-G9-04 | Personal data of the tailnet (T4) | (1) show the tailnet's name in full on the Tailscale section only, never in the dashboard, log, audit or model context; (2) show it with the part before an `@` hidden; (3) never show it | **(1)** | ORB-TS-005 stays met. Names of other devices, users, e-mail addresses and the list of other devices are never read by Oarfish at all. If the name is your e-mail address, anyone who is signed in to Oarfish sees it |
| D-DRAFT-G9-05 | Without `tun` (T6) | (1) refuse; (2) offer the userspace mode | **(1) refuse** | Tailscale is not offered on a kernel without the tun module; the userspace mode would make a reachability step impossible and needs a change of a package configuration file |
| D-DRAFT-G9-06 | Settings with which Oarfish starts the connection (T8) | (1) no name resolution change, no foreign routes, no firewall rules, no SSH, "shields up" until G9.4; (2) the vendor's defaults; (3) your own list | **(1)** | The device's LAN path, name resolution and firewall stay as they are. Names of your tailnet do not resolve on the device; other devices in the tailnet cannot reach it until G9.4. The vendor's upload of operating logs stays on and is named in the dialog |
| D-DRAFT-G9-07 | A new worker class `tailscale` (T2) | (1) a new class, root, no network, only the daemon's local socket; (2) the existing classes (`packages` for everything) | **(1)** | A small new sandbox in a signed component update (one new set, 5, which you sign; A1). With (2) the worker that talks to the daemon would have network and write access to the system |
| D-DRAFT-G9-08 | Device test of G9 (T11) | (1) the Ubuntu card for a fresh installation and a real login; the Raspberry Pi OS card for the foreign state and its status; (2) clean both cards; (3) no login test | **(1)**, with a test tailnet of yours that you delete afterwards | The login in G9.2 and G9.3 needs your vendor account and your hands (the browser step); the Ubuntu card must be reachable again (it was not on 2026-12-18) |

### Kurzfassung für den Eigentümer (Deutsch)

**Entschieden am 18. Dezember 2026:** Sie haben alle acht Empfehlungen angenommen, den Exit-Node auf nach dem MVP gelegt (G9.5) und G9.1 und G9.2 zu einem Schritt zusammengefasst (D-C128, A1). Gebaut ist noch nichts.

**Worum es geht.** Dies ist der Entwurf für Tailscale in Oarfish (G9.0). Es wurde nur geschrieben, nichts gebaut und nichts installiert. Tailscale ist ein Dienst, der Geräte über das Internet in einem privaten Netz („Tailnet“) verbindet. Bisher ist nichts entschieden; Ihre Antworten folgen in einem eigenen Dokument-PR.

**Zuerst die Überraschungen.** (1) Auf der Raspberry-Pi-OS-Karte läuft schon ein Tailscale (Version 1.104.6). Für Oarfish ist es „fremd“. Beim Lesen habe ich das nicht schnell genug bemerkt: Das Lese-Skript lief in einem Zug durch. Es hat nur gelesen, nichts geändert. (2) Die Ubuntu-Karte war nicht erreichbar; alles zu ihr sind Annahmen. (3) Das Tailscale-Paket startet den Dienst sofort beim Installieren und bringt das Paket `iptables` mit (ohne Regeln). (4) Der Dienst legt eigene Routing-Regeln an. Wenn Ihr Heimnetz Adressen aus dem Bereich 100.64.0.0/10 benutzt, würde es dadurch unerreichbar. Das wird vorher geprüft und abgelehnt.

**Der Vorschlag in einfachen Worten.** Oarfish nutzt nur die Paketquelle des Herstellers. Der Schlüssel dafür steckt im signierten Oarfish-Paket, er wird nie aus dem Netz geholt. Es gibt einen neuen kleinen Hilfsprozess „tailscale“ mit wenigen festen Befehlen: Status lesen, Anmelden, Verbinden, Trennen, Abmelden. Installieren und Entfernen laufen über den bestehenden Paket-Prozess, mit Vorschau vor dem Klick. Die Anmeldung läuft über eine Adresse des Herstellers, die Sie im Browser öffnen. Kein Schlüssel und kein Passwort geht durch Oarfish. Die Seite zeigt Zustand, Tailnet-Name, Adressen, Version und Warnungen. Andere Geräte, Benutzernamen und E-Mail-Adressen liest Oarfish gar nicht erst. Oarfish ändert dabei weder die Namensauflösung noch die Firewall noch Routen, und es schaltet SSH, Exit-Node und Subnetz-Router nicht ein.

**Die Schritte danach.** G9.1: nur ansehen (Status, Karte, Seite; Test AT-014). G9.2: installieren und anmelden. G9.3: der echte Ablauf auf beiden Karten (Test AT-015, Abnahmepunkt 13). G9.4: Oarfish auch über das Tailnet erreichbar machen (eigener Schritt, den Sie streichen können). Jeder Schritt ist allein sicher, und der Oarfish-Kern läuft immer ohne Tailscale.

**Ihre acht Entscheidungen** (jeweils mit meiner Empfehlung in fett in der Tabelle oben):
1. **Paketquelle:** nur die des Herstellers, Schlüssel fest im Oarfish-Paket. (Empfohlen.)
2. **Erreichbarkeit über das Tailnet:** als eigener letzter Schritt G9.4, im MVP, aber streichbar. Ohne ihn muss D-C70 Punkt 5 geändert werden. (Empfohlen: G9.4.)
3. **Schon vorhandenes Tailscale:** anzeigen und nach einem Dialog verbinden und trennen, nie ändern, entfernen oder abmelden. (Empfohlen.) Ihre Raspberry-Pi-OS-Karte müssten Sie dafür vor einem Neu-Test selbst aufräumen.
4. **Persönliche Daten:** den Tailnet-Namen ganz anzeigen, aber nur auf der Tailscale-Karte, nie in Dashboard, Logs oder KI-Kontext. Der Name kann Ihre E-Mail-Adresse sein. (Empfohlen.)
5. **Ohne `tun` im Kernel:** Tailscale nicht anbieten. (Empfohlen.)
6. **Einstellungen beim Verbinden:** keine Änderung an Namensauflösung, Routen, Firewall, kein SSH; „Schilde hoch“ bis G9.4. (Empfohlen.) Folge: Tailnet-Namen werden auf dem Gerät nicht aufgelöst, und der Hersteller bekommt weiter Betriebsprotokolle.
7. **Neuer Hilfsprozess „tailscale“:** ja, mit Ihrer Signatur für einen neuen Komponenten-Satz (5). (Empfohlen.)
8. **Gerätetest:** Ubuntu-Karte für Neu-Installation und echte Anmeldung, Raspberry-Pi-OS-Karte für den „fremd“-Fall; ein Test-Tailnet von Ihnen, das Sie danach löschen. (Empfohlen.) Die Ubuntu-Karte muss dafür wieder erreichbar sein.

## Device facts (class D)

Read-only commands, 2026-12-18, class D, "the Raspberry Pi OS card" and "the Ubuntu card" (not reachable). No host name, user name, address or hardware address is recorded.

| Fact | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| OS | `ID=debian`, 13 (trixie), Debian 13.7, `aarch64`, kernel 6.18.50+rpt-rpi-v8, systemd 257, dpkg architecture `arm64`, foreign `armhf` | **Assumption** from ADR 0015 A4 (Ubuntu 24.04, systemd 255); not read today |
| Tailscale | **installed and running**: package 1.104.6, `tailscale-archive-keyring` 1.35.181, `tailscaled.service` enabled and active (no restarts), `/etc/default/tailscaled` with port 41641 and empty flags, `/run/tailscale/tailscaled.sock` mode 0666 root, `/var/lib/tailscale` (4 kB), the interface `tailscale0` (type 65534, no `device` entry), the vendor's source file `…/stable/debian trixie main` | not read |
| `tun` | `/dev/net/tun` exists (10:200, 0666), modules `tun`, `nf_tables`, `nft_chain_nat`, `xt_*` loaded, module file `tun.ko.xz` present; `modinfo` not installed. (Loaded while the daemon runs; the baseline without it is unknown) | not read; ADR 0015 A4 recorded `tun` as not loaded |
| Network backend, firewall, resolver | NetworkManager active and enabled, systemd-networkd inactive, dhcpcd and `networking` absent, systemd-resolved not installed, `/etc/resolv.conf` is not a link, Netplan configuration files present, `nftables` inactive, UFW, firewalld and `netfilter-persistent` absent, `avahi-daemon` active. (The program-path checks `nft`, `iptables`, `ip` printed nothing in the shell used; not relied on) | not read |
| `ip rule` with the daemon running | 0 local; 5210 fwmark 0x80000/0xff0000 main; 5230 fwmark default; 5250 fwmark unreachable; 5270 `lookup 52`; 32766 main; 32767 default | not read |
| Memory and disk | total 425,116 kB, available 253,716 kB, swap 424,956 kB; root 117 GB with 110 GB free | not read |
| `tailscaled` | resident 40,132 kB, peak 46,264 kB, 13 threads | not read |
| Oarfish | `oarfish.service` active, `oarfish-broker.service` inactive (idle exit) | not read |

Not run on any card: any `tailscale` command, `apt-get`, `apt-cache` (one `apt-cache policy` read of the local cache ran in the first pass: installed and candidate version both 1.104.6), `modprobe`, `curl`, anything that writes.

## Sources read on 2026-12-18

Vendor documentation (titles as the pages show them): "Tailscale Packages - stable track" (`pkgs.tailscale.com/stable`: package lists, per-codename key and source files for Debian, Ubuntu and Raspbian); "Install Tailscale on Linux" (`tailscale.com/kb/1031`); "Tailscale CLI" (`kb/1080`); "tailscale up command" (`kb/1241`); "Userspace networking mode" (`kb/1112`); "Firewall mode" (`kb/1294`); "DNS resolution / resolv.conf" (`kb/1235`); the Raspberry Pi install page (`tailscale.com/docs/install/rpi`, which is for the older `raspbian` path and does not name the 64-bit OS, so it is not relied on for the path). Several pages did not state what was asked (the output and blocking behaviour of `up`, the socket's access rule, the effect of `down` on DNS, the netfilter-mode values); those items are **Assumption** with a named check. **Package contents:** the vendor's `arm64` package version 1.106.6 and its index (`Packages` of the `main` component for Debian trixie, read from the index, 160 versions of the package, the newest 1.106.6), the maintainer scripts, the unit file and the defaults file, unpacked on the development machine and not installed.

## Assumptions and where each is checked

| Assumption | Checked by |
|---|---|
| The vendor's `--peers=false` exists; the field names of `status --json`; the login address is in the status while the daemon waits | G9.1 (status), G9.2 (login), on a real answer |
| The daemon keeps waiting for the login after the program ended | G9.2 stop point 1 |
| The address's host and path pattern | G9.2, a real login |
| Each flag of T8 exists and behaves as described; `netfilter-mode=off` adds no rule at start; `shields-up` blocks inbound | G9.2 stop point 1 (rule set before and after) |
| `connect()` to a socket on a read-only `/run` works in the class `tailscale` | G9.1 |
| `apt`/`dpkg` and the vendor's scripts work with the class's empty capability set | G9.2 stop point 1 |
| No `tailscale` package in the distribution archives of the adapters | G9.1 (`apt-cache policy`, both cards) |
| The daemon loads the `tun` module itself when the node is missing | G9.2 on a card where `tun` is not loaded |
| Table 52 holds the route of 100.64.0.0/10 | G9.2 (`ip route show table 52`, read-only, after installation) |
| A tailnet's name of a personal account is an e-mail address | G9.1 on a real tailnet |
| Logout leaves the device listed in the tailnet's administration | G9.3 |
| The package's removal masks the unit and the daemon's cleanup removes its rules | G9.2 (package contents read: the mask is there; the rule removal is `--cleanup`, not observed) |
| The daemon's write volume on the card | G9.3 |
| The Ubuntu card's facts of this ADR | G9.1, as soon as it is reachable |

## Amendment A1: owner decisions

**A1 (2026-12-18; D-C128).** The owner answered the eight questions in chat with "Empfehlungen ja" and added two changes. Recorded in the pull request of this ADR.

| # | Decision |
|---|---|
| D-DRAFT-G9-01 | **A.** The vendor's repository only, the key compiled into the component set |
| D-DRAFT-G9-02 | **(b).** Reachability through the tailnet is a core function, its own step G9.4, inside the MVP; the owner may cut it later (then D-C70 item 5 and UC-05 are amended, T7) |
| D-DRAFT-G9-03 | **(2).** A foreign Tailscale is shown; after a naming dialog its status is read and it is connected and disconnected, never changed, removed or logged out |
| D-DRAFT-G9-04 | **(1).** The tailnet's name in full on the plugin's section only |
| D-DRAFT-G9-05 | **(1).** Without `tun` the plugin is refused; no userspace mode |
| D-DRAFT-G9-06 | **(1).** The fixed argument list of T8 (no DNS, route or firewall change, no SSH, shields up until G9.4); the vendor's log upload stays and is named in the dialog |
| D-DRAFT-G9-07 | **(1).** A new worker class `tailscale`; one component set (see below) |
| D-DRAFT-G9-08 | **(1).** The Ubuntu card for a fresh installation and a real login, the Raspberry Pi OS card for the foreign state, a test tailnet of the owner that is deleted afterwards. The Ubuntu card must be reachable again before the device checks |

**Two changes of the build plan T11.**

1. **G9.1 and G9.2 are one step:** one session, one pull request, one release and **one component set (5)**, built with the model the owner named for it (Opus). The four stop points of T11 stay inside the step; the read-only part is its own commits, so a return to it is possible. Stop point 1 (the spike on both cards: the class `packages` with its empty capability set, the flags of T8, whether the daemon waits after the program ended, the rule set before and after) comes before any other code of the step. G9.3, G9.4 and the acceptance criteria of T11 are unchanged; the step numbers G9.1 and G9.2 stay as the names of its two parts.
2. **The exit node is G9.5, after the MVP** (T8), with its own design stop. Nothing of it is built or prepared in G9.1 to G9.4.

**What stays open:** the answers that T11 leaves to stop points (the `packages` capability set, the argument list when G9.4 opens the tailnet), the Ubuntu card's facts, and every Assumption of the table above. Nothing is Verified.

## Amendment A2: G9.1 and G9.2 as implemented

**A2 (2026-12-18; D-C129).** Code and tests of the joined step, component set 5. Where A2 differs from the text above, A2 describes the code. Nothing is Verified.

### Where it is

| Part | Place |
|---|---|
| `tun` in detection | `backend/internal/platform/capabilities/tun.go`, [`DETECTION.md`](../DETECTION.md#capabilities) |
| Software table and object state | `backend/internal/host/table.go`, `object.go`; the core's cache and reads in `backend/internal/hostobject/` |
| Class `tailscale` | `backend/cmd/oarfish-worker/tailscale.go`: `status` (line 148), `control` (line 191), `parseStatus` (line 259), `use` (line 360) |
| Class `packages` | `backend/cmd/oarfish-worker/packages.go`: package table (line 77), `plan` (line 125), `install` (line 165), `remove` (line 238), `prepare` (line 362), `parseSimulation` (line 482); `conflicts.go`: `installable` (line 35); `updatelock.go` |
| Vendor key | `backend/cmd/oarfish-worker/tailscale-archive-keyring.gpg`, fingerprint `2596A99EAAB33821893C0A79458CA832957F5868` (`TestTailscaleKey`) |
| Broker | `backend/cmd/oarfish-broker/tailscale.go`, `packages.go`, `catalogue.go`; catalogue version 4 (`install/catalogue.json`) |
| Core | `backend/internal/server/control.go`, `packages.go`; `backend/internal/brokerclient/`; audit actions in [ADR 0009](0009-local-access-control-and-audit.md) A13 |
| Interface | `frontend/src/components/plugin/lazy/HostUse.svelte`, `HostPackage.svelte`, `HostControl.svelte` |

### Differences from the text above

| Text | As built | Why |
|---|---|---|
| T2: the operations of the card | `tailscale.use` added: the confirmation of a foreign installation as a catalogue operation (class `tailscale`: the worker checks the host again, the broker writes the ledger) | The confirmation changes the ledger, so it needs an operation |
| T2: the plan is made with the vendor's source only (T1) | The plan folder holds links to the system's package lists and a copy of its source files; only the vendor's source is refreshed | With the vendor's source alone `apt` cannot resolve a dependency of the distribution (seen: "Unable to locate package") |
| T2: empty capability set (open) | The class keeps it. Every `apt` call adds `APT::Sandbox::User=root` | Without the option `apt` fails on `setgroups`; with it the installation and the removal succeeded under the empty set (stop point 1) |
| T2: `MemoryMax=` of the class `packages` | 512M instead of 64M | `apt` does not fit into 64M where the limit is enforced |
| T1: distributions | Debian `bookworm` and `trixie`, Ubuntu `noble` and `resolute` | The Ubuntu device of the owner runs `resolute` |
| T3: the login address has a path of 1 to 64 characters | `^https://login\.tailscale\.com/a/[A-Za-z0-9]{12,32}$`, checked by worker, broker, brokerclient and interface | One observation (17 characters); narrow with a margin |
| T2, T3: sign-in, connect and disconnect are actions of the plugin (ADR 0015 P6, [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) 11.1) | They are buttons of the core (`HostControl.svelte`), drawn in the plugin's section. The route is `GET` and `POST /api/v1/plugins/control` ([AUTH.md](../AUTH.md#a-plugins-software-g91-g92)) | Level and dialog text belong to the core; the login address never reaches the plugin's process; the plugin cannot cause a change |
| T3: the worker reads the address while `up` waits | `up` runs with `--timeout=5s` and ends itself; the worker then reads the status once | The daemon keeps the address and accepts the approval after `up` has ended (stop point 1) |
| T8: a foreign Tailscale is connected with the fixed list | A foreign one in use gets `up` with no argument, only when its state is `Stopped`, and `down` | With any argument the vendor's program demands all settings or `--reset`, which would change the owner's settings. The bare form on a signed-in daemon is read from the vendor's source, not observed |
| T2: codes | `tailscale_state`, `tailscale_login_url_invalid` and the package codes added ([ADR 0011](0011-current.md), section 8) | One code per refusal |
| P4: capabilities | `tailscale.control` in the manifest, the ceiling and the vocabulary (privileged) | The second confirmation of a privileged part |
| 4.4 of the contract: hosts of `link_external` | A list of the broker's table (`plugin.list`, member `link_hosts`, for an installed plugin only), not of the manifest | A plugin cannot widen it. The core of the release before refuses a list with a member it does not know, and it runs again when an update is rolled back after set 5 is in place; then this plugin is not installed yet |

### Arguments as built

Every `tailscale` call has a cleared environment and a bounded output. No value of a request is part of an argument list.

| Call | Arguments | Deadline |
|---|---|---|
| Status | `status --json --peers=false` | 8 s |
| Sign-in | `up --reset --accept-dns=false --accept-routes=false --netfilter-mode=off --shields-up=true --ssh=false --advertise-routes= --advertise-exit-node=false --exit-node= --operator= --timeout=5s` | 12 s |
| Connect, installed by Oarfish | the same list with `--timeout=10s` | 12 s |
| Connect, foreign in use | `up` | 12 s |
| Disconnect, sign-out | `down`, `logout` | 12 s |

The `apt` calls of the installation: `-o APT::Sandbox::User=root`, for the refresh `Dir::Etc::sourcelist=<Oarfish's file>`, `Dir::Etc::sourceparts=-`, `APT::Get::List-Cleanup=0`, `APT::Update::Error-Mode=any`; for the installation `Dpkg::Options::=--force-confdef`, `--force-confold`, `DPkg::Lock::Timeout=60`, `-y -q --no-install-recommends --no-remove install tailscale=<version of the plan>`. The removal is simulated first and must name `tailscale` alone; it is `remove`, never `purge`.

The unit lines of the two classes are in [ADR 0014](0014-privileged-system-service.md), A4; `TestPluginArgvMatchesTheADR` compares them with the code.

**Limits of the broker:** one status read per 2 s; sign-in once per 30 s, each other control operation once per 10 s, each package operation once per 60 s; one package operation at a time, and none during an Oarfish update (shared lock, T9). Sign-in and sign-out need an installation by Oarfish (`host_not_managed`). Sign-in needs the administration mode and is risk H; connect, disconnect and sign-out are risk M with the administration mode.

### Results of stop point 1

Read on one Raspberry Pi 5 with Ubuntu 26.04 (`resolute`, kernel 7.0 of the board's package, systemd 259) with a private script, one run each, vendor version 1.106.6. Raspberry Pi OS only with the read-only status of a foreign daemon (1.104.6).

| Question | Result |
|---|---|
| `apt` under the empty capability set | Fails with `apt`'s own sandbox user; succeeds with `APT::Sandbox::User=root` (install, remove, reinstall) |
| The maintainer scripts | Succeed; they warn about a read-only `/run/needrestart` and `/root/.dpkg.cfg` |
| Size | 37.9 MB download, 73.7 MB on the card; no dependency was installed on this image |
| Daemon after the installation | Active and enabled; port 41641 |
| Rules | Four `ip rule` entries (5210 to 5270, table 52) and four empty `nft` tables appear with the installation; the `iptables` listing and the resolver file do not change. Table 52 has routes only while signed in and running. The `nft` tables stay after the removal until a restart; the `ip rule` entries do not |
| `tun` | Not loaded before; loaded by the installation |
| Sign-in | The address is in the status after 1 s; host `login.tailscale.com`, path `/a/` and 17 characters, no query, port or user; 47 characters in all |
| `up` ending before the approval | The daemon keeps the address; the approval afterwards leads to `Running` |
| `down`, `up` with the list, `logout` | `Stopped`, `Running`, `NeedsLogin` |
| `up` with no argument or with `--timeout` only | Refused on a daemon that is not signed in ("requires mentioning all non-default flags") |
| Removal | The unit is masked, the state folder stays; a reinstallation unmasks the unit |

### Assumptions

| Assumption | Answer |
|---|---|
| `--peers=false`, field names, the address in the status | Holds (both devices for the status; the address on one) |
| The daemon keeps waiting after the program ended | Holds |
| Host and path of the address | Holds; the length has one observation |
| The flags of T8; `netfilter-mode=off` adds no rule; `shields-up` blocks inbound | The flags are accepted. No filter rule appeared, only empty tables. **Blocking inbound was not checked** |
| `connect()` to a socket on a read-only `/run` | Holds (Raspberry Pi OS, the class's lines) |
| `apt` works with the empty capability set | Only with `APT::Sandbox::User=root` |
| No `tailscale` package in the distribution archives | Holds on the two devices for their releases |
| The daemon or the installation loads `tun` | Holds on the Ubuntu device |
| Table 52 holds the tailnet route | Routes present while signed in and running; their value was not recorded |
| A tailnet's name of a personal account is an e-mail address | It contained `@` on the Raspberry Pi OS device |
| Signing out leaves the device listed | Not checked (G9.3) |
| The removal masks the unit | Holds |
| Write volume of the daemon | Not measured (G9.3) |
| Facts of Ubuntu | For `resolute`, not for 24.04 |

### Measurements

| Item | `main` before | This step | Budget |
|---|---|---|---|
| Release bundle | 9,210,019 bytes | 9,575,880 bytes | 35 MB |
| Initial frontend, gzip | about 108.4 KB | about 114 KB | 750 KB |
| `install.sh` | | 72,309 bytes | 80,000 bytes |

Resident sizes of the daemon and of the plugin's process were not measured: the build reaches a device only with the signed set.

### Observed on devices, and not

**Device observation** (class D, not Verified): the results of stop point 1 above; on the Raspberry Pi OS card one status read of the foreign daemon under the class's unit lines, with package version, unit state, `ip rule`, firewall rules and resolver file equal before and after.

**Not observed on any device:** every part of the interface; the broker and the workers of set 5; installation, removal, sign-in, connect, disconnect and sign-out through Oarfish; `apt` started by the class itself; Ubuntu 24.04; a foreign daemon connected or disconnected by Oarfish.

### Known limit

A power cut while the package is being unpacked can leave a package that Oarfish's ledger does not name: it is then shown as foreign, and the person removes it themselves.

### Open for G9.3 and G9.4

The device workflow through the interface; the write volume and the resident sizes; whether signing out removes the device from the tailnet's list; whether `shields-up` blocks inbound; the exact argument list when G9.4 opens the tailnet.

## Amendment A3: taking over and removing an existing Tailscale

**A3 (2026-12-19; D-C130).** The owner asked for an existing Tailscale to be taken over and managed, or deleted, from the setup in the interface. A3 changes the T5 table and D-DRAFT-G9-03 and describes the code. It also records the faults found after the release of set 5. Nothing is Verified.

### Operations

| Operation | Class | For | Does |
|---|---|---|---|
| `tailscale.adopt` | `tailscale` | `foreign` or `in_use`, installed as a package | Writes the ledger entry `managed`. The worker checks the program, the package and the state named by the preflight id. No setting of the daemon changes at this moment. Capability `tailscale.control` |
| `tailscale.purge` | `packages` | `foreign`, `in_use` or `managed`, installed as a package | Purges `tailscale` (and `tailscale-archive-keyring` when it is installed) after a simulation that must name nothing else, then deletes the vendor's source files and key, Oarfish's source and key, `/etc/default/tailscaled`, `/var/lib/tailscale` and `/var/cache/tailscale`. The ledger entry is dropped. Capability `package.remove:tailscale` |

Both need the administration mode and a dialog of the core that names the object. All paths and package names are compiled in; a request carries the grant, the plugin and the preflight id only. A snap or a program without a package is not offered either operation (`host_foreign_present`).

A Tailscale that was taken over counts as installed by Oarfish: sign-in, connect with the fixed argument list of T8 (settings set otherwise are reset then), disconnect, sign-out and removal. Its packages keep coming from the source it was installed from. `remove` also deletes the vendor's source files.

Routes: `POST /api/v1/plugins/use` takes `adopt`; `POST /api/v1/plugins/package` takes the action `purge`. Audit: a takeover is `host_use_confirmed`, a complete removal `tailscale_removed` or `tailscale_failed`. Catalogue version 5.

### Faults of set 5 and their correction

| Fault | Cause | Correction |
|---|---|---|
| The installation failed with `source_unreachable` | The class `packages` has an empty capability set; the installation downloaded into the system's partial folders, which belong to `apt`'s download user | The installation works in folders of its own, as the plan does |
| A node deleted in the tailnet was shown as connected | The daemon still says `Running` | `Self.Online` false is read as `offline`; the page says that the tailnet does not reach the device. The member is left out when false |
| `tailscale0` had no IPv4 address and the state "Unbekannt" | The interface has no connected route; a tunnel reports `unknown` | The service asks for the address of an interface without one (ioctl `SIOCGIFADDR`, no netlink) and shows it when the kernel lists it as local; `unknown` with a carrier is shown as up |
| A Tailscale removed by hand stayed listed | The cached list of unit files (up to 30 minutes) | A unit that only that list names counts only while its file exists |


## Amendment A4: G9.4 (reachability through the tailnet)

**A4 (written 2026-12-20; accepted 2026-12-20 with the owner's answers, D-C133).** The design of T7 (b) is [ADR 0012 A6](0012-lan-access-https.md#amendment-a6-reachability-through-the-tailnet-g94). For this ADR: in T8 the row `--shields-up` becomes "**On**, and off only while the setting `tailnet_access` is on"; `--netfilter-mode` stays `off`. The broker keeps the shield of a `managed` daemon in a marker file of its own and has two new operations, `tailscale.shields_down` (with the grant) and `tailscale.shields_up` (the core's own); `login_start` and `up` of a `managed` daemon use the kept value. These parts are in the next component set (owner answer E4). The tailnet's access rules stay the person's.

## Amendment A5: G9.3 as observed

**A5 (written 2026-12-20).** G9.3 builds nothing. It ran the workflow of [A2](#amendment-a2-g91-and-g92-as-implemented) to A4 through the interface on one device: a Raspberry Pi 5 with Ubuntu 26.04, 4 GB of RAM, an SD card, one test tailnet. Everything below is **observed on one device, not Verified**. Class D means the production release `v0.1.0-alpha.26` with its published `install.sh`; class T means a test build of the commit of G9.4 with throwaway keys (set 7), which says nothing about the production signing path.

- **Workflow, class D.** Allow, install (about one minute, vendor source `pkgs.tailscale.com` for the Ubuntu release), sign in through the login address, disconnect, connect, sign out, remove, install again, sign in again: every step worked from the page. `dpkg --audit` stayed empty. After the installation the device had four routing rules (priorities 5210 to 5270) and four empty `nft` tables; the `iptables` rule set did not change. Removing the package took the four rules away, left the empty `nft` tables until the next restart, kept `/var/lib/tailscale`, left the source list and key out, and masked the unit. The second installation unmasked it.
- **Sign-out and the tailnet list.** After "Abmelden" the device **stays in the tailnet's list, offline**; the owner deleted it there by hand. The daemon sets `ShieldsUp` back to off at sign-out; Oarfish sets it to on at the next sign-in.
- **Audit and secrets.** Each action wrote one entry; none holds a login address, an address, a mail or a name. The vendor's own journal (`tailscaled`) does hold the login address, the account mail and a peer address; Oarfish does not write them, and the broker result file keeps the login address for the page (root, group `oarfish`).
- **Emergency switch.** With `/etc/oarfish/no-plugins` the broker answered `plugins_disabled` and the daemon kept running; the Netzwerk section said the state could not be read (it does not name the switch, the page Erweiterungen does). Removing the file restored the section. `systemctl stop tailscaled` showed "Der Dienst tailscaled antwortet nicht" and took the routing rules away; starting it brought them back.
- **Resources.** Idle, measured for about 17 minutes and not for an hour: the service held 18 MB, `tailscaled` 41 MB; no broker, no worker and no plugin process ran. Written to storage: `tailscaled` 8 KB, the service 0 KB. The installation moved the free memory by about 316 MB at its peak, and the whole card wrote about 549 MB over the session (download, package manager, journal), which is not a value of Oarfish alone.
- **Updates by the system.** `unattended-upgrades` allowed only the Ubuntu origins; the vendor package was not in its list (read, not waited for).
- **G9.4, class T.** The setting "Zugriff über Tailnet" asked for administration mode, listed the consequences, and waited 3 minutes for a confirmation. Not confirmed: it was taken back after exactly 3 minutes, the audit says `setting_rolled_back`, the shield was up again. With UFW on (default "deny incoming", only `ssh` on the wired interface allowed) the page was not reachable over the tailnet and the change was taken back the same way. Confirmed: SSH and the port of Oarfish were reachable from a second device in the tailnet, the certificate listed the tailnet addresses, and `nft` and `iptables` were the same before and after. Disconnect and connect kept the shield down; deactivating the extension took the setting back within two minutes. A restart with the setting on opened the tailnet listener only at the next 5-minute check (about 5 minutes after the start), not at the start. Turning the LAN access off while the tailnet access is on was refused. The owner's sign-in over the tailnet address worked; the confirmation by the owner's own click did not reach the service in time and was given from the first session, so confirming over the tailnet is **not cleanly evidenced**.
- **Two interfaces in one network.** The device had a wired and a wireless interface in the same network. ADR 0012 requires an address to belong to exactly one interface, so the listener of the LAN did not open until the wireless interface was down. Documented in INSTALL.md.
- **Not run.** A hanging plugin process (the process lives only while a page is open); the sign-in expiry; a node deleted in the tailnet while connected (the one-time check of A3); the update with the plugin active and the rollback; taking over a foreign Tailscale on this device; the idle hour. The takeover and the foreign `tailscaled` are covered by the device of the owner as read-only comparison only.
- **Wishes of the owner** (built by VR1b in the interface, [`UI.md`](../UI.md#tailscale-section-card-and-dialogs-g91-g92); the login address still opens through the dialog "Sie verlassen Oarfish", T3). Fewer words in the dialog "Tailscale installieren"; a button next to the login address that opens it in a new window; the dialog says "Systempakete: Keine" and "Nichts außerhalb des eigenen Datenordners" although the extension may install Tailscale (the manifest declares the software, no system package), and "ufw: active" because the unit of UFW runs while the firewall is off.

