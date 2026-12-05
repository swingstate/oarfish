# ADR 0015: The plugin system: one unprivileged process per plugin, started by the broker, shipped in the release, checked at the root side

- Status: **Proposed** (design stop G8.0, D-C120). The owner decides the open questions at the end; nothing here is a decision until then.
- Rests on D-C09, D-C10, D-C13, D-C43, D-C75, D-C87 item 12, D-C101 items 1 and 2, D-C105 to D-C108 and D-C120; on [ADR 0004](0004-plugin-boundaries.md), [ADR 0009](0009-local-access-control-and-audit.md), [ADR 0010](0010-current.md), [ADR 0011](0011-current.md), [ADR 0012](0012-lan-access-https.md), [ADR 0013](0013-release-keys.md) and [ADR 0014](0014-privileged-system-service.md).
- Written against: `main` at commit `f8752fd4e6e1767740454b4e205b9271e7ec598e` (merge of PR #94), release `v0.1.0-alpha.20`.
- Documents only. No code, unit, installer or workflow is changed, no device was touched, and nothing is Verified.

Labels as in [ADR 0012](0012-lan-access-https.md#how-to-read-this-adr): **Fact** (code or an accepted document says so), **Device observation** (seen on the reference device, with its source), **Measured on the Mac** (a build here, not the target), **Estimate**, **Assumption** (to be checked, with the step that checks it), **Proposal** (this ADR, open until the owner decides).

## Context

| # | Statement | Source |
|---|---|---|
| C1 | The core runs as the user `oarfish` with an empty capability set, `ProtectSystem=strict`, `/run` read-only and `AF_UNIX`, `AF_INET`, `AF_INET6` only | **Fact** `install/oarfish.service` |
| C2 | The broker is the only door for root operations besides the update helper. It accepts the uid `oarfish` only (`SO_PEERCRED`); its policy is the constant `corePolicy`, the hook of ADR 0011 B7 for the capability check of G8 | **Fact** [ADR 0011 current](0011-current.md) sections 3, 4.1, 9; `backend/cmd/oarfish-broker/policy.go` |
| C3 | Operations are compiled code; `catalogue.json` describes them and travels in the component set; workers are transient units that the broker starts with `systemd-run` and a compiled-in argument list per class; reading workers run with `DynamicUser=yes` where they can | **Fact** ADR 0014 S1, S2; ADR 0011 current 4.4 |
| C4 | The component key (offline) signs root code; the release key (in GitHub) signs only the unprivileged part. The key list has the scopes `release` and `components`; an unknown scope makes only its entry unusable, so a later scope can be added | **Fact** ADR 0013 R1, R2 |
| C5 | The helper is the only process that changes `/opt/oarfish`; `current` switches atomically and rolls back. The bundle check accepts regular files from an allow-list of exact names and refuses a directory below the top level | **Fact** [ADR 0010 current](0010-current.md) sections 1, 5; `backend/internal/relverify/tar.go:75-104` |
| C6 | The accepted documents require that a plugin process does not run as `oarfish` and cannot reach the broker or helper socket; the capability check is a boundary only then | **Fact** ADR 0010 T10, ADR 0011 B7, B8 (socket note), TB6, ADR 0014 S2, TP7 |
| C7 | D-C108 moved the unit generator and the `sysusers` step to G8, with a spike; ADR 0014 S5 shows the `setup` worker class as the way a component update adds a persistent unit or a system user | **Fact** D-C108, ADR 0014 S5 |
| C8 | The frontend is embedded in the binary; `frontend/src/routes.ts` is the one list of pages; every answer carries `Content-Security-Policy: default-src 'self'; frame-ancestors 'none'`; all texts are in the locale files in German and English | **Fact** `backend/internal/server/server.go:257`, [`UI.md`](../UI.md) |
| C9 | The audit line has the field `plugin`, always empty; the `Event` type has no plugin member | **Fact** `backend/internal/audit/audit.go:324-337`, ADR 0009 E7, ADR 0011 K10 |
| C10 | The core: `VmRSS` 8,480 kB after five idle minutes (`v0.1.0-alpha.4`); `VmHWM` 33,552 kB (32.8 MiB) after the pages Netzwerk and Speicher were open (`v0.1.0-alpha.16`). A small Go test program: `VmRSS` 5,792 kB after its work. The device has 415 MiB usable | **Device observation** [`DASHBOARD.md`](../DASHBOARD.md) verification status, [ADR 0008](0008-dashboard-metrics.md) "N1 and ST1 device result", [`AUTH.md`](../AUTH.md) measurements |
| C11 | Stripped `linux/arm64` builds (Go 1.27.3, `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`): `oarfish` 9,240,736 bytes, `oarfish-broker` 3,670,176, `oarfish-worker` 2,556,064, `oarfish-update-helper` 6,160,544, and a minimal Go program that serves one JSON line on a Unix socket 3,014,816. The bundle of `v0.1.0-alpha.20` is 8,863,156 bytes against the budget of 35,000,000 | **Measured on the Mac**; release asset size |
| C12 | `MemoryMax=` is not enforced on the reference image; the soft limit in the program and `TasksMax=` are what hold | **Fact** ADR 0011 current 9, ADR 0014 S1 |
| C13 | Specification 8.5: in the MVP plugins are first-party bundles with a manifest, frontend contributions and backend modules; privileged actions go through core and broker; process or WASM isolation is the later target for external plugins | **Fact** specification 8.5 |
| C14 | Navigation entries appear only when the function exists; "Erweiterungen" sits in the group System, "Apps" (containers) in Workload, Tailscale contributes to Network | **Fact** specification 7.2 |

## Requirements this design serves

| Requirement | Where |
|---|---|
| ORB-PLG-001 manifest with ID, version, API compatibility, permissions, platforms, dependencies | P2, P3 |
| ORB-PLG-002, ORB-ONB-004, ORB-NET-005 declared capabilities, approval, network effects named | P3, P4 |
| ORB-PLG-003 navigation, dashboard, views, workflows | P5 |
| ORB-PLG-004, -006, -008, ORB-TS-008, ORB-TS-010 lifecycle in the GUI, isolation, atomic update and rollback, plugin apart from its package | P6 |
| ORB-PLG-005, D-C43 no unchecked third-party code; external plugins disabled | P1, P2 |
| ORB-PLG-007, ORB-GEN-004 platforms and detected capabilities | P3 |
| ORB-PLG-009 no marketplace | P2, P5 |
| ORB-PLG-010 SDK, schema and example plugin | P3, P9 |
| ORB-SEC-003 the broker checks board and plugin capabilities | P4 |
| ORB-SEC-006, ORB-SEC-007, ORB-SEC-012 audit, no secrets, no generic executor, Assist never root | P4, P7, P8 |
| ORB-GEN-005, specification 4.2 the core starts without any plugin | P1, P6 |
| ORB-NFR-001, -002, -007, -008, -009, -016, -017 memory, no runtime, write load, separate updates | P1, P2, P6 |
| Specification 13.3 start without plugins, emergency path | P6 |

## Decisions proposed

### P1. Process model

| | (a) compiled into the core | (b) own binary, persistent units, own system user | (b2) own binary, transient unit started by the broker | (c) hybrid: logic in the core, separate process only where needed |
|---|---|---|---|---|
| What runs | Plugin packages inside `oarfish`, switched on and off | `oarfish-plugin-<id>` with a socket and a service unit in `/etc/systemd/system`, a user made by `sysusers` | `oarfish-plugin-<id>` as `oarfish-plugin-<id>.service`, started by a broker operation with a compiled-in `systemd-run` list, `DynamicUser=yes` | (a) for Tailscale and containers, (b2) for Assist |
| Memory, idle | No extra process; **Estimate** +1 to 3 MB resident per plugin in use | **Estimate** 5 to 10 MB per running plugin; 0 with socket activation and idle exit | As (b) with idle exit: 0 while not used | As (a), plus (b2) for Assist |
| Memory, worst case | Core `VmHWM` 32.8 MiB (C10) plus the plugins' share | **Estimate** core 33 MB + broker (up to its 40 MiB soft limit during one hash, a few MB otherwise) + 2 plugins × 10 MB ≈ 55 to 60 MB, under the 80 MB of ORB-NFR-002 | Same | Lower than (b) |
| Binary | **Estimate** +0.5 to 1.5 MB in `oarfish` | **Measured on the Mac** about 3 MB of runtime per binary (C11) plus the plugin code | Same | Mixed |
| CPU | Shared with the core | 0 when exited; **Estimate** 0.2 to 1 s to start on the Zero 2 W (not measured) | Same | Mixed |
| Isolation | None: same uid, a panic or leak hits the core; the broker cannot tell plugin from core (C6) | Own uid, own sandbox, own crash | Own dynamic uid, sandbox compiled into the broker | None for the two plugins that read untrusted daemon and engine data |
| ORB-SEC-003 | A formality | Real | Real (P4) | Formality for two plugins |
| ORB-PLG-006 | Recover per request only; a hang or leak cannot be isolated | systemd ends it, the core goes on | Same | Mixed |
| Update and rollback | With the core | With its artifact (P2) | With its artifact (P2) | Mixed |
| Root-level work | None | Files in `/etc`, a system user: the `setup` class or the generator, with the D-C108 spike | None beyond a broker operation; no file in `/etc`, no user | (b2) for one plugin |
| Runtime on the device | None | None | None: Go static binaries and the systemd that is required anyway | None |

**Recommendation: (b2).** One static Go binary per plugin, unprivileged, run as a transient unit that the broker starts (`plugin.run`, P4) with a sandbox compiled into the broker per plugin id: `DynamicUser=yes`, empty capability set, `NoNewPrivileges`, `ProtectSystem=strict`, `PrivateTmp`, `PrivateDevices`, `PrivateNetwork=yes` and `IPAddressDeny=any` unless the plugin's ceiling needs the network (only Assist), `StateDirectory=oarfish-plugin-<id>`, `RuntimeDirectory=oarfish-plugin-<id>`, `TasksMax=16`, and a Go soft memory limit set by the program (C12). The plugin serves one Unix socket in its runtime directory, checks that the peer is the uid `oarfish`, and exits after an idle time (proposal: 5 minutes without a request). **The core is its only client, and the plugin has no path to any root socket**: everything it needs from the system it asks the core for (P4). A plugin works only on a request of the core; it has no timer and no background work, so it costs nothing while no page uses it.

- **Why not (a):** it fails C6, makes ORB-SEC-003 a formality, and puts the parsing of container and daemon output into the process that faces the LAN.
- **Why not (b):** the same isolation, but it needs root writes to `/etc` and a system user, which (b2) avoids; it stays the fallback if the spike of G8.1 fails. With (b2), D-C108's generator and `sysusers` step are not needed for plugins; the `setup` class of ADR 0014 S5 stays the path for a later step that needs a stable uid (for example the container user, open until the G10 design stop).
- **Why not (c):** it saves memory exactly where isolation matters most.
- **Protocol (Proposal; G8.4 fixes it):** plugin protocol 1, one exchange per connection, JSON lines, strict decoding. The core sends one request (`view` or `action`, a name, typed arguments, the correlation ID). The plugin may send up to 16 `call` lines (a core read or a catalogue operation by name with typed arguments), each answered by the core, and ends with one `result`. Lines of at most 64 KiB, an answer of at most 256 KiB, a deadline of 10 s for a view; a long operation runs as a broker worker and the plugin returns its correlation ID.
- **Assumptions for the spike G8.1** (systemd 257 on the Raspberry Pi OS card; 255 stays open as in ADR 0014 S5): a transient service with `DynamicUser=yes` keeps its state directory across runs and gets the same uid back; its runtime directory is reachable by the core under `ReadOnlyPaths=/run`; only root can create `/run/oarfish-plugin-<id>`; idle exit and `--collect` clean up; start time and resident size of a stub.

### P2. Distribution and trust

| | D1 in the release bundle | D2 own signed artifact per plugin | D3 own tarball, same release |
|---|---|---|---|
| Where | Next to `oarfish` in the bundle, as flat names `oarfish-plugin-<id>` and `oarfish-plugin-<id>.manifest.json` (C5 refuses subdirectories) | A GitHub Release per plugin version in the same repository, fetched anonymously (D-C13) | An extra asset of the core release, downloaded on install |
| Key | Release key, through `checksums.txt` | A new scope `plugins` in the key list (ADR 0013 R2) | Release key |
| Verification on the device | The helper, as part of the release | A new helper transaction: verify, stage below `/opt/oarfish/plugins/<id>/<version>/`, switch a link per plugin | The helper, plus a download of each installed plugin before every core switch |
| Version | Equal to the core | Own; compatibility by `plugin_protocol` | Equal to the core |
| Rollback | With `current` | Own link and health check | With `current`, if the plugin was downloaded |
| ORB-NFR-016 (SOLL) | Not met for plugins: stated deviation | Met | Not met |
| Cost | **Estimate** +1.5 to 2.5 MB compressed per plugin in every download, 3 to 5 MB on the card per kept release | Helper transactions, a workflow path, a key scope, owner signing per plugin release, a compatibility matrix | Most moving parts of the three |

**Recommendation: D1 for the MVP; D2 later, together with external plugins.** The plugin binary is unprivileged code, which the release key may sign (C4): what it may do is fixed by the sandbox and the capability ceiling in the broker, which the component key signs. A stolen release key could ship a hostile plugin, as it could ship a hostile core today; it gains no root by it. A plugin's version is the release version; the core still checks `manifest_schema` and `plugin_protocol` and refuses what it does not know (fail closed), and checks that the running broker names every operation the plugin's capabilities need (ADR 0014 S2), so a component rollback hides the plugin instead of breaking it. **External plugins stay disabled** (ORB-PLG-005, D-C43): the core reads manifests only from the release directory, the broker starts only ids of its compiled-in list, and there is no upload path. ORB-NFR-016 is a SOLL; the deviation for plugins is listed under the proposed specification changes.

### P3. Manifest

- **Form.** JSON, at most 16 KiB, `manifest_schema` 1. **Strict:** an unknown or duplicate member, wrong letter case, `null` or data after the object make the manifest invalid; the plugin is then shown as not usable with the reason, and the core goes on. Strict, unlike the release manifest (ADR 0010 U4), because this file drives the permission dialog: an ignored member could be a permission nobody was shown.
- **Schema versioning.** An integer. The core knows a closed set of schemas (at first `{1}`); another number is `incompatible` with the reason `manifest_schema`. Every change, also an additive one, raises it.
- **Members.** `id` (`^[a-z][a-z0-9]{1,23}$`, equal to the file name and in the broker's compiled-in list); `version`; `publisher` (closed set; only `first_party` is accepted); `name_key`, `summary_key` (keys of the core's locale files, P5); `api` with `plugin_protocol_min` and `plugin_protocol_max`; `platforms` with `arch`, `os_adapters` (ids of the OS adapters), `boards` (profile ids or `*`) and `requires` (ids of detected capabilities, [`DETECTION.md`](../DETECTION.md)); `capabilities`, each an id of the vocabulary of P4 with a `reason_key`; `system_packages`, each a `ref` of the compiled-in package table (P4) and `need` (`required` or `optional`); `plugins` (dependencies on other plugins, empty in the MVP); `effects` (closed set: `network_interface`, `outbound_connections`, `inbound_connections`, `routes`, `firewall`, `dns`, `system_service`, `root_equivalent`); `contributions`, each a `slot` and a `view` (P5); `state.max_bytes`; `removal.keeps_system_packages`.
- **What the manifest is not.** It is a request, not an authority. Package sources, package names, operations and sandboxes never come from it; they are compiled into the broker and the worker. The dialog texts for effects and packages come from the core, not from the plugin.

Example for Tailscale (content is G9.0's; the capability `tun` is not detected today and would be added by G9):

```json
{
  "manifest_schema": 1,
  "id": "tailscale",
  "version": "0.1.0",
  "publisher": "first_party",
  "name_key": "plg.tailscale.name",
  "summary_key": "plg.tailscale.summary",
  "api": { "plugin_protocol_min": 1, "plugin_protocol_max": 1 },
  "platforms": { "arch": ["arm64"], "os_adapters": ["raspberry_pi_os", "ubuntu"], "boards": ["*"], "requires": ["systemd", "tun"] },
  "capabilities": [
    { "id": "network.read", "reason_key": "plg.tailscale.why.network_read" },
    { "id": "package.install:tailscale", "reason_key": "plg.tailscale.why.package" },
    { "id": "service.control:tailscaled.service", "reason_key": "plg.tailscale.why.service" },
    { "id": "tailscale.read", "reason_key": "plg.tailscale.why.read" },
    { "id": "tailscale.control", "reason_key": "plg.tailscale.why.control" }
  ],
  "system_packages": [{ "ref": "tailscale", "need": "required" }],
  "plugins": [],
  "effects": ["network_interface", "outbound_connections", "system_service"],
  "contributions": [
    { "slot": "network.section", "view": "tailscale.status" },
    { "slot": "dashboard.card", "view": "tailscale.card" }
  ],
  "state": { "max_bytes": 65536 },
  "removal": { "keeps_system_packages": true }
}
```

Example for containers (engine access, the engine refs and whether an engine installation exists at all are the G10 design stop's, D-C75, ORB-CNT-011):

```json
{
  "manifest_schema": 1,
  "id": "containers",
  "version": "0.1.0",
  "publisher": "first_party",
  "name_key": "plg.containers.name",
  "summary_key": "plg.containers.summary",
  "api": { "plugin_protocol_min": 1, "plugin_protocol_max": 1 },
  "platforms": { "arch": ["arm64"], "os_adapters": ["raspberry_pi_os", "ubuntu", "debian_family"], "boards": ["*"], "requires": ["systemd", "cgroup_v2"] },
  "capabilities": [
    { "id": "system.read", "reason_key": "plg.containers.why.system_read" },
    { "id": "container.read", "reason_key": "plg.containers.why.read" },
    { "id": "container.control", "reason_key": "plg.containers.why.control" },
    { "id": "container.deploy", "reason_key": "plg.containers.why.deploy" }
  ],
  "system_packages": [{ "ref": "docker", "need": "optional" }, { "ref": "podman", "need": "optional" }],
  "plugins": [],
  "effects": ["root_equivalent", "inbound_connections", "outbound_connections", "system_service"],
  "contributions": [
    { "slot": "nav.workload", "view": "containers.apps" },
    { "slot": "dashboard.card", "view": "containers.card" }
  ],
  "state": { "max_bytes": 262144 },
  "removal": { "keeps_system_packages": true }
}
```

### P4. Capabilities and the privileged side

**Vocabulary (closed, compiled into the core and the broker; a new id is code and, for a privileged one, a component update).** The names of specification 10.2, plus the ones marked new:

| Kind | Capability | Checked in | Maps to |
|---|---|---|---|
| Core data | `system.read`, `service.read`, `network.read`, `ai.context.read` (G11, redacted) | the core | core reads; no root |
| Privileged | `service.control:<unit>` | the core | `service.start`, `.stop`, `.restart` with that unit (the core may run these itself, see below) |
| Privileged | `package.install:<ref>`, `package.remove:<ref>` (new) | the broker | the package operations of the class `packages` with that ref |
| Privileged | `tailscale.read`, `tailscale.control` (new) | the broker | the operations of G9.0 |
| Privileged | `container.read`, `container.control`, `container.deploy` (new) | the broker | the operations of the G10 design stop |
| Not granted in the MVP | `network.routes.write` | the broker | none (ORB-TS-007 is KANN) |
| Never for a plugin | `system.power`, `admin.*`, the Oarfish update, `files.*`, `os.*` | | |

**Each operation needs exactly one capability** (D-C87 item 12). The table operation → capability → owning plugin id is compiled into the broker.

**Who calls the broker: the core, always** (open question 02). A plugin asks the core with a `call`; the core checks it and calls the broker with its own uid, as today. The plugin never sees the grant of the administration mode: the core adds the session's grant itself. **A plugin can cause a change only inside an action the person started** (a `POST` with CSRF); during a view the core refuses every changing `call` (`not_in_action`).

**The check at the privileged side (ORB-SEC-003).** For every operation that belongs to a plugin capability, the broker checks, before any lookup and in this order: the peer is the core (unchanged); the emergency switch is absent (P6); the registry file `/var/lib/oarfish-broker/plugins/<id>.json` (root, 0600) says the plugin is installed and active and the capability granted; the capability is within the **ceiling** compiled into the broker for that id; the board and OS allow the operation (a package ref names its OS adapters; the worker checks `/etc/os-release` and the architecture again, as ADR 0014 S6 does for the group `system`); then the proof of ADR 0014 S3. New codes: `plugins_disabled`, `plugin_inactive`, `capability_not_granted`, `platform_not_allowed`. So even a core that is taken over cannot run a plugin operation that the person never granted; to grant one it needs the administration mode, as for every other root action (ADR 0014 TP1). **Stated limit:** for `service.control:<unit>` the broker cannot tell a plugin's request from the core's own, because the core may run service operations itself (Activity page); that capability is checked in the core only and adds nothing the core does not already have.

**Approval.** The installation dialog (specification 7.3) shows purpose and publisher, platforms, each capability with its reason, the system packages with their source (from the compiled-in table), the effects with what they mean for services, routes and firewall (ORB-NET-005), and the removal and recovery behaviour. The person confirms in the administration mode; the core calls `plugin.install` with the id and the capabilities shown; the broker refuses anything outside the ceiling and writes the registry. A **wider** manifest after an update is not granted by itself (open question 05). A grant that the current manifest no longer declares is shown and can be revoked.

**Levels of ADR 0014 S3.** Plugin status and lists: State (session). Install, activate, deactivate, approve, remove, delete data: Change (administration mode and one dialog). Plugin operations: the level of the operation (reading content as root, for example container logs: Content; a change: Change; a root-equivalent deployment: Extra).

**New broker operations (G8).** `plugin.install`, `plugin.grant`, `plugin.revoke`, `plugin.activate`, `plugin.deactivate`, `plugin.remove`, `plugin.purge` (Change, with a grant); `plugin.run`, `plugin.stop`, `plugin.stop_all` (proof: the core; `plugin.run` only for an installed and active plugin, rate-limited). Arguments: a plugin id of the compiled-in list and, for install and grant, capability ids of the vocabulary; nothing else.

**Package installation for a plugin (the pattern G9 needs; the Tailscale operations themselves are G9.0's).** It fits the catalogue: a worker of the class `packages` (ADR 0014 S1) installs from a **compiled-in package table**: per ref and OS adapter the source, its signing key, the package names and the services the package brings. The request names the ref only; no package name, source, key or URL comes from a request, a manifest or a plugin (ADR 0014 S4, "Never in the catalogue"). The capability `package.install:<ref>` is granted at the plugin's installation, but the package installation is its own confirmed action with its own dialog (ORB-TS-003). The worker records root-side that Oarfish installed the package, so that removal is offered only for such packages and never as part of removing the plugin (ORB-TS-008). One package operation device-wide, shared with OSU1 (ADR 0014 S6). Whether the operation is named `package.install` with a ref or `tailscale.install` (ADR 0014 S4), and where the source file and the key go, is G9.0's.

**Audit.** The service stays the only writer (ADR 0009 E7). New actions `plugin_installed`, `plugin_approved`, `plugin_revoked`, `plugin_activated`, `plugin_deactivated`, `plugin_removed`, `plugin_data_deleted`, `plugin_failed` (aggregated, no user); target `plugin/<id>`. A change made for a plugin is audited under its operation's action and target with `plugin` set to the id. `Event` gets a plugin member (C9). The broker's operations record (ADR 0014 S10) gets the target `plugin/<id>` for the lifecycle operations.

### P5. UI contributions

| | U1 data-driven views | U2 first-party views compiled into the core frontend | U3 plugin-shipped bundles |
|---|---|---|---|
| How | The plugin answers in a closed schema of elements (status list, key-value card, table, action with dialog, typed form, progress); the core renders them | Svelte views in the core frontend, one lazily loaded chunk per plugin, shown only when the plugin is active and its manifest names the contribution | Each plugin brings its own scripts, loaded at run time |
| CSP | Unchanged | Unchanged | Same origin: allowed by `'self'`, but the plugin's script then has the person's full session and CSRF token, so the isolation of P1 is gone. A separate origin needs another port, another certificate on the LAN and `frame-src`: rejected |
| Feels native (7.3), design system (R-14), accessibility | Limited to the elements | Full | Up to each plugin |
| Update | Independent of the core | With the core | Independent |
| Initial bundle (ORB-NFR-006) | Small renderer | Unchanged: plugin chunks are not initial | Unchanged |

**Recommendation: U2**, because it fits D1 and gives native pages without plugin scripts in the browser. Navigation: `routes.ts` entries get an optional plugin id and appear only when `GET /api/v1/plugins` reports that plugin active; slots are a closed set (`nav.workload`, `nav.system`, `network.section`, `dashboard.card`); a `view` the frontend does not know is ignored and reported. Texts are in the core's locale files with the prefix `plg.<id>.`, both languages. Data from a plugin is shown as text, never as HTML, and bounded. The page "Erweiterungen" appears only when at least one plugin is available on this device (7.2). If the owner chooses D2, U2 no longer fits, and U1 is the way; U1 is also the path for external plugins later.

### P6. Lifecycle

| State | Meaning |
|---|---|
| `unavailable` | Not in this release, or the platform does not fit; the reason is shown |
| `available` | Can be installed |
| `installed` | In the registry, not active |
| `active` | Can be started on demand |
| `needs_approval` | The manifest declares capabilities that are not granted; runs with the granted ones (open question 05) |
| `incompatible` | Unknown `manifest_schema` or `plugin_protocol`, or the broker does not name a needed operation |
| `failed` | Failed three times within 10 minutes; not started again until the person clicks "Erneut versuchen" or the core restarts |

- **Install, activate, deactivate, remove** from the page "Erweiterungen", each a broker operation of P4. Installing the plugin installs no package; the package is its own action (P4). Deactivating stops the plugin process and does not stop a system service (G9.0 decides whether the Tailscale dialog offers that).
- **Update and core rollback (ORB-PLG-008).** With D1 a plugin is updated and rolled back with `current`, atomically, by the helper. At its start the core sends `plugin.stop_all`, so no plugin of the previous release keeps running. After a switch the core reads the new manifests: same or fewer capabilities, it goes on; more, `needs_approval`. The registry is not rolled back; a grant wider than an older manifest is harmless because the older plugin does not ask for it.
- **Plugin state across a rollback.** A plugin writes its state with a schema number; a breaking change writes a new file and keeps the old one until the next update. A plugin that finds only a newer schema refuses to start with `state_newer`, which the core shows; the core is not affected.
- **Isolation (ORB-PLG-006, ORB-GEN-005).** The core starts no plugin at its own start and never waits for one. Every request has a deadline. A crash ends the transient unit; the core counts it (`failed`, P6 table) and goes on. Nothing of this needs a root write.
- **Emergency path (specification 13.3; open question 06).** As root, creating the file `/etc/oarfish/no-plugins` makes the broker refuse `plugin.run` and every plugin operation (`plugins_disabled`), and the core shows "Erweiterungen sind abgeschaltet". Removing the file ends it. This is also the start without plugins; the core needs no flag of its own, because it starts none at its own start.
- **State storage.** `/var/lib/private/oarfish-plugin-<id>/` (systemd's place for `DynamicUser=yes`), 0700, owned by the plugin's uid; the core cannot read it. Budget: the manifest's `state.max_bytes`, at most 1 MiB, enforced by the plugin. Writes only when the person changes something or the plugin's subject changes, never on a timer; no cache on the card (no `CacheDirectory`); temporary data in its runtime directory (memory). *Estimate:* below 10 KB per day per plugin (ORB-NFR-009).
- **Removal (ORB-TS-008).** `plugin.remove` stops the plugin and deletes its registry entry; with the deletion of its data (open question 07) `plugin.purge` removes its state directory. The plugin binary stays in the release directory, because it is part of the release (D1). A system package is never removed with the plugin; `package.remove:<ref>` is a separate action with its own dialog, offered only for packages Oarfish installed. `install.sh --uninstall` removes the registry and the plugin state, never a package.

### P7. Data and secrets

- **Plugin answers are untrusted input** (AGENT_RULES 5.4): the core decodes them strictly, bounds lines, answers and strings, removes control characters, refuses unknown members, and the frontend shows them as text. Container output and daemon answers are bounded before parsing, in the worker or the plugin that reads them, never in the core.
- **No secret towards the core.** The protocol has no member that carries a secret from a plugin to the core (a test checks the decoder). A secret from the person to a plugin (for example a provider key of Assist) is a write-only field of an action: the core passes it on without logging or keeping it; the plugin stores it 0600 in its state directory, where the core cannot read it; the page shows only that one is stored (ORB-AI-004). Audit and logs have fixed fields only (ORB-SEC-007). The plugin writes only short status lines to the journal, never data content.
- **Model context** (G11): only through `ai.context.read`, which the core serves after redaction (ORB-AI-008, -009).
- **The Tailscale auth key is not needed.** ORB-TS-004 asks for a browser or device flow without a stored plain-text key: the login address is shown and confirmed (ADR 0014 S4), and the daemon keeps its own node key in its own state (**Assumption**, checked by G9.0). Oarfish then stores no Tailscale secret. Whether an auth-key path is offered at all is G9.0's; the recommendation is no.

### P8. Walk-throughs

| | Tailscale (G9) | Containers (G10) |
|---|---|---|
| P1 process | `oarfish-plugin-tailscale`, no network of its own; reads through the core | `oarfish-plugin-containers`, no network, never the engine socket (R-09, ORB-CNT-006) |
| P2 delivery | In the bundle from the release of G9 | In the bundle from the release of G10 |
| P3 manifest | Example above; needs the detected capability `tun` | Example above; engines optional (ORB-CNT-001) |
| P4 capabilities | `network.read`, `package.install:tailscale`, `service.control:tailscaled.service`, `tailscale.read`, `tailscale.control` | `system.read`, `container.read`, `container.control`, `container.deploy`; `root_equivalent` in the dialog |
| P5 UI | A section on the page Netzwerk and a dashboard card | The entry "Apps" in Workload and a dashboard card |
| P6 lifecycle | Removing the plugin keeps the package and its daemon (ORB-TS-008); install, update and recovery of Oarfish never need it (ORB-TS-010) | Removing the plugin keeps every engine and container |
| P7 data | No secret in Oarfish | Logs and output are untrusted, bounded; environment values never returned (ADR 0014 S4) |
| Needs from G8 | Registry, ceilings, `plugin.*`, the package-ref pattern, the slots `network.section` and `dashboard.card`, the audit with `plugin` | Registry, ceilings, `plugin.*`, the slots `nav.workload` and `dashboard.card`, the Content level for reading as root |
| Left to the design stop | G9.0: the package source and key, the operation names and shapes, the status read (worker or the daemon's local interface), the login flow and its confirmation, the `tun` detection, ORB-TS-007 | G10 (after ENG0): engine access, the container user (D-C75), the operations, templates and architecture check (ORB-CNT-007 to -009), whether an engine installation exists |

**Oarfish Assist (G11)** gets a ceiling without any privileged capability: no broker operation that changes or reads as root is ever reachable for it, so it never gets root (D-C101 item 2, ORB-SEC-012). It is the one plugin whose sandbox allows outbound connections.

### P9. Build plan for G8

No step builds a Tailscale or container feature or prepares one (AGENT_RULES 6.3); the broker's compiled-in list holds only `probe` in G8.

| Step | Scope | Acceptance criteria | Release | Device |
|---|---|---|---|---|
| G8.1 spike | No product code: the assumptions of P1 with a stub program, started by `systemd-run` with the proposed sandbox, on the reference card | Each assumption answered by an observation: state and uid across runs, the socket reachable from the service's sandbox, only root makes the directory, idle exit and cleanup, start time, resident size. A failure stops for an owner decision (fallback: (b) with the `setup` class). Useful on its own: it settles P1 and the spike item of D-C108 | No | Yes |
| G8.2 manifest | `internal/plugins`: strict decoder of schema 1, vocabulary tables, the compatibility check against detection, protocol and broker operations; the example plugin `oarfish-plugin-probe` (ORB-PLG-010: built and tested in CI; it reports its own runtime facts and has a test-only crash mode); a fuzz target | Tests for every refusal (unknown member, schema, platform, capability, protocol); both example manifests above decode; the example builds reproducibly | No | No |
| G8.3 root side | Broker: registry, the `plugin.*` operations, the policy of P4, ceiling and sandbox for `probe`, the emergency switch, the codes, `catalogue.json`; the bundle check of helper, installer and `bundlegen` accepts the flat plugin names (the first half of a two-step change, so the next release may carry plugin files) | Tests for each check and its order, each refusal recorded; an old-shape bundle still passes; `TestCatalogueFileEqualsCode` | No | No |
| G8.4 core side | Plugin host (start on demand, protocol 1, deadlines, failure count, `plugin.stop_all` at start), `/api/v1/plugins`, audit with `plugin`, the slots, the page "Erweiterungen" with the dialog of 7.3, both languages | Tests including a crashing and a hanging plugin with the core still serving; no entry "Erweiterungen" without an available plugin; `UI.md` and `AUTH.md` updated | No | No |
| G8.5 release 1 | One release with G8.2 to G8.4 and no plugin file; the owner signs the component set | Release checks green; GUI update on the reference card with the component confirmation; the core unchanged without plugins | Yes | Yes |
| G8.6 release 2 | The bundle carries `probe` (open question 08); no component change | On the card: install, approve, activate, crash isolation, deactivate, remove with and without data, emergency switch, a GUI update and a rollback with the plugin; resident sizes recorded against ORB-NFR-002 | Yes | Yes |

The G8 exit of specification 14.2 ("Fehlerhaftes Plugin blockiert Core nicht") is met by G8.4 (class C) and G8.6 (class D).

## Threats

| # | Threat | Answer | Residual |
|---|---|---|---|
| TG1 | Code execution in a plugin process | Own dynamic uid, compiled-in sandbox, no root socket, the core decides each `call`, no grant in the plugin | It can lie in its answers; they are untrusted (P7) |
| TG2 | Code execution in the core | As ADR 0014 TP1; a plugin operation needs a registry grant, and granting needs the administration mode | As TP1 |
| TG3 | A hostile plugin binary through a stolen release key | It runs only with the broker's sandbox and ceiling (component key) | As a hostile core today |
| TG4 | Hostile data from a daemon or engine | Bounded before parsing, outside the core, shown as text | Wrong but well-formed values |
| TG5 | A plugin takes the memory | Go soft limit in the program, `TasksMax`, idle exit, deadlines in the core | `MemoryMax=` is not enforced on the reference image (C12): a plugin can push the device into swap until it ends |
| TG6 | A plugin writes the card full | `state.max_bytes`, no cache directory, writes on change only | Enforced by the plugin itself; no quota |
| TG7 | A process poses as a plugin | The socket directory under `/run` can only be made by root for that unit name; the plugin checks the peer is `oarfish` | Assumption until G8.1 |
| TG8 | A rollback meets newer plugin state | Schema number, old file kept, `state_newer` | The plugin is unusable until the next update |
| TG9 | A plugin causes a change while a page only reads | Changing `call`s only inside an action the person started | None known |

## Proposed changes to the specification and other documents (not made in G8.0)

- Specification 14.2: the order of the work after SET1 as D-C120 says (G8.0, G8, G9.0, G9, then F1 and F2, ONB1, ENG0 and G10, G11, OSU1, VR1, G13); the sentence still names the order of D-C101.
- Specification 8.5: first-party plugins in the MVP are separate unprivileged processes started by the broker and delivered in the release bundle (P1, P2); 8.1 row "Plugin Host" accordingly.
- Specification 8.2: rows for the plugin binaries and manifests in the release directory, `/var/lib/oarfish-broker/plugins/`, `/var/lib/private/oarfish-plugin-<id>/`, `/run/oarfish-plugin-<id>/` and `/etc/oarfish/no-plugins`.
- Specification 10.2: the new capability names of P4 and the list of capabilities never given to a plugin.
- Specification 11, ORB-NFR-016: the deviation for plugins with D1, with its reason; ORB-NFR-002 and -017: plugin processes count towards the Oarfish process set, the daemons and engines they manage do not.
- Specification 13.3: the emergency path of P6.
- When accepted and built: ADR 0009 (actions, targets, the plugin member), ADR 0010 (the bundle check of the plugin files), ADR 0011 (B7 becomes the policy of P4; new codes), ADR 0014 (S2 and TP7 answered; S5 and D-C108 item 31: the generator and `sysusers` are not needed for plugins).

## Not decided here

- The Tailscale operations, the package source and the login flow (G9.0); engine access, the container user and the container operations (G10 design stop, after ENG0); Assist's providers and redaction (G11).
- External plugins, their signing scope and a data-driven UI for them (post-MVP).
- The exact protocol messages, sandbox lines, idle time and limits: G8.1 measures, G8.3 and G8.4 fix them in their amendments.
- Ubuntu and systemd 255: open as for ADR 0014 S5.

## Open questions for the owner

| # | Question | Options | Recommendation | Consequence |
|---|---|---|---|---|
| D-DRAFT-G8-01 | Process model | (a) compiled into the core; (b) own binary, persistent units, system user; (b2) own binary as a transient unit started by the broker, `DynamicUser`; (c) hybrid | (b2), with (b) as the fallback if G8.1 fails | Real isolation and a real broker check at no idle memory; no `/etc` writes or users for plugins; G8.1 spike first |
| D-DRAFT-G8-02 | Who calls the broker for a plugin | The core only; or the plugin directly under its own uid | The core only | No plugin reaches a root socket or holds a grant; the broker checks by operation, registry and ceiling, but cannot tell a plugin's service operation from the core's own |
| D-DRAFT-G8-03 | Distribution | D1 in the release bundle with the release key; D2 own artifacts with a scope `plugins`; D3 own tarball in the core release | D1; D2 with external plugins later | Plugin versions follow the core; ORB-NFR-016 is not met for plugins (stated deviation); no new key, helper transaction or workflow |
| D-DRAFT-G8-04 | UI | U1 data-driven; U2 compiled into the core frontend; U3 plugin bundles | U2 | Native pages, CSP unchanged; UI changes need a core release; with D2 it would have to be U1 |
| D-DRAFT-G8-05 | More capabilities after an update | Keep running with the granted ones, new functions hidden until approved; or deactivate until approved | Keep running | No surprise loss of a working plugin; the new parts wait for the dialog |
| D-DRAFT-G8-06 | Emergency path (13.3) | A root-made file `/etc/oarfish/no-plugins`; a flag in the service unit; deleting the registry by hand | The file | One documented shell step for recovery, no unit change; both core and broker honour it |
| D-DRAFT-G8-07 | Data on removal | Deleted by default, with the choice to keep; kept by default, with the choice to delete | Deleted by default | No stored secret (for example an Assist key) stays behind unseen; the package is never touched |
| D-DRAFT-G8-08 | The example plugin on devices | Ship `probe` as a small diagnostic plugin in release 2; a test build with throwaway keys only; no device check before G9 | Ship `probe` | A real plugin path is checked on the card before G9 (like `worker.probe`); the page "Erweiterungen" then appears with one diagnostic entry |

### Kurzfassung für den Eigentümer (Deutsch)

Es geht um acht Entscheidungen zum Erweiterungssystem. Nichts davon ist gebaut; G8 beginnt erst nach Ihren Antworten.

1. **Wie läuft ein Plugin? (G8-01)** Empfehlung: jedes Plugin ist ein eigenes kleines Programm ohne Root-Rechte. Der Broker startet es bei Bedarf mit festen Schutzregeln und einem eigenen, wechselnden Benutzer; ohne Nutzung kostet es keinen Speicher. Ein Gerätetest (G8.1) prüft das zuerst. Folge: Ein fehlerhaftes Plugin kann Oarfish nicht mitreißen.
2. **Wer spricht mit dem Broker? (G8-02)** Empfehlung: nur der Oarfish-Dienst. Das Plugin fragt den Dienst, der Dienst prüft und fragt den Broker. Folge: Kein Plugin erreicht Root-Schnittstellen oder hält die Freigabe des Administrationsmodus.
3. **Wie kommt ein Plugin aufs Gerät? (G8-03)** Empfehlung: im normalen Oarfish-Release, mit demselben Schlüssel. Folge: Plugins werden mit Oarfish aktualisiert und zurückgerollt; eigene Plugin-Updates (ORB-NFR-016, SOLL) gibt es im MVP nicht.
4. **Wie sieht die Oberfläche aus? (G8-04)** Empfehlung: Die Seiten der Plugins sind fester Teil der Oarfish-Oberfläche und erscheinen nur bei aktivem Plugin. Folge: Sie wirken wie eingebaut; keine fremden Skripte im Browser.
5. **Neue Berechtigungen nach einem Update (G8-05)** Empfehlung: Das Plugin läuft mit den alten Rechten weiter; Neues erscheint erst nach Ihrer Zustimmung.
6. **Notfall ohne Oberfläche (G8-06)** Empfehlung: Eine Datei `/etc/oarfish/no-plugins`, als Root angelegt, schaltet alle Plugins ab.
7. **Daten beim Entfernen (G8-07)** Empfehlung: Die Daten des Plugins werden standardmäßig gelöscht, auf Wunsch behalten. Systempakete wie Tailscale bleiben immer installiert.
8. **Beispiel-Plugin (G8-08)** Empfehlung: Ein kleines Diagnose-Plugin „probe“ kommt mit einem Release aufs Gerät, damit der Weg vor G9 auf dem Gerät geprüft ist. Folge: Die Seite „Erweiterungen“ zeigt dann einen Diagnose-Eintrag.
