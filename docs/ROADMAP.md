# Oarfish delivery roadmap

The status of every gate and task, and the order of the work from now (D-C101 item 5, with D-C103 item 4, D-C104 item 1 and D-C120). A row says what holds now in at most three sentences (D-C102); the history is in the ADRs, [`UPDATE.md`](UPDATE.md) and [`DECISIONS.md`](DECISIONS.md). One task at a time, nothing in parallel. Updating the status line of a gate or task is part of its definition of done; the rules for the implementation agent are in [`AGENT_RULES.md`](AGENT_RULES.md) (D-C79), and each gate gets its own prompt. A later gate is not implemented early unless the specification is changed first.

## Done

| Gate or task | Result |
|---|---|
| G0 | Specification and technical baseline. |
| G1 | Repository, skeleton, documentation, tests and CI. |
| G2 | Signed GitHub Release pipeline for Linux ARM64 ([ADR 0005](adr/0005-release-signing.md)). |
| G3 | Pull-based installer for Raspberry Pi OS ([ADR 0006](adr/0006-installer-verification.md), [`INSTALL.md`](INSTALL.md)). |
| G4 | Hardware, OS and capability detection and the Gerät page ([ADR 0007](adr/0007-detection-and-profiles.md), [`DETECTION.md`](DETECTION.md)). |
| G5 | Dashboard with real metrics ([ADR 0008](adr/0008-dashboard-metrics.md), [`DASHBOARD.md`](DASHBOARD.md)); the alert tuning and the UI foundation tasks followed (D-C42). |
| G5.1 | Local access control and audit ([ADR 0009](adr/0009-local-access-control-and-audit.md), [`AUTH.md`](AUTH.md)). Passed on 2026-11-02 on the reference device, with one open observation in `AUTH.md`. |
| G6 | GUI self-update with verification, health check and rollback through the update helper, steps G6.0 to G6.10 ([ADR 0010](adr/0010-update-helper.md#current-state), [`UPDATE.md`](UPDATE.md)). Closed by D-C86 (2026-11-13), which lists the items accepted as open. |
| G7 | systemd services, reboot and shutdown through the privilege broker, steps G7.0 to G7.6 and G7-FIX1 ([ADR 0011](adr/0011-privilege-broker.md#current-state), amendments A1 to A8). Passed by D-C100 (2026-11-26); the journal and process views are reserve behind the MVP (D-C69). |
| (spike) S1 | Device spike: wireless data, storage, write baseline, throttling, DNS source, OS update display ([ADR 0008](adr/0008-dashboard-metrics.md), "Amendment after S1"; D-C78). |
| (task) D-C79 | Agent rules in the tree, `docs/AGENT_RULES.md` (PR #37). |
| (task) HB | Helper bytes independent of the release version (D-C80, ADR 0010 A13; PR #38). |
| (task) metrics test race | A racy test of the metrics sampler fixed, test file only (PR #40). |
| (task) U1 | UI shell: navigation, language choice, tokens, colour baseline, logo mark (PR #34; [`UI.md`](UI.md)). |
| (task) N0 | Default route and DNS on the network card, the installed memory on the Gerät page (ADR 0008 "N0 as implemented", PR #68). Released in `v0.1.0-alpha.15` and observed on the reference device (ADR 0008 N0.9). Open: the SSID (with D-D10) and the reload after the next update; the resolver-stub fallback came with N1. |
| (task) C1 | Documentation cleanup, D-C101 and D-C102, `debian:13` and the N0 fuzz targets in CI, the signing approval in `release.yml`, board profile 1.2.0 (limitation `evidence_one_device`). Merged (PR #70). |
| (task) C2 | Specification 0.4.6 after D-C101, and the owner's choices as D-C103: OS and kernel updates through the GUI in the MVP, history and G12 behind it, the rule for Verified ([`VERIFIED.md`](VERIFIED.md)). Merged (PR #71). |
| (probe) UBU0 | Ubuntu Server 24.04 LTS on the reference board with `v0.1.0-alpha.14` and `v0.1.0-alpha.15`, class D, one device and one image ([`UBUNTU_PROBE.md`](UBUNTU_PROBE.md)). Install, units, detection, dashboard, GUI update and reboot work; the services list fails because `list-unit-files` takes 17 s there and blocks PID 1 (U1). Fix proposals U1 and U4 and inputs for DB1 and N1 are in the document; merged (PR #72). |
| (step) UF1, N1, ST1 | The fixes U1 (the unit-file states apart from the unit list, [ADR 0011 A9](adr/0011-privilege-broker.md#amendment-a9-uf1-the-read-path-and-the-ubuntu-wi-fi-unit)) and U4 (`netplan-wpa-` restart only), the page Netzwerk with the signal, prefixes and the servers behind a resolver stub (U3), and the read-only page Speicher ([ADR 0008](adr/0008-dashboard-metrics.md#amendment-n1-and-st1-as-implemented); D-C104). Merged (PR #73), released as `v0.1.0-alpha.16` and observed on the Raspberry Pi OS card (ADR 0011 A9.6, ADR 0008 device result); not rechecked on Ubuntu. The defect of the page Speicher (mounts of the sandbox of the service) is fixed by SF1. Open: the SSID (with D-D10), the write-load hint of ORB-STO-004. |
| (task) SF1 | The page Speicher lists no bind mount of the service's sandbox, and the page Netzwerk says how many IPv6 addresses are hidden because they contain a hardware address ([ADR 0008](adr/0008-dashboard-metrics.md#amendment-sf1-as-implemented)). Merged (PR #75), released as `v0.1.0-alpha.17` and observed on the Raspberry Pi OS card, class D (ADR 0008 SF1 device result; after the restart the update page reloaded itself to the sign-in page, and after the sign-in it showed the new version, [`UPDATE.md`](UPDATE.md)); not rechecked on Ubuntu. |
| (design block) DB1 | On paper: [ADR 0012](adr/0012-lan-access-https.md) LAN access with HTTPS (D-D10), [ADR 0013](adr/0013-release-keys.md) release keys with offline root keys (D-D12) and [ADR 0014](adr/0014-privileged-system-service.md) the privileged system service with the OS and kernel updates of OSU1. The owner's decisions are D-C105 to D-C108 (specification 0.4.8); D-D10 and D-D12 are closed. Done in PR #77. |
| (spike) SPK1 | Device spike before TR1 on the Raspberry Pi OS card (systemd 257): workers through `systemd-run`, grant directory, request and result files ([ADR 0014 A2](adr/0014-privileged-system-service.md#amendment-a2-spike-before-tr1-spk1-findings)), TLS in Go and the browser checks ([ADR 0012 A2](adr/0012-lan-access-https.md#amendment-a2-spike-before-tr1-spk1-findings)), and the byte-identical Mac build of helper and broker ([ADR 0013 A2](adr/0013-release-keys.md#amendment-a2-spike-before-tr1-spk1-the-reproducible-build)). All four systemd items hold; the spike found `/run` writable in the broker's sandbox (proposal: `ReadOnlyPaths=/run`). Done in PR #78. |
| (task) D1 | Short current versions of ADR 0010 and ADR 0011 ([`0010-current.md`](adr/0010-current.md), [`0011-current.md`](adr/0011-current.md)), and the section "Reading and output economy" in [`AGENT_RULES.md`](AGENT_RULES.md) so that a session reads those instead of the long histories. Docs only. Done in its PR. |

Nothing is Verified; the reference device (one Raspberry Pi Zero 2 W with Raspberry Pi OS Lite 64-bit) is Compatible.

## Next, in this order (D-C101 item 5, D-C103, D-C104, D-C120, D-C122)

| Step | Scope and status |
|---|---|
| (transition) TR1a | Release keys: three offline roots (two of three) sign the list of valid release keys, the release key from that list, the open component set with its signed number (ADR 0013 A3, D-C109); helper protocol 2 with the request `keys`. No list and no set signature exist yet, so `main` builds no release until TR1d. Done in its PR. |
| (transition) TR1b-1 | The administration mode at the root side: verifier, grants of 15 minutes, limiter, the proof for the existing operations in place of the fresh password, the 180 s power rule, the operations record, `ReadOnlyPaths=/run` for the broker; helper protocol 3 ([ADR 0014 A3](adr/0014-privileged-system-service.md#amendment-a3-tr1b-1-as-implemented), D-C110). Done in its PR, untagged; not checked on a device. |
| (transition) TR1b-2 | Workers through `systemd-run` (three classes, one worker each, request and result files), the catalogue with the diagnostic `worker.probe`, `catalogue.json` and `oarfish-worker` in the set, `ReadOnlyPaths=/run` for `oarfish.service` and the helper's unit, the files of the set in the second dialog ([ADR 0014 A4](adr/0014-privileged-system-service.md#amendment-a4-tr1b-2-as-implemented), D-C112). Done in its PR, untagged; not checked on a device. |
| (transition) TR1c-1 | LAN transport in the service: the settings file, one HTTPS listener per LAN address, the certificate of the service, the TLS rules of ADR 0012 N5 and N7, the connection bounds, first setup on the LAN, `lan` in `/healthz` ([ADR 0012 A3](adr/0012-lan-access-https.md#amendment-a3-tr1c-1-as-implemented), D-C113). Done in its PR, untagged; not checked on a device. |
| (transition) TR1c-2 | The login lanes L1 to L5 with the device cookie, the second audit ring and the fixed audit targets, texts that name the addresses that work now, and the fuzz targets that the CI step lacked (ADR 0012 N6, N7, [A4](adr/0012-lan-access-https.md#amendment-a4-tr1c-2-as-implemented), D-C114). Done in its PR, untagged; not checked on a device. |
| (transition) TR1c-3 | The LAN setting API with commit-confirmed changes, the helper's LAN criteria with `IPAddressAllow=` and `lan_untested`, the probe path of the session route, the installer options and output with both fingerprints and the setup link ([ADR 0012 A5](adr/0012-lan-access-https.md#amendment-a5-tr1c-3-as-implemented), [ADR 0010 A26](adr/0010-update-helper.md), D-C115). Done in its PR, untagged; not checked on a device. With it TR1c is done; the settings page is SET1. |
| (task) TR1-FIX1 | Fixes from the second review of TR1a to TR1c: handshake places for own addresses, summaries of refused requests in the broker record, the password change at the root side first ([ADR 0014 A5](adr/0014-privileged-system-service.md#amendment-a5-password-change-order)), distinct public keys, the refused-Host answer, installer input and setup token, two tests, and a window of 6 Argon2id computations per minute in the broker (TR1-FIX1c); TR1-FIX2 adds the reserve for the change-back in that window, its own error codes and texts. Done in its PR, untagged; not checked on a device. |
| (transition) TR1d | The new release key, the first key list and set signature, the one TR1 release `v0.1.0-alpha.18` and the device check (D-C116); its tag needed the exception line `unit-forms` (D-C111). TR1d-1 to TR1d-3 done in their PRs, the release published, and TR1d-4 checked installer, LAN, administration mode and one reboot on one device (class D, not Verified, [results](INSTALL.md#results-on-the-reference-device-tr1d-4)). Later the GUI update with the LAN criteria (TR1d-5, done through the GUI) and the audit entry of a rollback by the timer were observed ([results](INSTALL.md#results-on-the-reference-device-gui-updates-to-v010-alpha20)); open: the audit entry of a rollback at start (TR1-FIX3), Chrome and Firefox details and the Ubuntu card with systemd 255. |
| (task) TR1-FIX3 | The audit entry of a LAN change that is rolled back at start gets a correlation ID, D-C117 is recorded and open document points of TR1 are closed; `v0.1.0-alpha.19` was the target of the update test. Done in its PR; the entry of a rollback at start is not yet observed on the device. |
| (design stop) H1 | The settings store only, which SET1 needs (D-C101 item 6; D-C73). Answered by `/var/lib/oarfish/settings.json` of TR1c, without a second store (D-C118). |
| (task) SET1 | Settings page in the light procedure: LAN access with addresses and fingerprints, the rollback notice, language (D-C77), the update notice and its off switch (D-C119) and About with `GET /api/v1/about` ([`UI.md`](UI.md#settings-page-step-set1)). Done in its PR; observed on the Raspberry Pi OS card (class D, one browser, not Verified), not on Ubuntu. |
| (task) SET1-FIX1 | Follow-ups of SET1: the installer keeps the update notice, the audit target names the setting, the administration-mode button wraps, and the device result is recorded. Done in its PR; the installer change ships with the next release. |
| (design stop) G8.0 | The plugin system on paper with Tailscale and containers as the first known users ([ADR 0015](adr/0015-plugin-system.md), D-C120). ADR 0015 was redrafted after a review and accepted with the normative rules in [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md) (D-C121); the author guide [`PLUGIN_AUTHORING.md`](PLUGIN_AUTHORING.md) stays a draft until G8 is built. Done in its PR. |
| G8 | Plugin runtime and permission model; the capability check at the privileged side (ORB-SEC-003). Three steps ([ADR 0015 P9](adr/0015-plugin-system.md#p9-build-plan-for-g8), D-C121): G8.1 spike on both cards and the foundations, G8.2 root side and host inventory (one release), G8.3 core side and all extension points (one release, the G8 exit). G8.1 done: the foundations, and the spike on both cards with the channel K1 ([A2](adr/0015-plugin-system.md#amendment-a2-device-observation-g81), [A3](adr/0015-plugin-system.md#amendment-a3-g81-part-b-as-implemented)). G8.2 done in its PR, untagged until its release steps complete: the root side of plugins, the ledger and the host inventory with the card Host ([A4](adr/0015-plugin-system.md#amendment-a4-g82-as-implemented)). G8.3 done in its PR, untagged until its release steps complete: the plugin host in the service, protocol 1 as built, the routes, the renderer, the six extension points and the page "Erweiterungen", with `probe` as the first plugin ([A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented), D-C124). |
| (design stop) VR0 | Design stop for the visual refresh, docs only: every element of the owner's mockup is classified as VR1, later step or never; `UI.md` changes for shell, header, theme choice and new components; the list of API fields VR1 uses, target none new (D-C122). Not started. |
| (task) VR1a | Visual refresh, first part: tokens, sidebar, header, the theme choice of U2 if the owner decides it, the shared confirmation dialog, Dashboard, sign-in and setup frame. VR1 adds no function and no write path; functions that do not exist stay out (specification 7.1). Not started. |
| (task) VR1b | Visual refresh, second part: Gerät, Netzwerk, Speicher, Aktivität, Update, Einstellungen, Konto, Erweiterungen and the plugin frames; one release and a device check (class D). U2 stays part of VR1; D-C82 stays reserved for U2 (D-C122). Not started. |
| (design stop) G9.0 | Tailscale on paper before G9: the package source, the typed operations and the login flow (D-C75, D-C120). Not started. |
| G9 | Tailscale plugin, installed through the GUI by a typed privileged operation; its design stop is G9.0 (D-C75, D-C120). |
| (design stop) F1, (task) F2 | Files, read-only: the first fixed roots, block list, size limit and acceptance criteria with an ADR, then the implementation; root reading through typed operations after authentication (D-C101 item 5; D-C75). Not started. |
| (task) ONB1 | First-start assistant in the light procedure (ORB-ONB-001: account, binding, device name, detected platform, optional plugins); the binding part follows D-D10, the plugin part follows G8. Not started. |
| (probe) ENG0 | Container engine probe on the device, just before the design stop of G10 (D-C120). Not started. |
| G10 | Docker and Podman plugin; the service's access to the engine is decided in a design stop before G10 (D-C75). |
| G11 | Oarfish Assist, read-only MVP; it never gets root (D-C101 item 2). |
| (task) OSU1 | OS and kernel updates through the GUI (ORB-OSU-001 to ORB-OSU-003, D-C101, D-C103): design in DB1, build after TR1. Not started (design: ADR 0014 S6). |
| (task) VER1 | Evidence for the status Verified (specification 3.6, 16 item 8), under the rules of [`VERIFIED.md`](VERIFIED.md) (D-C103); part of the G13 acceptance. Not started. |
| G13 | Hardening and MVP acceptance. |

## Specification items without a step

Items the specification asks for that no step covers yet. Each keeps the proposal of the C1 report (D-C103 item 6).

| Item | Specification | Proposal |
|---|---|---|
| OpenAPI description of `/api/v1` | 8.7 | Plan in G13, with a test that every route is in the file. |
| Diagnostics bundle with preview and redaction | 13.1 | Plan with G11, which needs the same redaction; otherwise behind the MVP. |
| Recovery flag to start without plugins | 13.3 | Decided (D-C121, [ADR 0015](adr/0015-plugin-system.md) P6): the file `/etc/oarfish/no-plugins`, built in G8.2 (broker) and G8.3 (core). |
| `/etc/oarfish/config.json` | 8.2 | Decide in DB1: the service cannot write `/etc` (`ProtectSystem=strict`); either the privileged service writes it, or 8.2 names the settings store of H1. |
| Documented backup path | 13.2 | Plan in G13, after TR1 has fixed the file layout. |

## Behind the MVP

| Item | Note |
|---|---|
| (task) H2 | 24-hour history of CPU, memory and temperature, behind the MVP (D-C101 item 6); the specification change is made (4.1, 12.3; D-C103). |
| G12 | Full Ubuntu Server LTS ARM64 qualification, behind the MVP (D-C101 item 6, specification 14.2); the MVP keeps the preparation (specification 16 item 10). |
| Reserve | Journal and process views (ORB-LOG-001, ORB-PRC-001; D-C69). |
| (task) T1 | Throttling and undervoltage warnings (ORB-DASH-004). S1: undervoltage is readable from the `rpi_volt` hwmon alarm file; a frequency cap is not available as a flag. |
| Web terminal | An optional expert plugin with its own design and decision; no administration task needs it (D-C101 item 1). |
| Post-MVP | Armbian, Rockchip, additional boards and external plugins. |
