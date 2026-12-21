# VR0 design: tokens, shell, theme, components, pages

Planned state after VR1a and VR1b. Paths are under `frontend/src`. The token and accessibility rules of [`UI.md`](../UI.md) stay; this file says what changes.

## Tokens

The mockup's colours are largely the ones in `styles/tokens.css`. Only the rows below change. All ratios are computed.

### New colours

| Token | Light | Dark | Use |
|---|---|---|---|
| `--color-surface-soft` | `#f8fafc` | `#152636` | Quiet fill inside a card: fact boxes, quiet buttons |
| `--color-accent-hover` | `#045050` | `#53b8ba` | Hover of the primary button |
| `--color-backdrop` | `rgb(15 23 32 / 0.36)` | `rgb(0 0 0 / 0.55)` | Behind a modal dialog; carries no text |

Pairs to add to `styles/contrast-pairs.ts`:

| Foreground on background | Minimum | Light | Dark |
|---|---|---|---|
| `text` on `surface-soft` | 4.5 | 12.46 | 13.55 |
| `text-secondary` on `surface-soft` | 4.5 | 6.45 | 7.72 |
| `text-disabled` on `surface-soft` | 4.5 | 5.03 | 5.48 |
| `accent` on `surface-soft` | 4.5 | 6.30 | 8.00 |
| `critical-fg` on `surface-soft` | 4.5 | 7.02 | 7.33 |
| `focus-ring` on `surface-soft` | 3 | 3.99 | 10.68 |
| `border-strong` on `surface-soft` | 3 | 4.62 | 5.14 |
| `accent-fg` on `accent-hover` | 4.5 | 9.26 | 7.68 |

`--color-backdrop` is not a hex value, so the colour pair checks do not cover it.

### Changed values

| Token | Now | New |
|---|---|---|
| `--radius-sm`, `-md`, `-lg` | 4, 6, 8 px | 9, 14, 20 px. `--radius-full` stays |
| `--shadow-card` light | one layer | `0 1px 2px rgb(15 23 32 / 0.04), 0 4px 16px rgb(15 23 32 / 0.05)` |
| `--shadow-card` dark | one layer | `0 1px 2px rgb(0 0 0 / 0.4)` |
| `--shadow-raised` light, dark | one layer | `0 20px 60px rgb(15 23 32 / 0.28)`, `0 20px 60px rgb(0 0 0 / 0.5)` |
| `--weight-bold` | none | 700, page title and big numbers |

After comparing the builds with the mockup (VR1a), the owner asked for its sizes, so that a page fits a laptop window: `--text-lg` 18 px, `--text-xl` 20 px, `--text-2xl` 28 px, `--text-3xl` 36 px, `--sidebar-width` 15.5 rem, card gaps of 14 px, soft button borders and no meter border. The page title uses `--text-2xl`. The big number of a metric tile uses the new token `--text-3xl`. Body text stays `--text-md`.

### Not taken

| Mockup value | Reason | Used instead |
|---|---|---|
| Softer accent fill | Repository value already passes | `--color-accent-subtle-bg` |
| Light amber meter fill | 2.69:1 | `--color-warning-border` |
| Pale input border | 1.63:1 | `--color-border-strong` |
| Pale danger border | 1.99:1 | `--color-critical-border` |
| Pale amber border | 1.45:1 | `--color-warning-border` |
| Header, track and signal fills, dashed border | No use in VR1 | `--color-surface`, `--color-surface-muted` |
| Tall header | Less room for content | the header strip as built |

### Category colours

VR1 uses none. The mockup's six array and share hues appear only in elements classified later. Its violet and teal accents map to `information` and `neutral`.

## Shell and header

| Topic | Rule |
|---|---|
| Sidebar, from 60 rem | 14 rem: brand, administration-mode bar, navigation, version line. The user menu and the account entry leave the sidebar |
| Order | One flat list, no group headings (D-C135, it was grouped in VR0): Dashboard, Hardware (was Gerät), Speicher, Netzwerk, Aktivität, Erweiterungen, Einstellungen. Update is an area of Einstellungen; plugin pages have no entry and are opened from Erweiterungen |
| Erweiterungen entry | Only when a plugin is available (built rule). Moves before Einstellungen (specification 7.2). New puzzle-piece icon |
| Header strip | The first row of the main column: page title, the connection indicator on pages with a stream, the user menu. The update notice stays directly below it. Not sticky, not translucent |
| Below 60 rem | The built wrapping top bar with brand, administration-mode bar and navigation. The header strip is below it, with the user menu. Nothing is sticky, nothing scrolls sideways |
| Phone, below 40 rem | The header strip wraps: title first, indicator and user menu on the next line |
| Skip link, landmarks | Unchanged: skip link to `main`, one `nav`, one `main`, one `h1` per page, focus on the `h1` after a route change |

One user menu exists in the page. `AppShell` hands it to `PageHeader` as a snippet in the Svelte context; `PageHeader` renders it as its last item.

## Theme choice

| Topic | Rule |
|---|---|
| Choices | "Hell" / "Light", "Dunkel" / "Dark", "Automatisch" / "Automatic"; default "Automatisch" |
| Place | Einstellungen, card "Darstellung" / "Appearance", a labelled group of three buttons with `aria-pressed`, the form of `LanguageSwitch` |
| Storage | `localStorage`, key `oarfish.theme`, values `light` and `dark`. "Automatisch" removes the key. Any other value counts as "Automatisch" |
| Storage refused | The choice holds until the page is loaded again |
| Document | `data-theme="light"` or `"dark"` on `html`; no attribute for "Automatisch" |
| Server | Nothing is sent. No route, no setting, no audit entry |

### First paint under the content security policy

The policy is `default-src 'self'`: no inline script and no inline style. The design is:

1. A file `frontend/public/theme.js`, served as `/theme.js`. It reads the key in a `try` block and sets the attribute. It does nothing else.
2. `index.html` loads it in `head` as a classic script without `defer`, `async` or `type="module"`. The browser runs it before it paints.
3. The service already serves embedded files without a hashed name with `Cache-Control: no-cache`, so it updates with the binary.
4. `lib/theme.svelte.ts` handles the choice at run time with the same key.

In `tokens.css`:

| Selector | Content |
|---|---|
| `:root` | Light values, `color-scheme: light dark` |
| `@media (prefers-color-scheme: dark)` with `:root:not([data-theme='light'])` | Dark values |
| `:root[data-theme='dark']` | The same dark values, `color-scheme: dark` |
| `:root[data-theme='light']` | `color-scheme: light` |

The dark values stand twice. A test keeps both blocks equal. `light-dark()` is not used, because the shadows differ in their geometry.

No settings detail or policy rule makes this impossible. VR1a checks that the build emits `/theme.js` unchanged and prints no warning about the script tag.

Tests VR1a adds: the script sets the attribute for `light` and `dark`, sets nothing for no key, another value or a refused store; the key is the same in script and module; `index.html` holds the classic script before the module script; the two dark blocks are equal; the card changes attribute and key; no request is sent.

## New and changed components

| Component | Purpose and props, in words | States | Accessibility | Replaces or extends |
|---|---|---|---|---|
| `Dialog` | The modal frame: id, title, busy, close handler, content | open, busy | Native modal `dialog` (focus kept inside, page inert); focus on the title; Escape closes unless busy; backdrop click does not close; focus returns to the opener | Moves from `components/plugin/lazy/Dialog` to `components/` |
| `ConfirmDialog` | One confirmation: title; texts for target, effect, permission, fallback; confirm label; danger flag; busy; error; extra content (waiting list, checkbox); confirm and close handlers | open, busy, error | As `Dialog`; the four facts are a description list; the error is an `alert` | Built on `Dialog`; used by the power dialog and the plugin confirmations |
| "Sie verlassen Oarfish" | The built dialog: plugin name, full address as text, a link that opens a new tab without referrer and opener | open | As `Dialog` | Stays in the plugin chunk; restyled through `Dialog` |
| `AdminDialog` | Unchanged behaviour | as built | as built | Restyled |
| `ThemeChoice` | No props | three choices | Labelled group, `aria-pressed`, pressed state not by colour alone | New |
| `Switch` | Label, checked, disabled, change handler | on, off, disabled | Native checkbox with `role="switch"` and a visible label | The update notice checkbox (VR1b) |
| `StepList` | Ordered steps and the current one | done, current, pending, failed | Ordered list with `aria-current="step"`; each state also as a word | The list on Update (VR1b) |
| `Card` | As built; adds a tile form with a big number | normal, stale, tile | Unchanged | Extends |
| `PageHeader` | As built; renders the user menu snippet | — | One `h1` | Extends |
| `AppShell`, `UserMenu`, `AuthShell` | As built, restyled; user menu moves | — | Unchanged | Extends |

The inline confirmations of Update and Aktivität stay inline; their rules are built and tested. The certificate confirmation on Einstellungen stays inline too. Live regions stay as built: one per page for connection and results.

## Page by page

Three widths: phone below 40 rem (one column), middle 40 to 60 rem (two columns, top bar), wide from 60 rem (sidebar; grids fit as many columns as the minimum width allows). Grids use `auto-fit` with a minimum column; no fixed card height.

States: **loading** and **error** use `EmptyState` with a retry button; **empty** says what is missing; **stale** dims values with `--opacity-stale`; **lost** adds the warning notice above the content. All are built; VR1 restyles them. Data mapping is in [`inventory.md`](inventory.md) and [`api-fields.md`](api-fields.md).

| Page, step | Order and layout | Phone / middle / wide | States |
|---|---|---|---|
| Dashboard, VR1a | Alerts (full width); tiles CPU, memory, storage, temperature, each with its value, meter and facts, the rest behind the technical details; then network and "Gerät"; then plugin cards | tiles 1 / 2 / 4; "Gerät" and network 1 / 1 / 2 | loading, error, empty (no sensor, file system or interface), stale, lost |
| Anmelden, Einrichten, power status, VR1a | One centred card as built | one column at all widths | busy, field error, form error, unreachable |
| Einstellungen, VR1a | The built cards plus "Darstellung" | as built | as built |
| Gerät (now Hardware, D-C135), VR1b | Support card with profile and limitations (full); hardware, system; CPU and memory "Auslastung jetzt" from the live stream; sensors; capabilities (full); host card; plugin sections; reload | 1 / 2 / 2 to 3 | loading, error; stale and lost for the live values |
| Speicher, VR1b | Boot medium; file systems; further mounts; plugin sections | 1 / 1 / 2 for the file system entries | loading, error, empty, stale, lost |
| Netzwerk, VR1b | "Heimnetz" card (interface, address with copy, gateway, DNS, host name); interfaces; routing; plugin sections | 1 / 2 / 2 to 3 | loading, error, empty, stale, lost |
| Aktivität, VR1b | Power card; service card with summary, search, state filter, list; panel "Aktionen" below its row | list rows stack on phone | loading, error, systemd missing, broker missing, empty filter result |
| Update, VR1b | Notices; version; progress with step list; failure; component confirmation; result; available release | one column, content width | all built states |
| Einstellungen, VR1b | Rollback notice; headings "Darstellung und Sprache", "Hinweise", "Zugriff", "Über Oarfish" with their cards; plugin sections | 1 / 2 / 2 | loading, error, pending change |
| Konto, VR1b | One card | one column | as built |
| Erweiterungen, VR1b | Headings "Installiert" and "Verfügbar" with one card per plugin; note on signed releases | 1 / 2 / 2 to 3 | loading, disabled, unreachable, error, none |

The metric tiles are the four built cards in a new form. Nothing the Dashboard shows today is removed. The mockup's "Gerät" card replaces the summary strip and keeps all its items.

## Plugin frames

| Topic | Rule |
|---|---|
| Places | After the core content of a page (`dashboard.card`, `section`, `settings.section`), at the object (`object.action`), or the plugin's own page |
| Form | The core's card and tokens. No plugin logo, colour or shape; the icon is the neutral one (contract 8) |
| Failed | The error state of the frame with a link to "Erweiterungen"; no restart from here, no old values (contract 6) |
| Inactive | Nothing is shown |
| Slow | The built waiting state of the frame; the rest of the page is not held up |
| Limits | Those of [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md); VR1 changes none |
| Tailscale, containers, Assist, files | Frame only. Their content is designed in their own design stops |
