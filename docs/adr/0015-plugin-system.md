# ADR 0015: The plugin system: integration through a versioned contract, one unprivileged process per plugin, a host inventory, and the check at the root side

- Status: **Accepted** (2026-12-08, accepted by the owner in chat with all twelve recommendations of the redraft of 2026-12-06 and the build plan in three steps; D-C121, [amendment A1](#amendment-a1-owner-decisions)). G8.1 built the foundations ([A3](#amendment-a3-g81-part-b-as-implemented)) and ran the spike ([A2](#amendment-a2-device-observation-g81)); G8.2 built the root side ([A4](#amendment-a4-g82-as-implemented)); G8.3 built the core side and protocol 1 ([A5](#amendment-a5-g83-as-implemented), D-C124). Nothing is Verified.
- Companion documents: [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) (Accepted, normative, contract version 1; the rules for how plugins integrate, behave and look) and [`PLUGIN_AUTHORING.md`](../PLUGIN_AUTHORING.md) (a guide, not normative).
- Rests on D-C09, D-C10, D-C13, D-C43, D-C75, D-C87 item 12, D-C101 items 1 and 2, D-C105 to D-C108 and D-C120; on [ADR 0004](0004-plugin-boundaries.md), [ADR 0007](0007-detection-and-profiles.md), [ADR 0008](0008-dashboard-metrics.md), [ADR 0009](0009-local-access-control-and-audit.md), [ADR 0010](0010-current.md), [ADR 0011](0011-current.md), [ADR 0012](0012-lan-access-https.md), [ADR 0013](0013-release-keys.md) and [ADR 0014](0014-privileged-system-service.md).
- Written against: `main` at commit `f8752fd4e6e1767740454b4e205b9271e7ec598e` (merge of PR #94), release `v0.1.0-alpha.20`; the first draft is commit `d370fc5` of this branch.
- The design stop changed documents only. No code, unit, installer or workflow is changed, no device was touched, and nothing is Verified.

Labels as in [ADR 0012](0012-lan-access-https.md#how-to-read-this-adr): **Fact** (code or an accepted document says so, with file and line), **Device observation** (seen on the reference device, with its source), **Measured on the Mac** (a build here, not the target), **Estimate** (not a measurement), **Assumption** (recalled, not checked; with the step that checks it), **Proposal** (this ADR; since A1 a proposal of P1 to P11 is an accepted decision, and a number in it stays an estimate until the step that builds it measures it). Every number without a label is a proposal and an estimate.

## The owner's goals

Given by the owner in chat on 2026-12-05 and 2026-12-06. They are the yardstick of this redraft.

| # | Goal | Where |
|---|---|---|
| G1 | A plugin delivers very different things: a page, a section in a core page, a provider for a core function, an alternative or extension, one action on a core object. Oarfish sets the rules | P5, the contract |
| G2 | The rules are revised later; they live in their own versioned file with a change procedure | The contract, section 13 |
| G3 | GUI-first for every plugin | P5, the contract section 9 |
| G4 | External plugins later, if they are safe; G8 must not block that path | P11 |
| G5 | Host awareness: detect what the host already runs, show it, never take over or break a foreign setup silently | P10 |
| G6 | Plugins make sense for the product: native, small on a device with 512 MB | P1, P5, P6 |

## Context

| # | Statement | Source |
|---|---|---|
| C1 | The core runs as the user `oarfish` with an empty capability set, `ProtectSystem=strict`, `PrivateDevices=yes`, `ReadOnlyPaths=/run`, its runtime directory `/run/oarfish` with mode 0750, and `AF_UNIX`, `AF_INET`, `AF_INET6` only | **Fact** `install/oarfish.service:32-37`, `:46`, `:57` |
| C2 | The broker is the only door for root operations besides the update helper. It accepts the uid `oarfish` only; its policy is the constant `corePolicy`. The hook was built for a plugin that connects under its own uid: `Caller.Plugin` is "set only by the broker from the peer uid" | **Fact** [ADR 0011 current](0011-current.md) sections 3, 9; `backend/cmd/oarfish-broker/policy.go:9-12`, `:33-43` |
| C3 | Operations are compiled code; `catalogue.json` describes them; workers are transient units that the broker starts with `systemd-run` and a compiled-in argument list per class. Today the catalogue holds `worker.probe` only, and every class runs as root with an empty capability set | **Fact** ADR 0014 S1, S2, A4; `backend/cmd/oarfish-broker/catalogue.go:50-52` |
| C4 | One worker per class runs at a time; a second start is `busy` | **Fact** ADR 0014 A4; `backend/cmd/oarfish-broker/worker.go:538`, `:549` |
| C5 | `systemd-run` from the broker's sandbox took 318 to 352 ms, its child peaked at 7,400 to 7,504 kB, and a throwaway reading worker at 2,692 to 2,876 kB `VmHWM` | **Device observation (SPK1)** ADR 0014 A2.3, systemd 257 |
| C6 | With `DynamicUser=yes`, systemd puts `RuntimeDirectory=` under `/run/private/` (root, 0700) with a link in its place; the service user cannot read it there | **Device observation (SPK1)** ADR 0014 A2.1 X5, A2.3 "Extra" |
| C7 | A unit ended by `RuntimeMaxSec=` is `failed` and stays listed; with `--collect` a failed unit is unloaded at once and its result cannot be read | **Device observation (SPK1)** ADR 0014 A2.1 X3, X4 |
| C8 | `MemoryMax=` is not enforced on the reference image (`cgroup_disable=memory`); the soft limit in the program and `TasksMax=` are what hold | **Fact** ADR 0011 current 9, ADR 0014 S1, A2.2 |
| C9 | systemd 255 (the Ubuntu card) was checked for none of the items of the worker spike | **Fact** ADR 0014 A2.5 |
| C10 | The component key (offline) signs root code; the release key signs only the unprivileged part. An unknown scope in the key list makes only its entry unusable, so a scope can be added later | **Fact** ADR 0013 R1, R2 |
| C11 | A bundle holds four exact release files and the component set; every other name, and a directory below the top level, fails. The helper that is installed checks the bundle of the next release | **Fact** `backend/internal/relverify/layout.go:17-24`, `tar.go:77-82`; `backend/cmd/oarfish-update-helper/stage.go:434` |
| C12 | The accepted documents require that a plugin process does not run as `oarfish` and cannot reach the broker or helper socket | **Fact** ADR 0010 T10, ADR 0011 B7, ADR 0014 S2, TP7 |
| C13 | The core: `VmRSS` 8,480 kB after five idle minutes; `VmHWM` 33,552 kB after the pages Netzwerk and Speicher were open. One password hash: `VmHWM` 25,020 kB of a benchmark binary, 5,792 kB afterwards. The device has 415 MiB usable | **Device observation** [`DASHBOARD.md`](../DASHBOARD.md) (line 215), [ADR 0008](0008-dashboard-metrics.md) (line 194), [`AUTH.md`](../AUTH.md) (line 315) |
| C14 | Stripped `linux/arm64` builds (Go 1.27.3, `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`): `oarfish-broker` 3,670,176 bytes, `oarfish-worker` 2,556,064, `oarfish-update-helper` 6,160,544 | **Measured on the Mac** by this review, equal to the first draft |
| C15 | `oarfish` 9,240,736 bytes; a minimal Go program that serves one JSON line on a Unix socket 3,014,816; the bundle of `v0.1.0-alpha.20` 8,863,156 bytes against the budget of 35,000,000 | **Measured on the Mac** by the first draft; not measured again |
| C16 | The initial frontend is 83,478 bytes compressed against the budget of 750,000 | **Fact** [`UI.md`](../UI.md#size-and-performance) (measured on a developer Mac, as that document says) |
| C17 | `frontend/src/routes.ts` is the one list of pages; every answer carries `Content-Security-Policy: default-src 'self'; frame-ancestors 'none'`; all texts are in the locale files in German and English; the component set of the design system is closed and documented | **Fact** `frontend/src/routes.ts:32-41`, `backend/internal/server/server.go:257`, [`UI.md`](../UI.md#components) |
| C18 | Detection knows seven capabilities, reads files only and never reads `/etc/passwd`, a host name or a hardware address. The network data knows the interface kinds `ethernet`, `wifi` and `other` | **Fact** `backend/internal/platform/capabilities/capabilities.go:14-25`, [`DETECTION.md`](../DETECTION.md#privacy), `backend/internal/metrics/types.go:113-118` |
| C19 | The core already knows foreign software by unit name: `tailscaled.service` is restart-only, and `docker.service`, `containerd.service` and `podman.service` are a critical kind. Its deny list has the four Oarfish unit names and the prefix `systemd-`, no prefix for transient Oarfish units | **Fact** `backend/internal/services/classify.go:38-51`, `:55-66`, `:78-92` |
| C20 | The service list is read with two fixed `systemctl` shapes, `--type=service` only | **Fact** `backend/internal/services/systemctl.go:44-45`; D-C87 item 3 |
| C21 | A LAN address belongs to a physical interface, "so never a tunnel, bridge, veth or container interface" | **Fact** [ADR 0012 N1](0012-lan-access-https.md#n1-listeners-ports-and-addresses) |
| C22 | Specification 8.5: in the MVP plugins are first-party bundles with a manifest, frontend contributions and backend modules; privileged actions go through core and broker; process or WASM isolation is the later target for external plugins. Specification 3.5 names installed binaries and sockets as sources for optional capabilities | **Fact** specification 8.5, 3.5 |
| C23 | The audit line has the field `plugin`, always empty | **Fact** ADR 0009 E7, ADR 0011 K10 |

## Review of the first draft

**Judgement.** The security frame of the first draft is right and stays: plugins are unprivileged processes without a path to a root socket, the core is the only caller of the broker, the broker checks a root-owned registry and a compiled-in ceiling, the manifest is a request and never an authority, a package installation names a compiled-in ref only. The draft is weak where the owner's goals lie: it answers "how does a plugin run" and not "how does a plugin integrate". It has four slots, compiled-in views, no host awareness and no path for external plugins, and its process model rests on an assumption that a device observation already contradicts.

**Findings, by severity.**

| # | Severity | Finding | Evidence | Better |
|---|---|---|---|---|
| F1 | High | The channel of (b2) does not work as drafted. The plugin listens "in its runtime directory" and "the core is its only client", but with `DynamicUser=yes` that directory is below `/run/private` (root, 0700). The draft lists this as an assumption for the spike although SPK1 observed the opposite | First draft P1 (lines 65, 71); C6 | P1: the plugin never listens. It gets one connected socket to the core |
| F2 | High | No host awareness (G5). Nothing says what Oarfish must know before it acts, nothing marks what Oarfish manages, and there is no conflict check. ORB-TS-002 ("vorhandene Installation") has one sentence | First draft P4, P6 | P10 |
| F3 | High | U2 (views compiled into the core frontend) makes every plugin a core release and closes the door for external plugins; the draft says so itself. Four slots cannot express a settings section, a provider, an object action or a file source (G1) | First draft P5 (line 195) | P5 and the contract: U1 as the default, U2 as a listed exception |
| F4 | High | The view data path is not designed. A view may make 16 calls; each privileged read is a worker start of about a third of a second (C5), and a second read of the same class is `busy` (C4). A dashboard card keeps its plugin running, so "costs nothing while no page uses it" does not hold for the default page | First draft P1 (lines 65, 70), P5; C4, C5 | P6: one coalesced read per view, a cache with a minimum age, cards served from the last answer, a limit of running plugins |
| F5 | Medium | The memory sum leaves out the password hash, the `systemd-run` child and a worker. With them the sum is **estimated** at 33 + 24 + 7.5 + 3 + 2 × 10 ≈ 87 MB, above the 80 MB of ORB-NFR-002 (SOLL), when all coincide | First draft P1 (line 55); C5, C13 | P1: at most two plugin processes, a shorter idle time, a measurement in G8.1 and at the G8 exit |
| F6 | Medium | "ORB-SEC-003: a formality (a), real (b2)" overstates it. With the core as the only caller the broker cannot tell a plugin from the core in either model; the draft states this limit for `service.control` only. What the root side gives is: an operation the person never granted is refused, also for a core that is taken over | First draft P1 (line 59), P4 (lines 171-173); C2 | P4 says exactly what is checked where; every request made for a plugin names the plugin, so a logic error of the core fails closed |
| F7 | Medium | The example manifest for Tailscale names three effects. A default installation of that daemon also adds routing rules, firewall rules and, unless switched off, changes name resolution (**Assumption**, from the product's documentation, from memory; G9.0 checks). ORB-NET-005 wants routes and firewall effects in the dialog | First draft P3 (line 115) | P3: effects are checked against the package table of the root side, not only declared |
| F8 | Medium | Access through the tailnet has no path: a LAN listener exists on physical interfaces only (C21), so an active Tailscale plugin does not make Oarfish reachable over it (UC-05) | C21; first draft P8 | P10 H6 and "Not decided here": a listener on a provider's interface is a core function with its own decision, input for G9.0 |
| F9 | Medium | The spike is planned on systemd 257 only, and the fallback (b) needs the `setup` class that no spike has seen. Ubuntu is a mandatory target and its systemd 255 is unchecked for workers (C9) | First draft P1 (line 71), "Not decided here" | P9: G8.1 runs on both cards |
| F10 | Medium | The two-release plan is forced by D1: flat plugin files are new names in the bundle, and the installed helper refuses them (C11). It is not needed for any other reason | First draft P9 (G8.3, G8.5, G8.6); C11 | P2: first-party plugin code inside the `oarfish` binary, run as its own process; no new file name, no change of the bundle check |
| F11 | Low | `files.*` is "never for a plugin", but ORB-FIL-005 knows roots that belong to a plugin | First draft P4 (line 167); specification 6.13 | The provider contract `files.source` (definition; F1 decides the content) |
| F12 | Low | The capability `tun` cannot be probed at `/dev/net/tun`: the core has `PrivateDevices=yes` | C1 | P10 H2: a sysfs probe |
| F13 | Low | The transient units `oarfish-plugin-*` and `oarfish-op-*` would appear on the Activity page with buttons that the broker then refuses | C19 | P6: a prefix in the deny list, and their own rows in the resource view (ORB-NFR-017) |
| F14 | Low | There is no operation that reads the registry, although "plugin status and lists" is a State-level read | First draft P4 (line 179) | P4: `plugin.list` |

**Walk-through of the G1 integrations, and where the first draft had no answer.**

| Plugin | Integration | First draft | This redraft |
|---|---|---|---|
| Tailscale | Section in Netzwerk, dashboard card | Slots exist, as compiled views | `section` on `network`, `dashboard.card`, U1 elements |
| Tailscale | Connectivity provider | No answer | Provider contract `network.connectivity` (contract 11.1) |
| Tailscale | Login flow | "Shown and confirmed" | Elements `value_copy` and `link_external` with a confirmation and a host allow-list |
| Tailscale | Existing installation | One sentence | P10: states `foreign`, `in_use`, `managed`; use needs a dialog that names it |
| Containers | Own page, root-equivalent actions, logs | Page as a compiled view | `page` with `table`, `key_value`, `output` (Content level), actions at the level Extra; the deploy assistant is a candidate for a U2 exception, decided by the G10 design stop |
| A second mesh VPN | Conflicts with Tailscale, routes | No answer | Claims of the provider contract, one holder per claim, foreign holders count (P10 H6) |
| A file browser | Alternative view, "open with", a share as a source | No answer; `files.*` forbidden | `page`, `object.action` on `file` (reserved until F2), provider `files.source`; the core page Files stays (P5) |
| Assist | Reads only, never root | Ceiling without a privileged capability | Unchanged; in addition `object.action` ("explain") on alerts and services, and the sandbox profile `egress` |

## Requirements this design serves

| Requirement | Where |
|---|---|
| ORB-PLG-001 manifest with ID, version, API compatibility, permissions, platforms, dependencies | P3 |
| ORB-PLG-002, ORB-ONB-004, ORB-NET-005 declared capabilities, approval, network effects named | P3, P4, P10 |
| ORB-PLG-003, ORB-DASH-007 navigation, dashboard, views, workflows | P5, the contract |
| ORB-PLG-004, -006, -008, ORB-TS-008, ORB-TS-010 lifecycle in the GUI, isolation, update and rollback, plugin apart from its package | P6, P10 |
| ORB-PLG-005, D-C43 no unchecked third-party code; external plugins disabled | P2, P11 |
| ORB-PLG-007, ORB-GEN-004, ORB-HW-004 platforms and detected capabilities | P3, P10 |
| ORB-PLG-009 no marketplace | P5, P11 |
| ORB-PLG-010 SDK, schema and example plugin | P9, [`PLUGIN_AUTHORING.md`](../PLUGIN_AUTHORING.md) |
| ORB-GEN-001, specification 7.4, D-C101 item 1 everything through the GUI | P5, the contract section 9 |
| ORB-SEC-003 the broker checks board and plugin capabilities | P4 |
| ORB-SEC-006, -007, -012 audit, no secrets, no generic executor, Assist never root | P4, P7, P8 |
| ORB-TS-002, ORB-CNT-001, -006, -011 existing installations, engines, sockets | P10 |
| ORB-NFR-001, -002, -007, -008, -009, -016, -017 memory, no runtime, write load, separate updates | P1, P2, P6 |
| Specification 7.3, R-14 native feeling, one design system | P5, the contract section 10 |
| Specification 13.3 start without plugins, emergency path | P6 |

## Decisions proposed

### P1. Process model

| | (a) compiled into the core, same process | (b) own process, persistent unit, system user | (b2) transient unit, dynamic user, the plugin listens (first draft) | (b3) transient unit, dynamic user, one connected socket handed to the plugin |
|---|---|---|---|---|
| Isolation | None: a panic, a leak or hostile daemon data hits the process that faces the LAN | Own uid, sandbox, crash | As (b) | As (b) |
| Root-level work | None | A file in `/etc` and a system user: the `setup` class of ADR 0014 S5, never seen by a spike | None beyond a broker operation | None beyond a broker operation |
| Channel | Function call | The plugin's socket in its runtime directory | Not reachable by the core (F1, C6) | The core listens in its own runtime directory; the plugin never listens |
| Idle cost | None | None with idle exit | None with idle exit | None with idle exit |
| Path for external plugins (G4) | A second model has to be built later | Fits | Fits | Fits |

**Recommendation: (b3).** One process per plugin, unprivileged, as the transient unit `oarfish-plugin-<id>.service` that the broker starts (`plugin.run`, P4) with an argument list compiled into the broker per sandbox profile: `DynamicUser=yes`, empty capability set, `NoNewPrivileges`, `ProtectSystem=strict`, `PrivateTmp`, `PrivateDevices`, `ReadOnlyPaths=/run`, `StateDirectory=oarfish-plugin-<id>`, no runtime directory, `TasksMax=16`, `--collect`, a soft memory limit set by the program (C8). The profile `none` adds `PrivateNetwork=yes` and `IPAddressDeny=any`; the profile `egress` (only Assist needs it) leaves outbound connections. A plugin works only on a request of the core; it has no timer and no background work.

- **Why isolation at all, when the plugins are first-party.** Three reasons hold: a plugin turns daemon and engine data into views, and that data is hostile input (AGENT_RULES 5.4); a crash or leak of a plugin must not take the sign-in page with it (ORB-PLG-006); and it is the only model that external plugins can use later (C22), so building it now means it is exercised before it has to carry third-party code.
- **Channel (Proposal; an Assumption until G8.1; the observation is in [A2](#amendment-a2-device-observation-g81)).** The core makes one socket per plugin in its runtime directory, `/run/oarfish/plugins/<id>.sock` (mode 0600), before it asks for `plugin.run`. The plugin gets a connected stream to it and keeps it for its life; when it closes, the plugin exits. Candidates, in this order:
  - **K1** `OpenFile=` in the unit: systemd connects to the socket and hands the plugin the open descriptor. The core then sees a peer with uid 0 and pid 1 and accepts nothing else. **Assumption** (from the systemd documentation, from memory: available since systemd 253, usable as a transient property).
  - **K2** a read-only bind of a directory of the core into the plugin's namespace; the plugin connects itself.
  - **K3** a static system user per plugin through the `setup` class (model (b)); the plugin listens in its own runtime directory.
- **Protocol (Proposal; G8.3 fixes it).** Plugin protocol 1: JSON lines on that one stream, strict decoding, one exchange at a time. The core sends `view`, `action` or `provider` with a name, typed arguments and the correlation ID. The plugin may send up to 4 `call` lines (a core read or a catalogue operation by name with typed arguments), each answered by the core, and ends with one `result`. Lines of at most 64 KiB, an answer of at most 256 KiB, deadlines as in P6.
- **Memory (F5).** At most **two** plugin processes at a time; a third start stops the one that was idle longest. Idle exit after 120 s without a request. *Estimate* per process: 6 to 10 MB resident. *Estimate* of the worst coincidence: core 33 MB + broker with one hash 24 MB + `systemd-run` 7.5 MB + one worker 3 MB + two plugins 20 MB ≈ 87 MB, above the 80 MB of ORB-NFR-002 for the moment of the hash; without the hash about 69 MB. The parts are device observations of different releases (C5, C13); the sum is not a measurement. G8.1 measures a stub, the G8 exit (G8.3) measures the real set, and the limit of two is changed by that result.
- **Spike G8.1, on systemd 257 and on systemd 255** (F9; the Ubuntu card of ADR 0014 A2.5). Each line is answered by an observation: the transient unit with `DynamicUser=yes` starts from the broker's sandbox; K1, then K2, with the peer the core sees; the state directory persists across runs, and whether a new uid causes a recursive change of owner (write load); an exit with success and a crash leave no failed unit behind (C7); start time from a cold broker and from a warm one; resident and proportional size of a small stub and of a stub of the size of `oarfish` (P2); name resolution in the profile `egress`; how the unit shows in the service list.
- **Fallback, in this order,** each an owner decision if the spike fails: K3 with the `setup` class and its own spike (D-C108); then (a) with the same contract and the same manifest, the plugin code behind the same interface inside the core. With (a) the check of P4 still refuses what was never granted, but hostile daemon data is then parsed in the core.

### P2. Distribution and trust

| | D1 files in the release bundle | D1a inside the `oarfish` binary, run as its own process | D2 own signed artifact per plugin |
|---|---|---|---|
| Where | `oarfish-plugin-<id>` and a manifest file next to `oarfish` | The unit runs `/opt/oarfish/current/oarfish plugin <id>`; manifest and locale files are embedded, like the board profiles (ADR 0007, decision 3) | Its own release, a helper transaction, `/opt/oarfish/plugins/<id>/<version>/` |
| Bundle check (root code) | Changes; the release before the first plugin file must carry the new helper (C11) | Unchanged | New transaction |
| Size | **Measured on the Mac** about 3 MB per binary (C15) | **Estimate** 0.3 to 1 MB of code per plugin in `oarfish` | As D1 |
| Memory | Own text pages per binary | The text pages are those of the running core (shared); **Estimate** 2 to 3 MB more resident per process than a small binary, mostly shared; G8.1 measures both sizes | As D1 |
| Version | Equal to the core | Equal to the core | Own |
| Key | Release key | Release key | A new scope `plugins` (C10) |
| ORB-NFR-016 (SOLL) | Not met for plugins | Not met for plugins | Met |

**Recommendation: D1a for the first-party plugins of the MVP; D2 later, together with external plugins (P11).** The process boundary of P1 is the same in D1 and D1a: a different process, uid and sandbox. What D1a removes is root-side work that buys nothing: a new bundle shape, a change of the helper's check and the forced order of two releases (F10). A test keeps the server packages from importing plugin packages (as `architecture_test.go` does for detection), so plugin code runs only in the plugin process. Protocol, manifest and contract do not know where a plugin's program lies; D2 adds a second source, it does not replace the first.

**Trust.** Plugin code is unprivileged code, which the release key may sign (C10). What it may do is fixed by the sandbox profile and the capability ceiling in the broker, which the component key signs. A stolen release key could ship a hostile plugin, as it could ship a hostile core today; it gains no root by it. The core checks `manifest_schema`, the contract range and `plugin_protocol` and refuses what it does not know (fail closed), and it checks that the running broker names every operation the plugin's capabilities need (ADR 0014 S2), so a component rollback hides the plugin instead of breaking it. **External plugins stay disabled** (ORB-PLG-005, D-C43): the core reads only embedded manifests, the broker starts only ids of its compiled-in table, and there is no upload path.

### P3. Manifest

- **Form.** JSON, at most 16 KiB, `manifest_schema` 1. **Strict:** an unknown or duplicate member, wrong letter case, `null` or data after the object make the manifest invalid; the plugin is then shown as not usable with the reason, and the core goes on. Strict, unlike the release manifest (ADR 0010 U4), because this file drives the permission dialog.
- **Members.** `id` (first-party form `^[a-z][a-z0-9]{1,23}$`; the form `<publisher>.<name>` is reserved for external plugins and refused today); `version`; `publisher` (closed set; only `first_party` is accepted); `name_key`, `summary_key`; `api` with `contract_min`, `contract_max`, `contract_revision_min` (the contract, section 13) and `plugin_protocol_min`, `plugin_protocol_max`; `platforms` with `arch`, `os_adapters`, `boards` and `requires` (ids of detected capabilities); `capabilities`, each an id of the vocabulary of P4 with a `reason_key`; `system_packages`, each a `ref` of the compiled-in package table and `need`; `host` with `software` (refs of the software table of P10 it reads) and `touches` (the closed kinds of host objects its actions may create or change: `package`, `unit_state`, `interface`, `routes`, `dns`, `firewall`, `listener`, `container`); `effects` (the closed set of the first draft); `contributions`, each with an extension point of the contract; `texts` (the locale files, German and English with identical keys); `sandbox` (a profile id, a request; the ceiling decides); `state.max_bytes`; `removal.keeps_system_packages`.
- **What the manifest is not.** It is a request, not an authority. Package sources, package names, operations and sandbox lines never come from it. The dialog texts for effects, capabilities and packages come from the core.
- **Effects are checked, not only declared (F7).** The package table of the root side names, per ref, the host objects the package is known to touch. A manifest whose `effects` and `host.touches` are narrower than the table of a package it installs is invalid. The dialog shows the union.

Example for Tailscale (the content is G9.0's; it shows the shape only):

```json
{
  "manifest_schema": 1,
  "id": "tailscale",
  "version": "0.1.0",
  "publisher": "first_party",
  "name_key": "plg.tailscale.name",
  "summary_key": "plg.tailscale.summary",
  "api": { "contract_min": 1, "contract_max": 1, "contract_revision_min": 0, "plugin_protocol_min": 1, "plugin_protocol_max": 1 },
  "platforms": { "arch": ["arm64"], "os_adapters": ["raspberry_pi_os", "ubuntu"], "boards": ["*"], "requires": ["systemd", "tun"] },
  "capabilities": [
    { "id": "host.read:network", "reason_key": "plg.tailscale.why.host" },
    { "id": "package.install:tailscale", "reason_key": "plg.tailscale.why.package" },
    { "id": "package.remove:tailscale", "reason_key": "plg.tailscale.why.remove" },
    { "id": "tailscale.read", "reason_key": "plg.tailscale.why.read" },
    { "id": "tailscale.control", "reason_key": "plg.tailscale.why.control" }
  ],
  "system_packages": [{ "ref": "tailscale", "need": "required" }],
  "host": { "software": ["tailscale"], "touches": ["package", "unit_state", "interface", "routes", "dns", "firewall"] },
  "effects": ["network_interface", "outbound_connections", "routes", "dns", "firewall", "system_service"],
  "contributions": [
    { "point": "provider", "contract": "network.connectivity", "contract_version": 1 },
    { "point": "section", "page": "network", "view": "status" },
    { "point": "dashboard.card", "view": "card" }
  ],
  "texts": { "de": "de.json", "en": "en.json" },
  "sandbox": "none",
  "state": { "max_bytes": 65536 },
  "removal": { "keeps_system_packages": true }
}
```

### P4. Capabilities and the privileged side

**Vocabulary (closed, compiled into the core and the broker; a new id is code and, for a privileged one, a component update).**

| Kind | Capability | Checked in | Maps to |
|---|---|---|---|
| Core data | `system.read`, `service.read`, `network.read`, `ai.context.read` (G11, redacted) | the core | core reads; no root |
| Host inventory | `host.read:<domain>` (new; domains in P10) | the core | the facts of P10, limited to the software refs the manifest names |
| Privileged | `service.control:<unit>` | the core, and the broker when the request names a plugin | `service.start`, `.stop`, `.restart` with that unit |
| Privileged | `package.install:<ref>`, `package.remove:<ref>` (new) | the broker | the package operations of the class `packages` with that ref |
| Privileged | `tailscale.read`, `tailscale.control` (new) | the broker | the operations of G9.0 |
| Privileged | `container.read`, `container.control`, `container.deploy` (new) | the broker | the operations of the G10 design stop |
| Provider | `files.source` (new, reserved) | the core | a plugin serves its own roots (ORB-FIL-005); F1 decides |
| Not granted in the MVP | `network.routes.write` | the broker | none (ORB-TS-007 is KANN) |
| Never for a plugin | `system.power`, `admin.*`, the Oarfish update, the LAN and certificate settings, the core operations `files.*`, `os.*` | | |

**Each operation needs exactly one capability** (D-C87 item 12).

**Who calls the broker: the core, always** (open question 02). A plugin asks the core with a `call`; the core checks it and calls the broker with its own uid. The plugin never sees the grant of the administration mode. **A plugin can cause a change only inside an action the person started** (a `POST` with CSRF); during a view the core refuses every changing `call` (`not_in_action`). The alternative, a plugin that calls the broker under its own uid, would hand a plugin the grant or a second proof and give it a root socket; rejected.

**Every request made for a plugin names it.** The broker request gets the member `plugin`; the built hook (`Caller.Plugin`, C2) is filled from this member, no longer from a peer uid. This amends ADR 0011 B7 when built.

**What the root side checks, and what it does not (F6).** For a request with `plugin` set, before any lookup and in this order: the peer is the core; the emergency switch is absent (P6); the registry file `/var/lib/oarfish-broker/plugins/<id>.json` (root, 0600) says the plugin is installed and active and the capability granted; the capability is within the **ceiling** compiled into the broker for that id; the board and OS allow the operation; the host preflight of P10 (in the worker); then the proof of ADR 0014 S3. An operation that belongs to a plugin capability is refused without `plugin`. New codes: `plugins_disabled`, `plugin_inactive`, `capability_not_granted`, `platform_not_allowed`, and the `host_*` codes of P10.

- **It protects** against an operation the person never granted, also when the core is taken over (granting needs the administration mode, ADR 0014 TP1), and against a logic error of the core that would run plugin A's operation for plugin B.
- **It does not protect** against a core that is taken over and names the right plugin for a granted operation. The binding between a running plugin process and its capabilities is enforced by the core. `service.control:<unit>` without `plugin` stays the core's own operation.

**Approval.** The installation dialog (specification 7.3) shows purpose and publisher, platforms, each capability with its reason, the system packages with their source, the effects, **what the host inventory found** (P10: an existing installation, another provider, the firewall and the network manager), and the removal and recovery behaviour. The person confirms in the administration mode; the core calls `plugin.install` with the id and the capabilities shown; the broker refuses anything outside the ceiling and writes the registry. A wider manifest after an update is not granted by itself (open question 05).

**Levels of ADR 0014 S3.** Plugin status and lists: State. Install, activate, deactivate, approve, remove, delete data: Change. Plugin operations: the level of the operation in the catalogue, never a level the plugin names.

**New broker operations (G8).** `plugin.list` (State); `plugin.install`, `.grant`, `.revoke`, `.activate`, `.deactivate`, `.remove`, `.purge` (Change, with a grant); `plugin.run`, `.stop`, `.stop_all` (proof: the core; `plugin.run` only for an installed and active plugin, rate-limited); `host.ledger` (State, P10). Arguments: a plugin id of the compiled-in table and, for install and grant, capability ids of the vocabulary; nothing else.

**Package installation for a plugin** (the pattern G9 needs; the operations themselves are G9.0's). A worker of the class `packages` installs from a **compiled-in package table**: per ref and OS adapter the source, its signing key, the package names, the services the package brings and the host objects it touches. The request names the ref only (ADR 0014 S4, "Never in the catalogue"). The package installation is its own confirmed action with its own dialog (ORB-TS-003), after the preflight of P10. One package operation device-wide, shared with OSU1 (ADR 0014 S6).

**Audit.** As the first draft: the service stays the only writer (ADR 0009 E7); the actions `plugin_installed`, `plugin_approved`, `plugin_revoked`, `plugin_activated`, `plugin_deactivated`, `plugin_removed`, `plugin_data_deleted`, `plugin_failed` (aggregated); target `plugin/<id>`; a change made for a plugin is audited under its operation with `plugin` set (C23). New: `host_use_confirmed` with the target `host/<kind>/<ref>` (P10). The broker's operations record gets the `plugin` of the request.

### P5. Integration and UI

**The rules are not in this ADR.** [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) holds them, with its own version and change procedure (G2). This ADR decides only the frame.

| | U1 data-driven elements | U2 a view compiled into the core frontend | U3 plugin-shipped scripts |
|---|---|---|---|
| How | The plugin answers in a closed set of elements; the core renders them with the components of the design system (C17) | A Svelte view in the core frontend, lazily loaded | The plugin's own scripts in the page |
| CSP | Unchanged | Unchanged | The plugin's script would have the person's session and CSRF token: rejected |
| Native feeling, accessibility | Given by construction: the same components, tokens and checks as the core pages | Full, by review | Up to each plugin |
| Update | With the plugin | With the core | With the plugin |
| External plugins | Fits | Never | Never |

**Recommendation: U1 is the default and the only way for an external plugin. U2 is an exception that the contract lists by name** (contract section 15; empty in version 1), each with its reason and its decision. The renderer is one lazily loaded part of the core frontend (*estimate*: 8 to 15 KB compressed, against 83,478 of 750,000 today, C16).

- **Extension points** (contract section 2): `page`, `section`, `dashboard.card`, `settings.section`, `provider`, `object.action`. A closed set with stable ids; a new one is a change of the contract.
- **GUI-first is a rule, not a question** (ORB-GEN-001, specification 7.4, D-C101 item 1): every setting and workflow of a plugin is reachable in the GUI; no plugin needs a shell, a file edit or an installer run (contract section 9).
- **May a plugin replace a core function?** Recommendation (open question 11): **no. Alternative or extension only; the core version stays reachable and stays the default.** A file browser plugin is a second page and an "open with" action next to the core page Files. Sign-in, the administration mode, update, LAN, certificate and security settings and their dialogs are never replaced, overlaid or imitated (contract section 8).
- **Texts** come from the plugin's locale files, both languages, as plain text; dialog texts for capabilities, effects and packages come from the core. Data from a plugin is shown as text, never as HTML, and bounded.
- The page "Erweiterungen" appears only when at least one plugin is available on this device (specification 7.2).

### P6. Lifecycle, data flow, failure and idle

| State | Meaning |
|---|---|
| `unavailable` | Not in this release, or the platform does not fit; the reason is shown |
| `available` | Can be installed |
| `installed` | In the registry, not active |
| `active` | Can be started on demand |
| `needs_approval` | The manifest declares capabilities that are not granted; runs with the granted ones (open question 05) |
| `incompatible` | Unknown `manifest_schema`, contract or `plugin_protocol`, or the broker does not name a needed operation |
| `failed` | Failed three times within 10 minutes; not started again until the person clicks "Erneut versuchen" or the core restarts |

- **Install, activate, deactivate, remove** from the page "Erweiterungen", each a broker operation of P4. Installing the plugin installs no package. Deactivating stops the plugin process and no system service.
- **Data flow of a view (F4).** The browser asks the core for a contribution; the core answers at once with what it has. One view makes at most 4 calls and at most **one** privileged read. The core runs one read per operation and argument set at a time and gives every waiting asker the same answer, so `busy` (C4) does not reach a page. Every answer has a minimum age chosen by the core per extension point (contract section 12); within it the core answers from memory without starting anything. Nothing is read without a viewer (ORB-DASH-006).
- **Dashboard cards** are served from the last answer the core holds. A refresh happens at most every 60 s while the dashboard is visible. A card never starts a worker by itself more often than that, and never shows a spinner in place of the dashboard.
- **The core page always works.** A core page renders its own content first; a plugin's section is asked for afterwards and has its own loading, error and stale state. A plugin that is slow, failed or inactive costs the core page nothing but that one section.
- **Deadlines.** Start of a plugin until its first line: 3 s. A view: 5 s. An action: 10 s; a longer operation runs as a broker worker, and the plugin returns its correlation ID for a `progress` element. On a deadline the core closes the stream, asks for `plugin.stop` and counts a failure.
- **Idle.** A plugin exits with success 120 s after its last request. The limit of two running plugins of P1 holds. No `RuntimeMaxSec=` that would end a plugin in the middle of a request (C7); the backstop is the core's `plugin.stop`.
- **Failure.** A crash ends the transient unit; the core counts it and goes on. Three failures within 10 minutes: `failed`. Nothing of this needs a root write. The core starts no plugin at its own start and never waits for one (ORB-PLG-006, ORB-GEN-005).
- **Activity page and resource view (F13).** The deny list gets the prefixes `oarfish-plugin-` and `oarfish-op-`. Plugin processes count towards the Oarfish process set (ORB-NFR-002) and are shown as Oarfish's; the daemons and engines they manage are shown apart (ORB-NFR-017).
- **Update and core rollback (ORB-PLG-008).** With D1a a plugin is updated and rolled back with `current`, atomically, by the helper. At its start the core sends `plugin.stop_all`. After a switch the core reads the new manifests: same or fewer capabilities, it goes on; more, `needs_approval`. The registry is not rolled back.
- **Plugin state across a rollback.** A schema number in the state; a breaking change writes a new file and keeps the old one until the next update. A plugin that finds only a newer schema refuses with `state_newer`, which the core shows.
- **Emergency path (specification 13.3; open question 06).** As root, creating the file `/etc/oarfish/no-plugins` makes the broker refuse `plugin.run` and every plugin operation (`plugins_disabled`), and the core shows "Erweiterungen sind abgeschaltet". This is also the start without plugins. It is a recovery path, not a normal product path (contract section 9).
- **State storage.** `/var/lib/private/oarfish-plugin-<id>/` (systemd's place for `DynamicUser=yes`), 0700; the core cannot read it. At most `state.max_bytes`, at most 1 MiB, enforced by the plugin. Writes only when the person changes something, never on a timer; no cache on the card. *Estimate:* below 10 KB per day per plugin (ORB-NFR-009).
- **Removal (ORB-TS-008).** `plugin.remove` stops the plugin and deletes its registry entry; `plugin.purge` removes its state directory (open question 07). A system package is never removed with the plugin; `package.remove:<ref>` is a separate action, offered only for a package the ledger of P10 names as managed. `install.sh --uninstall` removes the registry, the ledger and the plugin state, never a package.

### P7. Data and secrets

- **Plugin answers are untrusted input** (AGENT_RULES 5.4): the core decodes them strictly, bounds lines, answers and strings, removes control characters, refuses unknown members and unknown elements, and the frontend shows them as text. Container output and daemon answers are bounded before parsing, in the worker or the plugin that reads them, never in the core.
- **No secret towards the core.** The protocol has no member that carries a secret from a plugin to the core. A secret from the person to a plugin (for example a provider key of Assist) is a write-only field of a form: the core passes it on without logging or keeping it; the plugin stores it 0600 in its state directory; the page shows only that one is stored (ORB-AI-004). It passes through the memory of the process that faces the LAN for the time of one request; stated. Audit and logs have fixed fields only (ORB-SEC-007).
- **Model context** (G11): only through `ai.context.read`, which the core serves after redaction (ORB-AI-008, -009). Host facts of P10 reach a model only through it.
- **The Tailscale auth key is not needed** (ORB-TS-004; **Assumption**, checked by G9.0): the login address and code are shown with the elements `value_copy` and `link_external`, and the daemon keeps its own key.

### P8. Walk-throughs

| | Tailscale (G9) | Containers (G10) | A second mesh VPN (hypothetical) | A file browser (hypothetical) | Assist (G11) |
|---|---|---|---|---|---|
| Extension points | `provider` `network.connectivity`; `section` on `network`; `dashboard.card` | `page` (via Erweiterungen, D-C135); `dashboard.card` | `provider` `network.connectivity`; `section` on `network` | `page` (via Erweiterungen, D-C135); `object.action` on `file`; `provider` `files.source` | `page` reached from "Erweiterungen" (specification 7.2); `object.action` on `alert` and `service`; `settings.section` |
| Capabilities | `host.read:network`, `package.install:tailscale`, `tailscale.read`, `tailscale.control` | `host.read:containers`, `container.read`, `.control`, `.deploy` | `host.read:network`, its own read and control | `files.source` | `ai.context.read`; none that is privileged |
| Host awareness (P10) | An existing daemon is `foreign` until its use is confirmed; a package that Oarfish did not install is never removed | Each engine `absent`, `foreign` or `managed`; no engine socket is opened by the core or the plugin; existing containers are foreign objects | Refused with `host_provider_conflict` when its claim meets another holder, also a foreign one | A share that is already mounted is a foreign object; mounting is not in the MVP (specification 4.3) | Reads facts only after redaction |
| Elements | `status`, `key_value`, `value_copy`, `link_external`, `action`, `progress` | `table`, `key_value`, `output` (Content level), `action` (Change, Extra), `form`, `plan`, `progress` | As Tailscale | `table`, `action`, `link_internal` | `form` with a `secret` field, `key_value`; the conversation view is a candidate for a U2 exception |
| Sandbox profile | `none` | `none`; never the engine socket (R-09, ORB-CNT-006) | `none` | `none` | `egress` |
| Left to the design stop | G9.0: package source and key, operations, status read, login flow, the `tun` probe, the listener on the tailnet (F8), ORB-TS-007 | G10 after ENG0: engine access, the container user (D-C75), operations, templates, the deploy assistant | Its own design stop, post-MVP (specification 4.4) | F1, F2 and a later design stop | G11: providers, redaction, the conversation view |

**No place without an answer is left in the frame,** but four answers are definitions that their own design stops fill: the provider contract `network.connectivity`, the provider contract `files.source`, the listener on a provider's interface (F8) and the two candidates for a U2 exception.

### P9. Build plan for G8

No step builds a Tailscale or container feature or prepares one (AGENT_RULES 6.3). The broker's table holds only the id `probe` in G8; the software table of P10 holds no entry for Tailscale or an engine before G9 and G10. Every step is its own session, pull request and stop point. **Three steps** (D-C121, A1); they replace the six steps of the redraft, and every acceptance criterion of those six is kept in the row that took its scope over.

| Step | Scope | Acceptance criteria | Release | Device |
|---|---|---|---|---|
| G8.1 spike and foundations | **Part A, spike, no product code:** the list of P1 with stub programs, on the Raspberry Pi OS card (systemd 257) and the Ubuntu card (systemd 255); the results become amendment A2. **Part B, foundations, nothing wired into the running service:** the contract in machine form with the test that keeps it equal to [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md); the strict manifest decoder with a fuzz target; the vocabulary tables; the SDK package and the example plugin `probe` (ORB-PLG-010), built and tested in CI | Part A: each line answered by an observation on both cards; the channel candidate chosen; start time, resident and proportional size recorded. A failure stops part A for an owner decision (fallback order of P1); part B does not depend on the channel and goes on. Part B: tests for every refusal (unknown member, schema, contract, platform, capability, a contribution outside the contract's limits); the example manifests decode; a changed limit in the document fails the test | No | Yes, both cards (part A only) |
| G8.2 root side and host inventory | **Root side:** broker registry, the `plugin.*` operations, `plugin` in the request, the policy of P4, ceiling and sandbox profile for `probe`, the emergency switch, the ledger and `host.ledger`, the `host_*` codes with one diagnostic operation that claims and releases a diagnostic object and changes nothing else, `catalogue.json`; the deny-list prefixes. **Host inventory, the part without root:** the inventory of P10 in the core with the fact kinds that need no root and no entry for Tailscale or an engine; `GET /api/v1/host`; a read-only card on the page Gerät; both languages | Tests for each check and its order, each refusal recorded; `TestCatalogueFileEqualsCode`; the unit texts unchanged, or the two-step rule named. Fixture tests per fact kind and per unreadable source; the read recorder shows only allow-listed files; nothing is read without a request; no host name, user name or hardware address in any answer. On the card: the GUI update with the component confirmation; the core unchanged without plugins; the inventory card agrees with the device, and the cost of one read is recorded | Yes, one release with the core and the component set (the owner signs offline) | Yes |
| G8.3 core side and all extension points | **Plugin host:** the channel of G8.1, protocol 1, deadlines, coalesced reads, the cache, the limit of two, failure count, `plugin.stop_all` at start; `/api/v1/plugins`; audit with `plugin`. **UI:** the renderer of the U1 elements; all six extension points (`page`, `dashboard.card`, `section`, `settings.section`, `object.action`, and the provider registry with a diagnostic provider contract; `network.connectivity` and `files.source` stay definitions); the page "Erweiterungen" with the dialog of 7.3 and the host facts. **`probe` as a plugin** exercising each extension point (open question 08). The amendments "as implemented"; [`UI.md`](../UI.md) and [`AUTH.md`](../AUTH.md) | Tests including a crashing, a hanging and a slow plugin with the core still serving and the core page complete; every element with its limits and its accessibility checks; tests per extension point for its limits, its order and the failed, inactive and slow plugin; the three core pages work with a failing section; no entry "Erweiterungen" without an available plugin. On the card: install, approve, activate, every extension point in one browser, crash isolation, deactivate, remove with and without data, emergency switch, a GUI update and a rollback with the plugin; resident sizes against ORB-NFR-002. The G8 exit of specification 14.2 ("Fehlerhaftes Plugin blockiert Core nicht") is met here (class C and class D) | Yes | Yes |

**Why three steps lose no quality.** The acceptance criteria are those of the six steps, unchanged. Every release still gets its check on the reference device. The root side still comes before the core side that uses it, as in TR1. The spike still comes before everything that depends on the channel; the foundations of part B do not, which is why they can share its step. What is saved: three pull requests, two releases and two device sessions. The price is larger pull requests. Each step therefore commits its parts separately, reports its criteria per part, and may stop at the boundary between its parts (in bold above) if one review cannot carry the whole; it never merges a part unreviewed.

**The two-release plan of the first draft** (F10) is replaced: with D1a no release has to go first for the bundle check. If D1 were ever chosen instead, the change of the bundle check would join G8.2, and no plugin file could travel before the release of G8.2 is installed.

### P10. Host awareness

Oarfish is installed on a host that may already run other things: a mesh VPN, a container engine, a web server on a port, another network manager, a firewall, another management tool. **Oarfish observes first, shows what it found, and changes only what it manages or what the person named in a dialog.**

**H1. One read-only host inventory in the core.** A package next to the detection of ADR 0007, with the same rules: typed facts from a closed set of kinds, bounded reads, files only in the core, no program, no generic query, no shell. It never reads `/etc/passwd`, a host name or a hardware address ([`DETECTION.md`](../DETECTION.md#privacy)). **It reads on demand only:** when a page or a dialog asks, and before an action. No timer, no write. An answer is kept in memory for a short time (10 s for file reads, 60 s for root reads, as ADR 0014 S7). Each list is bounded (64 entries per kind).

**H2. The facts, and where each comes from.**

| Fact kind | What | Source in the core (no root) | Root read, only where needed |
|---|---|---|---|
| `unit` | Name, load, active and start mode of the services of the software table | The existing read path (C20) | None |
| `package` | Installed or not, version, kind of installation (`package`, `binary`, `snap`, `unknown`) | A bounded scan of the package database's status file for the names of the software table; existence of the binaries of the table (specification 3.5) | None |
| `package_origin` | Where an installed package comes from: the distribution, a vendor source that the table knows, or unknown | Existence of the source file the table names | The exact origin: part of the plan of OSU1 (ADR 0014 S6) |
| `interface` | Kind beyond C18: `wireguard`, `tun`, `bridge`, `veth`, `vlan` | sysfs: the device type of the interface and the presence of its tun or bridge entries | None |
| `kernel_feature` | For example `tun` (F12) | sysfs and procfs, never `/dev` (C1) | None |
| `network_backend` | Which tool manages the interfaces: NetworkManager, systemd-networkd, dhcpcd, ifupdown, netplan; more than one is reported as such | Unit facts and the existence of their configuration directories | None |
| `resolver` | Who owns name resolution: a local stub, the network manager, a VPN, a plain file | The target of the resolver file's link and the stub detection of ADR 0008 N0 | None |
| `listener` | Listening TCP and UDP ports with family and scope (`loopback`, `all`, `specific`) and whether the owner is root, Oarfish or another user | procfs of the network (**Assumption**: readable in the core's sandbox, as the routes of ADR 0008; checked by G8.2) | The owning unit: one typed read of the class `netread`, State level |
| `route` | Default routes (exists, ADR 0008 N0); routing rules and tables beyond the main one | The existing read | Rules and tables: one typed read of the class `netread` (the core has no `AF_NETLINK`, C1) |
| `firewall_backend` | nftables, ufw, firewalld, a persistent iptables set: present, enabled, active | Unit facts | Whether rules are loaded, without their content: a typed read, built by the first step that needs it |
| `container_engine` | Docker, Podman, containerd: units, socket paths by existence, kind of installation. **Never a connection to a socket** (ORB-CNT-006) | Unit facts and existence | None in G8; engine access is G10's |
| `manager` | Another tool that manages a domain of the host (network, packages, containers, the device as a whole), from a small compiled-in table of unit names | Unit facts | None |

The **software table** is compiled in: per ref the unit names, package names, binaries, socket paths, interface patterns and source files that identify it. An entry is data without commands. G8 builds the mechanism with the generic kinds; the entry for Tailscale comes with G9, the entries for the engines with G10. A fact that cannot be read is `unknown`, never "absent".

**H3. Ownership.** The root side keeps a **ledger** `/var/lib/oarfish-broker/managed.json` (root, 0600, written atomically, only by an operation that made the change): per object its kind, its ref, the operation's correlation ID, the plugin and the time. The core reads it through `host.ledger`. From the ledger and the facts, every host object a plugin deals with has one of these states:

| State | Meaning | What the page says | What Oarfish may do |
|---|---|---|---|
| `absent` | Not on the host | "Nicht installiert" | Offer the installation |
| `foreign` | On the host, not in the ledger | "Bereits vorhanden, nicht von Oarfish eingerichtet" | Show it. Nothing else |
| `in_use` | Foreign, and the person confirmed that Oarfish may operate it | "Bereits vorhanden, wird von Oarfish gesteuert" | The plugin's normal operations (for example connect, disconnect). Never remove, replace, reconfigure its package or its source |
| `managed` | In the ledger and on the host | "Von Oarfish eingerichtet" | Everything the plugin's capabilities allow, removal included |
| `drifted` | In the ledger, but changed outside Oarfish (another version origin, a masked unit, a missing file) | "Von Oarfish eingerichtet, außerhalb geändert" | As `in_use` until the person decides; a missing object drops its entry with a note |

**H4. Rules.**

1. **Observe before acting.** Every operation that creates or changes a host object runs a **preflight** at the root side, in the worker, from its own reading (as the worker of ADR 0014 S6 simulates again). The core's check is for the page; the worker's check is the one that counts.
2. **A foreign setup is never changed, removed, reconfigured or restarted without a dialog that names it.** The dialog names the object, its state and what will happen to it. The confirmation is a Change-level action, audited as `host_use_confirmed`, and recorded in the ledger as `in_use`.
3. **The dialog and the action see the same host.** The dialog's facts have a preflight id (a hash of the facts shown); the action carries it; a different result at the root side is `host_changed`, and nothing happens. The pattern is that of `plan_changed`.
4. **Unknown is not absent.** If a needed fact cannot be read, the action is refused with `host_unknown`.
5. **Refusals are typed:** `host_foreign_present` (an installation meets an existing foreign one), `host_use_not_confirmed`, `host_not_managed` (a removal of something Oarfish did not set up), `host_port_in_use`, `host_provider_conflict`, `host_network_manager_conflict`, `host_firewall_conflict`, `host_changed`, `host_unknown`. Each has one sentence in both languages that names the object and the next step.
6. **Nothing is installed next to itself.** An installation is refused while the same software is present in another kind of installation (a binary, a snap, a container).
7. **A plugin sees only its own part:** the facts for the software refs and domains its manifest names and its capability `host.read:<domain>` covers (domains: `network`, `containers`, `packages`, `listeners`).

**H5. Adoption.** Recommendation (open question 10): **the MVP has observe and use, not adopt.** Use (state `in_use`) lets a plugin operate what is there. Adoption would move a foreign object to `managed`, with removal and source changes; it needs proof that the object is what the table expects (source, key, version, configuration), and a mistake removes something the person set up. It can be added later as one more confirmed action without a change of the model. (Added for Tailscale: [ADR 0016 A3](0016-tailscale-plugin.md#amendment-a3-taking-over-and-removing-an-existing-tailscale), D-C130.)

**H6. Providers and conflicts.** A connectivity provider reports its **claims** in the provider contract (contract 11.1): the interface it owns, the prefixes it routes, and whether it takes the default route, name resolution or firewall rules. The core holds one registry of claims from the active providers **and from the foreign holders the inventory sees** (an existing VPN interface, a default route through a tunnel). Several providers may be active together. A claim that only one can hold (the default route, name resolution) has one holder; a second claim is refused with `host_provider_conflict`, naming the holder. In the MVP no plugin may claim the default route (ORB-TS-007, `network.routes.write` not granted). **Making Oarfish reachable through a provider** needs a listener on the provider's interface and a certificate for its address; ADR 0012 N1 excludes both today (C21, F8). That is a function of the core with its own decision, and input for G9.0.

**H7. How the requirements map.**

| Requirement | Mapping |
|---|---|
| ORB-TS-002 installation, existing installation, version | `absent` is "nicht installiert"; `foreign`, `in_use` and `managed` are "installiert" with their marker; "Update verfügbar" comes from the package plan of OSU1, not from the plugin |
| ORB-TS-003, ORB-ONB-004 source, packages, service changes before the click | The package table of P4 and the facts of H2 in one dialog |
| ORB-TS-008 plugin apart from its package | `package.remove` only for `managed` (`host_not_managed` otherwise) |
| ORB-NET-005 services, routes and firewall effects named | Effects checked against the package table (P3), and the dialog shows the network manager, the firewall backend and the other providers found |
| ORB-NET-003 a change of primary connectivity needs a way back | A provider cannot claim the default route in the MVP (H6) |
| ORB-CNT-001 engines detected independently | One `container_engine` fact per engine, each with its own state; none, one or both |
| ORB-CNT-002 engine origin stays visible | The fact's kind of installation and state are shown with every engine |
| ORB-CNT-006 no loosened socket permissions | The inventory never opens an engine socket; no operation changes a socket's mode or a group (contract section 8) |
| ORB-CNT-011 no engine installed unasked | An engine installation, if G10 offers one, is its own action with the preflight; `host_foreign_present` when an engine of another kind of installation exists |
| ORB-SVC-003 critical services | The table of C19 becomes part of the software table; no second list |
| ORB-NFR-017 foreign daemons apart | P6, resource view |

### P11. External plugins later

Post-MVP (D-C43, specification 4.4: "Signierte externe Plugins und kuratierter Katalog"). Nothing of this is built in G8. **What G8 must not block, and how it does not:**

| Later need | What G8 does today |
|---|---|
| A second source of plugins besides the release | Protocol, manifest and contract do not know where a plugin's program lies (P2). The core's plugin list has a source per entry; today only `embedded` |
| Identity without collisions | The id form `<publisher>.<name>` is reserved; `publisher` is a closed set with one value (P3) |
| A UI without foreign code in the browser | U1 is the default now, so first-party plugins exercise the path external plugins must use (P5). An external plugin never gets a U2 exception |
| Isolation | The process model of P1 is the one external plugins need (C22). A plugin is one static program for `linux/arm64`; the protocol is JSON lines and names no language |
| Ceilings and sandboxes from signed data | Today both are compiled tables in the broker, behind one lookup function. Later a **signed plugin catalogue** can feed the same lookup: an entry names the plugin id, publisher, version and hash, a ceiling as a subset of the capabilities marked as allowed for external plugins, and the **id** of a sandbox profile that is compiled into the broker. A catalogue never carries a sandbox line, an operation, a command or a path. Until a decision exists, no code reads a ceiling from a file; this does not weaken today |
| A key for that catalogue | A new scope `plugins` in the key list, signed by the roots (C10). The scope signs the catalogue only; it never signs root code and never a release. An older helper ignores the entry |
| Operations | An external plugin cannot bring an operation (ADR 0014 S2). It combines capabilities that exist; a new privileged operation is always a component update signed by the component key |
| Installation and update | A helper transaction per plugin artifact (D2 of P2), with its own link and rollback |
| Honesty in the page | The publisher is shown in every dialog and on every contribution of an external plugin; no marketplace (ORB-PLG-009) |
| Memory without a kernel limit | The limit of running plugins (P1) and the deadlines are enforced by the core, not by the plugin |

**"Safe" then means:** reviewed and signed into the catalogue by the owner offline; U1 only; a compiled sandbox profile; a ceiling without root-equivalent capabilities unless a decision says otherwise; host-awareness rules as for every plugin.

## Threats

| # | Threat | Answer | Residual |
|---|---|---|---|
| TG1 | Code execution in a plugin process | Own dynamic uid, compiled-in sandbox, no root socket, the core decides each `call`, no grant in the plugin | It can lie in its answers; they are untrusted (P7) |
| TG2 | Code execution in the core | As ADR 0014 TP1; a plugin operation needs a registry grant, and granting needs the administration mode | A granted operation can be called with the right plugin name (P4) |
| TG3 | A hostile plugin through a stolen release key | It runs only with the broker's sandbox and ceiling (component key) | As a hostile core today |
| TG4 | Hostile data from a daemon or engine | Bounded before parsing, outside the core, shown as text | Wrong but well-formed values |
| TG5 | Plugins take the memory | Soft limit in the program, `TasksMax`, idle exit, at most two processes, deadlines in the core | `MemoryMax=` is not enforced on the reference image (C8) |
| TG6 | A plugin writes the card full | `state.max_bytes`, no cache directory, writes on change only | Enforced by the plugin itself; no quota |
| TG7 | A process poses as a plugin | The core's socket is 0600 in a directory only `oarfish` enters; with K1 the peer must be pid 1 | Assumption until G8.1 |
| TG8 | A rollback meets newer plugin state | Schema number, old file kept, `state_newer` | The plugin is unusable until the next update |
| TG9 | A plugin causes a change while a page only reads | Changing `call`s only inside an action the person started | None known |
| TG10 | A plugin imitates a core dialog to get the password or a confirmation | No plugin script, style or HTML; a closed element set without a password field outside the core's dialog; confirmation dialogs are the core's (contract sections 3, 4, 8) | A misleading sentence in a plugin's own text |
| TG11 | A plugin breaks a foreign setup | State `foreign` by default, the preflight at the root side, typed refusals, the dialog that names the object (P10) | Software the table does not know is not seen; an effect of a package that its table entry does not name |
| TG12 | The host changes between the dialog and the action | The preflight id (H4 rule 3) | The time between the preflight and the change inside one worker |
| TG13 | An external login link leads somewhere else | `https` only, hosts from the plugin's compiled ceiling, shown in full, opened only by the person's click after a confirmation | A hostile page at an allowed host |
| TG14 | The inventory leaks device data | Typed facts, no host name, user name or hardware address, redaction before a model sees any (P7) | Port numbers and unit names are shown to a signed-in person |

## Changes to the specification and other documents

The specification items below were made with D-C121 (specification 0.4.12). The items under "When built" follow with the step that builds them.

- Specification 14.2: the order of the work after SET1 as D-C120 says; the sentence still names the order of D-C101.
- Specification 18.2: [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) as a normative document, once accepted.
- Specification 8.5 and 8.1: first-party plugins in the MVP are separate unprivileged processes started by the broker, delivered with the release, integrated through the contract (P1, P2, P5); a row "Host Inventory" in 8.1.
- Specification 8.2: rows for `/var/lib/oarfish-broker/plugins/`, `/var/lib/oarfish-broker/managed.json`, `/var/lib/private/oarfish-plugin-<id>/`, `/run/oarfish/plugins/` and `/etc/oarfish/no-plugins`.
- Specification 3.5: the host inventory and its rule "observe before acting"; 6.7: ORB-PLG-011 for host awareness (states, the naming dialog, typed refusals) and ORB-PLG-012 for integration through the contract only, no core function replaced.
- Specification 7.3: the installation dialog also shows what the host inventory found.
- Specification 10.2: the new capability names of P4 and the list of capabilities never given to a plugin.
- Specification 11: ORB-NFR-016, the deviation for plugins; ORB-NFR-002 and -017, plugin processes count towards the Oarfish process set, the daemons and engines they manage do not.
- Specification 13.3: the emergency path of P6.
- When built: ADR 0009 (actions, targets, the plugin member), ADR 0011 (B7: `plugin` comes from the request, the policy of P4, the new codes, the deny-list prefixes), ADR 0012 (only if a listener on a provider's interface is decided), ADR 0014 (S2 and TP7 answered; S5 and D-C108 item 31: the generator and `sysusers` are not needed for plugins unless G8.1 falls back to K3; the ledger next to the operations record), [`DETECTION.md`](../DETECTION.md) (the inventory), [`UI.md`](../UI.md) (the renderer and the extension points).

## Not decided here

- The Tailscale operations, the package source, the login flow, the `tun` probe and the listener on the tailnet (G9.0); engine access, the container user, the container operations and the deploy assistant (G10 design stop, after ENG0); Assist's providers, redaction and conversation view (G11); the roots and the content of `files.source` (F1, F2).
- External plugins, their catalogue, its key scope and their installation (post-MVP, P11).
- Adoption of a foreign installation (post-MVP, P10 H5).
- The exact protocol messages, sandbox lines, channel, idle time and limits: G8.1 measures, G8.2 and G8.3 fix them in their amendments. Every limit in the contract is a proposal until then.
- Whether an Ubuntu device may run plugins before G12: G8.1 reports systemd 255; the qualification stays G12's.

## Open questions for the owner

**All twelve were decided on 2026-12-08 as recommended (D-C121, [A1](#amendment-a1-owner-decisions)).** Numbers 01 to 08 are those of the first draft; where a recommendation changed, the row says so. 09 to 12 are new. No question was dropped. GUI-first (G3) and "external plugins are post-MVP" (G4) are not questions: the baseline answers them (ORB-GEN-001, D-C101 item 1, D-C43).

| # | Question | Options | Recommendation | Consequence |
|---|---|---|---|---|
| D-DRAFT-G8-01 | Process model | (a) inside the core process; (b) own process, persistent unit, system user; (b2) transient unit, the plugin listens; (b3) transient unit, dynamic user, one connected socket handed to the plugin | **Changed: (b3)**, at most two plugin processes, idle exit after 120 s; fallback K3, then (a) | Real isolation at no idle memory, no `/etc` write. The spike G8.1 runs first, on both systemd versions |
| D-DRAFT-G8-02 | Who calls the broker for a plugin | The core only; or the plugin directly under its own uid | The core only; **added:** every such request names the plugin | No plugin reaches a root socket or holds a grant. The broker refuses what was never granted; it cannot stop a taken-over core from using a granted operation |
| D-DRAFT-G8-03 | Distribution | D1 files in the bundle; D1a inside the `oarfish` binary as its own process; D2 own artifacts with a scope `plugins` | **Changed: D1a**; D2 with external plugins later | No new bundle shape, no change of the helper's check, no forced order of two releases. Plugin versions follow the core; ORB-NFR-016 is not met for plugins (stated deviation) |
| D-DRAFT-G8-04 | UI | U1 data-driven elements; U2 compiled into the core frontend; U3 plugin scripts | **Changed: U1 as the default; U2 only as an exception listed in the contract; U3 never** | Plugins look native by construction; a plugin's UI changes without a core release once D2 exists; the path for external plugins is exercised from the start. A view the elements cannot express needs a decision |
| D-DRAFT-G8-05 | More capabilities after an update | Keep running with the granted ones, new functions hidden until approved; or deactivate until approved | Keep running | No surprise loss of a working plugin |
| D-DRAFT-G8-06 | Emergency path (13.3) | A root-made file `/etc/oarfish/no-plugins`; a flag in the service unit; deleting the registry by hand | The file | One documented shell step for recovery only; both core and broker honour it |
| D-DRAFT-G8-07 | Data on removal | Deleted by default, with the choice to keep; kept by default, with the choice to delete | Deleted by default | No stored secret stays behind unseen; a system package is never touched |
| D-DRAFT-G8-08 | The example plugin on devices | Ship `probe` as a small diagnostic plugin; a test build with throwaway keys only; no device check before G9 | Ship `probe` | Every extension point and the whole lifecycle are checked on the card before G9; the page "Erweiterungen" then shows one diagnostic entry |
| D-DRAFT-G8-09 (new) | The rules for plugins | Their own file [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md), contract version 1, normative once accepted, changed only with a decision; or rules inside this ADR | The own file, with the six extension points and the element set of version 1 | The rules can be revised without amending the ADR; a test keeps a machine-readable form equal to the file |
| D-DRAFT-G8-10 (new) | Host awareness and adoption | (1) inventory, ledger, the states of P10 with observe and use, no adoption in the MVP; (2) the same with adoption; (3) no inventory, each plugin checks for itself | (1) | Oarfish never changes a foreign setup without a dialog that names it; a package Oarfish did not install is never removed by Oarfish. The inventory is built in G8.2 |
| D-DRAFT-G8-11 (new) | May a plugin replace a core function | No: alternative or extension only, the core version stays reachable and the default; or yes, with a setting | No | A plugin failure never removes a core function; sign-in, administration mode, update, LAN, certificate and security dialogs are never a plugin's |
| D-DRAFT-G8-12 (new) | The path for external plugins | Accept P11 as the direction (reserved id form, U1 only, compiled sandbox profiles, a signed catalogue with a key scope `plugins` later), nothing built; or leave it open | Accept as direction | G8 builds nothing for external plugins and blocks nothing; the catalogue and its key get their own design stop after the MVP |

### Kurzfassung für den Eigentümer (Deutsch)

**Entschieden am 8. Dezember 2026:** Sie haben alle zwölf Empfehlungen angenommen, dazu den Bau in drei statt sechs Schritten (D-C121, A1). Gebaut ist noch nichts.

Es geht um zwölf Entscheidungen zum Erweiterungssystem. Acht Fragen kennen Sie aus dem ersten Entwurf; bei drei davon hat sich die Empfehlung geändert.

1. **Wie läuft ein Plugin? (G8-01, geändert)** Jedes Plugin ist ein eigenes kleines Programm ohne Root-Rechte. Der Broker startet es bei Bedarf; ohne Nutzung kostet es keinen Speicher. Neu: Das Plugin öffnet selbst keine Schnittstelle, sondern bekommt eine fertige Verbindung zum Oarfish-Dienst. Der erste Entwurf hätte auf dem Gerät so nicht funktioniert. Es laufen höchstens zwei Plugins gleichzeitig. Ein Gerätetest (G8.1, Teil A) prüft das zuerst, auf Raspberry Pi OS und auf Ubuntu.
2. **Wer spricht mit dem Broker? (G8-02)** Nur der Oarfish-Dienst. Neu: Er nennt dem Broker immer das Plugin, für das er fragt. Folge: Was Sie nie freigegeben haben, lehnt der Broker ab.
3. **Wie kommt ein Plugin aufs Gerät? (G8-03, geändert)** Die Plugins von Oarfish stecken im normalen Oarfish-Programm, laufen aber als eigener Prozess. Folge: kein neues Paketformat und kein Zwang zu zwei Releases hintereinander. Eigene Plugin-Updates gibt es im MVP nicht.
4. **Wie sieht die Oberfläche aus? (G8-04, geändert)** Ein Plugin beschreibt seine Inhalte mit festen Bausteinen (Statuszeile, Tabelle, Formular, Aktion mit Bestätigung, Fortschritt). Oarfish zeichnet sie mit seinen eigenen Bauteilen. Folge: Plugins sehen aus wie Oarfish und bringen keinen eigenen Code in den Browser. Eigene Ansichten sind nur als benannte Ausnahme möglich.
5. **Neue Berechtigungen nach einem Update (G8-05)** Das Plugin läuft mit den alten Rechten weiter; Neues erscheint erst nach Ihrer Zustimmung.
6. **Notfall ohne Oberfläche (G8-06)** Eine Datei `/etc/oarfish/no-plugins`, als Root angelegt, schaltet alle Plugins ab.
7. **Daten beim Entfernen (G8-07)** Die Daten des Plugins werden standardmäßig gelöscht, auf Wunsch behalten. Systempakete bleiben immer installiert.
8. **Beispiel-Plugin (G8-08)** Ein kleines Diagnose-Plugin „probe“ kommt aufs Gerät, damit alles vor G9 auf dem Gerät geprüft ist.
9. **Regeln für Plugins (G8-09, neu)** Die Regeln stehen in einer eigenen Datei mit Versionsnummer (`PLUGIN_CONTRACT.md`). Sie legt fest, wo ein Plugin etwas beitragen darf: eigene Seite, Abschnitt in einer Oarfish-Seite, Karte im Dashboard, Abschnitt in den Einstellungen, Anbieter für eine Oarfish-Funktion, Aktion an einem Objekt. Folge: Die Regeln lassen sich später ändern, aber nur mit einer Entscheidung.
10. **Was schon auf dem Gerät läuft (G8-10, neu)** Oarfish sieht zuerst nach, was vorhanden ist (zum Beispiel ein schon installiertes Tailscale, eine Container-Engine, eine Firewall, ein belegter Port), und zeigt es an. Oarfish merkt sich, was es selbst eingerichtet hat. Fremdes wird nur angezeigt. Steuern darf Oarfish es erst, wenn Sie es in einem Dialog erlauben, der es beim Namen nennt. Entfernen oder umbauen darf Oarfish Fremdes im MVP nie.
11. **Darf ein Plugin eine Oarfish-Funktion ersetzen? (G8-11, neu)** Nein. Ein Plugin ergänzt oder bietet eine Alternative; die Oarfish-Funktion bleibt erreichbar. Anmeldung, Administrationsmodus, Update und Sicherheitseinstellungen gehören nie einem Plugin.
12. **Plugins von anderen Entwicklern (G8-12, neu)** Erst nach dem MVP. Jetzt wird nichts dafür gebaut, aber der Weg bleibt offen: feste Bausteine statt eigenem Code, feste Schutzprofile, später ein von Ihnen signierter Katalog.

## Amendment A1: owner decisions

Accepted by the owner in chat on 2026-12-08: the recommendations of the report are to be carried out in full, recorded as **D-C121**. The body above already carries the decisions; this amendment says what they are and what they change.

- **Open questions 01 to 12:** each decided as recommended. 01 (b3), at most two plugin processes, idle exit after 120 s, fallback K3 and then (a), each fallback an owner decision. 02 the core is the only caller of the broker, and every request made for a plugin names it. 03 D1a, D2 later with external plugins. 04 U1 as the default, U2 only as an exception listed in the contract, U3 never. 05 a plugin keeps running with the capabilities granted; new ones wait for approval. 06 the file `/etc/oarfish/no-plugins`. 07 plugin data is deleted on removal by default; a system package never. 08 `probe` ships. 09 [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) is a normative document, contract version 1, revision 0. 10 inventory, ledger, observe and use, no adoption in the MVP. 11 no plugin replaces a core function. 12 P11 is the direction for external plugins; nothing is built for them.
- **The build plan in three steps.** The owner asked whether the steps G8.2 to G8.6 could be joined without losing quality. They are joined into G8.1 spike and foundations, G8.2 root side and host inventory, G8.3 core side and all extension points (P9); the criteria are unchanged, the reasons are in P9.
- **The specification** is changed with the decision (0.4.12): 3.5, 6.7 (new ORB-PLG-011 and ORB-PLG-012), 7.3, 8.1, 8.2, 8.5, 10.2, 11 (ORB-NFR-002, -016, -017), 13.3, 14.2 (row G8 and the order of D-C120) and 18.2. The other documents follow with the step that builds what they describe.
- **What stays open** is the list "Not decided here". The channel `OpenFile=` stays an **Assumption** until G8.1 part A; every number of P1, P6, P10 and of the contract stays an estimate until a step measures it.

## Amendment A2: device observation (G8.1)

Part A of G8.1 ran the list of the spike of P1 with throwaway programs, never with product code: a small listener in the role of the core (a socket in its own runtime directory, mode 0600), a starter in the role of the broker (a template unit with the sandbox of `install/oarfish-broker.service`, changed only in name, program and directories) that runs `systemd-run` with an argument list compiled into it per case, and a stub in the role of the plugin. Every object had the prefix `g81-spike-`; the starter and the listener ran as their own units next to the running Oarfish, which was not touched. Afterwards every unit, program, runtime and state directory and failed-unit entry was removed; only journal lines remain. **Device observation**, nothing Verified.

- **Cards.** Raspberry Pi OS: the Raspberry Pi OS Lite 64-bit card of the reference device, systemd 257 (Debian package 257.13), Oarfish `v0.1.0-alpha.20` installed, one session on 2026-12-12. Ubuntu: the Ubuntu Server 24.04.5 card of ADR 0014 A2.5, systemd 255 (package 255.4), Oarfish installed, one session on the same evening. The same programs and units on both cards, with one difference: on Ubuntu the starter's `ExecPaths=` also names the large stub (see A6).
- **Argument list of the stub** (both profiles): `--unit=g81-spike-plugin-probe.service --collect --no-ask-password --service-type=exec`, with `--wait` where the line says so, and the properties of P1: `DynamicUser=yes`, `CapabilityBoundingSet=`, `AmbientCapabilities=`, `NoNewPrivileges=yes`, `ProtectSystem=strict`, `PrivateTmp=yes`, `PrivateDevices=yes`, `ReadOnlyPaths=/run`, `StateDirectory=g81-spike-plugin-probe`, `TasksMax=16`, `ExecPaths=` the stub, and `OpenFile=<socket>:core` for K1; the profile `none` adds `PrivateNetwork=yes` and `IPAddressDeny=any`.

| Line | Raspberry Pi OS (systemd 257) | Ubuntu (systemd 255) | Method |
|---|---|---|---|
| A1 transient unit with `DynamicUser=yes` from the broker's sandbox | **Holds**, both profiles. The starter runs as uid 0 with an empty effective and bounding capability set, `NoNewPrivs` 1 and seccomp mode 2, and `systemd-run` from it is accepted. The stub runs with a dynamic uid, effective, permitted and bounding sets 0, `NoNewPrivs` 1, seccomp mode 2; `/run` and `/etc` are read-only to it, its private `/var/tmp` is writable | **Holds**, both profiles, the same values as on Raspberry Pi OS | `/proc/self/status` read by each program and written to the listener; write attempts by the stub |
| A2 K1 `OpenFile=` | **Works.** `systemd-run` accepts `OpenFile=` as a transient property; the stub gets `LISTEN_FDS=1`, `LISTEN_FDNAMES=core` and descriptor 3, a connected stream socket. The listener's `SO_PEERCRED` shows uid 0, gid 0 and **the pid of the stub itself** (equal to `MainPID` of the unit), not pid 1 as P1 assumed. The stub cannot connect to the socket by its path (permission denied) | **Works**, the same as on Raspberry Pi OS: one connected stream on descriptor 3, the peer uid 0, gid 0 and the stub's own pid (equal to `MainPID`); a connect by path is refused | environment and `fstat`/`getsockopt` in the stub; `SO_PEERCRED` in the listener; `systemctl show -p MainPID` |
| A3 K2 read-only bind | Not run: K1 works (the gate runs K2 only if K1 fails) | Not run: K1 works | |
| A4 state directory across runs, new uid | **Persists**: 200 files written in one run are read in the next. The same unit name gets the same uid again; a different `User=` gets a different uid. Files on disk belong to 65534:65534 (systemd 257 maps the dynamic uid at the mount); no recursive change of owner was seen. Start about 200 to 209 ms either way; 200 sectors (about 100 KiB) written to the card per run, mostly journal, the same for a new and for the same uid; 0 in an idle control of the same length | **Persists**: 200 files read again in the next run, the same uid each run. A different `User=` got **the same uid** as before: systemd 255 reuses the owner of the existing state directory. The files belong to that uid on disk (no mapping at the mount); no recursive change of owner was seen. Written per run, after `sync`: 3,232 sectors (about 1.6 MiB) in the run that wrote the 200 files, 1,264 to 1,352 (about 650 KiB) in each run that only read, the run with the other `User=` included; 0 in an idle control | `stat` of the files below `/var/lib/private`; `/proc/diskstats` before and after each run; `systemctl show` of the unit's uid |
| A5 success and crash leave no failed unit | **Holds.** Exit 0 and a panic (exit 2), each with and without `--wait`: 0 failed units afterwards. With `--wait` the starter gets the exit status and the line "Finished with result: exit-code"; without `--wait` `systemd-run` returns 0 at once. The listener sees the end of the stream in every case | **Holds**, the same as on Raspberry Pi OS: exit 0 and the panic (exit 2) with and without `--wait` leave 0 failed units; with `--wait` the starter gets the status and "Finished with result: success" or "exit-code" | `systemctl --failed`; exit status and output of `systemd-run` in the starter; read of the listener |
| A6 start time, cold and warm | From the starter's call of `systemd-run --wait` to the first line at the listener; cold is a new starter process, warm is a starter that has already started the stub. Small stub: cold median 177 ms (165 to 189, n = 7), warm 170 ms (161 to 214, n = 9). Stub of the size of `oarfish`: cold 179 ms (169 to 194, n = 6), warm 188 ms (174 to 214, n = 9). The whole call of `systemd-run` took about 203 to 228 ms; its peak resident size was 7,696 to 7,840 kB | Small stub: cold median 232 ms (231 to 236, n = 7), warm 239 ms (235 to 246, n = 9). Large stub: cold 245 ms (239 to 250, n = 6), warm 250 ms (247 to 256, n = 9). The whole call took 289 to 321 ms; peak resident size of `systemd-run` 7,168 to 7,424 kB. **First attempt with the large stub failed**: `systemd-run` refused with "Failed to find executable ...: Permission denied", because systemd 255 looks for the program inside the caller's own sandbox, where only the paths of `ExecPaths=` may be executed. With the large stub added to the starter's `ExecPaths=` it ran | clock of the device, read by the starter before the call and by the listener at the first line; `ru_maxrss` of the child in the starter |
| A7 resident and proportional size, limits | Small stub (3,276,960 bytes): resident 3,836 kB median (3,708 to 3,968, n = 16), proportional 1,958 kB (it shares its file with the listener). Stub of the size of `oarfish` (a copy of `cmd/oarfish` with a stub branch, 8,978,592 bytes): resident 7,772 kB median (7,648 to 8,008, n = 15), proportional about equal to resident. `TasksMax=16` gives `pids.max` 16; the 16th thread fails, the program exits 2, no failed unit. A soft limit of 16 MiB set by the program with garbage collection off holds a churn of 256 MiB at a peak of 14,992 kB; a control without limit reaches 53,004 kB with a churn of 48 MiB | Small stub: resident 3,752 kB median (3,732 to 3,912, n = 17), proportional 1,877 kB. Large stub: resident 7,760 kB median (7,672 to 7,864, n = 16), proportional about equal. `TasksMax=16` the same as on Raspberry Pi OS. Soft limit: peak 15,624 kB with a churn of 256 MiB; control without limit 53,008 kB with 48 MiB | `VmRSS`, `VmHWM` of `/proc/self/status` and `Pss` of `/proc/self/smaps_rollup` in the stub; `pids.max` of its cgroup |
| A8 network in the profiles | `egress`: name resolution through the remote name server works, a TCP connection to the internet works, and **a TCP connection to the core's port on 127.0.0.1 works too**. `none`: name resolution and TCP fail with "network is unreachable", the loopback port with a timeout | `egress`: the name server is the local stub resolver on a loopback address; name resolution and TCP to the internet work, and **the core's loopback port is reachable** as on Raspberry Pi OS. `none`: name resolution and a connect by name fail with "operation not permitted", a connect by address with "network is unreachable", the loopback port with a timeout | resolver lookup and TCP dials from the stub, each with a deadline |
| A9 how the unit shows | While it runs: one row "loaded active running" in `systemctl list-units`, described as `[systemd-run]` and the command; `list-unit-files` shows it as `transient`. After its end: no row in either | While it runs: one row "loaded active running"; the description is the command alone, without `[systemd-run]`; `list-unit-files` shows `transient`. After its end: no row | `systemctl list-units` and `list-unit-files` with the unit name |

**Channel: K1** (`OpenFile=`), the first candidate of P1. It works on both cards; K2 and K3 were not needed and were not run.

**Findings for G8.2 and G8.3** (Proposals until the owner decides):

1. The peer of the K1 stream is the plugin's own process with uid 0 (P1 assumed pid 1). The core can still check it: the pid must be the `MainPID` of `oarfish-plugin-<id>.service` and the uid 0. G8.3 checks that and nothing weaker.
2. The profile `egress` reaches the core's loopback port on both cards. The plugin then meets the sign-in like any LAN client and gains nothing that the LAN does not have. A plain `IPAddressDeny=localhost` for `egress` would close the path but would also break name resolution on Ubuntu, where the resolver is a loopback stub; a deny of the core's port alone would not. A decision for G8.2, which compiles the profiles.
3. A nested `RuntimeDirectory=a/b` leaves the parent `a` behind when the unit stops. The core's own directory is not nested; the note is for G8.3.
4. Each start writes to the card, mostly journal: about 100 KiB on Raspberry Pi OS, about 650 KiB on Ubuntu. At the idle exit of 120 s this is small; a plugin that is started often would add up. An estimate for G8.3, not a measurement of a real plugin.
5. On systemd 255 `systemd-run` must be able to execute the plugin's program inside the broker's own sandbox. With D1a the program is the `oarfish` binary, so G8.2 must name it in the broker's `ExecPaths=` (a unit text change with the two-step rule of ADR 0014) or start it through a path the broker may already execute. On systemd 257 this was not needed.
6. On systemd 255 a new `User=` name reuses the uid of an existing state directory, and the files are owned by that uid on disk; on systemd 257 they are mapped at the mount. Neither case changed owners recursively. P1 is not affected; G8.3 should not rely on a new uid per run.
7. Start until the first line is about 170 to 190 ms on Raspberry Pi OS and about 230 to 250 ms on Ubuntu, the same order for a small and a large program; the estimates of P6 can use these.

## Amendment A3: G8.1 part B as implemented

Part B built the foundations of P9 without wiring them into the running service. File and line facts are at the commit of this amendment.

- **Contract in machine form** (`backend/internal/plugin/contract/contract.go`): contract version 1, revision 0 (lines 23 and 24), plugin protocol 1 (line 30), and the tables C-1 to C-8 of [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md). `contract_test.go` parses each table marked "machine-checked" from the document and compares it with the code in both directions, and the version line; `TestChangedDocumentFails` changes the document in eight places and `TestChangedDataFails` changes the code, each must fail.
- **Strict reader** (`backend/internal/plugin/strictjson`): duplicate members, `null`, trailing data, invalid UTF-8 and too deep nesting are refused; numbers are kept as literals, an integer must be written as one.
- **Vocabulary** (`backend/internal/plugin/vocab/vocab.go`): `Product()` (line 119) takes the OS adapters, the board and generic profiles and the detection capabilities from the code that owns them. Capabilities: `system.read`, `service.read`, `network.read`, `host.read:<domain>`, `service.control:<unit>`, `package.install:<ref>` and `package.remove:<ref>`; prefixes that are always refused: `system.power`, `admin.`, `files.`, `os.`, `network.routes.write`. No id of G9 to G11 is in it; the package and software tables are empty.
- **Manifest decoder** (`backend/internal/plugin/manifest`): `Decode` (manifest.go line 122) reads the manifest and both locale files and refuses with one typed code per rule, 55 codes (`AllCodes` in codes.go). `TestRefusals` has at least one case per code and `TestEveryCodeHasATest` fails when one has none; the example manifest of the authoring guide and the example of P3 decode; `FuzzDecode` is in `make fuzz`.
- **SDK** (`backend/internal/plugin/sdk`): the plugin side of protocol 1, marked `draft` in its first line until G8.3. `Serve` (sdk.go line 151) runs one exchange at a time with at most 4 calls, lines of at most 64 KiB, results bounded per point (`answerLimit`, line 325) and the idle exit; `Inherited` (line 111) takes descriptor 3 of K1.
- **Example plugin** `probe` (`backend/internal/plugin/probe`): the manifest of the authoring guide, both locale files, the page view `start` and the card view `card`; tests only.
- **Architecture** (`backend/internal/plugin/architecture/architecture_test.go`): `cmd/oarfish`, the broker, the helper, the worker and `internal/server` import no plugin package (line 69); the plugin packages run no program and import no `net/http`, `plugin` or `unsafe` (line 88). `cmd/oarfish` for linux/arm64 has the same size before and after (8,913,056 bytes, stripped, measured on the development machine; only build-id and VCS fields differ), so the release bundle is unchanged.

**Choices made here and left open** (each can be changed by G8.2 or G8.3, or by a decision):

1. Every member of the manifest is required, an empty list is `[]`; P3 did not say whether a member may be left out.
2. An id with a `.` is refused with its own code (`id_reserved_form`): the form of external ids (P11) is reserved.
3. `removal.keeps_system_packages` must be `true` (open question 07: a system package is never removed).
4. Bounds of the decoder: nesting 6, capabilities 16, packages 8, software 8, contributions 16, entries of a platform list 16, a key of at most 96 characters. Estimates, not taken from the contract.
5. The protocol draft adds a first line `hello` from the plugin (id, protocol, status), which P1 does not name; `provider` requests are not in the draft yet.
6. The SDK builds and checks the elements `text`, `status`, `key_value`, `meter`, `notice`, `empty`, `group` and `link_internal` only; the others of contract section 3 wait for the renderer of G8.3.
7. The example of P3 asks for the platform capability `tun`, which detection does not report; the test decodes it with a test vocabulary that adds it. Whether detection gets `tun` belongs to G9.
8. The status line of [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) still says that nothing of it is built. Changing it needs a decision (contract 13.6), so it is left as it is.

## Amendment A4: G8.2 as implemented

G8.2 built the root side of the plugin system and the host awareness of P10 at the broker and in the core. The owner accepted the choices 1 to 8 of A3 and the twelve recommendations of A1 (D-C123). File facts are at the commit of this amendment. Nothing is Verified.

**Broker (`backend/cmd/oarfish-broker`).**

- **Plugin member and policy.** A request made for a plugin carries the member `plugin` (an id of the form of P3). Only the plugin operations and `service.start`, `service.stop`, `service.restart` accept it; the caller is still the core's uid, and `Caller.Plugin` is taken from the member (ADR 0011 B7 as amended here, open question 02). A capability that only a plugin may hold is refused without the member (`capability_not_granted`); no operation of G8.2 has one (`pluginOnly` holds `package.install` and `package.remove` for G9 to G11).
- **Table.** `pluginTable` in `plugins.go` is compiled in: `probe`, ceiling `system.read`, profile `none`, `arm64`, the OS adapters `raspberry_pi_os`, `ubuntu` and `debian_family`, board `*`. No id of G9 to G11 is in it. `testdata/plugin-table.json` is its readable form (`TestPluginTableFileEqualsCode`); `TestBrokerTableEqualsManifest` in `backend/internal/plugin` compares that file with the vocabulary and the manifest of `probe`, because the broker imports no package of this module.
- **Registry.** `/var/lib/oarfish-broker/plugins/<id>.json`, root 0600, folder root 0700: `schema` 1, `id`, `active`, `granted`, `changed`, `cid`. At most 4 KiB, strict; another schema is refused and never reset (`internal`). Written atomically with `fsync` by the plugin operations only.
- **Operations** (catalogue version 2, `install/catalogue.json`): `plugin.list` (L, session), `plugin.install` and `plugin.grant` (H, admin), `plugin.revoke`, `plugin.activate`, `plugin.deactivate`, `plugin.remove`, `plugin.purge` (M, admin), `plugin.run` (M, core), `plugin.stop` and `plugin.stop_all` (L, core). Their class is `broker`: they run in the broker, never in a worker. A request that changes nothing is `already_in_state`. `plugin.deactivate`, `plugin.remove` and `plugin.purge` stop the plugin's unit first. `plugin.run` is at most 6 in 60 s (`rate_limited`); `plugin.stop_all` passes the emergency switch.
- **Check of P4 and its order** (`checkForPlugin`), for a service operation made for a plugin: the emergency switch (`plugins_disabled`), the table (`plugin_unknown`), the registry installed and active (`plugin_inactive`), the capability granted and inside the ceiling (`capability_not_granted`), the platform (`platform_not_allowed`), the host preflight (a hook; no operation of G8.2 uses it), then the proof (`admin_required`), then the operation's own checks. The first failing check answers; nothing runs before. `TestCheckOrderOfP4` has one case per check and pairs of failing checks. The platform is read from `/etc/os-release` (`ID`, `ID_LIKE`) and `runtime.GOARCH`; the board is not read, so the table names `*`.
- **Emergency switch.** While `/etc/oarfish/no-plugins` exists (any file; one that cannot be checked counts as present), every plugin operation except `plugin.stop_all` and every request with the member `plugin` is `plugins_disabled`, and `status` answers `plugins_disabled: true`. The installer never makes it.
- **Deny list.** The prefixes `oarfish-plugin-` and `oarfish-op-` are on the deny list of the service operations (`unit.go`, copied in `internal/services/classify.go`).
- **New codes** (ADR 0011-current section 8): `plugins_disabled`, `plugin_unknown`, `plugin_inactive`, `capability_not_granted`, `platform_not_allowed` and the nine `host_*` codes of H4 rule 5.
- **Record.** Every line of the operations record has the member `plugin` (`-` for the core); a plugin operation has the target `plugin/<id>`.
- **plugin.run.** `systemd-run` with the list of the plugin's profile, compiled from the table; nothing of a request is in it. The program is the `oarfish` binary with the fixed argument `plugin` and the id (D1a); the plugin mode itself is G8.3. `allowedPluginShape` is the last check. A unit that runs is `already_in_state`; a refusal of `systemd-run` (for example the core's socket is missing) is `job_failed`.

Profile `none` of `probe`:

```plugin-argv none probe
--unit=oarfish-plugin-probe.service
--collect
--no-ask-password
--service-type=exec
--property=DynamicUser=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=NoNewPrivileges=yes
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ReadOnlyPaths=/run
--property=StateDirectory=oarfish-plugin-probe
--property=TasksMax=16
--property=NoExecPaths=/
--property=ExecPaths=/opt/oarfish/current/oarfish
--property=OpenFile=/run/oarfish/plugins/probe.sock:core
--property=PrivateNetwork=yes
--property=IPAddressDeny=any
--
/opt/oarfish/current/oarfish
plugin
probe
```

Profile `egress`, compiled and tested, reached by no plugin of the table (see the stop point 2 below):

```plugin-argv egress probe
--unit=oarfish-plugin-probe.service
--collect
--no-ask-password
--service-type=exec
--property=DynamicUser=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=NoNewPrivileges=yes
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ReadOnlyPaths=/run
--property=StateDirectory=oarfish-plugin-probe
--property=TasksMax=16
--property=NoExecPaths=/
--property=ExecPaths=/opt/oarfish/current/oarfish
--property=OpenFile=/run/oarfish/plugins/probe.sock:core
--
/opt/oarfish/current/oarfish
plugin
probe
```

**plugin.purge** deletes the plugin's data. The broker may not write below `/var/lib/private`, and root without capabilities may not enter the directory of a dynamic user. So the purge runs as a transient unit of the same name, the same dynamic user and the same state directory, without network and without the core's socket, and `find` empties the directory without following a link and without leaving its file system. The directory itself stays, empty; systemd removes it only with `systemctl clean`, which would need a unit file. With `--wait` the broker gets the exit status. Where no state directory exists, nothing starts.

```plugin-purge probe
--unit=oarfish-plugin-probe.service
--collect
--no-ask-password
--service-type=exec
--wait
--property=DynamicUser=yes
--property=CapabilityBoundingSet=
--property=AmbientCapabilities=
--property=NoNewPrivileges=yes
--property=ProtectSystem=strict
--property=PrivateTmp=yes
--property=PrivateDevices=yes
--property=ReadOnlyPaths=/run
--property=StateDirectory=oarfish-plugin-probe
--property=TasksMax=16
--property=ExecPaths=/usr/bin/find
--property=PrivateNetwork=yes
--property=IPAddressDeny=any
--
/usr/bin/find
-H
/var/lib/oarfish-plugin-probe
-xdev
-mindepth
1
-delete
```

`TestPluginArgvMatchesTheADR` compares the three blocks with the code.

**Ledger and host preflight (P10 H3, H4).**

- **Ledger** `/var/lib/oarfish-broker/managed.json`, root 0600: `schema` 1 and `entries`, at most 64 rows and 32 KiB; a row is `kind`, `ref`, `state` (`managed` or `in_use`), `cid`, `plugin` (`-` for the core) and `time`. Strict; a missing file is an empty ledger, a broken one is never reset. Only an operation that made a change writes it. G8.2 knows one object, the diagnostic object (`diagnostic`/`probe`).
- **host.ledger** (class `broker`, L, session) answers the rows.
- **States and transitions** (`hostState`, `hostTransitions` in `ledger.go`): `absent`, `foreign`, `in_use`, `managed`, `drifted`. Foreign to managed (adoption) is not in the table (H5; added later by [ADR 0016 A3](0016-tailscale-plugin.md#amendment-a3-taking-over-and-removing-an-existing-tailscale), D-C130). Only a confirmed use leads to `in_use`.
- **host.probe** (class `hostread`, worker version `worker-2`, L, session): a diagnostic operation that runs the preflight of H4 on the diagnostic object. Its presence is the marker file `/run/oarfish-host-probe`, which nothing of Oarfish makes; a folder or a link there is `unknown`. Members `action` (`claim` or `release`) and `preflight`, the id of H4 rule 3: SHA-256 of `oarfish-preflight-1`, kind, ref and state, each followed by a line feed, as 64 lowercase hexadecimal digits. The broker locks the ledger, tells the worker whether the object is managed, and writes the change after the worker allowed it. A different preflight id is `host_changed`; unknown facts are `host_unknown` (unknown is not absent); a foreign object at a claim is `host_foreign_present`; a release of what is not managed is `host_not_managed`. The vector of the state `absent` is `565906efbce335142b9e1665d7407261e279fe0d766069d101d930d55f5af5fa`; the worker's tests and the core's host package hold it.

**Host inventory in the core (P10 H1, H2; `backend/internal/host`).**

- **Kinds.** `unit`, `package`, `interface`, `kernel_feature`, `network_backend`, `resolver`, `listener`, `route`, `firewall_backend`, `container_engine`, `manager`, in this order; the same list as the audit's host kinds, held by `TestKindsAreTheAuditKinds`. What each reads is in [`DETECTION.md`](../DETECTION.md#host-inventory-g82). Files only, from a compiled-in allow list; unit facts through the read path of the service list. A unit that the list does not name is looked up among the unit files in `/etc`, `/run`, `/usr/lib` and `/lib` below `systemd/system` before it is called absent: while the unit-file states are still being read, a unit that is installed but not loaded is not in the list (seen on the Ubuntu card, where a disabled `nftables` showed as absent before this was added).
- **Unknown is not absent.** A source that cannot be read makes its kind `unknown` with no facts; one unreadable listener table makes the whole kind unknown.
- **On demand.** No read at start, no timer, no write. A kind is kept for 10 s; one read per kind at a time, and every asker who waits gets the same answer. The kinds of one inventory are read side by side, so the three unit kinds wait for one list read. Root reads (60 s) are not built in G8.2.
- **Bounds.** At most 64 facts per kind (`truncated`); the largest possible answer of `GET /api/v1/host` stays below 256 KiB (`TestHostAnswerIsBounded`).
- **Software table.** `host.Product` is empty: no entry for Tailscale or an engine before G9 and G10. The mechanism is tested with visibly fake refs. The tables of network backends (NetworkManager, systemd-networkd, dhcpcd, ifupdown, Netplan), firewall backends (nftables, UFW, firewalld, iptables with saved rules) and managers (Cockpit, Webmin, PackageKit, unattended-upgrades, snapd) are generic.
- **Filter and preflight id.** `host.ForPlugin` keeps the kinds of a granted `host.read:<domain>` and, of `unit`, `package` and `container_engine`, only the plugin's own refs; `host.PreflightID` is the id of H4 rule 3 with the same vector as the worker. Neither has a caller before G8.3.
- **Route and page.** `GET /api/v1/host` (session, GET only, `no-store`, `503 host_unavailable` without the inventory, 8 s per answer). The Gerät page has the read-only card "Host" ([`UI.md`](../UI.md#host-card-on-the-gerät-page-g82)).
- **Tests.** Fixture facts per kind, closed words, unknown per unreadable source, the read recorder (only allow-listed paths; nothing read without a request), privacy (a host name, a user name, a hardware address and a name server in the fixture never reach the answer), the bound of 64, cache and coalescing, the filter. Fuzz: `FuzzParseSockets`, `FuzzParseDpkgStatus`, and for the broker `FuzzDecodeLedger`, `FuzzDecodeRegistry`, all in `make fuzz`.

**Device observations (class D, 2026-12-13).** Ubuntu Server 24.04 (systemd 255) with `v0.1.0-alpha.15` installed, and Raspberry Pi OS Lite 64-bit (systemd 257) with `v0.1.0-alpha.20`. Throwaway units with the prefix `g82-`, removed afterwards; the running Oarfish was not touched. A dynamic user's state directory leaves the link `/var/lib/<name>` behind when only the private directory is removed; it was removed by hand.

- **Broker unit on Ubuntu (A2 finding 5).** On the Ubuntu card (systemd 255), a throwaway unit with the `[Service]` text of `install/oarfish-broker.service` (only `Description=` and `ExecStart=` changed) ran `/usr/bin/systemd-run` for `/opt/oarfish/current/oarfish -version` with the properties of the profile `none` (without `OpenFile=`, as no core socket existed). systemd-run was **not refused**: the transient unit started, printed the version and ended with status 0. The broker unit has no `ExecPaths=` and needs none, because `/opt` is not mounted `noexec` (in G8.1 the program was below `/run`, which is). No unit change is made; the stop point of the step did not arise.
- **Listeners readable in the core's sandbox.** A throwaway unit with the `[Service]` text of `install/oarfish.service` (user `oarfish`, its own state, cache and runtime directories, and `ExecPaths=` for the measuring program below `/run`) read the inventory with the package's code. Ubuntu: `/proc/net/tcp`, `tcp6`, `udp` and `udp6` were readable; 9 listeners with family, port, scope and owner, which agree with `ss -lntu` on the card (the two loopback addresses of the stub resolver are one fact per port and family). Raspberry Pi OS: Raspberry Pi OS (systemd 257): readable as well; 12 listeners, which agree with `ss -lntu` on the card (6 TCP and 6 UDP), among them the core's port on loopback and on the LAN address, both with the owner `oarfish`. The same throwaway broker unit ran the program there too.
- **The inventory against the card's own commands (Ubuntu).** Network backends: systemd-networkd active, Netplan configuration present, the others absent (`systemctl is-active`, `is-enabled`, `ls`). Firewall: UFW active, nftables inactive, firewalld and iptables with saved rules absent. Managers: unattended-upgrades and snapd active, PackageKit inactive, Cockpit and Webmin absent. Kernel features: all five not loaded (`lsmod`; the kernel has them as modules). Resolver: systemd-resolved (`readlink /etc/resolv.conf`). Route: IPv4 default present, no IPv6 default. Raspberry Pi OS: NetworkManager active, systemd-networkd inactive, Netplan and the NetworkManager configuration present, dhcpcd and ifupdown absent; nftables inactive, the other firewalls absent; no manager installed; `tun` and `nf_tables` loaded, the others not (`/sys/module`); one virtual interface of the kind `tun`; the resolver a plain file (two `nameserver` lines); a default route for IPv4 and IPv6 (`ip route`). Each agrees with the card's own commands.
- **Cost of one read.** Measured with the inventory code in the core's sandbox, three reads 11 s apart in one process (resident size `VmRSS`). Ubuntu: 4.1 s for the first read, of which about 4 s is the service list's wait for the unit-file states (`filesGrace`); 2.1 s and 0.1 s for the next two; the process grew from 4.7 MiB to 5.4 MiB after the first read and 7.0 MiB after the third. Raspberry Pi OS: 2.5 s for the first read, 0.09 s and 0.08 s for the next two; the process grew from 4.6 MiB to 5.6 MiB after the first read and 7.1 MiB after the third. The service's own resident size before and after one read on the device is measured after the release (see the report of the step).

**Open points.**

- **The network of `egress` (A2 finding 2; owner decision before G11, D-C123 item 3).** Observed: on both cards a process with the profile `egress` reaches the core's loopback port. On Ubuntu the resolver is a loopback stub (`127.0.0.53`). Tried on the Ubuntu card with a throwaway unit and a dynamic user: without a rule, name resolution, the internet and the core's port all work; with `IPAddressDeny=localhost` all three fail; with `IPAddressDeny=localhost` and `IPAddressAllow=127.0.0.53/32`, name resolution and the internet work and the core's port is blocked. Raspberry Pi OS (the resolver is a name server in the network): with `IPAddressDeny=localhost` alone, name resolution and the internet work and the core's loopback port is blocked; the core's LAN listener on port 8484 is still reached. Options:
  1. `IPAddressDeny=localhost` plus `IPAddressAllow=` for the stub address where the card has one. Closes the loopback path. It does not close the core's LAN listener (TR1), which a plugin with network can reach like any device in the home network, and the stub address must be known when the profile is compiled (it is fixed for systemd-resolved, but another resolver may use another address).
  2. Accept the path: a plugin on the core's port is a client like a LAN client; it has no session and meets the sign-in, the CSRF and the origin checks. Nothing to compile.
  3. Option 1 and, in addition, the core refuses a connection whose peer is a plugin's unit (a check on the socket's peer, possible for loopback only). More code in the core for a path that option 2 already guards.
  **Recommendation:** option 2 for G11, with the sentence in the threat list, because option 1 does not close the LAN path and the sign-in is the guard either way; option 1 can be added later without a contract change. Not decided here.
- **`ExecPaths=` of a plugin.** Without `NoExecPaths=` the line `ExecPaths=` of P1 has no effect; it is kept as P1 says and as the workers do (ADR 0014 A4). Whether a plugin unit should get `NoExecPaths=/` is a question for G8.3, which starts the first plugin.
- **The first read** of the inventory waits up to 4 s for the unit-file states when no page has read them before; the card shows its loading state meanwhile.
- **Not built:** root reads (owner of a listener, rules and tables), `package_origin`, adoption, a listener on a provider's interface, the core side of the emergency switch, every caller of the filter, of `plugin.run` and of `host.probe` in the product (G8.3 and later).

**Assumptions of P10 and A2 answered.** The listener tables are readable in the core's sandbox (Ubuntu yes; Raspberry Pi OS yes). The broker needs no `ExecPaths=` to start the `oarfish` binary on systemd 255 (yes, above).

## Amendment A5: G8.3 as implemented

G8.3 built the core side of the plugin system: the plugin host in the service, protocol 1 as built, the plugin mode of the `oarfish` binary with `probe`, the routes `/api/v1/plugins`, the renderer, the six extension points and the page "Erweiterungen". The owner's choices are D-C124. File facts are at the commit of this amendment. Nothing is Verified; the device checks of the G8.3 release and of its results release are recorded below as they are made.

**Plugin host (`backend/internal/pluginhost`).**

- **Channel (P1, K1).** The core creates `/run/oarfish/plugins/` (0700, owner the service user, inside its own runtime directory and not nested through `RuntimeDirectory=`, A2 finding 3) and one socket `<id>.sock` (0600) per start, before it asks the broker for `plugin.run`. It accepts one connection per start; then the listener is closed and its path removed (a stale path of a former start is removed before the next).
- **Peer check (A2 finding 1, D-C124 item 1a).** The peer must have uid 0 and the pid that is `MainPID` of `oarfish-plugin-<id>.service`. The `MainPID` is read with a third fixed shape of the services package, `systemctl show --no-pager --property=MainPID -- oarfish-plugin-<id>.service`, for plugin units only ([ADR 0011-current](0011-current.md) R1 has a pointer line). Any other peer is closed and counted as a failure. `peer_linux.go` reads `SO_PEERCRED`; on another system the check refuses every peer.
- **Deadlines (P6).** From `plugin.run` to the first line `hello` 3 s; `plugin.run` itself 10 s; a page view 5 s, every other point 3 s; an action 10 s. On a deadline the core closes the stream, asks for `plugin.stop` and counts a failure.
- **Failures.** Three in 10 minutes set the plugin to `failed`; it is not started again until "Erneut versuchen" (the route `manage` with `retry`, which clears the core's count and needs no administration mode because it changes nothing on the root side) or a restart of the core. A failure is audited as `plugin_failed`, aggregated, with the member `plugin`. The parts of a failed plugin stay in their places and show the error state with a link to the page "Erweiterungen" (contract section 6); the route `GET /api/v1/plugins` lists their contributions for that.
- **Lifecycle.** At most two plugin processes; a third start stops the one idle longest, and when both are busy the request is answered `plugins_busy`. The idle exit after 120 s is the SDK's; the core keeps no timer for it. At its start the core sends `plugin.stop_all` and reads the broker's status and registry once, in its own goroutine; it starts no plugin and waits for none.
- **States (P6).** Computed in the core from the registry (`plugin.list`), the manifest, the platform and the broker's catalogue: `unavailable` (not for this device; not listed), `available`, `installed`, `active`, `needs_approval` (an updated manifest asks for more than was granted; open question 05: it keeps running with the granted ones), `incompatible` (the manifest or contract does not fit, or the running broker's catalogue lacks an operation the capabilities need), `failed`. The page reads the registry at most every 10 s.
- **Emergency switch (P6, core side).** When the broker's `status` says `plugins_disabled`, or the broker cannot be reached, the core starts nothing and the routes answer `plugins_unavailable`; the page says "Erweiterungen sind abgeschaltet" or that they cannot be reached. Fail closed. While the switch is set, no plugin part and no plugin page is shown on another page (a correction after the device check, below).
- **Coalescing and cache.** One read per plugin, operation and argument set at a time; every waiting asker gets the same answer. The minimum ages of contract C-7 (page 5 s, section, settings section and provider 10 s, card 60 s). A card is served from its last answer up to 180 s, then shown with "Veraltet". An action drops what the core holds of that plugin. No read without a viewer.
- **Calls.** By name from a compiled-in table (`Config.Calls`); the core checks the capability the call needs against the granted ones before anything else runs. Check order: unknown call (`unknown_call`), a changing call outside an action (`not_in_action`), arguments (`bad_request`), capability (`capability_not_granted`), the limit of 1 privileged call (`call_limit`), then the call. A fifth call or a call out of sequence ends the session. The answer is an object of at most 48 KiB. G8.3 has one call, `system.summary` (capability `system.read`), the share of the memory in use read from `/proc/meminfo`; it changes nothing.
- **Untrusted input.** Every line is decoded with `strictjson`; an answer is checked as a whole against contract table C-4 and the per-point rules (`contract.DecodeAnswer`): an unknown element or member, a key that is not in both locale files of the plugin, a notice of more than two sentences, a `link_external` host that is not in the plugin's host list, or a broken limit makes it invalid as a whole. Nothing of a plugin's raw error reaches a page, a log line or the audit.
- **Architecture.** `TestServiceDoesNotImportPluginCode`: the service path (`cmd/oarfish` without `plugin.go`, `internal/server`, `internal/pluginhost`) may import only `contract`, `strictjson`, `vocab` and `manifest` of the plugin packages; `plugin.go` imports `sdk` and `probe`; the broker, the helper and the worker import no plugin package; the host imports no `os/exec`, `net/http`, `plugin`, `unsafe` or `server`. Positive controls are in the test.

**Protocol 1 as built (D-C124 item 5).** Changes against the draft of G8.1:

1. `hello` has `plugin` and `protocol` only; the member `status` (`draft`) is gone.
2. `view` carries `args`: `object` and `ref` for the view of an object action, which is a view at the point `page`; `cursor` for the next part of a page view.
3. `action` carries `point`, where the person started it. An action is accepted only if the plugin offered it in an answer at that point (at most 64 offers per plugin are kept), with its fixed arguments and the fields of its form; a field value is checked against its kind and validators.
4. `provider` requests are built: `cid`, `contract`, `request`, `args`; the result carries `data`, which the core checks per contract and version (`diagnostic.probe` v1: `state` and `version`, at most 16 KiB).
5. A `result` with another `cid`, a line that is not JSON or over the limit, an unknown message type, a call out of sequence or a fifth call ends the session. A well-formed answer that breaks the contract counts a failure and keeps the session. `ok: false` with a code is a refusal of the plugin: the core shows its own error state and counts no failure.
6. The SDK builds and checks all 16 elements of C-4 and loses its draft mark; `PLUGIN_AUTHORING.md` section 4 has the messages.

**Plugin mode and `probe`.** `oarfish plugin <id>` takes descriptor 3 (`sdk.Inherited`) and runs the plugin of that id from the compiled-in map; nothing of the service starts in that mode; an unknown id or a missing stream ends it with a fixed line on standard error. `probe` (0.2.0, ceiling `system.read`) contributes each extension point once: its page `start` with a second view `elements`, a section on Gerät, a dashboard card, a settings section with a form that stores one name in `$STATE_DIRECTORY/label` (atomically, only on a change, within `state.max_bytes` 4096), the provider `diagnostic.probe`, and object actions on `service` and `network.interface` that open a view with the object's reference. It shows 14 of the 16 elements on a device; `link_external` and `progress` are tested in class C only (D-C124 item 2a): its host list is empty, and the read path of `progress` comes with G9.0. No fault-injection switch exists in the product.

**Routes and audit (`backend/internal/server/plugins.go`).** `GET /api/v1/plugins` (`fresh=1` reads the registry), `GET /api/v1/plugins/detail`, `GET /api/v1/plugins/view`, `POST /api/v1/plugins/manage`, `POST /api/v1/plugins/action`; session for every route, CSRF and origin for the POST routes, the administration mode for every operation that reaches the broker and for an action of a plugin that can reach a changing call; bounded queries and bodies; `no-store`. The details are in [`AUTH.md`](../AUTH.md#plugin-routes-g83). Audit with the target `plugin/<id>` and the member `plugin`: `plugin_installed`, `plugin_approved`, `plugin_activated`, `plugin_deactivated`, `plugin_removed`, and `plugin_data_deleted` for a removal with the data (the default; open question 07), `plugin_failed` aggregated. A refused request of these routes has the new fixed target `plugins`. `plugin_revoked` and `host_use_confirmed` have no caller in this step (`probe` revokes nothing and has no host object).

**Frontend.** The renderer is one chunk loaded on first use (`components/plugin/lazy`); the initial frontend does not contain it. The six extension points, the page "Erweiterungen" (a menu entry only while a plugin fits the device; flat menu since D-C135) and the install dialog of specification 7.3 with the host facts are described in [`UI.md`](../UI.md). No new token, no new shell.

**Broker.** `NoExecPaths=/` is in the argument list of `plugin.run` (the A4 blocks show it) with `ExecPaths=` naming the one program, checked on both cards. Not in `plugin.purge`: see the device observations below (D-C124 item 2). No unit file in `install/` changed.

**Device observations (class D, 2026-12-13).**

- **`NoExecPaths=/` (D-C124 item 2), Raspberry Pi OS card (systemd 257).** Throwaway transient units with the prefix `g83-`, removed afterwards; the running Oarfish was not touched. With the plugin unit's properties, `NoExecPaths=/` and `ExecPaths=/opt/oarfish/current/oarfish`, the statically linked `oarfish` ran (`-version`, status 0). Control: the same unit with `/bin/sh` as program failed with status 203/EXEC. The purge unit's shape with `NoExecPaths=/` and `ExecPaths=/usr/bin/find` failed with 203/EXEC; the journal said that executing `/usr/bin/find` was not permitted: `find` is dynamically linked, and its loader and libraries below `/usr/lib` are not in `ExecPaths=`. With `ExecPaths=/usr/bin/find /usr/lib` it ran. The purge unit therefore stays as G8.2 shipped it: the owner chose this at stop point 2 of the step (D-C124 item 2), against adding `/usr/lib` to `ExecPaths=` (which would leave the lock almost without effect) and against a purge by the static `oarfish` binary (an open point, below).
- **`NoExecPaths=/`, Ubuntu card (systemd 255, 2026-12-14).** The same throwaway units with the prefix `g83-`, removed afterwards; the running Oarfish was not touched. The plugin unit's properties with `NoExecPaths=/` and `ExecPaths=/opt/oarfish/current/oarfish` ran the statically linked `oarfish` (`-version`, status 0); the control with `/bin/sh` failed with 203/EXEC. The purge unit's shape as released (without `NoExecPaths=`) emptied a state directory that a run had filled (files and a folder; nothing left); with `NoExecPaths=/` it failed with 203/EXEC as on Raspberry Pi OS. No failed unit was left on either card.
- The checks of the release (install, extension points, crash isolation, idle exit, peer check, resident sizes, card writes of one start) follow in the results pull request.

**Device results of the first release (class D, 2026-12-14, Raspberry Pi OS card, systemd 257, `v0.1.0-alpha.22`).** The owner worked the GUI in a browser on another computer over HTTPS in the home network; the agent read the pages in the same browser and checked the device over SSH with reads only, except for the crash and emergency-switch checks the owner allowed for this step. The Ubuntu card follows with the second release (owner decision of 2026-12-14).

- **Update.** From `v0.1.0-alpha.21` on the update page, with the second confirmation for the privileged parts (the owner's report); the helper's phases ended `committed`, the broker on the card has the hash of component set 3. No installer run. The entry `update_finished` for the release was written when the update page was next opened, with the correlation id of `update_started`, as for the releases before.
- **Install, approve, activate.** The install dialog showed the permission `system.read` with its reason, no packages, no changes to the system and the host facts. The registry of the broker then had `probe` active with `system.read` granted; the audit has `plugin_installed` and `plugin_activated` with `plugin` set. The plugin ran as a transient unit `oarfish-plugin-probe.service` under a dynamic uid. The channel of K1 (`OpenFile=`) and the peer check worked with the product code.
- **Every extension point, in one browser.** The page `start` answered and "Erweiterung fragen" gave the plugin's answer; the page `elements` showed the 14 elements marked for the device, `link_external` and `progress` as tested only; the dashboard card; the section on Gerät; the settings form refused a name with a space with the core's text and saved a valid one into `label` of the plugin's state directory; the object action on a service (Aktivität) and on a network interface (Netzwerk) opened its dialog with that object; the provider `diagnostic.probe` gave the self-test on the page "Erweiterungen".
- **Idle exit.** The unit ended about 120 s after the last request ("Deactivated successfully"); no failed unit.
- **Resident sizes (ORB-NFR-002).** `probe` 9.9 to 10.0 MB, the service 18.2 to 18.8 MB while plugin parts were shown, the broker 4.9 to 6.9 MB: together below 36 MB, against the 80 MB of ORB-NFR-002 and the estimate of F5.
- **Card writes (A2 finding 4).** 144 and 248 sectors (about 72 and 124 KiB) for one start of the plugin each; a control without a start, 0 over 20 s.
- **A hanging plugin.** The plugin's process was stopped with `SIGSTOP` three times while its page was open. Each request ran into the deadline of 5 s; the core closed the stream and stopped the unit itself; the page showed the core's error text, and Dashboard and Gerät kept working. After the third time the page "Erweiterungen" showed `failed` ("dreimal in 10 Minuten") with 3 failures; the audit had one `plugin_failed` aggregated with the count 3. "Erneut versuchen" without the administration mode set the count to 0 and the plugin answered again. No failed unit was left.
- **A crashing plugin.** `SIGKILL` of the idle plugin process: the next request started it again and it answered; a crash with no request open counted no failure.
- **Peer check.** A process as root connected to the plugin's socket in the short time of a start, before the plugin did. The core sent it nothing (0 bytes), closed it, stopped the unit and counted one failure (`plugin_failed`); the page showed the error state. The socket existed only during the start: the test program tried 7,670 times before it found it.
- **Emergency switch.** With `/etc/oarfish/no-plugins` made as root, the page "Erweiterungen" said "Erweiterungen sind abgeschaltet" and offered no change. The file was removed again and the page was as before.
- **Deactivate and remove.** Deactivate, activate again, then remove with the data: the audit has `plugin_deactivated`, `plugin_activated`, `plugin_removed` and `plugin_data_deleted`; the registry was empty, the plugin's state directory was empty (the empty directory stays, as documented), no plugin unit was left. The purge unit as G8.2 shipped it (D-C124 item 2) did this on the card. Removal without the data, after a new install: `plugin_removed` without `plugin_data_deleted`, the registry empty, the state directory not touched (its time unchanged). It was empty already, so that the data are kept was not seen with data in it; class C covers that.
- **Not run on the device.** The GUI update with `probe` active, the rollback with `probe` and the Ubuntu card: see the second release below.

**Corrections after the device check.** Found on the card and corrected in the results pull request; the component set did not change (the hash of its build equals set 3):

- The parts of a failed plugin and its navigation entry disappeared, against contract section 6. `GET /api/v1/plugins` now lists the contributions of a failed plugin, and the renderer shows their error state with the link to the page "Erweiterungen".
- While the emergency switch was set, the parts of an active plugin showed an error state, against [`INSTALL.md`](../INSTALL.md) ("no plugin part is shown on another page"). The renderer now shows none while the list says `disabled`.
- `plugin_failed` had no member `plugin`; it has now.
- The install dialog named the operating systems by their ids (`raspberry_pi_os`); it uses the core's names now.
- An object action whose label names the plugin had the plugin's name twice ("… (Erweiterung …)"); the core adds the name only when the label does not have it.
- Not changed: the action of `probe` appears on each of about 90 services of the list (it conforms to contract 2.6; a matter for VR1).

**Second release (`v0.1.0-alpha.23`, 2026-12-14).** Made from the results pull request with the corrections above; the component set of its merge commit, built twice, is set 3 unchanged (`ffff466c…3820`), and the published release verifies anonymously with set 3. On the Raspberry Pi OS card the GUI update from `v0.1.0-alpha.22` ended `committed` (class D); `probe` was not installed at the time, so this is not the update with an active plugin. The core logged once that it could not acknowledge the helper's last result (`cancelled`): the core writes `update_finished` and acknowledges the result when the update page reads the helper's status, with the context of that request; a request the browser cancels leaves the acknowledgement to the next read. This also explains why `update_finished` of `v0.1.0-alpha.22` appeared only when the update page was next opened. The owner decided on 2026-12-14 that the GUI update with `probe` active, the rollback with `probe` in class T (with the device test kit of G6.10, which the owner names first and the agent reads and describes before anything runs) and the Ubuntu card come with the next release that the device receives.

**A finding of the CI fuzz test (2026-12-14).** `FuzzReadRequest` of `oarfish-worker` found a request file that the worker accepts although it names a member twice in different case (`class` and `ClAss`): `encoding/json` matches member names without regard to case and takes a repeated member. The file is written only by the broker as root into a folder no one else can reach, and its values must still pass every check, so this is a gap in the strict form, not an open door. The worker is part of the component set, so the correction waits for the next release that needs a new set (owner decision of 2026-12-14); a re-run of the job passed. **Closed in the release of component set 4 (D-C127):** the worker checks the top level of the request itself (one object, only the known member names, each exactly as written and at most once, nothing after it), as the broker's reader does; `strictjson` is not imported, because the root-side programs import no plugin package (`TestServiceDoesNotImportPluginCode`) and the worker is standard library only. The case-variant duplicate is a fixed test and a seed of `FuzzReadRequest`.

**Answered points of A2 and A4.** A2 finding 1: checked as proposed (uid 0 and `MainPID`). A2 finding 3: the socket directory is the core's own and not nested. A4 "`ExecPaths=` of a plugin": the plugin unit gets `NoExecPaths=/`. A4 "Not built": the core side of the emergency switch and the callers of the filter and of `plugin.run` exist now; `host.probe` still has no caller in the product.

**Release of component set 4 (`v0.1.0-alpha.24`, D-C127).** Published on 2026-12-18 from commit `af90929ea25b0620a06fd01ea737f21de2425769`, set hash `32ad3ab1b7739fb288ed5259434607b632ee19d34fe2cdc4041a2979d06375c8`; the anonymous download verified. Against `v0.1.0-alpha.23` only `oarfish-worker` differs among the compared files.

**The GUI update with `probe` active (2026-12-18, Raspberry Pi OS card, class D).** Before: `v0.1.0-alpha.23`, `probe` installed and active with `system.read` granted, one value saved in its settings section (a state file of 6 bytes). The update from the update page to `v0.1.0-alpha.24` asked for the second confirmation and ended `committed` (the helper's phases `staging`, `staged`, `c_switching`, `c_switched`, `c_verified`, `c_committed`, `switching`, `verifying`, `committed`; audit `update_started` and `update_finished`, both `success`). The installed `oarfish-worker`, `oarfish-broker` and helper have the digests of set 4; `/healthz` reports the new version; 0 failed units. The new core sent `plugin.stop_all` at its start; `probe` was started again 13 seconds later by a `plugin.run` after the next sign-in, on demand. Its registry entry, the granted capability and its state file (same digest and time) are unchanged; `NoExecPaths=/` is in effect on the running unit. The unit had already ended by its idle exit before the update began, so the run shows that the state survives an update, not that a running process is stopped by one.

**Not run (owner decisions of 2026-12-18, D-C128).** The rollback with `probe` installed (class T): not run; the device test kit is older than the signed key list and component set of ADR 0013 and would have to be adapted first. The rollback that leaves new components installed was observed earlier without a plugin ([`UPDATE.md`](../UPDATE.md#phase-6-class-t), F31). That a rollback with `probe` keeps its grant and state is expected from the design (the switch of `current` does not touch the registry or the state directory) and is **not verified**. The extensions on Ubuntu Server: postponed, to be checked later on a Raspberry Pi 5; no time is set. Nothing becomes Verified; the reference device stays Compatible.

**Open points.** A purge by the static `oarfish` binary (a purge mode that empties the state directory without following a link and without leaving it), which would let the purge unit carry `NoExecPaths=/` too; not built, no step owns it yet. The extensions on Ubuntu Server, on a Raspberry Pi 5 (D-C128). The rollback with `probe` in class T: not planned; no step owns it. The acknowledgement of the helper's result with the context of the page's request: a small core change, no step owns it yet. The limits of contract section 12 as measured values in the contract (the card showed the deadline of a page view and the resident sizes above). The root side's host list for `link_external` and the read path of `progress`: G9.0. The network of `egress`: before G11 (D-C123 item 3).

## Amendment A6: G9.1 and G9.2 as implemented

**A6 (2026-12-18).** The first plugin that is a product, `tailscale`, is built. Its facts are in [ADR 0016 A2](0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented). What changes here:

- The manifest example of P3 carries `package.remove:tailscale`: a removal needs its own capability.
- The hosts a `link_external` of a plugin may name are a list of the broker's table and reach the core with `plugin.list` (`link_hosts`), not through the manifest.
- The control buttons of the plugin's section are drawn and worded by the core, not sent by the plugin as `action` elements. The plugin's process takes part in no change and never sees the login address.
- The confirmation "Verwendung bestätigen" of a foreign installation (P10 H3) is the catalogue operation `tailscale.use`.

## Amendment A7: flat menu, plugin pages via Erweiterungen (NAV1, D-C135)

- **Status:** accepted with D-C135. Facts, not a new design.
- **Changed rule.** The text above says that a plugin page sits "in Workload" or in the navigation group System and has an entry of its own. Since D-C135 the main menu is flat and has core pages only. A plugin's page keeps its address `#/x/<id>/<view>` but has no entry: it is reached with the link "Öffnen" in the plugin's row on the page Erweiterungen, which is the current entry while the page is shown, and the page has a link back. Apps (G10) is the one planned exception and is not built.
- **Unchanged.** The manifest still carries `group` and the core still validates it ([`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) 2.1); it places nothing now. The contract's core page names (`device`, `update`) are API vocabulary and stay; a `link_internal` to them goes to `#/hardware` and `#/settings/update`. No backend, manifest or broker change.
- **Not verified on a device.** Class C only.

## Amendment A8: diagnostic plugins are not offered (D-C151)

- **Status:** accepted with D-C151.
- **Changed rule.** `probe` proved the plugin system; since there are product plugins it has no purpose for a person. The plugin host does not list a plugin of the core's list of diagnostic plugins ([`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) 11.3), answers it as unknown, and refuses to install it. This also takes it out of the first start.
- **Installed by an earlier version.** The broker's registry says so; then the plugin is shown and works as before, and can be switched off and removed. After the removal it is gone from the page. Data kept at the removal (at most 4 KiB) stays in its folder.
- **Unchanged.** The manifest, the plugin mode, the broker's table and the worker: no file of the component set changes. The automated tests use `probe` as before. A device check of the extension points now uses a product plugin.
- **Not verified on a device.** Class C only.

## Amendment A9: the confirmation dialog is short (D-C154)

- **Status:** accepted with D-C154.
- **Changed rule.** P4 lists what the installation dialog shows. It still shows all of it, in two parts: first one plain sentence per capability, after an update only for the capabilities that are not granted yet; then "Details", closed at first, with everything else and the capability ids. A change of packages, services or the network is always in the first part ([`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) rule "Never hide").
- **Where.** A plugin in the state `needs_approval` keeps its parts in their places and runs with the granted capabilities, as open question 05 decided. Before, only the page Apps stayed and the parts of other plugins disappeared. Its page and its sections say that a confirmation is needed and open the dialog there.
- **Unchanged.** What the core sends to the broker, and the proof of the administration mode.
- **Not verified on a device.** Class C only.

## Amendment A10: Files as a plugin (D-C158)

- **Status:** accepted with D-C158 when the pull request is merged.
- **Changed rule.** P4 kept `files.*` away from every plugin. Now the plugin `files` of the core has the capabilities `files.read`, `files.write` and `files.shares`, and `backup` has `files.shares`. The broker's table (P7) is the ceiling: no other plugin can get them. `files.source` stays forbidden until a design stop fills it.
- **Operations.** Every operation of a file or a share belongs to one of the three capabilities. The broker checks the emergency switch, the state of the plugin, its granted capabilities and the platform after the proof of the person and before anything is started. The proof of ADR 0014 stays: a plugin adds a condition and replaces none.
- **The member `plugin`** names the plugin a request is made for. For these operations it may be absent and then means `files`, so that a service from before this change, after a step back to it, works while the plugin is active.
- **A page of the core.** The page is `#/files` and is compiled into the core (contract table C-8). No plugin process runs for it.
- **Not verified on a device.** Class C only.
