# VR0 element classification

One row per mockup element. **Label** is the stage label in the mockup (— means none). **Class** is the decision of this record:

- `VR1a`, `VR1b`: everything it shows exists today, or it can show "empty" or "not available" without a new source.
- `LATER:<step>`: it needs a function or data the device lacks. "after the MVP" means no roadmap step covers it.
- `NEVER`: it contradicts the baseline or the plugin contract. The reason names the rule.

"new" in the last column means a new component. `—` means nothing is built for it.

How the list was made: the static markup of each mockup page was walked for headings, cards, tabs, controls and dialogs; the shared script was read for the shell and the dialogs; lists that the scripts generate were read in the scripts. The sign-in, setup, account and power status pages are not in the mockup.

## Shell (shared script)

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| S1 | Skip link | — | VR1a | Exists | `AppShell` |
| S2 | Sidebar brand mark and name | — | VR1a | Exists | `AppShell`, `BrandMark` |
| S3 | Navigation: Dashboard, Gerät, Speicher, Netzwerk, Aktivität, Update, Erweiterungen, Einstellungen | vr1 | VR1a | Exists. Order follows specification 7.2 | `routes.ts` |
| S4 | Navigation entry Apps | g10 | LATER:G10 | Container plugin | — |
| S5 | Navigation entry Dateien | f2 | LATER:F2 | Files do not exist | — |
| S6 | Group headings "Workload", "System" | — | VR1a | Exist as built | `AppShell` |
| S7 | Count badge of pending updates at "Update" | — | LATER:OSU1 | One application update is already announced by the notice | — |
| S8 | Version footer | — | VR1a | Exists | `VersionLine` |
| S9 | Header: page title | — | VR1a | Exists as page heading | `PageHeader` |
| S10 | Header: subtitle with host name and page facts | — | NEVER | D-C125 item 4 | — |
| S11 | Header: WLAN signal pill | — | NEVER | D-C125 item 4; a new status source | — |
| S12 | Header: live indicator | — | VR1a | Exists; only on pages with a stream | `ConnectionIndicator` |
| S13 | Header: administration-mode pill (click ends it) | — | VR1a | Stays the built bar in the sidebar; restyled. D-C125 item 4 does not list it for the header | `AdminBar` |
| S14 | Header: user pill | — | VR1a | Moves the existing user menu into the header | `UserMenu` |
| S15 | Header: separate logout button | — | NEVER | D-C125 item 4; logout stays in the user menu | `UserMenu` |
| S16 | Translucent sticky header | — | NEVER | `UI.md`: no sticky element covers focus | — |
| S17 | Sticky mobile bar with sideways scrolling | — | NEVER | Same rule; group names would be hidden | `AppShell` |
| S18 | Toasts that vanish | — | NEVER | `UI.md`: results stay on the page | — |
| S19 | Confirmation dialog with target, effect, fallback | — | VR1a | Specification 7.1: target, effect, permission and fallback; texts are the caller's | new `ConfirmDialog` |
| S20 | Information dialog with facts, copy and external links | — | VR1b | Only as the built "Sie verlassen Oarfish" and detail views | `plugin/lazy/Dialog` |
| S21 | Progress dialog with cancel | — | NEVER | No operation can be cancelled; progress is shown on the page | — |
| S22 | Restart and shutdown dialog: waiting operations | — | VR1b | Exists | `pages/ActivityPower` |
| S23 | Same dialog: number of affected apps | — | LATER:G10 | No app data | — |
| S24 | Administration-mode dialog | — | VR1a | Exists; restyled | `AdminDialog` |
| S25 | Theme by address parameter | — | NEVER | Mockup aid; the choice is D-C125 item 3 | — |
| S26 | Stage notes, stage filter, stage-empty card | — | NEVER | Mockup aid | — |

## Dashboard

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| D1 | Card "Hinweise" with count | vr1 | VR1a | Built alert list | `AlertList` |
| D2 | Tile CPU: usage, 1-minute load, clock | vr1 | VR1a | `cpu` of metrics | `Card`, `Meter` |
| D3 | Tile Arbeitsspeicher | vr1 | VR1a | `memory` | `Card`, `Meter` |
| D4 | Tile Speicherplatz of the system file system | vr1 | VR1a | `storage`; other file systems stay listed in the card | `Card`, `Meter` |
| D5 | Tile Temperatur: value | vr1 | VR1a | `temperatures` | `Card` |
| D6 | Temperature meter with fixed maximum and the word ok, warm or critical | vr1 | NEVER | Limits set in the browser; the alert list carries the state (`DASHBOARD.md`) | — |
| D7 | Card "Apps": table of apps | g10 | LATER:G10 | No app data. As a core-page table it would be NEVER: `dashboard.card` has no table | — |
| D8 | Apps card link "all apps" | g10 | LATER:G10 | With D7 | — |
| D9 | Card "Gerät": model, system, uptime, support status, link | vr1 | VR1a | Replaces the summary strip; keeps all its items | `Card`, `KeyValueList` |
| D10 | Card "Gerät": network kind | vr1 | VR1a | `network[].kind` | `KeyValueList` |

Built content the mockup drops stays: the network card with routing, sparklines, technical details and plugin cards (ORB-DASH-001).

## Gerät

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| G1 | Board card: profile, support badge, limitations | vr1 | VR1b | `support`, `profile` | `Card`, `Badge` |
| G2 | Board photograph | vr1 | NEVER | D-C43: no hard-coded board asset or name | — |
| G3 | Hardware facts: model, SoC, memory, boot medium, temperature | vr1 | VR1b | `device`, `metrics` | `KeyValueList` |
| G4 | Hardware facts: CPU core name; boot device name | vr1 | LATER:after the MVP | Not in any answer | — |
| G5 | Text "in normal range" at the temperature | vr1 | NEVER | Limit set in the browser | — |
| G6 | System facts: system, kernel, architecture, uptime | vr1 | VR1b | `device`, `metrics` | `KeyValueList` |
| G7 | System facts: Docker and Podman versions | vr1 | LATER:G10 | The host card already lists container engines; versions as facts belong to the plugin | `HostCard` |
| G8 | Section "Auslastung jetzt": CPU usage and load | vr1 | VR1b | `metrics.cpu` | `Card`, `Meter` |
| G9 | Per-core bars | vr1 | LATER:after the MVP | No per-core data | — |
| G10 | Memory bar, available, swap | vr1 | VR1b | `metrics.memory` | `Card`, `Meter` |
| G11 | Memory cache size | vr1 | LATER:after the MVP | Not in the answer | — |
| G12 | Card "Top-Prozesse" | reserve | LATER:after the MVP | No process data | — |
| G13 | Link "all processes" | reserve | LATER:after the MVP | With G12 | — |
| G14 | Card "Datenträger-IO" | vr1 | LATER:after the MVP | No input/output data, although labelled vr1 | — |

Built content the mockup drops stays: support explanation, capabilities, sensors, host card, plugin sections.

## Speicher

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| P1 | Tab "Übersicht" | vr1 | NEVER | One view only; no tab bar is built for one tab (`UI.md`, progressive disclosure) | — |
| P2 | Tab "Arrays" | nach-mvp | LATER:after the MVP | RAID | — |
| P3 | Stat tiles: capacity, used, arrays, SMART | — | LATER:after the MVP | No drive inventory; storage is read-only (D-C75) | — |
| P4 | Panel "active drives" with array tabs | — | LATER:after the MVP | Arrays | — |
| P5 | Panel "available drives" with "new array" | — | LATER:after the MVP | Write function | — |
| P6 | Box system and boot medium | — | VR1b | `boot_medium` | `Card` |
| P7 | Drive row marks: boot medium, mounted | — | VR1b | Built marks of the file system list | `pages/Storage` |
| P8 | Drive row marks: in array, available, not usable | — | LATER:after the MVP | No inventory | — |
| P9 | Drive menu: partitions, format, SMART test, scrub, check, dissolve | — | LATER:after the MVP | Write functions | — |
| P10 | Dialog "why not usable" | — | LATER:after the MVP | With P8 | — |
| P11 | Generic confirmation modal of the page | — | NEVER | One shared dialog (S19) | — |
| P12 | Three-step array wizard | — | LATER:after the MVP | RAID | — |
| P13 | Toast | — | NEVER | See S18 | — |
| P14 | Array cards and free-drive strip | nach-mvp | LATER:after the MVP | RAID | — |

Built file system meters, marks, further mounts and plugin parts stay.

## Netzwerk

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| N1 | Tabs "Übersicht", "Erweitert" | vr1 | NEVER | After this table "Erweitert" holds nothing; one view needs no tabs | — |
| N2 | Card "Heimnetz": interface, state, address | vr1 | VR1b | `network` | `Card`, `Badge` |
| N3 | Same card: gateway, DNS | vr1 | VR1b | `routing` | `KeyValueList` |
| N4 | Same card: network name (SSID) | vr1 | LATER:after the MVP | Not read (ORB-NET-002) | — |
| N5 | Copy button at the address | — | VR1b | Built value-copy pattern | `plugin/lazy/Elements` |
| N6 | Card "Fernzugriff": provider rows | g9 | LATER:G9 | Contract 11.1, `network.connectivity`; rows also need object state and plugin name | plugin parts |
| N7 | Six provider state words | g9 | LATER:G9 | They match the contract states | — |
| N8 | Netbird row | nach-mvp | LATER:after the MVP | Not in the specification; needs a change first | — |
| N9 | Empty sentence with link to "Erweiterungen" | g9 | LATER:G9 | Core shows it with the card | — |
| N10 | Card "Datenverkehr 24 h" with top consumers | nach-mvp | LATER:after the MVP | No traffic history | — |
| N11 | Interface card WLAN: state | vr1 | VR1b | `network` | `Card` |
| N12 | WLAN signal bars and word | vr1 | VR1b | `signal`; shown as words and value, not as bars | `pages/Network` |
| N13 | WLAN frequency, chip, connected since | vr1 | LATER:after the MVP | Not read | — |
| N14 | WLAN hardware address | vr1 | NEVER | Hardware addresses are never read (privacy, [ADR 0008](../adr/0008-dashboard-metrics.md)) | — |
| N15 | WLAN switch with 5-minute fallback dialog | — | LATER:after the MVP | Write function (ORB-NET-003) | — |
| N16 | WLAN "networks …" and picker dialog | nach-mvp | LATER:after the MVP | Write function | — |
| N17 | Bluetooth card, switch, pairing dialog | nach-mvp | LATER:after the MVP | No Bluetooth function | — |
| N18 | Fixed card for an absent Ethernet port | vr1 | NEVER | D-C43: cards come from what is detected | — |
| N19 | Card "Erweiterung: Tailscale": address, name, exit node, connect and disconnect | g9 | LATER:G9 | Plugin | — |
| N20 | Tailscale login flow: admin mode, device code, leave dialog | g9 | LATER:G9 | Plugin; contract 4.4 | — |
| N21 | Dialog "only one of two providers connected" | — | NEVER | Contract 11.1: several providers may be connected | — |
| N22 | Failure box with "try again" and "last seen" | vr1 | NEVER | Contract 6: a failed plugin shows an error with a link to "Erweiterungen"; the core keeps no old values | — |
| N23 | Failed-plugin frame | vr1 | VR1b | Built frame | `plugin/lazy/Framed` |
| N24 | "Erweitert", card "Allgemein": host name | vr1 | VR1b | `hostname`; shown once, as a fact | `KeyValueList` |
| N25 | Link "change in the settings" | vr1 | LATER:after the MVP | Nothing to change there | — |
| N26 | mDNS switch | vr1 | LATER:after the MVP | Write function | — |
| N27 | Card "network and addressing": DNS, gateway, address mode, address, apply | nach-mvp | LATER:after the MVP | Write function | — |

Built interface facts, routing card and plugin parts stay.

## Aktivität

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| A1 | Tabs of the page | vr1 | NEVER | Only "Dienste" is built in VR1; one view needs no tabs | — |
| A2 | Buttons restart and shutdown at the top | vr1 | VR1b | The built card, moved above the list | `pages/ActivityPower` |
| A3 | Tab "Protokoll" with its pane | reserve | LATER:after the MVP | No log route (ORB-LOG-001 reserve) | — |
| A4 | Log filters: range, 24 hours, level, source, search, follow | reserve | LATER:after the MVP | With A3 | — |
| A5 | Tab "Dienste" | vr1 | VR1b | `services`; exists | `pages/Activity` |
| A6 | Failed count | vr1 | VR1b | `services.counts.failed` | `pages/Activity` |
| A7 | Search field and state filter | vr1 | VR1b | Built | `pages/Activity` |
| A8 | Table: service, state, start mode, note | vr1 | VR1b | Built list, restyled | `pages/Activity` |
| A9 | Buttons start, stop, restart in each row | vr1 | VR1b | Look only: the built panel "Aktionen" with its rules stays | `pages/Activity` |
| A10 | Confirmation of a service action | vr1 | VR1b | Built rules; inline as today | `pages/Activity` |
| A11 | Footer note about one-time tasks and own services | vr1 | VR1b | Text | `pages/Activity` |
| A12 | Tab "Prozesse" with sortable table | reserve | LATER:after the MVP | No process data | — |
| A13 | Tab "Änderungen": table time, account, what, target, result | vr1 | LATER:after the MVP | No route reads the audit; no step covers it. Labelled vr1 | — |
| A14 | Filter by kind, note "last 500", note "not editable" | vr1 | LATER:after the MVP | With A13 | — |

## Update

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| U1 | Card Oarfish: state badge, installed, available | vr1 | VR1b | `update` | `Card`, `Badge` |
| U2 | Release notes as points; signature verified | vr1 | VR1b | `available.notes`, `verified`; notes stay plain text | `pages/Update` |
| U3 | Size; "during the update"; "on failure" | vr1 | VR1b | `download_size`; fixed texts | `pages/Update` |
| U4 | Stated duration of the update | vr1 | NEVER | Invented value (specification 7.1) | — |
| U5 | Step bar: load, signature, switch, health, done | vr1 | VR1b | `job.step` | new `StepList` |
| U6 | Last check and "Jetzt prüfen" | vr1 | VR1b | Built | `pages/Update` |
| U7 | "Installieren" with confirmation | vr1 | VR1b | Built inline confirmation with password | `pages/Update` |
| U8 | Card "System": packages by class, plan, two install buttons | osu1 | LATER:OSU1 | No system update function | — |
| U9 | Strip: channel | vr1 | VR1b | `available.channel`, only when a release is offered | `pages/Update` |
| U10 | Strip: "nothing is installed automatically" | vr1 | VR1b | Text | `pages/Update` |
| U11 | Strip: last update | vr1 | VR1b | `last_result` | `pages/Update` |
| U12 | Link "earlier updates under Änderungen" | vr1 | LATER:after the MVP | With A13 | — |
| U13 | Link "change channel" | vr1 | LATER:after the MVP | No channel setting | — |

Built states the mockup lacks stay: notices, staged release, component second confirmation, failure, rollback.

## Erweiterungen

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| E1 | Tabs "Installiert", "Verfügbar" | vr1 | VR1b | As two headed groups on one page, not as tabs | `plugin/lazy/PluginsPage` |
| E2 | Tab "Updates" with count, update list and button | vr1 | NEVER | First-party plugin code is part of the `oarfish` binary; it updates with Oarfish (D-C121) | — |
| E3 | Plugin card: icon, name, state badge, purpose | vr1 | VR1b | `plugins`, `plugins/detail` | `Card`, `Badge` |
| E4 | Card: vendor | vr1 | VR1b | `publisher` of the detail | `PluginsPage` |
| E5 | Card: version | vr1 | VR1b | `version` | `PluginsPage` |
| E6 | Card: update badge and tags "off by default", "preview" | vr1 | NEVER | See E2; no such property exists | — |
| E7 | Button "open" | vr1 | VR1b | Link to the plugin page when it has one | `PluginsPage` |
| E8 | On and off switch with confirmation | vr1 | VR1b | Stays the built buttons "Aktivieren", "Deaktivieren" | `PluginsPage` |
| E9 | Menu "details", "uninstall" | vr1 | VR1b | Buttons, no popover menu | `PluginsPage` |
| E10 | Details dialog | vr1 | VR1b | `plugins/detail` | `plugin/lazy/Dialog` |
| E11 | Install dialog with the seven points | vr1 | VR1b | Built dialog covers all seven points of specification 7.3 and more; restyle | `PluginsPage` |
| E12 | Install progress | vr1 | NEVER | No progress source; the built busy state stays | — |
| E13 | Uninstall dialog | vr1 | VR1b | Built, with "delete data" | `PluginsPage` |
| E14 | Update dialog | vr1 | NEVER | See E2 | — |
| E15 | Failure box with "try again" | vr1 | VR1b | Built `retry` | `PluginsPage` |
| E16 | Empty notes of the groups | vr1 | VR1b | Built empty state | `EmptyState` |
| E17 | Note "only from signed releases" | vr1 | VR1b | True text | `PluginsPage` |
| E18 | Catalogue entry containers | vr1 | LATER:G10 | Plugin not built | — |
| E19 | Catalogue entry Tailscale | vr1 | LATER:G9 | Plugin not built | — |
| E20 | Catalogue entry Netbird | vr1 | LATER:after the MVP | Not in the specification | — |
| E21 | Catalogue entry Oarfish Assist | vr1 | LATER:G11 | Plugin not built | — |
| E22 | Consent dialog of Assist | vr1 | LATER:G11 | Plugin not built | — |
| E23 | Catalogue entry backup | vr1 | LATER:after the MVP | Not built | — |
| E24 | Catalogue entry Web-Terminal | vr1 | LATER:later step | "later step, no VR1 element" (D-C125 item 5) | — |
| E25 | Dialog "connecting one provider disconnects another" | vr1 | NEVER | Contract 11.1 | — |
| E26 | Counts in the subtitle | vr1 | NEVER | See S10 | — |

The catalogue shows only plugins that the device offers. No entry is listed ahead of its step.

## Einstellungen

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| T1 | Tabs "Allgemein", "System", "Sicherheit" | vr1 | VR1b | As section headings on one page, not as tabs | `pages/Settings` |
| T2 | Tab "Board" | nach-mvp | LATER:after the MVP | Board tuning | — |
| T3 | Mode "Hell", "Dunkel", "Automatisch" | vr1 | VR1a | D-C125 item 3 | new `ThemeChoice` |
| T4 | Text size, reduce animations | nach-mvp | LATER:after the MVP | No setting; the system preference for motion is followed | — |
| T5 | Notification switches | vr1 | LATER:after the MVP | No notification function, although labelled vr1 | — |
| T6 | Language | vr1 | VR1b | Built | `LanguageSwitch` |
| T7 | Region and date format | vr1 | LATER:after the MVP | No setting | — |
| T8 | Card "Dashboard": start page, live values, header clock | vr1 | LATER:after the MVP | No function | — |
| T9 | Host name field and save | vr1 | LATER:after the MVP | Write function; ONB1 shows the name (read-only), ONB2 lets the person change it in the assistant and on Einstellungen (D-C137) | — |
| T10 | mDNS switch | vr1 | LATER:after the MVP | Write function | — |
| T11 | Time: NTP switch, server, time zone | vr1 | LATER:after the MVP | No function | — |
| T12 | Oarfish update: installed, available, link | vr1 | VR1b | `about` and the update notice; the link leads to Update | `pages/Settings` |
| T13 | Channel select | vr1 | LATER:after the MVP | No setting | — |
| T14 | Update notice switch | vr1 | VR1b | `update_notice` | new `Switch` |
| T15 | Restart and shutdown | vr1 | NEVER | Specification 7.2 places them on Aktivität; one entry point | — |
| T16 | User: name, role | vr1 | VR1b | `session.username`; one role exists | `pages/Settings` |
| T17 | Password "change" | vr1 | VR1b | Link to Konto | `pages/Account` |
| T18 | Password dialog on this page with 8-character rule | vr1 | NEVER | Konto is the one place; the minimum is 12 characters | — |
| T19 | Sessions "end others" | vr1 | LATER:after the MVP | No route | — |
| T20 | Local network address, switch, certificate, fingerprint | vr1 | VR1b | `settings`; built buttons and rules stay | `pages/Settings` |
| T21 | Automatic sign-out select | vr1 | LATER:after the MVP | No setting | — |
| T22 | Link to the network page | vr1 | VR1b | Link | `pages/Settings` |
| T23 | Export and import of configuration | nach-mvp | LATER:after the MVP | No function | — |
| T24 | Factory reset | nach-mvp | LATER:after the MVP | No function | — |
| T25 | Board strip; performance, zram | nach-mvp | LATER:after the MVP | No function | — |
| T26 | Board: WLAN power save, Bluetooth | nach-mvp | LATER:after the MVP | No function | — |
| T27 | Board: HDMI, status LED | nach-mvp | LATER:after the MVP | No function | — |
| T28 | Board: power supply and throttling | nach-mvp | LATER:after the MVP | No data (ORB-DASH-004, step T1 behind the MVP) | — |
| T29 | Generic confirmation modal of the page | — | NEVER | One shared dialog (S19) | — |

Built rollback notice, about card and plugin settings sections stay.

## Apps

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| C1 | Four summary tiles | g10 | LATER:G10 | Container plugin | — |
| C2 | Tabs Apps, Images, Volumes, Einstellungen | g10 | LATER:G10 | The G10 design stop decides page or listed exception | — |
| C3 | Runtime filter, text filter, "add app" | g10 | LATER:G10 | Same | — |
| C4 | Container list with row menu | g10 | LATER:G10 | Same | — |
| C5 | Images with pull dialog | g10 | LATER:G10 | Same | — |
| C6 | Volumes with create dialog | g10 | LATER:G10 | Same | — |
| C7 | Runtime, registry, updates, network defaults, clean-up | g10 | LATER:G10 | Same | — |
| C8 | Create dialog with catalogue | g10 | LATER:G10 | Same | — |
| C9 | Log dialog and remove dialog | g10 | LATER:G10 | Same | — |

## Dateien

| # | Element | Label | Class | Reason | Repository |
|---|---|---|---|---|---|
| F1 | Tabs "Freigaben", "Datei-Manager" | f2 | LATER:F2 | Files are built in F2 | — |
| F2 | List of shares | f2 | LATER:after the MVP | Network shares are not part of F2 (read-only files) | — |
| F3 | Two-pane reading view, view toggle, search, swap | f2 | LATER:F2 | Read-only | — |
| F4 | New folder, upload, mount remote, copy, move | nach-mvp | LATER:after the MVP | Write functions | — |
| F5 | Row menu, modal, toast | — | LATER:F2 | F2 designs them with the shared components | — |

## Points checked specifically

| Question | Finding |
|---|---|
| Aktivität "Dienste" | Exists (`services`). VR1b. |
| Aktivität "Änderungen" | No route reads the audit, specification 7.2 does not list it for Activity, no roadmap step builds it. Labelled vr1 in the mockup; later. |
| Dashboard "Apps" card, container lines on Gerät | G10. The card as a table would also break the contract. The built host card already names container engines. |
| Install dialog against specification 7.3 | The built dialog shows purpose and publisher, platforms, capabilities, packages, effects, removal behaviour and host findings, plus data and the administration-mode sentence. The mockup adds no missing point. |
| Netzwerk "Fernzugriff" | The six state words are those of contract 11.1. The mockup lacks the object state (section 7) and allows only one connected provider, which the contract does not. G9 builds it. |
| Speicher tabs | Arrays are behind the MVP, so one view is left. No tabs. |
| Docker, Podman | G10. |
| Tailscale | G9. |
| Netbird | Not in the specification. After the MVP. |
| Assist | G11. |
| Files | Reading F2; writing and shares after the MVP. |
| Backup, Bluetooth, firewall, WLAN switching, fixed address, RAID | After the MVP. No element is built in VR1. |

No tab bar is needed anywhere in VR1, so no tab component is built.

## Defects not carried over

| Defect | Rule it breaks |
|---|---|
| Literal colours in page styles | All colours are tokens |
| Input border at 1.63:1 | 3:1 for component borders |
| Danger button border at 1.99:1 | 3:1 |
| Amber pill border at 1.45:1 | 3:1 |
| Light amber bar at 2.69:1 on its track | 3:1 for graphics |
| Fixed pixel card heights that hide overflow | Reflow (WCAG 2.2 AA) |
| Dialogs as plain overlays without focus trap or inert page | ORB-NFR-011 |
| Switches without name, role or state | ORB-NFR-011 |
| Messages that vanish by themselves | ORB-NFR-011 |
| Tab-styled buttons without tab behaviour | ORB-NFR-011 |
| Focus outline removed on fields | Visible focus |
| Sticky header and sticky scrolling bar that can cover focus | Focus not obscured |
| Popup menus without focus handling | ORB-NFR-011 |
| Sample personal and hardware values shown in fields | No personal data in the product |
| Password rule of 8 characters | The minimum is 12 |
| Text below 12 px | Smallest text size is 12 px |
| "Live" and "last seen" shown without a source | Specification 7.1 |
| Information only in tooltips | Keyboard and touch access |
| Markup built from strings | Untrusted data must not become HTML |
