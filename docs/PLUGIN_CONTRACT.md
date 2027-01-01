# Plugin contract

- Status: **Accepted, normative.** Contract version **1**, revision **1** (revision 0 on 2026-12-08, D-C121; revision 1 on 2026-12-13, D-C124: the provider contract `diagnostic.probe`, section 11.3; section 8 item 6 clarified on 2026-12-31 with D-C191: the rule binds plugin processes and elements, and the core scheduler of the plugin `monitor` is the named exception, [ADR 0031](adr/0031-monitoring-plugin.md) — no machine-checked table changed, so version and revision stay 1.1). Version 1 is built: G8.1 built the machine-readable form and the SDK, G8.3 the plugin host, the renderer and the extension points (D-C124 item 4).
- This file says how a plugin integrates into Oarfish, how it behaves and how it looks. [ADR 0015](adr/0015-plugin-system.md) says how a plugin runs and what the root side checks; [`PLUGIN_AUTHORING.md`](PLUGIN_AUTHORING.md) is the guide for an author. Both were accepted together; a difference between them is a defect and is fixed under [section 13](#13-versioning-and-change-procedure).
- It is its own file so that it can be revised without amending the ADR. How it changes is in [section 13](#13-versioning-and-change-procedure).
- **The numbers of this file were proposals and estimates.** G8.3 built them and measured what a device can measure; section 12 marks each limit that was measured with its value. The others stay design limits.

Words: **must**, **never** and **may** are meant strictly. "The core" is the Oarfish service and its frontend. "The person" is the signed-in administrator.

## Contents

1. [Principles](#1-principles)
2. [Extension points](#2-extension-points)
3. [The element set](#3-the-element-set)
4. [Actions, confirmation and progress](#4-actions-confirmation-and-progress)
5. [Texts](#5-texts)
6. [When a plugin fails, is inactive or is slow](#6-when-a-plugin-fails-is-inactive-or-is-slow)
7. [Host awareness](#7-host-awareness)
8. [What a plugin may never do](#8-what-a-plugin-may-never-do)
9. [GUI-first](#9-gui-first)
10. [Design and accessibility](#10-design-and-accessibility)
11. [Provider contracts](#11-provider-contracts)
12. [Limits](#12-limits)
13. [Versioning and change procedure](#13-versioning-and-change-procedure)
14. [The machine-readable form](#14-the-machine-readable-form)
15. [Listed exceptions](#15-listed-exceptions)

## 1. Principles

1. **The core draws, the plugin describes.** A plugin answers with elements of a closed set; the core renders them with its own components. A plugin ships no script, no style and no HTML.
2. **A plugin extends, it does not replace.** Every core function stays reachable and stays the default.
3. **The core page always works.** A plugin that fails, hangs or is switched off costs a core page nothing but the plugin's own part.
4. **Everything through the GUI.** No plugin needs a shell, a file edit or an installer run.
5. **Observe before acting.** A plugin shows what is already on the host and never changes a foreign setup silently.
6. **A plugin has nothing by default.** It contributes only at the extension points its manifest names, with the capabilities the person granted.
7. **Closed and versioned.** Extension points, elements and limits are closed lists. What is not in the list does not exist.

## 2. Extension points

The closed list of contract version 1. The id is stable; it is what a manifest names in `contributions[].point`.

Table C-1 (machine-checked): extension points.

| Id | What it is | Where it appears | Needs |
|---|---|---|---|
| `page` | A page of the plugin | Reached with the link "Öffnen" in the plugin's row on the page Erweiterungen; no navigation entry of its own (D-C135) | Any granted capability |
| `section` | A section of the plugin inside a core page | On an accepting page (2.2), after the core's own sections, as one card with the plugin's name | Any granted capability |
| `dashboard.card` | One card on the Dashboard | After the core cards, plugins in the order of their id | A read capability |
| `settings.section` | A section on the page Einstellungen | In the area "Erweiterungen" at the end of the page, never between the core's sections | Any granted capability |
| `provider` | An implementation of a core function behind a typed contract (section 11) | Nowhere by itself: the core shows providers in its own page, all in the same way | The capability the provider contract names |
| `object.action` | One action on an object of a core page | In the object's list of further actions, after the core's own actions | Any granted capability |

### 2.1 `page`

- **Elements:** all of section 3.
- **Placement:** no navigation entry (D-C135). The core menu is flat and lists core pages only; a page of a plugin is reached with "Öffnen" in the plugin's row on the page Erweiterungen, which is also the current entry while the page is shown, and the page has a link back to it. The link appears only while the plugin is active (specification 7.1, "Keine Fake-Funktion"). The manifest still carries `group`, an icon and a label key and the core still validates them, but they place nothing; a plugin gets a menu entry only where the specification names it (Apps, G10; Dateien, D-C158, whose page is a listed exception, section 15).
- **Views:** a page has one start view and may have further views of the same plugin, reached by `link_internal` or as the result of an action. The address is `#/x/<plugin id>/<view>`; the core owns the router.
- **Heading:** the core renders the one `h1` from the plugin's label key. The plugin cannot set the document title beyond it.

### 2.2 `section`

Table C-2 (machine-checked): core pages that accept sections.

| Page id | Page | Accepts sections since |
|---|---|---|
| `network` | Netzwerk | 1.0 |
| `storage` | Speicher | 1.0 |
| `device` | Gerät | 1.0 |

- The pages Dashboard (cards only), Aktivität, Update, Einstellungen (through `settings.section` only), Konto, Anmelden, Einrichten and the page "Erweiterungen" accept no section. Dateien, the page of the plugin Files, accepts none; a later revision may add it.
- **Elements:** `text`, `status`, `key_value`, `table`, `meter`, `notice`, `empty`, `group`, `action`, `value_copy`, `link_external`, `link_internal`, `progress`. No `form`, no `output` and no `plan` inside a core page: a workflow belongs on the plugin's own page or in a dialog the core opens for an action.
- **Frame:** the core renders the section as a card with the heading from the plugin's label key and the line "Erweiterung: <name>". The section never sits above core content.
- **Page Netzwerk** (D-C156): a section of the page `network` is drawn in the core's card "Schnittstellen", in the tab of the plugin's interface below the core's values, or in a tab with the plugin's name while that interface is not there. The core's controls for the plugin's software stand beside it. The name of the plugin alone is its heading (D-C179); it is no card of its own. The core's card "Mesh-VPN" links to the tab (`#/network/<plugin id>`). Storage and Gerät show sections on the page as before.

### 2.3 `dashboard.card`

- **Elements:** `status`, `key_value` (at most 4 rows), `meter`, `link_internal` (one, to the plugin's page or section). No action, no form, no output: the Dashboard shows state, it does not change it (ORB-DASH-007).
- **Data:** served from the last answer the core holds; refreshed only while the Dashboard is visible, at most once in the interval of section 12. A card whose answer is older than three intervals is shown with the mark "Veraltet", like the core's cards.

### 2.4 `settings.section`

- **Elements:** `text`, `key_value`, `form`, `action`, `notice`, `status`.
- Settings of a plugin are the plugin's own. A plugin never reads or shows a setting of the core (language, LAN access, certificate, update notice, account).

### 2.5 `provider`

- A provider has no element of its own. It answers typed requests of a provider contract (section 11); the core turns the answers into its own UI.
- Several plugins may provide the same contract. The core shows them side by side and never picks one silently.
- A provider may come with a `section` or a `page` of the same plugin for what the typed contract does not cover (for example a login flow).

### 2.6 `object.action`

Table C-3 (machine-checked): core objects that accept actions.

| Object id | Object | Page | Accepts actions since |
|---|---|---|---|
| `network.interface` | A network interface | Netzwerk | 1.0 |
| `storage.filesystem` | A file system | Speicher | 1.0 |
| `service` | A system service | Aktivität | 1.0 |
| `alert` | A hint on the Dashboard | Dashboard | 1.0 |
| `file` | A file or directory | Files | Reserved: usable when F2 exists |

- An object action has a label key and either opens a view of the plugin with a reference to the object, or runs an action of the plugin with the confirmation of section 4.
- The core passes the object's stable reference (for example the unit name or the interface name), never the object's data.
- A plugin's action never replaces, reorders, renames or hides an action of the core. The core's actions come first; the plugin's are listed under "Weitere Aktionen" with the plugin's name.

### 2.7 Adding an extension point

A new extension point, a new accepting page or a new object is a change of this contract (section 13): additive, a new revision, with a decision. The request states: which requirement it serves, which elements it allows, its limits, how the core page behaves when the plugin fails, and why an existing point is not enough. A point is never added for one plugin's convenience if the same need can be met by a view on the plugin's own page.

## 3. The element set

The closed list of contract version 1 ("U1" in ADR 0015). The core renders each element with the named component of the design system ([`UI.md`](UI.md#components)); an element the core does not know makes the whole answer invalid (section 6).

Table C-4 (machine-checked): elements.

| Element | Renders as | Fields | Limits |
|---|---|---|---|
| `text` | A paragraph | `text_key` with parameters, or `data` (plain text) | 500 characters |
| `status` | `Badge` | `tone` (`neutral`, `success`, `information`, `warning`, `critical`), `label_key` | The word carries the meaning, never the tone alone |
| `key_value` | `KeyValueList` | Rows of `label_key`, `value` (data or a key), optional `note_key`, `mono` | 24 rows; a value 200 characters |
| `table` | A native table that becomes a list on a narrow screen | Columns of `label_key`; rows of cells (data or a key, or one `status`); per row an optional `link_internal` and up to 3 `action`s; a cursor for the next part | 6 columns; 50 rows per answer; a cell 200 characters |
| `meter` | `Meter` | `value` from 0 to 1, `label_key`, `level` (`ok`, `relevant`, `critical`), the value as text | One value |
| `notice` | `Notice` | `tone`, `text_key` with parameters | 2 sentences |
| `empty` | `EmptyState` | `title_key`, optional `description_key`, optional one `action` | Used for "nothing found" and for a plugin's own error state |
| `group` | A sub-heading with children | `title_key`, children | Nesting depth 2; 12 children |
| `action` | A native button | `action` (a name of the plugin), `label_key`, typed arguments, `tone` (`default`, `critical`) | Section 4 |
| `form` | `FormField`s and one submit button | Fields of the kinds `text`, `number`, `select` (closed options), `toggle`, `secret` (write-only); per field `label_key`, optional `help_key`, a validator of the closed set (`required`, `max_length`, `range`, `pattern_id`) | 12 fields; no free regular expression: `pattern_id` names a pattern compiled into the core |
| `plan` | The change preview of specification 5.2, step 4 | Lines of a closed kind (`package`, `service`, `interface`, `route`, `dns`, `firewall`, `listener`, `container`, `data`) with a `text_key` and data | 24 lines. Shown before the confirmation of a Change or Extra action |
| `progress` | A native `progress` with a phase text | The correlation ID of a broker operation; phase keys from the plugin's locale files | One operation; the core reads the progress, the plugin does not push it |
| `output` | Bounded monospace text | `data` (plain text), a cursor for an older part | 64 KiB and 500 lines per answer; the core masks secrets (ORB-LOG-002) and removes control characters before it shows a line; never rendered as markup |
| `value_copy` | A short value with a copy button | `label_key`, `value` | 128 characters; for a device code or an address |
| `link_external` | A link that leaves Oarfish | `label_key`, `url` | `https` only; the host must be in the list the root side holds for the plugin; section 4.4 |
| `link_internal` | A link inside Oarfish | A core page id, or a view of the same plugin | Never a view of another plugin |

Rules for all elements:

1. **Data is text.** Every `data`, `value` and cell is plain text: bounded, without control characters, shown with the page's own escaping. Nothing a plugin sends is ever interpreted as HTML, as a link (outside `link_external`), as a key of the core's texts or as an instruction.
2. **Keys are the plugin's.** A `*_key` names a key of the plugin's own locale files (section 5). A plugin cannot name a key of the core.
3. **No element takes a password** of the Oarfish account. `secret` is for a secret of the plugin's own subject (for example a provider key); its label must never ask for the Oarfish password, and the core adds the line "Dieses Feld gehört zur Erweiterung <name>" to every `secret` field.
4. **No image, no icon of its own, no colour, no size.** A tone is a word of the closed set; the core picks the colour and the icon.
5. **No timer in an element.** Refresh is the core's (section 12).

## 4. Actions, confirmation and progress

### 4.1 An action

An action is a name of the plugin with typed arguments. The person starts it with a button; the core sends it as a state-changing request with its CSRF protection. A plugin can cause a change **only** inside an action; during a view every changing call is refused.

### 4.2 The confirmation level is the operation's

The level comes from the catalogue of the root side for the operations the action uses (ADR 0014 S3), **never from the plugin**. The core opens the dialog; a plugin cannot open, style or word a confirmation dialog.

Table C-5 (machine-checked): confirmation levels.

| Level | When | What the person sees |
|---|---|---|
| None | The action changes only the plugin's own view or state | No dialog |
| State | A read without arguments that only reports a state | No dialog; a session is enough |
| Content | Reading content as root (for example container logs) | The administration mode |
| Change | A change that can be undone | The administration mode and one dialog that says what happens, with the `plan` if the action has one |
| Extra | A change that can cut access or is close to root (for example a root-equivalent deployment) | The administration mode and a second, separate dialog that names the consequence |
| Commit-confirmed | Network and certificate settings of the core | Never available to a plugin |

- The dialog's title, its buttons, the sentence about the administration mode and the sentences for effects, capabilities and packages are the core's texts. The plugin contributes the `plan` and one sentence of its own (`confirm_key`), shown below the core's text and marked with the plugin's name.
- A `critical` action that the catalogue rates lower is still shown at the catalogue's level; a plugin cannot lower a level, and it cannot raise one to imitate a core dialog.

### 4.3 Progress

A long operation runs as a worker of the broker. The action's answer names its correlation ID; the view shows a `progress` element bound to it. The core reads the progress and the result; a lost browser, a restart of the core or the end of the administration mode does not stop the operation. The result is one of the closed codes of the operation, shown with the plugin's sentence for that code and, on a failure, with the next step.

### 4.4 External links

- Shown in full as text before anything opens. The core opens a dialog "Sie verlassen Oarfish" with the address and the plugin's name; only the person's click opens it, in a new tab, without a referrer and without access to the Oarfish page.
- Never opened by itself, never in a frame, never as a redirect.
- A login flow (for example of a mesh VPN) shows the address with `link_external` and the code with `value_copy`, and a `status` that the core refreshes. A login into a foreign network is a way in: its start is an action of the level the catalogue sets, with its own dialog. For the first provider, `tailscale`, the core draws this flow itself and the login address never reaches the plugin ([ADR 0016 A2](adr/0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented)).
- The hosts an external link of a plugin may name are the root side's: the privilege broker's table of plugins holds them per plugin and answers them with `plugin.list` (`link_hosts`). A manifest cannot name or widen them.

## 5. Texts

- Every text of a plugin is in its locale files, **German and English with identical keys**; a test fails when a key is missing in one. A plugin never sends a sentence as data in place of a key.
- The text rules of [`UI.md`](UI.md#text-rules) hold: plain language, short sentences, the Sie-form in German, no exclamation mark, the terms of the core ("Hinweis", "Arbeitsspeicher", "Gerät"), "Unbekannt" and "Nicht verfügbar" for a missing value.
- Texts are plain text with named placeholders (`{name}`); no markup. A placeholder is filled with data and escaped by the core.
- The core's own texts about a plugin (the installation dialog, capabilities, effects, packages, host states, refusals, the failure states of section 6) are in the core's locale files and cannot be changed by a plugin.

## 6. When a plugin fails, is inactive or is slow

Table C-6 (machine-checked): behaviour per extension point.

| Extension point | Inactive or not installed | Slow (past the time budget of section 12) | Failed or invalid answer |
|---|---|---|---|
| `page` | No link "Öffnen"; the address shows the first core page | The page frame with "Wird geladen …", then the error state at the deadline | The page frame with the error state and "Erneut versuchen"; the navigation and every other page work |
| `section` | Nothing: no card, no placeholder | The core page is complete without it; the card shows "Wird geladen …", then the error state | A compact error state inside the card; the core page is untouched |
| `dashboard.card` | Nothing | The last answer with "Veraltet", or nothing if there is none | The last answer with "Veraltet", then a compact "Nicht verfügbar" |
| `settings.section` | Nothing | As `section` | As `section` |
| `provider` | The core's page shows the function without this provider | The provider's row says "Antwortet nicht" | The provider's row says "Nicht verfügbar"; other providers and the core's own data are untouched |
| `object.action` | The action is not listed | The dialog or view shows "Wird geladen …" | An error message; the object and the core's actions are untouched |

- The core renders its own content first and asks for a plugin's part afterwards. A plugin never delays the first paint of a core page.
- An answer that breaks a limit, names an unknown element or member, or is not well-formed is **invalid as a whole**: nothing of it is shown. The core does not cut an answer to make it fit.
- A plugin in the state `failed` (ADR 0015 P6) is not started by a page. Its contributions show the error state with a link to the page "Erweiterungen".
- Error states are the core's texts. They never show a plugin's raw error.

## 7. Host awareness

The rules of [ADR 0015 P10](adr/0015-plugin-system.md#p10-host-awareness), as far as a plugin must follow them.

1. **Read through the inventory.** A plugin learns what is on the host from the facts of the host inventory, through its capability `host.read:<domain>`, for the software its manifest names. It never probes the host on its own.
2. **Show the state of every host object it deals with,** with the core's words: "Nicht installiert", "Bereits vorhanden, nicht von Oarfish eingerichtet", "Bereits vorhanden, wird von Oarfish gesteuert", "Von Oarfish eingerichtet", "Von Oarfish eingerichtet, außerhalb geändert". A plugin never shows a foreign object as its own.
3. **Before the first action on a foreign object,** the person confirms a dialog of the core that names the object. Without it the plugin shows the object read-only.
4. **Before every action that creates or changes a host object,** the view shows a `plan`, and the action carries the preflight id of the facts shown. A refusal of the root side (`host_*`) is shown with the core's sentence for it; a plugin never retries a refused action by itself and never offers a way around it.
5. **Unknown is not absent.** When a fact is `unknown`, the plugin offers no action that depends on it.
6. **Declare what it touches.** The manifest's `host.touches` and `effects` name every kind of host object an action may create or change. An action that touches something else is a defect of the plugin.
7. **A provider reports its claims** (11.1) truthfully and before it activates them.
8. **Never remove, replace or reconfigure what Oarfish did not set up.** Removal is offered only for an object in the state `managed`.

## 8. What a plugin may never do

1. **Never replace, overlay or imitate** the sign-in, the setup, the administration mode and its password dialog, the update of Oarfish, the LAN access, certificate and security settings, a confirmation dialog of the core, a refusal of the core, or the page "Erweiterungen" with its permission dialog.
2. **Never ask for the Oarfish password** or any credential of the Oarfish account, in any element.
3. **Never ship scripts, styles, HTML, fonts, images or frames.** The Content Security Policy of the core does not change for a plugin.
4. **Never replace a core function** or make one unreachable; never change, hide or reorder a core page's own content, navigation entry or action.
5. **Never contribute outside its manifest,** and never to another plugin's page or view.
6. **Never act without the person:** no change outside an action, no background work, no timer, no action at the core's start. This rule binds plugin processes and plugin elements. The one exception is the core itself: while the first-party plugin `monitor` is active, the core runs one scheduler with a closed, compiled-in job table ([ADR 0031](adr/0031-monitoring-plugin.md), D-C191); no plugin ships a timer or code that runs by itself.
7. **Never reach the root side by itself:** no broker or helper socket, no grant, no program started for a privileged purpose.
8. **Never name a package, a source, a key, a unit file, a path, a command or an address for the root side to use.** These are compiled into the root side (ADR 0014 S4).
9. **Never loosen a permission of the host:** no change of a socket's mode, no group membership, no firewall opening beyond what its dialog named.
10. **Never send a secret towards the core** or write one to a log; never show a stored secret again.
11. **Never claim a state it did not read:** no "connected", "up to date" or "all fine" from old or missing data (text rule 8 of [`UI.md`](UI.md#text-rules)).
12. **Never hide** that a system package, a service or a network change is needed (specification 7.3).

## 9. GUI-first

1. Every setting of a plugin is reachable in the GUI, in its `settings.section` or on its page.
2. Every workflow of a plugin is complete in the GUI: installation, the installation of its system package, sign-in to its service, daily use, repair after a failure, deactivation, removal and the deletion of its data.
3. No plugin has a configuration file that a person is meant to edit, a command a person is meant to run, or a step that needs an installer run.
4. A function is finished only when its happy path, its validation errors, its failure and its recovery path are in the GUI and the state is read again after the action (specification 7.4).
5. Where a plugin cannot do something through the GUI, it does not offer it. It never points to a shell as the normal way.
6. The one path outside the GUI is the emergency switch of specification 13.3 (ADR 0015 P6). It is recovery, not use.

## 10. Design and accessibility

1. A plugin's contributions are rendered by the core's components with the core's tokens ([`UI.md`](UI.md#design-tokens)); a plugin has no visual choice beyond the closed fields of an element.
2. The same checks as for a core page hold for every extension point with a plugin in it ([`UI.md`](UI.md#accessibility)): contrast, a visible focus, target size, one `h1` per page with no skipped heading level, native interactive elements only, no meaning by colour alone, reflow at 320 CSS pixels, both colour schemes, forced colours.
3. Headings: the core sets the level. A `page` has the `h1`; a `section` or card has an `h2`; a `group` has the next level.
4. Live regions are the core's. A plugin's contribution is never announced by itself; an error state uses the roles of `EmptyState`.
5. The states of [`UI.md`](UI.md#states) exist for every contribution: loading, loaded, stale, error, empty.
6. Every element has a test in the core for its limits and its accessible name; a plugin is tested with its views against the renderer in both languages.
7. Size: the renderer is loaded only when a plugin contributes; the initial frontend stays within ORB-NFR-006.

## 11. Provider contracts

A provider contract is a typed request and answer between the core and a plugin, with its own version. Version 1 of this file **defines** two product contracts, 11.1 and 11.2; neither is built in G8, and each is completed by the design stop that builds its first provider. Revision 1 adds the diagnostic contract 11.3, which G8.3 builds.

### 11.1 `network.connectivity`, version 1 (definition; first provider `tailscale`, G9.1)

A way to reach the device or other networks beyond the local network, for example a mesh VPN. Needs the capability `host.read:network` and the read capability of the plugin's own subject.

| Request | Answer |
|---|---|
| `state` | `state` of the closed set `not_installed`, `stopped`, `needs_login`, `connecting`, `connected`, `error`; the object state of section 7 (`absent`, `foreign`, `in_use`, `managed`, `drifted`); up to 4 addresses; the interface name; a network name as data |
| `claims` | What the provider holds or would hold when active: `interface`; up to 16 `prefixes`; `default_route`, `dns`, `firewall` (each `no`, `would`, `active`) |

- **The first provider** ([ADR 0016](adr/0016-tailscale-plugin.md) T4) answers `state` with `state`, `object_state`, `addresses`, `interface` and `network` (the network's name as data), and `claims` with `interface`, the node's own addresses as `prefixes`, and `default_route`, `dns` and `firewall` as `no`. The core reads `state` for the card "Fernzugriff" (D-C132, `GET /api/v1/plugins/connectivity`, [`AUTH.md`](AUTH.md#plugin-routes-g83)), once when the page Netzwerk opens and when the plugin list changes; `claims` and the conflict decision come with their consumer.
- **Conflicts are the core's decision.** The core compares the claims of all active providers and of the foreign holders the host inventory sees. `default_route` and `dns` have one holder each; a second claim is refused (`host_provider_conflict`) with the holder named. Overlapping prefixes are shown as a hint before activation.
- In the MVP no provider may claim `default_route` (ORB-TS-007, ORB-NET-003).
- Connect, disconnect, sign-in and sign-out are **actions** of the plugin's own `section` or `page` (section 4), not requests of this contract; the contract carries state only.
- The core shows all providers in one card "Fernzugriff" on the page Netzwerk, each with its plugin's name, its state as a word, its first IPv4 address and the link to the tab of its section (D-C132, D-C156). Local access without any provider stays complete (ORB-NET-004).
- Whether Oarfish itself listens on a provider's interface is not part of this contract (ADR 0015 P10 H6).

### 11.2 `files.source`, version 1 (definition; the first provider completes it)

A further root for the page Dateien that belongs to another plugin than Files (ORB-FIL-005); it needs Files to be active as well. Needs the capability `files.source`.

| Request | Answer |
|---|---|
| `roots` | Up to 4 roots, each with an opaque id, a label key and `read_only` (always `true` in version 1) |
| `list` (root id, an opaque position, a cursor) | Up to 200 entries: name as data, kind (`file`, `directory`, `other`), size, time, an opaque position |
| `read` (root id, an opaque position, an offset) | One part of at most 192 KiB and whether more follows |

- Positions are opaque values of the provider. The core never builds a path for a provider and never passes one from the browser.
- The core applies its own rules to everything a provider returns: the size limit, the audit entry per access, text only (ORB-FIL-004). Content is not masked (D-C136); a provider must not offer a root that holds secrets. A provider's root appears only while its plugin is active.
- A provider never serves a path of the core's block list (ORB-FIL-002); the root side enforces this for any root a typed operation reads.
- Writing is not part of version 1 (specification 4.3).

### 11.3 `diagnostic.probe`, version 1 (built by G8.3; revision 1)

A check of the plugin system itself: it proves that the core can ask a provider, decode its typed answer and show it. Needs the capability `system.read`. Added by D-C124 item 3.

| Request | Answer |
|---|---|
| `state` | `state` of the closed set `ready`, `degraded`; `version`, the plugin's version as data (`major.minor.patch`, optionally a suffix) |

- **Diagnostic, never a product function.** The core never offers this contract to a product plugin: only the plugins of the core's own list of diagnostic plugins (in version 1.1: `probe`) may provide it, and the manifest decoder refuses it from any other.
- The core shows the answer **only** on the plugin's own entry of the page "Erweiterungen", as one line "Selbsttest: bereit" or "Selbsttest: eingeschränkt", never on another page.
- A manifest that provides it needs `contract_revision_min` 1 (section 13 rule 4).
- The answer is at most 16 KiB; anything beyond the two members, another state or another form of the version makes the answer invalid as a whole (section 6).

### 11.4 Adding a provider contract

As 2.7. A provider contract is added only for a function the core already has or decides to have; a plugin cannot define one.

## 12. Limits

Table C-7 (machine-checked): limits per plugin and per page. All are proposals.

| Limit | Value |
|---|---|
| `page` contributions per plugin | 1 page, 8 views |
| `section` contributions per plugin and page | 1 |
| Plugin sections per core page, all plugins | 4 |
| `dashboard.card` per plugin | 1 |
| Plugin cards on the Dashboard, all plugins | 4 |
| `settings.section` per plugin | 1 |
| `object.action` per plugin and object kind | 2 |
| Plugin actions shown per object, all plugins | 4 |
| Providers per plugin and contract | 1 |
| Elements in one answer | 40 |
| Size of one answer | 256 KiB; a `dashboard.card` 2 KiB; a `section` 16 KiB |
| Calls of the plugin to the core per view | 4, of which at most 1 privileged read |
| Time budget until the placeholder becomes an error: `page` | 5 s |
| Time budget: `section`, `settings.section`, `object.action`, `provider` | 3 s |
| Minimum age before the core asks again: `dashboard.card` | 60 s |
| Minimum age: `section`, `provider` | 10 s |
| Minimum age: `page`, while it is open | 5 s; a plugin may ask for a longer one, never a shorter one |
| Refresh without a viewer | Never |
| Locale file per language | 64 KiB |
| Manifest | 16 KiB |

When more plugins contribute than a page limit allows, the core shows the first by plugin id and one line "Weitere Erweiterungen" that links to the page "Erweiterungen". A manifest that breaks a per-plugin limit is invalid.

**Built and measured (G8.3, D-C124 item 4).** Every limit of table C-7 is enforced as written: the per-plugin ones by the manifest decoder, the per-answer ones by the core's answer check and by the SDK before it sends, the time budgets and minimum ages by the plugin host, the per-page ones by the renderer (ADR 0015 [amendment A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented)). The table keeps its values. A value that a device measured is listed here with the measurement; a limit not listed here is a design limit, not measured.

- *Measured:* none yet. The device checks of the G8.3 release record the time from the start of a plugin to its first line, the time of a view, and the resident sizes of the service and of `probe`, and add them here in the results pull request.

## 13. Versioning and change procedure

1. **The contract has a version and a revision,** written `1.0`. The version rises with a breaking change, the revision with an additive one.
2. **Additive** (a new revision): a new extension point, accepting page, object, element, optional field, provider contract or provider request; a higher limit. A plugin written for `1.0` works unchanged with `1.3`.
3. **Breaking** (a new version): removing or renaming anything; a new required field; a lower limit; a changed meaning; a changed behaviour of section 6.
4. **In the manifest:** `contract_min` and `contract_max` are the versions the plugin works with; `contract_revision_min` is the lowest revision of `contract_max` it needs. The core activates a plugin only when it supports a version in that range at that revision or a higher one; otherwise the plugin is `incompatible` with the reason shown (ORB-PLG-001).
5. **How long an old version is kept.** When version N+1 exists, the core keeps version N for at least twelve months after the first release that carries N+1, and never drops it in a patch release. Dropping it needs a decision and a line in the release notes of the release before.
6. **Every change needs a decision.** A change of this file is a pull request that changes this file and its machine-readable form together and carries an entry in [`DECISIONS.md`](DECISIONS.md). A new version also needs an amendment of ADR 0015. Nobody changes a limit in code alone: the test of section 14 fails.
7. **Before the acceptance of the MVP,** version 1 may still change in a breaking way with a decision, because no plugin outside this repository exists. From the first external plugin on, rule 3 holds without exception.
8. **Who proposes.** A design stop of a plugin (G9.0, G10, G11, F1) may propose a revision; it does not make one. The proposal names what 2.7 asks for.

## 14. The machine-readable form

The first build step of G8 (G8.1, part B) adds the same content as data: the extension points, the accepting pages and objects, the elements with their fields and limits, the confirmation levels, the behaviour table and the limits. **A test keeps both equal:** it reads the tables marked "machine-checked" in this file and compares them with the data, as the tests of the broker compare the catalogue and the worker argument lists with their documents. A difference fails the build, in either direction. The manifest decoder, the renderer and the plugin host use that data and no second list.

## 15. Listed exceptions

A view that the element set cannot express may be compiled into the core frontend ("U2" in ADR 0015) **only** if it is listed here. An exception is first-party only, is reviewed like a core page, keeps every rule of sections 8 to 10, and gets its data from its plugin through the same protocol.

Table C-8 (machine-checked): listed exceptions.

| Plugin | View | Reason | Decision |
|---|---|---|---|
| files | manager | Two panes with selection, drag and drop, upload and an editor cannot be said with the elements of C-4. The page is the core page `#/files`; no plugin process runs for it. | D-C158 |
| monitor | overview | One compact row per check with state, last run, interval and a run button, plus a settings dialog, cannot be said with the elements of C-4. The page is the core page under Erweiterungen; no plugin process runs for it, the state lives in the service. | D-C197 |

Candidates that their design stops may propose: the deploy assistant of the containers plugin (G10) and the conversation view of Oarfish Assist (G11). Before an exception is proposed, the design stop shows why a new element would not serve better; a new element helps every plugin, an exception helps one.
