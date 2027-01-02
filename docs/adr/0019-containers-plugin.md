# ADR 0019: Containers plugin design: rootless Podman for deploy, root engines only shown and controlled

- Status: **Accepted** (2026-12-23, the owner answered the open questions in chat; D-C140, [amendment A1](#amendment-a1-owner-decisions)). Nothing of it is built and nothing is Verified.
- Requirements: ORB-CNT-001 to -011, ORB-GEN-005, ORB-NET-005, ORB-SEC-007 and -012, ORB-NFR-002, -016, -017, UC-06, UC-07, AT-016, AT-017, risk R-09
- Related: D-C75, D-C120, ADR 0014, ADR 0015, ADR 0016
- Changed by: [ADR 0023](0023-app-list-and-own-containers.md) (signed app list, app updates, own containers) replaces the compiled-in templates of C6 and the closed argument values of C4 for own containers

## Read this first: findings and surprises

1. **No memory limit on the reference device as shipped.** The kernel command line holds `cgroup_disable=memory` (not from `cmdline.txt`). `podman run --memory` then **fails** ("opening file `memory.max` for writing: No such file or directory"), and live memory values are zero (class D, Pi OS card). With `cgroup_enable=memory cgroup_memory=1` appended to `cmdline.txt` and a reboot, the limit is set and the values are real. The change was removed again.
2. **Rootless Podman does not run under `NoNewPrivileges`** (class D, both cards), the setting every worker class so far uses.
3. **Docker changes the host's network:** it turns on IP forwarding, sets the forward policy to drop, and published ports bypass ufw (Docker documentation). Docker was not installed or measured.
4. **Removing Podman leaves directories** (`/var/lib/containers`, `/var/lib/cni` on the Pi OS card, `/run/podman` until a reboot), so removal by Oarfish must handle them.
5. The documentation reading is partial: the engine APIs, the CLI JSON formats, image signature verification and the Ubuntu rootless notes were not read in full. Statements about them are **Assumptions**, checked in G10.1.

## Device facts (class D, 2026-12-23)

| Fact | Raspberry Pi OS card (Zero 2 W) | Ubuntu card (Raspberry Pi 5) |
|---|---|---|
| OS, kernel | Debian 13 trixie, 6.18, aarch64 | Ubuntu 26.04, 7.0, aarch64 |
| cgroup v2 controllers | cpuset cpu io pids; **no memory** | includes memory |
| Engines before | none | none |
| User namespaces | allowed | allowed; `apparmor_restrict_unprivileged_userns` 1 |
| Network and firewall | NetworkManager; nftables; no ufw | systemd-networkd; **ufw active** |
| Memory, free disk | 415 MiB (262 available), zram swap; 110 GB | 3978 MiB; 53 GB |
| Candidates: podman / docker.io | 5.4.2 / 26.1.5 | 5.7.0 / 29.1.3 |

## Measurement (class D, Podman from the distribution, both cards)

One temporary unprivileged user with lingering; image `docker.io/library/httpd:latest`, digest `sha256:54ab2173eabf90ae07c2c94d5d648fe4a33ca1e132c8fcd14096b0480541303f`; port published on loopback only.

| Value | Pi OS card | Ubuntu card |
|---|---|---|
| Package download / added disk (apt) | 35.1 MB / 157 MB | 28.3 MB / 99 MB |
| Installation time | 73 s | 21 s |
| Resident, user manager idle | 16 MB | 16 MB |
| Resident, all processes of the user with one container | about 59 MB | about 61 MB |
| Available memory before / with container | 262 / 236 MiB (222 with limits on) | 3528 / 3474 MiB |
| Image and storage on disk | 157 MB | 157 MB |
| Pull / start / stop / list | 31 s / 0.7 to 0.9 s / 1.5 to 2.6 s / 0.25 s | 6 s / 0.2 s / not timed / not timed |
| Memory limit 64 MB | fails without the switch; works with it | works |
| Ruleset, `ip rule`, routes, links, forwarding | unchanged | unchanged |
| Tailscale backend | running before, during, after | running before, during, after |
| After removal | ruleset, routes, listeners, users, packages as before | the same |

Card writes and CPU at idle were not measured separately. Start of containers after a reboot was not measured.

**What stayed on the cards:** on the Pi OS card the security updates of `passwd` and `login.defs` that the installation pulled in, and downloaded package files in the apt cache. The temporary user, its data, the packages, the leftover directories and the boot-file change were removed. The Pi OS card was restarted twice; the Ubuntu card was not restarted.

## C1. Engine access and the container user (ORB-CNT-006, -010, R-09, ORB-SEC-012, D-C75)

| | Model | A compromised worker or plugin path reaches | A hostile image reaches | Sandbox needs | Can manage |
|---|---|---|---|---|---|
| a | Root worker, engine CLI by fixed argument vectors | With Docker: root (the CLI commands the root daemon). The fixed vectors are the only limit | As the engine runs it (root daemon: an escape is root) | root, `AF_UNIX`, the socket, no network for list, logs and lifecycle | list, inspect, logs, stats, start, stop, restart |
| b | Root worker speaking the engine API | Same as a; no vector limit, the whole API is reachable in code | Same | Same, plus an HTTP client and two API dialects in a root program | Same |
| c | Rootless Podman, dedicated unprivileged system user, worker runs as that user | That user: its containers, images and volumes; not root, not other users' files. Network as any local process (loopback and LAN) | An escape lands as that user (or a subordinate id), not root | `User=oarfish-containers`, user namespaces, setuid `newuidmap` (so no `NoNewPrivileges`, measured), the user's manager (linger) | All of a, plus deploy |
| d | Rootless Docker | As c | As c | As c, plus a per-user daemon and vendor extras; more memory | As c |
| e | `docker` group or `chmod` of a socket | Root, permanently, for every process of that account | Same | none | **Refused**: ORB-CNT-006, contract section 8 |

**Recommendation.** One overall rule: **Oarfish deploys only into an engine that is not root; a root engine that the person already has is shown and started or stopped, never deployed into.**

- **Podman: model c.** System user `oarfish-containers` (no login shell, home `/var/lib/oarfish-containers`, mode 0700, one subordinate id range of 65536, lingering on). Created by a typed operation from the package table, without arguments, and recorded in the ledger. No API socket is enabled; the worker runs the CLI by fixed vectors. Both cards: with `no_new_privs` set, `newuidmap` fails with "write to uid_map failed: Operation not permitted" (class D), so the `containers` class is the one worker class without `NoNewPrivileges=yes`. Its other restrictions stay. That a container started by a transient system unit survives the unit is an **Assumption**; G10.1 settles it (start in the user's own manager). Removal of the plugin keeps user and data; removal of the engine (`managed` only) deletes the user and, after a second dialog, images and volumes.
- **Docker: model a**, list, inspect, logs, stats, start, stop, restart of existing containers. No create, no deploy. The dialog says that this path commands a root service (R-09).
- **Existing root Podman containers** (`foreign`): same scope as Docker.
- b is refused (wider root surface, two API dialects), d is not offered in the MVP, e is never done. No engine socket is opened by the core or a plugin process (ORB-CNT-006, answered; R-09 is limited to the Docker and root-Podman path, which has no create operation).

## C2. Engine detection and host awareness (ORB-CNT-001, -002, -011, ORB-NET-005, ADR 0015 P10)

Software table entries, data without commands:

| Ref | Units | Binaries | Packages | Sockets (existence only) | State | Interfaces |
|---|---|---|---|---|---|---|
| `docker` | `docker.service`, `docker.socket` | `docker`, `dockerd` | `docker-ce`, `docker.io` | `/run/docker.sock` | `/var/lib/docker` | `docker0`, `br-*`, `veth*` |
| `podman` | `podman.socket`, `podman.service` | `podman` | `podman` | `/run/podman/podman.sock` | `/var/lib/containers`, the container home | `podman*` |
| `containerd` | `containerd.service` | `containerd` | `containerd`, `containerd.io` | `/run/containerd/containerd.sock` | `/var/lib/containerd` | none |

One `container_engine` fact per engine (none, one, both). States as in P10 H3: `absent` offers the installation (Podman only); `foreign` shows that it exists and nothing else; `in_use` (dialog that names the engine) allows list, inspect, logs, stats and lifecycle; `managed` adds deploy and removal. A snap, a static binary or an engine inside a container is `host_foreign_present`. Containers and networks that Oarfish did not create are foreign objects: shown, changed only after a dialog that names them. Preflight id and `host_changed` as in H4. **Adoption of a foreign engine: out** (recommendation). D-C130 took over Tailscale because it has one daemon with one configuration; an engine carries other people's containers and data, and removal could destroy them.

## C3. Engine installation (ORB-CNT-011, ORB-GEN-005, specification 5.2)

| Option | For | Against |
|---|---|---|
| Never | No root surface for packages | No engine on a fresh card, so no deploy (ORB-CNT-007) without a shell |
| **Podman from the distribution (recommended)** | No vendor key or source, no daemon, updates with the OS | Version follows the release (5.4.2 on the Pi OS card; 5.7.0 on the Ubuntu card) |
| Docker from the vendor repository with a pinned key | Newest Docker | Root daemon, a new source and key, firewall changes, more memory and disk |
| Both | Choice | Twice the build and test work |

**Recommendation:** Podman from the distribution only, on `debian trixie` and `ubuntu` 26.04; every other release is `package_source_unknown`. Package table entry: ref `podman`, packages `podman`, `uidmap`, `passt` (installed without recommends; `dbus-user-session` must already be there, else it is added), units: the package itself enables `netavark-dhcp-proxy.socket` (socket `/run/podman/nv-proxy.sock`, `0660 root:root`, class D); all `podman*` units stay disabled; touches `package`, `user`. The plan before the click names packages and sizes, the new user, the kernel modules, no firewall change, no forwarding change and, on the Zero 2 W, the memory switch. Removal keeps images and volumes unless the second dialog says delete.

**LAN path, name resolution, Oarfish access (C1 to C3).** Rootless Podman with `pasta` creates no host bridge, no firewall rule and no forwarding change (class D, both cards: ruleset, `ip rule`, routes, links and forwarding identical before and during a running container). A published port below 1024 is refused by the kernel for that user; port 8484 is refused by the operation. Docker is never installed; where it exists, Oarfish changes nothing of its network.

## C4. Operations (ORB-CNT-004, -005, ORB-SEC-007, -012)

Two worker classes: `containers` (runs as `oarfish-containers`, network only for deploy) and `containers-root` (root, `AF_UNIX` only, Docker and root Podman, no create). Package work stays in `packages`. Arguments are closed enums, ids and hashes; never a name, image, path, command or environment value.

| Operation | Arguments | Level | Capability | Bounds |
|---|---|---|---|---|
| `containers.engine_plan` / `_install` / `_remove` | none; plan id and preflight id | Change | `package.install:podman`, `package.remove:podman` | as ADR 0016 T2; one package operation device-wide |
| `containers.list` | engine | State | `container.read` | 64 entries, 256 KiB, 15 s |
| `containers.stats` | engine | State | `container.read` | one snapshot, only while a viewer is there, at most every 10 s |
| `containers.inspect` | engine, container id | Content | `container.read` | allow-list of fields |
| `containers.logs` | engine, container id, lines (100 or 500) | Content | `container.read` | tail only, 64 KiB, no follow |
| `containers.start`, `.stop`, `.restart` | engine, container id | Change | `container.control` | 1 per 10 s per container; state read again afterwards |
| `containers.plan` | template id, typed values | Change | `container.deploy` | checks port, architecture, memory, disk |
| `containers.deploy` | plan id, preflight id | Extra | `container.deploy` | 15 min |
| `containers.remove` | engine, container id | Change | `container.deploy` | only containers Oarfish deployed |
| `containers.memory_switch_on` | preflight id | Extra | `package.install:podman` | Raspberry Pi OS adapter only; adds two fixed tokens to `cmdline.txt` (backup, atomic write, one line checked); reboot by the existing operation. Only if D-DRAFT-G10-04 says so |

Pause, pull and image update are not in the MVP. A container id is 64 hex characters, taken from a list the worker made; the worker lists again before acting and answers `container_gone` if it is missing (a replaced container has a new id). `inspect` returns image, state, health, ports, networks, volume names and targets, restart policy, resource limits. It drops environment, command line, entry point, labels and host paths of mounts. Logs may contain secrets the masking does not know; this is why they need the administration mode. New codes (proposal): `engine_not_installed`, `engine_output_invalid`, `engine_cli_failed`, `container_gone`, `image_arch_mismatch`, `port_reserved`.

## C5. Views (ORB-CNT-002, -003, -004, ORB-DASH-007, ORB-PLG-007)

One page: engine state (`key_value`, `status`), one `table` for both engines with an engine column and the line "Nur ansehen und steuern" for root engines; details (`key_value`, `table`); logs (`output`); deploy (`form`, `plan`, `progress`). Dashboard card: running and stopped counts (`key_value`, 2 rows), minimum age 60 s. Within table C-7 (50 rows, 256 KiB). No background read without a viewer. Engine bridges are never LAN addresses (ADR 0012 N1); no claim in `network.connectivity`.

## C6. Deploy assistant and templates (UC-07, ORB-CNT-007 to -010, AT-017)

Templates are compiled-in data in the worker: image by digest, port choice, data directory, memory and CPU limit, log cap, restart policy, minimum memory, architectures. No host mount outside `<home>/data/<template>`, no privileged mode, host network, device or added capability. Values: port from a free list (8080 to 8099), nothing free-text. The image architecture is checked from the manifest before the pull is used; a mismatch is blocked, never emulated. The digest pins the content; no publisher signature is checked. **First template:** a small static web server from the engine ecosystem's official images (recommended: the official nginx Alpine image; digest fixed in G10.3), tested by deploy, page fetch, stop, start, reboot, remove on both cards. Built from existing elements; **no U2 exception**. Compose and Quadlet are not used as formats; nothing here blocks them later.

## C7. Resources (ORB-NFR-002, -016, -017)

Rootless Podman has no daemon. Measured figures are in the table under "Measurement": about 16 MB resident for the lingering user's manager, about 60 MB with one small web server, about 100 to 160 MB of disk for the packages, plus images. Offered on: `aarch64`, cgroup v2, Debian trixie (Pi OS) and Ubuntu 26.04; others `unavailable` with the reason. Zero 2 W: page warns "wenig Arbeitsspeicher"; a template whose minimum exceeds the available memory is refused. Logs: 5 MB cap per deployed container, `k8s-file` set explicitly (the default is `journald` on the Ubuntu card and `k8s-file` on the Pi OS card). Deploy refused below 2 GB free (`not_enough_space`). A hard disk quota is not available without file system support; residual risk. Engine processes are shown as external, not as Oarfish's.

## C8. LAN path and access

Install: no interface, route, firewall or forwarding change for rootless Podman. Run: `pasta` needs no host bridge. Publishing: ports below 1024 refused by the kernel, 8484 refused by the operation; a published port listens on all addresses, also a Tailscale address when tailnet access is on; the dialog says so. Failure of the engine or a container cannot stop Oarfish (no dependency of its units). A hostile image can still use memory and CPU (finding 1) and reach the LAN as any local process. Emergency switch: stops the plugin and refuses its operations; running containers keep running and are named. Docker present: Oarfish changes none of its rules; only start, stop and restart of containers, which changes that engine's own rules as usual.

## C9. Lifecycle

Activate and deactivate the plugin leave engine and containers untouched. Plugin removal keeps the engine (compare ORB-TS-008). Engine removal only for `managed`: stops Oarfish's containers, removes packages, then asks separately before deleting images, volumes and the user. Updates of the engine come with the system (OSU1); the plugin never polls. After an Oarfish rollback an older broker names fewer operations and the page hides them. After a reboot, containers with a restart policy are started by the user's manager.

## C10. New threats

| Threat | Control | Residual |
|---|---|---|
| Hostile image or registry | Digest pin, closed template list | A bad digest chosen by us; no signature |
| Container escape | Unprivileged user and user namespace | Kernel flaws |
| Hostile logs or names | Bounds, strict parse, control characters removed, text only | Secrets in logs |
| Publishing on 8484 or changing the firewall | Port list; rootless changes no rule | Root engines do what they did before |
| Plugin calls control or deploy outside an action | Broker checks capability, level and proof | As for every plugin |
| Id changed between list and action | Re-list, full id | none known |
| Secrets in inspect | Field allow-list | New fields are dropped by default |
| Resource exhaustion | Limits, minimum memory, disk check | On the Pi as shipped a limit cannot be set at all (D-DRAFT-G10-04); no disk quota |
| Compromised package source | Distribution archive only | As the OS itself |
| Socket or `docker` group opened by another tool | Shown as a finding; Oarfish never does it | Oarfish cannot prevent it |

## C11. Build plan for G10

| Step | Content | Accepted when | Release |
|---|---|---|---|
| G10.1 | Spike on both cards: rootless Podman from a worker unit (user manager, survival of the container, restart after reboot, AppArmor). Then user, package table, engine plan, install, remove, host facts | Spike results recorded; install and removal leave LAN and Tailscale unchanged; AT-016 | yes, component set |
| G10.2 | Plugin, list, details, logs, stats, start, stop, restart (both engine kinds) | Views and lifecycle on both cards with a test container | yes, component set |
| G10.3 | Deploy assistant, first template, remove | AT-017, UC-07 on both cards, survives reboot | yes, component set |
| G10.4 | Evidence, security review notes, release | Roadmap row G10, specification 16 items 14 and 19 (containers part) | yes |

If the spike fails, stop and return to the owner; G10.2 with a root engine alone would be useful but cannot deploy. First engine: **Podman** (no daemon, smaller, in both distributions' archives); The measurement supports it on both cards; the owner decides D-08 and D-D05 (D-DRAFT-G10-01). Nothing is Verified before VER1.

| Requirement | Step |
|---|---|
| ORB-CNT-001, -002, -011 | G10.1, G10.2 |
| ORB-CNT-003, -004, -005 | G10.2 |
| ORB-CNT-006 | G10.1 (held by tests in every step) |
| ORB-CNT-007, -008, -009 | G10.3 |
| ORB-CNT-010 | stays open by design (C6) |

## C12. Proposed document changes (when built)

Specification 6.9: none needed. 14.2 and D-08: name Podman (G10.4). ADR 0014: two worker classes, the operation rows (G10.1). ADR 0015 P8: add `package.install:podman` (G10.1). PLUGIN_CONTRACT: no new element (G10.2). DETECTION.md: table entries (G10.1). UI.md: the page and dialogs (G10.2, G10.3). INSTALL.md: engine, user, removal (G10.3).

## Open questions for the owner

| No. | Question | Options | Recommendation and consequence |
|---|---|---|---|
| D-DRAFT-G10-01 | Which engine does Oarfish install? | Podman only; Docker only; both; none | Podman only: smallest, no root service; people who want Docker install it themselves |
| D-DRAFT-G10-02 | What with an existing Docker? | show and start/stop; show only; ignore | Show and start/stop, never create: useful, but a second worker class with root |
| D-DRAFT-G10-03 | Take over a foreign engine? | no; yes | No: other people's data stays untouched |
| D-DRAFT-G10-04 | Memory limits on the Pi (switched off by the firmware) | (a) Oarfish offers the switch with a reboot; (b) deploy without a limit, with a warning; (c) no deploy on such a device | (a): tested once on the Pi OS card, limit and live values work; without it one application can take all memory and Oarfish with it. Risk: it writes the boot file |
| D-DRAFT-G10-05 | First template | small web server (official image); another application you name | Web server: easy to test; not very useful by itself |
| D-DRAFT-G10-06 | Who reaches a deployed application? | home network (and Tailscale if on); only the Pi itself | Home network, named in the dialog; "only the Pi" would be useless without a shell |
| D-DRAFT-G10-07 | Storage limits | 5 MB log per container and 2 GB free space; other values | As proposed; images can still fill the card up to that line |

## Kurzfassung (Deutsch)

1. Oarfish installiert auf Wunsch nur Podman. Podman läuft ohne Admin-Rechte.
2. Ein vorhandenes Docker wird angezeigt. Man kann Container starten und stoppen, aber keine neuen anlegen.
3. Fremde Container-Software übernimmt Oarfish nicht.
4. Auf dem Pi Zero sind Speichergrenzen ab Werk aus. Ich empfehle, dass Oarfish sie auf Wunsch einschaltet. Dafür startet der Pi einmal neu.
5. Die erste Vorlage ist ein kleiner Webserver.
6. Die Anwendung ist im Heimnetz erreichbar. Das steht vorher im Dialog.
7. Logs sind begrenzt, und bei wenig freiem Platz wird nichts neu angelegt.

## Sources read on 2026-12-23

- Docker, "Install Docker Engine on Debian"
- Docker, "Packet filtering and firewalls"

## Assumptions and where each is checked

| Assumption | Checked by |
|---|---|
| A container started through the user's manager survives the worker unit and returns after a reboot | G10.1 spike |
| AppArmor does not block rootless Podman from a worker unit on Ubuntu | G10.1 spike |
| `ps`, `inspect`, `stats` and `logs` output parses as described, bounded | G10.1, G10.2 |
| No publisher signature is checked by default for the template image | G10.3 |
| Published ports on all addresses behave with ufw and the tailnet as described | G10.3 |
| Docker and root Podman lifecycle by CLI works as described | G10.2 |

## Amendment A1: owner decisions

The owner answered the seven open questions on 2026-12-23 (D-C140). Where this amendment and the text above differ, this amendment holds.

| Question | Decision |
|---|---|
| D-DRAFT-G10-01 | **Changed.** For the MVP Oarfish installs Podman. Installing Docker is required too, **after the MVP**, and the MVP must be prepared for it. |
| D-DRAFT-G10-02 | As recommended: an existing Docker is read, started and stopped in the MVP. |
| D-DRAFT-G10-03 | As recommended: no takeover of a foreign engine. |
| D-DRAFT-G10-04 | As recommended (a): Oarfish offers the memory switch, with a dialog and a restart. |
| D-DRAFT-G10-05 | As recommended: a small web server first. |
| D-DRAFT-G10-06 | As recommended: reachable in the home network, named in the dialog. |
| D-DRAFT-G10-07 | **Changed.** 5 MB and 2 GB are the defaults; both are configurable on a separate settings subpage under "Apps" (specification 7.2). |

**What this changes in the design.**

- **Prepared for Docker (C3, C4).** The package table, the ledger, the capabilities (`package.install:<engine>`, `package.remove:<engine>`) and the operations `containers.engine_plan`, `.engine_install` and `.engine_remove` are keyed by an engine id, a closed enum, from G10.1 on. The MVP table holds the entry `podman` only; a request for another id is refused. The entry `docker` (vendor source with a compiled-in key, as ADR 0016 T1) and what Oarfish may do with a Docker it installed, deploy included, get their own design stop after the MVP. Until then the rule "never deploy into a root engine" holds.
- **Limits are settings (C6, C7).** Log size per container: 1, 5, 10 or 50 MB (default 5). Minimum free space for a deploy: 1, 2, 5 or 10 GB (default 2). Both are closed lists, changed at level Change, carried in the plan and checked by the worker. A changed log size applies to containers deployed afterwards.
- **Page (C5).** The plugin's page is "Apps" with a settings subpage.
- **Memory switch (C4).** `containers.memory_switch_on` is part of the build (G10.1), Raspberry Pi OS adapter only, level Extra.

## Amendment A2: spike of G10.1 (class D, 2026-12-23)

The spike ran on both cards (Pi OS card: Zero 2 W, Debian 13; Ubuntu card: Pi 5, Ubuntu 26.04). Podman, `uidmap` and `passt` came from the distribution; the user `oarfish-containers` was made as C1 says (system user, home `/var/lib/oarfish-containers` mode 0700, one subordinate range of 65536, lingering). The image was the one of the earlier measurement, pinned by digest. Both cards were cleaned afterwards. Nothing here is Verified.

| Question (ADR text) | Pi OS card | Ubuntu card |
|---|---|---|
| Podman starts from a transient system unit that runs as the user, without `NoNewPrivileges`, with `ProtectSystem=strict`, `ProtectHome=read-only`, a closed capability set and the address families of the class `packages` | Yes | Yes |
| A container started in that unit **survives the end of the unit** (`podman run -d`; the container's own scope is made in the user's manager) | Yes, answers HTTP 200 afterwards | Yes, the same |
| A container started by `systemd-run --user` in the user's manager runs | Yes | Yes |
| `podman-restart.service` of the user's manager, enabled, with a container of restart policy `always` | Container is back after a reboot (up 41 s after the boot began) | Not rebooted; unit enabled, the rest as on the other card |
| AppArmor blocks rootless Podman from a unit (Ubuntu assumption of C1) | No profile of Podman, `conmon`, `crun` or `pasta` denied anything; the only denials of the log belong to the profile of `who` | Same (`pasta` has a profile that loads without denial) |
| Firewall rules, `ip rule`, routes, links and forwarding before and after install, run and container | Unchanged (hash of all of them equal) | Unchanged |

**Two surprises that change the build:**

1. `ProtectHome=yes` hides `/run/user`, so the user's runtime folder cannot be reached ("lstat /run/user/997: permission denied"). The class `containers` uses `ProtectHome=read-only`. The unit also needs `WorkingDirectory=` set to the user's home (otherwise the engine tries the calling account's folder and fails).
2. `NoNewPrivileges=yes` made `newuidmap` fail on the first start of a fresh user ("write to uid_map failed: Operation not permitted"); once the user's pause process existed, a plain `podman ps` worked under it. A worker cannot rely on that, so C1 stays: the class `containers` runs without `NoNewPrivileges`.

**Not yet measured:** a reboot of the Ubuntu card (it holds the owner's test set-up; to be done together with G10.3), the memory switch on the Pi OS card (it was measured by hand in G10.0; the operation is built in G10.1 and tested then), and the effect of a firewall other than `ufw`/`nftables` as shipped.

## Amendment A3: G10.1 as built (2026-12-23)

Built: the engine operations, the user, the plugin with its page and the core's dialog. **Not built yet:** the memory switch (`containers.memory_switch_on`, A1 item "Memory switch"). It is needed only when a container gets a memory limit (G10.3); it is the first task of the next step, so the catalogue changes once more before the release. Nothing here is Verified.

| Part | As built |
|---|---|
| Operations | `containers.engine_plan`, `containers.engine_install`, `containers.engine_remove`, class `packages`, risk Medium, High, High, proof administration mode. Member `engine`, a closed list that holds `podman` (a request with another id is a malformed request, in the client, the broker and the worker). Plan and preflight are ids of 64 hexadecimal digits as for Tailscale. Catalogue version 10, worker version 10. |
| Capabilities | `package.install:podman` for plan and install, `package.remove:podman` for remove. They are in the ceiling of the plugin `containers` (broker table) and nowhere else. The plugin also has `host.read:containers`. |
| Ledger | Kind `package`, ref `podman`. Where an installation of Tailscale is Oarfish's when its source file is there, an engine has no source file: the entry is written when the program `/usr/bin/podman` is there after an installation (the preflight demanded that it was absent). An entry whose program is gone is dropped at the next read. |
| Systems | `debian trixie` and `ubuntu resolute` (26.04). Any other answers `package_source_unknown`. |
| Packages | `podman`, `uidmap`, `passt` and `dbus-user-session`, from the system's own sources, installed without recommends and never with a removal (`--no-remove`); each package of the plan is installed in the version the plan showed. The plan lists what apt would add or upgrade (11 packages on the Pi OS card, 10 on the Ubuntu card). No source file and no key are made. |
| Preflight | The plan and the installation refuse when a Podman package, `/usr/bin/podman` or `/usr/local/bin/podman`, a snap or the socket `/run/podman/podman.sock` exists (`host_foreign_present`). |
| User | `oarfish-containers`: system user, home `/var/lib/oarfish-containers` mode 0700, shell `/usr/sbin/nologin`, one range of 65536 subordinate ids (the first range above every range in `/etc/subuid` and `/etc/subgid`, at least 200000), lingering on. Made by `useradd`, `usermod` and `loginctl` in the worker, after the packages. An existing user of the name is used again, and a range it has is not added to. |
| Removal | `apt-get remove` of the packages that are installed from a fixed list (`podman`, `uidmap`, `passt` and what only they bring), simulated first: if anything else would go, nothing is removed (`failed`). The user, its images and its volumes **stay**; deleting them is a decision of its own (C9), built with the deploy. There is no purge for an engine (the service refuses it, the page offers none). |
| Service | The core's routes `POST /api/v1/plugins/package` and `GET /api/v1/plugins/operation` serve the plugin as they serve Tailscale; the ref comes from the plugin's manifest (`podman`). The audit gains `engine_installed`, `engine_removed` and `engine_failed` (target `plugin/containers`, `engine_failed` aggregated). |
| Page | The plugin contributes a `page` (view `engine`), reached from Erweiterungen at `#/x/containers/engine`. The page shows the state of the engine; the core's dialog for installation and removal stands beside it (the plan names the packages, sizes, the new user, no service and no network change). The page "Apps" of C5 comes with G10.2. |
| Docker | The software table also names `docker` and `containerd` (units, programs, sockets, interfaces, state folders) so that the host inventory sees them (C2). Nothing acts on them yet. |

**Checked (class C, jsdom and Go tests with fake programs):** the plan, the installation and the removal against a fake system with the refusals of C3, the request forms, the ledger, the capabilities, the routing of the engine operations in the host object source, the plugin's page in both languages. **Spike (class D):** A2. **Not checked:** an installation and a removal through the page on a real card (done in the device test of this step, see the pull request), the memory switch, Docker.

## Amendment A4 (G10.2): the memory switch as built

- **Operation.** `containers.memory_switch_on`, class `packages`, risk High, proof administration mode, member `engine` (`podman`) and `preflight` as for a removal; it is held only for an engine the ledger holds as managed. Capability `package.install:podman` (it configures the engine Oarfish installed; no new capability word). Catalogue version 11, worker version 11. Phases `checking`, `writing`, `verifying`.
- **What it does.** On Raspberry Pi OS the kernel starts with `cgroup_disable=memory`, so a container cannot get a memory limit. The worker adds the two fixed words `cgroup_enable=memory cgroup_memory=1` to the one line of `cmdline.txt` (under `/boot/firmware` or `/boot`), keeps a copy beside it once (`cmdline.txt.oarfish-backup`), replaces the file in one step and reads it back. It refuses a file that is not exactly one line, refuses when the controller is already there or the words are already written (`already_in_state`), and writes nothing else.
- **Restart.** The operation does not restart the hardware. The dialog says that the limits work after the next restart; the person restarts with the existing restart control.
- **State.** The host object of a managed engine carries `memory`: `on` (the kernel offers the controller), `restart` (the words are written, the controller is not yet there), `off` (the boot line turns it off, the switch is offered) or nothing (not known; Ubuntu on a Pi 5 needs no switch). The page shows it as one row. The audit gains `engine_memory_on`.
- **Not done here.** The memory limit of a container itself is G10.3.

- **Device test (class D, worker code only).** Raspberry Pi OS on a Pi Zero 2 W: the switch wrote the two words, the file stayed one line, a second call answered `already_in_state`; after a restart the memory controller was there, and a container with a 32 MB limit read that limit and was killed when it asked for more. Ubuntu 26.04 on a Pi 5: the controller was there without the switch, the call answered `already_in_state`, the same limit worked. Broker and page wait for the signed component set.

## Amendment A5 (G10.2, first part): list and steps for Podman

- **Built.** Operations `containers.list`, `.start`, `.stop`, `.restart` (catalogue 12, worker 12), capabilities `container.read` and `container.control`, the worker class `containers`, the routes `GET` and `POST /api/v1/plugins/containers`, the core's list with its confirm dialog beside the page of the plugin, and the audit actions of ADR 0009 A16. The list is read when the page is opened and after a step.
- **Class.** The worker of `containers` stays root (it has to read the broker's request, which is private to root) and starts `/usr/bin/podman` as `oarfish-containers` with its home and runtime folder. C4 said the class runs as that user; the program does, the worker does not. ADR 0014 A11 lists the unit's properties.
- **Gate.** The broker lists and steps only for an engine the ledger holds as managed, for an active and granted plugin; a step needs the administration mode. A container id is 64 hex digits from a list; the worker lists again before a step and answers `container_gone` when it is not there. At most 20 lists a minute and six steps a minute on one container.
- **Not yet built.** The Docker part (C2 `in_use`, the class `containers-root`), details, logs and stats, the dashboard card. The worker already reads and steers Docker.

- **Device test (class D, worker code with the unit's properties).** On both cards, with a test container: list, stop, start and restart worked and the container kept running after the unit ended. With `ProtectHostname=yes` every start failed (`crun: sethostname: Operation not permitted`), so the class `containers` does not set it. Broker, service and page wait for the signed component set.

## Amendment A6 (G10.2, second part): a Docker that was there before

- **Built.** `containers.engine_use` (catalogue 13, worker 13), class `containers-root` (ADR 0014 A11), and the list and steps for `docker`. The page shows that Docker is there and reads nothing until the person confirms its use in a dialog that names it (C2 `in_use`). Oarfish installs, changes and removes nothing of Docker.
- **Gate.** `engine_use` needs the administration mode, `container.control` and the preflight id of the foreign object; the worker checks that the program is there. The ledger then holds Docker as in use; a Docker removed outside Oarfish drops the entry. List and steps for Docker need that entry.
- **Not built.** Ending the use from the page, details, logs, stats, the dashboard card.
- **Device test (class D, worker code only; Ubuntu 26.04 on a Pi 5, Docker 29 from the distribution).** Use, list, stop, start and restart through the unit of `containers-root` pass. The test found that Docker writes a warning about its configuration to standard error when the home folder is closed; the worker now reads only the standard output of an engine. The service and the page wait for the signed set. Docker was removed afterwards; its empty firewall chains stay until the next restart.

## Amendment A7: the installation on a device (ADR 0014 A12)

- **Found with v0.1.0-alpha.29 (both cards).** The installation failed in the unit of `packages`, and the unit of `containers` could not start Podman from a fresh state.
- **Fixed and tested (class D, worker with the unit properties, Raspberry Pi OS and Ubuntu).** Engine plan, install, list and removal pass; on Ubuntu also stop, start and restart of a container, which keeps running after the unit ended. The broker, the service and the page wait for the signed set.
- **Texts.** The page says first that the plugin is the basis and that the engine is installed afterwards.

## Amendment A8 (G10.3, first part): add and remove an app

- **Built.** `containers.deploy` and `containers.remove` (catalogue 14, worker 14, capability `container.deploy`), class `containers-deploy`. One template: **Excalidraw**, the official image by the digest of its multi-architecture index, port 80 inside, 128 MB, restart always, log size capped. It replaces the small web server of C11 as the first template (owner decision, D-C142).
- **A person chooses** a port from 8080 to 8099. The log size (5 MB) and the minimum free space (2 GB) are the defaults of A1; the settings page for them is not built.
- **No separate plan operation.** C4 foresaw `containers.plan` and a plan id. The choice is made of closed lists only, so `deploy` checks the hardware itself (free space, port, memory limits, existing app) and answers at once; its steps and end are read like a package operation (`checking`, `downloading`, `starting`). Its proof is the administration mode, not "Extra".
- **Start after a restart** through `podman-restart.service` of the engine's user.
- **Reach.** The app speaks plain HTTP on its port in the home network (and the tailnet, if access is on) without a sign-in; the dialog says so (D-DRAFT-G10-06, answered).
- **Remove** takes only a container that carries the template label and Oarfish's name, with its anonymous volumes. The image stays.
- **An update** adds the capability: the plugin then waits for approval and runs with the granted ones; the page Apps stays and asks for it.
- **Fixed with it.** The worker of catalogue 13 did not carry `containers.engine_use`: "Docker verwenden" failed in v0.1.0-alpha.30. The device test of A6 had not covered this path. A test now holds that every container operation is carried.

## Amendment A9 (G10.3): Uptime Kuma and app data

- **Template.** Uptime Kuma, the official image `2-slim` by the digest of its multi-architecture index, port 3001 inside, 256 MB. No new broker operation; the template id joins the closed list.
- **Data.** An app that keeps data gets a named volume `oarfish-<template>` of the engine's user, not the folder `<home>/data/<template>` of C6: Podman sets the ownership inside the user namespace itself. Removing the app keeps the volume; adding it again uses it. Deleting the data is not built.
- **First account.** The app asks for its account at the first visit; until then anyone in the home network can create it. The dialog says that an account is created at the first visit.
- **Measured (without memory limit, before setup).** Raspberry Pi Zero 2 W: download 120 s, answers after 30 s, about 125 MB resident, 150 MB left available. Pi 5: download 34 s, answers after 5 s, about 160 MB resident.
- **Device test (class D, worker with the unit properties, Ubuntu 26.04 on a Pi 5).** Add, list, remove, add again: the data written before is still there, 106 MB of 256 MB in use. Not run on the Pi Zero (its memory limits are off).

## Amendment A10 (G10.3): where the data of apps goes, and Syncthing

- **Choice (the owner's decision).** Before the first app, the page Apps asks where the data of new apps goes: a drive that is mounted below `/mnt` with ext4, XFS or Btrfs, or the system card. Without such a drive it says that the card has little room and wears with writing. A drive that is not set up is set up on the page Speicher (ADR 0018). The choice can be changed; an app keeps the folder it was made in. Downloaded images stay on the system card.
- **Keeping.** The service keeps the choice in its state folder and passes it with `containers.deploy` as `place` (a volume name; absent for the system card). The worker checks the mount table again.
- **Folders.** `<base>/oarfish-apps/<template>/<folder>`, base `/srv` or `/mnt/<name>`, owned by the engine's user. This replaces the named volume of A9 and the folder of C6; no release had the volume. Every step is opened without following a link; a folder that is there is taken only when the engine's user owns it, and a new one only while it is empty. The class `containers-deploy` gets `CAP_CHOWN` for this.
- **Syncthing.** The official image by digest, the page on the chosen port, 22000 for the exchange (TCP and UDP), 256 MB, `PUID=0` so that the files belong to the engine's user. Discovery on the local network (21027) is not published. The page of Syncthing has no password until one is set; the dialog says so.
- **Device test (class D, worker with the unit properties).** Raspberry Pi 5 with Ubuntu 26.04 and Raspberry Pi Zero 2 W with Pi OS (memory limits switched on for the test): add Syncthing on the system card, its page answers, remove, add again. On the Pi 5 also on an ext4 file system in an image file mounted below `/mnt`, and Uptime Kuma with a folder. No real drive, and not the service or the page.

## Amendment A11 (G10.3): Safebucket

- **Two containers.** Safebucket (`oarfish-safebucket`) and its object store RustFS (`oarfish-safebucket-store`), both official images by digest, 384 MB each (the app alone used 238 MB on a Pi 5 just after its setup). The app uses the store's network, so no extra package for names inside a network is needed; the store publishes the chosen port and 9000. The list shows one app; start, stop, restart and remove act on both.
- **Address.** The page of Safebucket uploads to the store directly. Both are set up for the address the person used to reach Oarfish, taken from that request by the service. Over another address the uploads fail. Plain HTTP in the home network.
- **First account.** The person types e-mail and password (12 to 72 printable characters) in the dialog. The password goes with the deploy to the root side and into a file of the app's folder that only the engine's user reads; it is in no log, no audit entry and no command line.
- **Keys.** Token, second-factor and store keys are random, kept in the app's folder (mode 0600) and used again when the app is added again. The bucket and its rule for the app's page are made with the `curl` of the store's image; the worker itself speaks to no network.
- **Hardware.** Refused below 900 MiB of memory in all (ORB-CNT-008), so not on a Raspberry Pi Zero 2 W.

## Amendment A12: a changed engine can be removed

- Engine state `drifted` (the ledger says Oarfish installed it, the facts differ, for example after a failed installation) offered no action. It now offers the removal, with the same operation, confirmation and admin mode.
- The worker accepts the preflight of `drifted`: it removes what is left of the engine's fixed package list, still only when nothing else would go with it, and succeeds when nothing is left. The broker then drops the ledger entry, and the engine can be installed again.

## Amendment A13: limits of apps

- The settings of the page Apps hold the two limits of C7: log size per app 1, 5, 10 or 50 MiB (default 5) and free space for a new app 1, 2, 5 or 10 GiB (default 2). Setting them needs the capability to add apps and the admin mode, and is audited (`container_limits_set`).
- The service keeps them in its state directory and sends them with each setup; the broker and the worker accept only these values, as before. Apps that exist keep their settings.

## Amendment A14: card Apps on the Dashboard

- The list of Podman's containers carries memory and processor of each running one, read once with `stats --no-stream` in the same operation. Best effort: without it (for example without memory control) the list is the same without the numbers.
- The Dashboard draws a card when the containers plugin is active and a container exists: at most four, those using most memory, then processor. The card is the core's, like the page Apps (C5). Docker's containers have no numbers yet.
- alpha.34, after mockup V3.1: a table with name, state, engine, CPU and memory, and how many of all apps run. The numbers are those of now (A16), read every 5 seconds while the page is in view; the list is still read once.


## Amendment A15: a restart is a stop and a start

- With Podman the worker stops the app and starts it again instead of `podman restart`: on a Pi Zero 2 W (Podman 5.4.2) a restart of an app with published ports mostly failed and left it stopped.

## Amendment A16: what each app uses

- **Memory and processor now.** The service reads them itself from the control groups of the running containers (`libpod-<id>.scope` in the manager of the engine's user), without root and without the broker: `GET /api/v1/services/usage` gains `containers` with id, share of all processors, memory and memory limit. The page Apps asks every 3 seconds while its settings are shown. The numbers of A14 stay for the card of the Dashboard; `podman stats` answers a mean since the start there, not the load now.
- **Disk space.** `containers.sizes` (catalogue 23, worker 23, capability `container.read`, proof session, Podman only) answers per container the size of its image with what it wrote inside itself, and path and size of the app's folder of A10; the dialog "Details" of an app shows the path. The worker takes the folder's path from the engine only in the exact form A10 makes for that template and adds it up with `du` inside the engine's user namespace; it needs no further capability. After 18 seconds what is not added up has no size; the paths are read first. It runs in a class of its own, `containers-sizes`, so that the list and the steps do not wait. The page asks once when it is opened and when an app came or went. Two apps with the same image layers each count them. For the apps of Oarfish it also answers the size of the image alone and its version (catalogue 28): the label `org.opencontainers.image.version`, foreign text of at most 40 characters, or else the version of the app list for the image it names.
- **An app with a part** counts both containers; the list names the second one (`part_id`).
- **Engine state.** Podman has no service that runs all the time; "inactive" is normal and is no longer shown for the engine Oarfish installed. A failed one still is.
- **Docker** is not measured.
- **Checked.** Go and jsdom tests with fake programs; the three Podman commands by hand as an unprivileged user with Podman 4.9 on x86-64 (a created, not running container). **Not checked:** a running app, the unit, both cards, the page on a device.

## Amendment A17 (G10.3): Navidrome, Audiobookshelf, Jellyfin

- **Templates.** The official images by the digest of their multi-architecture index: Navidrome 0.66.0 (port 4533 inside, 256 MB), Audiobookshelf (port 80, 512 MB), Jellyfin 12.4 (port 8096, 1536 MB). No new broker operation; they are entries of the app list (ADR 0023 A).
- **Folders.** Settings and databases, and apart from them the media: `music`; `audiobooks` and `podcasts`; `media`. Media are put there with the page Dateien.
- **Minimum memory.** A template may name the memory the hardware needs in all; `deploy` refuses with `hardware_too_small`. Jellyfin asks for 1800 MiB of MemTotal, so that hardware sold with 2 GB passes and a Zero 2 W does not.
- **Device test (class D, worker with the unit properties).** Raspberry Pi Zero 2 W with Pi OS (memory limits switched on for the test, podman 5.4.2) and Raspberry Pi 5 with Ubuntu 26.04 (podman 5.7.0), on the system card: add, the page answers, remove, add again with the folders of before. Jellyfin on the Zero is refused with `hardware_too_small` before any download. Not the service or the page of Oarfish, and no drive.

| App | Memory in use, Zero / Pi 5 | Image | First start with download, Zero / Pi 5 |
|---|---|---|---|
| Navidrome | 15 / 15 MB | 240 MB | 57 / 11 s |
| Audiobookshelf | 71 / 90 MB | 435 MB | 87 / 24 s |
| Jellyfin | refused / 150 to 180 MB | 866 MB | refused / 51 s |

## Amendment A18 (G10.3): AdGuard Home and Pi-hole

- **In the app list** the special needs are words of `requires` (`port-53`, `adguard-web`, `pihole-setup`); what they do is fixed in the worker. An older Oarfish shows these two apps as needing a newer one.
- **Current rule** (C8): ports below 1024 are refused by the kernel, and a deploy changes no setting of the system. **New rule** (owner decision, D-C159): the port limit below.
- **AdGuard Home's page** stays on port 80 inside (`--web-addr`), the default of its first setup. A person who picks another port there reaches it again after a restart of the app.
- **Folders.** A folder of an app may belong to an id of the engine user's subordinate range, because Pi-hole gives its folder to its own user.
- **Pi-hole's password file** has mode 0600 and belongs to the engine's user. The password is in no answer, state or journal of Oarfish; the engine's own container log holds it too.
- **Templates.** The official images by the digest of their multi-architecture index, 256 MB each, the page on the chosen port, port 53 (TCP and UDP). Only one of the two is set up at a time (`dns_app_exists`).
- **Port 53.** While a DNS app is set up, `net.ipv4.ip_unprivileged_port_start` is 53 (`/etc/sysctl.d/60-oarfish-dns.conf`); removing the app puts the earlier value back and removes the file. This lets every user without rights listen on ports from 53 on for that time.
- **Beside the hardware's own resolver.** Where only a loopback address holds port 53 (systemd-resolved), the app is bound to the address of the home network, and that resolver keeps working. When this address changes, the app has to be removed and added again.
- **Start of the hardware.** With a bound address the engine's start of the apps can run before the network has it. A drop-in (`/etc/systemd/user/podman-restart.service.d/60-oarfish-dns.conf`) makes it try again every 10 s; it goes with the app.
- **First password.** Pi-hole makes one itself; it is written to `passwort.txt` in the app's folder. AdGuard Home asks for an account in its own first setup.
- **Restart.** The device test found that "podman restart" left apps with published ports stopped (A15).
- **Device test** (same setup as in A17). Both boards: the limit goes to 53 and back, DNS answers another computer over UDP and TCP, the query log shows that computer's address, the second DNS app is refused, the app comes back after a start of the hardware, Pi-hole's `passwort.txt` logs in. AdGuard Home was tested with a configuration without an account in place of its first setup. No router was changed.

| App | Memory in use, Zero / Pi 5 | Image | First start with download, Zero / Pi 5 |
|---|---|---|---|
| AdGuard Home | 49 / 48 MB | 78 MB | 18 / 5 s |
| Pi-hole | 5 / 10 MB | 118 MB | 32 / 10 s |

## Amendment A19: the images Podman keeps (catalogue 29)

- **Owner request.** The settings of the page Apps list every image with its size, its place, its version, and offer deleting and updating it.
- **Two operations** of the class `containers`, Podman only: `containers.images` (session) and `containers.image_remove` (admin, capability `container.deploy`, the id of an image as its only choice).
- **What the list says.** At most 64 images: id, name, the version from its label, size, the containers made from it, and whether it is the kept version before an update. No path.
- **Removal** looks at the list again and refuses an image a container or a way back needs. Nothing is removed with force; an image with several names is untagged first. While an app is being set up, updated or created, the broker refuses (`os_package_manager_busy`), because a downloaded image has no container yet.
- **Updating** an image adds no operation: the page offers the update of the app that uses it (ADR 0023 B).
- **Place.** Images are in the engine user's home on the system drive, whatever place the app data has.


## Amendment A20: removing an app with its data (catalogue 30)

Removing an app keeps its folder. A person can now have the folder deleted too;
the choice is off each time the dialog opens.

- `containers.remove_data` (container, admin proof, capability
  `container.deploy`, class containers-deploy): runs like an update, beside the
  request, because a large folder takes time.
- The worker removes the container and then, as the engine's user, the folder
  Oarfish made for the app (`<place>/oarfish-apps/<app>`). Folders of drives a
  person chose for an own container are never touched.
- While the folder cannot be reached (drive not mounted) nothing is removed. A
  folder that cannot be deleted after the app is gone answers `app_data_kept`.
- Folders of apps removed earlier stay; there is no step for them yet.

## Amendment A21: details and log of an app (catalogue 34)

- **Two read operations** of the class `containers`, for Podman and for a Docker in use: `containers.inspect` and `containers.logs`. Both need the administration mode and `container.read` (ADR 0014 S2, level "Content") and are recorded.
- **Details** are built from an allow list: state, health, restart behaviour, ports, folders with their kind and whether they are writable, networks, and for Docker the current use. Environment, command, labels and the host paths of volumes are not read into the answer.
- **Log.** The last 100 or 500 lines, both output streams. ANSI codes are removed, secrets are masked with the same rules as the journal view, and the answer is at most 64 KiB, keeping the newest lines. The log is untrusted text and is shown as text only. It is not stored.
- **Masking is a help, not a guarantee.** An app can print a secret in a form no rule knows. That is why the log needs the administration mode.

## Amendment A22: finishing a cut update when the service starts (catalogue 34)

- `containers.recover` (capability `container.deploy`, a session of the service, no choice) runs the way back of ADR 0023 B for an update that a power failure or restart left open. Before, this happened only with the next update.
- The service calls it once when it starts and tries again after 30 s, 2 min and 10 min while the hardware is busy. With no open update the root service starts no worker.

## Amendment A23: a failed start of one app, and a stop of an app that is gone

Seen on the Ubuntu hardware on 2026-12-29: at a start of the hardware the DNS app could not yet bind its port, so `podman-restart.service` failed. With the default `KillMode=` systemd then killed every process of the unit, the monitors and networks of the other apps included. The retry started only the DNS app. Podman still called the others running, although they answered nothing, and a stop of one reported a failure.

- A second drop-in, `/etc/systemd/user/podman-restart.service.d/50-oarfish-keep.conf` (`KillMode=process`), is written when an app is added and when an app is started or restarted, and goes with the engine. So apps set up before get it with their next start.
- A stop that Podman reports as failed counts as done when `inspect` says afterwards that the container does not run.
- The page Apps marks only an app that does not run.
- **Not checked:** a start of the hardware with the drop-in.

## Amendment A24: waiting for the network at the start, and the engine's reason

Owner request in chat on 2026-12-29, after A23.

- `50-oarfish-keep.conf` also waits up to 60 s for a default route before the apps are started (`ExecStartPre=`), and tries a failed start again every 30 s (`Restart=on-failure`), for every app and not only a DNS app. A drive that is not there yet is covered by the retry.
- When a `start`, `stop`, `run`, `pull` or `rm` of Podman fails, the worker writes the last lines of its error output (at most 500 printable characters) to its journal. Before, they were thrown away. The answer to the page stays a code; the page Aktivität shows the journal with its masking.
- **Not checked:** a start of the hardware with the drop-in.

## Amendment A25: apps of several containers; Paperless-ngx, LibreChat, Immich, Home Assistant (D-C180)

- **Owner request.** Add AFFiNE, Paperless-ngx, Immich, Nginx Proxy Manager, Caddy and LibreChat to the apps, where it makes sense.
- **Parts.** A template may have further containers. They are data of the worker (`parts.go`), with images pinned by digest; a list entry can only name one of these sets in `requires`. The first part holds the network namespace, the others and the app join it. Only the app's port is published, so a database or cache is reached by its own app alone. Safebucket keeps its second published port.
- **Order and failure.** The holder of the network starts first and stops last. A failed setup removes every container it made; the folders stay.
- **Updates.** The folder of each part is copied with the app's `state` folders. A list changes the image of the app only; a part changes with a release.
- **Secrets.** Made by the worker, kept in the app's folder, handed over in environment files, never on a command line. PostgreSQL keeps its own user; its folder then belongs to an id below the engine's user (A10).
- **The apps.** Paperless-ngx with Valkey (user name and first password chosen in the dialog, both required), LibreChat with MongoDB (the person types the API key of their provider into the app; the first account manages), Immich with Valkey and PostgreSQL **without** the machine learning container: its documentation asks for 6 GB for that. All three need more memory than the Raspberry Pi Zero 2 W has. No mark "Verified".
- **Not added.** Caddy has no web page of its own. Nginx Proxy Manager needs the ports 80 and 443, which is a decision of its own. AFFiNE follows once it has been tried. Home Assistant is one container without the network of the hardware, so it does not find devices on the Wi-Fi by itself, and with no device but a radio stick a person picks (A26).

## Amendment A26: a radio stick for Home Assistant (D-C181)

- **Owner decision** (decision card, 2026-12-29: "Ja, nur diesen einen Stick"). Current rule: apps get no device (C6, ADR 0023 D2). New rule: Home Assistant may get one USB serial stick the person picks in the set-up dialog. Own containers and every other app still get none.
- **Choosing.** The service lists the sticks from `/sys` (`ttyUSB*`, `ttyACM*` on USB only; never the console of the board). The request names a stick by vendor, product, serial and interface, never a path. Two sticks that look the same are not offered. The stick is optional: none is chosen until the person picks one.
- **Right.** The worker writes `/etc/udev/rules.d/70-oarfish-stick-home-assistant.rules`: that stick gets the owner `oarfish-containers`, mode 0600 and a link of its own. The engine's user joins no group. The container gets the link as `/dev/ttyUSB0`, without privileged mode or an added capability.
- **End.** Removing the app removes the rule and gives the port back to root. No new operation; the two classes that add and remove containers already write below `/etc`.
- **Limits.** A stick without a serial number is matched by vendor and product. Without the stick the app does not start; after it is plugged in again the app needs a restart. All apps run as the same engine user, so an app that escaped its container could open the stick too.
- **Not tested:** on any hardware and with any stick.

## Amendment A27: what a person stopped stays stopped

Owner request in chat on 2026-12-29. Every app has the restart policy `always`, and `podman-restart.service` starts every container with it at a start of the hardware, also one a person had stopped: Podman forgets the stop at that start (`resetContainerState`, 5.4.2 and 5.7.0).

- **Stop.** After the stop of an app that starts with the hardware, the worker sets the policy `no` for its containers. These are the apps of the list and own containers with "start with the hardware".
- **Start and restart.** The policy is set to `always` again before the start. A restart never sets `no`. The update and the way back do the same for containers they start again.
- **Apps stopped before.** While the hardware has not started again, Podman still knows the stop (`State.StoppedByUser`). The worker sets `no` for such an app when the list of containers is read. An app that was running again after a start of the hardware has to be stopped once more.
- A container that ended by itself, or whose start at boot failed, keeps `always`. Docker is not changed.
- **Checked** with Podman 5.7.0 in a container on a development machine, the start of the hardware simulated: a container stopped with the policy `no` stayed stopped, one with `always` ran again. **Not checked:** on any hardware.

## Amendment A28: LibreChat first account and closed registration (D-C182)

- **Owner request** in chat on 2026-12-29. The setup dialog asks for user name, e-mail address and password, like Paperless-ngx with the e-mail address LibreChat additionally requires.
- **Provisioning.** The worker reads the number of documents in `LibreChat.users` through `mongosh` in the database container, with a two-minute bound. If it is not zero, existing accounts stay untouched and no script runs. Only an empty collection gets an account through `/app/config/create-user.js` in the pinned image; the first unscoped account becomes ADMIN in `registerUser`. This makes a retry and a new setup with kept data idempotent.
- **Secret boundary.** The password goes to the script over standard input, never in arguments, `app.env`, logs or audit.
- **Cleanup.** A fixed app or part name that already exists refuses setup before a pull or start. Every container of the attempt gets a cryptographically random setup label. Every later setup failure reads the raw engine list and removes only known containers with that label, by container ID, including ambiguous or cancelled runs. A foreign container that wins a name race or replaces one has a different label and ID and is never removed. Cleanup gets a fresh 30-second bound even after cancellation, tolerates containers absent from a partial setup, tries every owned ID and verifies the raw list again; the folders stay.
- **Registration.** The worker removes every `ALLOW_REGISTRATION` entry from its LibreChat template and appends exactly one `ALLOW_REGISTRATION=false`. This holds from the first start and when an update reconstructs the container, without changing or re-signing the app list. There is no open-registration window on the LAN.
- **Existing empty installations.** Update, manual rollback and interrupted recovery refuse an existing LibreChat installation whose user collection is empty with `account_required` before downloading, removing or copying anything; the exact refusal reaches the operation result. The account check never runs `mongosh` in a stopped database. Recovery starts a stopped database for the check and stops it again on refusal; both restart paths use a fresh bounded context after cancellation. The person creates the first account in the old version first; this prevents a lockout.
- **Checked:** the pinned 0.8.9 image contains `create-user.js` and `mongosh`; its `registerUser` assigns ADMIN to the first unscoped account. Unit and dialog tests pass, and the focused worker tests ran on Linux/arm64 with a fake engine. **Not checked:** a real account creation and login on hardware, a release, and publishing.

## Amendment A29: AFFiNE (D-C200)

- **Owner request** in chat on 2027-01-01: AFFiNE is to be in the app list before `v0.1.0`. It was left out in A25 until it had been tried.
- **Containers.** AFFiNE with Valkey and PostgreSQL with pgvector, as upstream's compose file has them. The database takes a password made by the worker; upstream's file trusts every connection. The image lies on `ghcr.io`.
- **Migration.** Upstream runs it in a container of its own before the app. Here it is the first half of the app's command, so set-up, update and the way back migrate with the image they start. Until the database answers, the command fails and the restart policy tries again.
- **First account.** The dialog asks for user name, e-mail address and a password of 12 to 32 characters, the longest AFFiNE takes by default. The worker waits for the app and asks its own set-up endpoint for the account; the password goes over standard input. When there is an account already, as with kept data, nothing changes. A failure removes the containers; the folders stay. Between the start of the app and this call, a person in the home network could create the first account; the set-up then ends without an error.
- **Registration.** Where there is no `config.json`, the worker writes one that closes the public registration. A file that is there stays, also what the person changed in it.
- **Memory.** Like Immich, AFFiNE needs more than the Raspberry Pi Zero 2 W has.
- **Checked** on a Raspberry Pi 5 with Ubuntu and Podman 5.7.0 on 2027-01-01, by hand with the arguments of the worker under a test user: the app answered about 30 s after its start; the account call, with the password over standard input, made the account and did nothing the second time; signing in worked, and an unknown address got no account. In a headless browser over plain HTTP: a new workspace, typed text, an uploaded picture, all still there after a stop and a start (20 s). About 320 MB of memory in use by the three containers. The app's log notes "Blocked CORS request" for its own address; the page works all the same. The test containers, images and folders were removed afterwards.
- **Not checked:** setting up, updating and removing through Oarfish itself, other browsers, and a start of the hardware. No mark "Verified".

## Amendment A30: settings of an app (D-C205)

- **Owner request** in chat on 2027-01-01: the settings of every app are to be changeable before `v0.1.0`, with environment variables under "Erweitert". This part covers the apps with one container.
- **Fields.** Port (8080 to 8099), memory limit (1, 2 or 4 times the default of the list), log size (1, 5, 10 or 50 MB) and up to 32 environment variables, together at most 3000 bytes.
- **Operations.** `containers.settings` reads, `containers.settings_set` changes; both have fixed fields and no command or path from the page. The values live in `apps/settings/<app>.json` under the state folder, readable by root only, and reach Podman through a root-only environment file, not through the argument list.
- **Locked.** The names of the first account, the client address header and Pi-hole's listening mode are refused. A variable of the owner replaces a variable of the same name from the list.
- **Secrets.** A name that looks like a secret (password, token, key, address with a login) is returned without its value; the page keeps or replaces it.
- **Change and way back.** A record in `apps/changes/` is written first. The container is made anew with the same image and folders. When the app does not answer, the old values come back; after a power cut the next start finishes the way back. A stopped app is stopped again after the check.
- **Apps with several containers.** Memory, log size and variables go to the main container; the others keep running. A new port makes all containers of the app anew with the images they run, because one of them holds the network. Names that point to the further containers, their keys and the closed registration are locked.
- **SafeBucket address.** The page shows the address the app is set up for. A new one rewrites the address lines of its file and the access rule of its store; keys and first account stay. Publishing it further also needs a reachable file store; the storage lines stay locked.
- **Own containers.** The dialog of a new container opens filled: ports, variables, folders, memory, log size and the start behaviour can change; image, name, command and the place of the own folders stay. Values of variables are not returned. `containers.own_settings` reads over the socket; a change is a plan (`containers.own_plan`) that `containers.own_create` runs with the image that is there. No data is copied or removed; a folder that is taken out stays on the drive. A kept previous version is dropped. A stopped container is stopped again.
- **Backup.** The backup carries these values (D-C206, ADR 0022 A6).
- **Not checked:** nothing was run on a device.

## Amendment A31: the folder behind a mount (D-C207)

- **Changes A21.** The details of a container now name the folder of the hardware behind a bind mount (`source`, at most 200 characters). Without it a person cannot see where an app keeps what. A volume of the engine has no source in the answer.
- **Unchanged.** The operation, its rights, the administration mode and the record in the audit log; environment, command and labels are still not read. No new operation, so the catalogue number stays.
- **Older root side.** Without the field the page shows the place as not available.
- **Not checked:** nothing was run on a device.

## Amendment A32: existing folders for an app of the list (D-C208)

- **Changes A30 and A31.** An app of the list can get up to four existing folders of a drive beside the ones the list sets, for example films for Jellyfin. The folders of the list stay as they are.
- **Operation.** `containers.settings_set` takes one further member, `folders`: drive, path below it, place in the container, and whether the app may write. Without the member the folders stay; an empty list takes them out, and nothing on the drive is removed. `containers.settings` names them. No new operation, class or proof, so the catalogue number stays.
- **Checks.** The form is the one of an own container (ADR 0023 D1a), checked by the service, the broker and the worker with one package (`internal/owncontainer`, standard library only, which the broker now links too): a folder below `/mnt/<drive>`, not the drive itself, nothing hidden, nothing in `oarfish-apps`, no system place in the container. Before the old container goes, the worker opens each folder step by step without following a link or leaving the drive, and asks as the engine's user whether it can be read and, if chosen, written. Read only is the default.
- **Folders of the app.** A place in the container that is one the list sets, or lies above one, is refused (`folder_locked`), so the data of the app cannot be covered. A place below one is allowed.
- **Right.** Besides `container.deploy` the service asks for `container.create`, the right that gives an own container existing folders.
- **Kept.** The folders are part of the record of A30: an update, the way back and the recovery after a power cut start the app with them. They go to the main container only. An update or a step back is refused before anything is stopped while a folder is not reachable (`folder_missing`).
- **Backup.** The file carries the folders (ADR 0022 A7).
- **Older root side.** It does not name folders, and the page then shows them without fields.
- **Not checked:** nothing was run on a device.
