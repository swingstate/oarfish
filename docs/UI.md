# User interface foundation

Oarfish has one app shell, one set of design tokens, a small set of components, designed states, and the pages built on them, in a light and a dark theme: Dashboard and Hardware (UI foundation task, D-C42, D-C43; the first page was called Home until the shell of task U1, D-C71), since Gate G5.1 the access pages Einrichten (setup), Anmelden (login) and Konto (account), described in [`AUTH.md`](AUTH.md) and in [Access states](#access-states-gate-g51) below, since step G6.8 the update controls (an area of the page Einstellungen since D-C135), described in [Update page](#update-page-step-g68) below, since step G7.4 the page Aktivität with the service list and start, stop and restart, described in [Activity page](#activity-page-step-g74) below, since step G7.5 restart and shutdown of the device on the same page, described in [Restart and shutdown](#restart-and-shutdown-step-g75) below, and since the step UF1 with N1 and ST1 the pages Netzwerk and Speicher, described in [Network page](#network-page-task-n1) and [Storage page](#storage-page-task-st1) below. The normative sources are specification 7 (GUI principles), ORB-GEN-003 (progressive disclosure), ORB-GEN-006 (texts from translation resources), ORB-NFR-006 (bundle size), ORB-NFR-011 (keyboard, WCAG 2.2 AA) and ORB-NFR-012 (browsers). The Dashboard itself is described in [`DASHBOARD.md`](DASHBOARD.md#dashboard-page).

**Status: implemented and tested** with jsdom unit tests and with headless Chrome on one developer Mac (layout checks at five widths, reference screenshots). **Checked once on a Raspberry Pi Zero 2 W with `v0.1.0-alpha.5`** in Safari, Chrome and Firefox ([hardware result](INSTALL.md#ui-foundation-v010-alpha5)). The shell of task U1 (navigation groups, language choice, version line, tokens) was checked in Chrome on one Mac only. The Update page of step G6.8 was checked in Chrome on one Mac against the development scenario mode only; it has not run against a real update service or device. The second confirmation and the texts of G6.10 step c were checked in jsdom and, for layout only, in headless Chrome on one Mac against the scenario mode. The Activity page of step G7.4 and its restart and shutdown part of step G7.5 were checked in jsdom only (class C): not in any real browser, not against a real service, broker or device, and no real restart or shutdown was made. **Not verified:** a screen reader, keyboard use in Safari, forced-colours mode in a real browser, the lost-connection display on the device, the U1 shell on the device and in Safari and Firefox, the Update page against a device, and the Activity page in any real browser or against a device. The new look of VR1a (tokens, shell and header, theme choice, shared confirmation, Dashboard, access frame) was checked in jsdom and in headless Chromium on one Mac, not on a device. See [Verification status](#verification-status) and [Known gaps](#known-gaps).

The tokens in this file are named and explicit on purpose. They are meant to be carried into a design tool and back. The source of truth is [`frontend/src/styles/tokens.css`](../frontend/src/styles/tokens.css); `tokens.test.ts` fails when a token this file lists is missing there, and `docs.test.ts` fails when this file lacks a token, a component or a text that the code has.

## Contents

1. [Code layout](#code-layout)
2. [Design tokens](#design-tokens)
3. [Components](#components)
   - [Shell, navigation and language](#shell-navigation-and-language-task-u1)
   - [Theme choice](#theme-choice-vr1a)
   - [Phone layout](#phone-layout-d-c174)
   - [Installable web app (PWA)](#installable-web-app-pwa)
4. [Layout rules and breakpoints](#layout-rules-and-breakpoints)
5. [States](#states)
   - [Access states](#access-states-gate-g51)
   - [Update page](#update-page-step-g68)
   - [Activity page](#activity-page-step-g74)
   - [Restart and shutdown](#restart-and-shutdown-step-g75)
   - [Network page](#network-page-task-n1)
   - [Storage page](#storage-page-task-st1)
   - [Managed drives](#managed-drives-adr-0018-st2)
   - [Plugins](#plugins-renderer-extension-points-and-the-page-erweiterungen-g83)
   - [Settings page](#settings-page-step-set1)
   - [Visual refresh](#visual-refresh-vr1)
6. [State and label texts](#state-and-label-texts)
7. [Text rules](#text-rules)
8. [Accessibility](#accessibility)
9. [Data-driven rendering](#data-driven-rendering)
10. [Add a page](#add-a-page)
11. [Add a card](#add-a-card)
12. [Reference screenshots](#reference-screenshots)
13. [Size and performance](#size-and-performance)
14. [Verification status](#verification-status)
15. [Known gaps](#known-gaps)

## Code layout

```text
frontend/src/
  main.ts                  mounts App, imports the two style files
  App.svelte               router (hash) and AppShell; after an accepted restart or shutdown the status view instead (G7.5)
  routes.ts                the list of pages: the only place that knows them
  ../public/theme.js       applies the kept theme choice before the first paint (VR1a)
  ../public/manifest.json  the web app manifest: standalone display, icons (PWA)
  ../public/icon.svg       the app icon, the mark on the accent colour; the PNGs are rendered from it
  ../public/icon-192.png, icon-512.png, icon-maskable-512.png, apple-touch-icon.png
                           the icons of the manifest and of the home screen (PWA)
  mobile.test.ts           pins the phone layout and the manifest rules in the source
  lib/theme.svelte.ts      the theme choice and its browser store (VR1a); sets the theme-color tags
  lib/routeFocus.ts        a page change puts the focus on the next h1 (VR1a)
  lib/shellHeader.ts       what the shell hands to the header strip of a page (VR1a)
  styles/tokens.css        every colour, space, size and duration (both themes)
  styles/base.css          element defaults, focus ring, utilities, forced colours, reduced motion
  styles/contrast-pairs.ts every text and graphic colour pair with its WCAG minimum
  components/              the reusable components (below)
  pages/Dashboard.svelte        Dashboard, built on the components
  pages/Device.svelte      Gerät, built on the components
  pages/Setup.svelte       Einrichten: first start with the setup token (G5.1), also from the setup link (TR1c-1)
  pages/Onboarding.svelte  steps 2 to 6 of the first start (ONB1), read-only except the user (ACC1) and the device name (ONB2); step 1 is Setup
  pages/Login.svelte       Anmelden (G5.1)
  pages/Account.svelte     Konto: name, password, signed-in browsers, user of the hardware and SSH keys, reached from the user menu
  pages/Update.svelte      Update: versions, check, apply, progress and result (G6.8)
  pages/Activity.svelte    Aktivität: its tabs and restart and shutdown; the tabs are in components/activity/ (D-C164)
  pages/ActivityPower.svelte the card "Neustart und Herunterfahren" and its confirmation dialog (G7.5)
  pages/PowerStatus.svelte the status view after an accepted restart or shutdown; asks /healthz only and opens the sign-in (G7.5, A11)
  pages/Network.svelte     Netzwerk: interfaces, addresses with prefix, Wi-Fi signal, routes and name servers (N1)
  pages/Storage.svelte     Speicher: file systems, boot medium, marks, other mounts; read-only (ST1)
  lib/live.svelte.ts       the live snapshot of a page other than the Dashboard (the Dashboard's data path, N1, ST1)
  lib/network.ts           the signal word and texts, the addresses with prefix (N1)
  lib/routing.ts           the texts of the default routes and the name servers (N0, N1)
  lib/storage.ts           the marks, the low-capacity warning and the kinds of the page Speicher (ST1)
  dev/metricsMock.ts       scenario mode of the network card, Gerät, Netzwerk and Speicher; never in a production build (N0, N1, ST1)
  lib/session.ts           the session client; the CSRF token lives in its module variable only
  lib/authErrors.ts        error codes of the access endpoints to sentences
  lib/update.ts            client of the update routes, with run-time shape checks of every answer (G6.8)
  lib/updateErrors.ts      error codes of the update routes to sentences (G6.8)
  lib/update.fixtures.ts   one synthetic State per state of the Update page, for tests and the scenario mode
  dev/updateMock.ts        development scenario mode (?mock=<scenario>); never in a production build
  lib/services.ts          client of the services routes, with run-time shape checks of every answer (G7.4)
  lib/serviceErrors.ts     the result codes of a service action, states, start modes and kinds to words (G7.4)
  lib/services.fixtures.ts synthetic service lists and last actions, for tests and the scenario mode (G7.4)
  dev/servicesMock.ts      scenario mode of the Activity page, with the power scenarios; never in a production build (G7.4, G7.5)
  lib/power.ts             client of the power routes and /healthz, with run-time shape checks; the accepted signal (G7.5)
  lib/powerErrors.ts       the codes of a refused power request and the waiting kinds to sentences (G7.5)
  lib/power.fixtures.ts    synthetic power states and waiting lists, for tests and the scenario mode (G7.5)
  lib/ui.ts                tones, navigation entry and group types, and how API values map to them
  lib/lang.svelte.ts       the chosen language, its browser store, html lang (D-C77)
  lib/version.ts           the version from /healthz for the sidebar footer
  lib/settings.ts          client of the settings routes and /api/v1/about, with run-time shape checks (SET1)
  lib/settingsArea.ts      the areas of the page Einstellungen: Allgemein and Update (NAV1, D-C135)
  lib/settingsErrors.ts    the refusals of the settings routes to sentences (SET1)
  lib/settings.fixtures.ts synthetic settings states, for tests and the scenario mode (SET1)
  lib/updateNotice.svelte.ts the update notice: asked once at the opening, only while switched on (SET1)
  dev/accountMock.ts       scenario mode of the page Konto; never in a production build (ACC1)
  dev/filesMock.ts         scenario mode of the page Dateien; never in a production build (F2)
  dev/settingsMock.ts      scenario mode of the settings page; never in a production build (SET1)
  test-setup.ts            tests start as a first visit by a German browser with an empty store
  lib/icons.ts             the own icon set (inline SVG paths)
  lib/contrast.ts          WCAG contrast maths in plain TypeScript
  lib/i18n.ts              t, msg and fmt: texts in the chosen language
  lib/locales/de.ts, en.ts the texts, in two named groups
```

Production code contains no interface, port, hardware address or board name (D-C43); a test scans for them.

## Design tokens

All values are CSS custom properties on `:root` in `tokens.css`. The light set is the default. The dark set replaces only colours and shadows. It applies when the system asks for it (`prefers-color-scheme: dark`) and the choice is not "Hell", or when the choice is "Dunkel" (see [Theme choice](#theme-choice-vr1a)). The dark values stand twice in `tokens.css`, once for each case, and `tokens.test.ts` keeps both blocks equal. `color-scheme` follows the active theme, so scrollbars and form controls do too. Under `forced-colors: active` the system colours decide; borders, outlines and shapes carry the meaning (`base.css` and the components).

Colour roles:

- **Surfaces.** `page` is the grey background, `surface` is a card, `surface-soft` is a quiet box inside a card (the four facts of a confirmation); `surface-muted` is a track or a hover; in the dark theme it has the colour of `panel` (V3.1 palette 2, black with teal), so a track or a hover reads as a recess in a card. `panel` is the frame around the cards (sidebar); it equals `surface` in the light theme.
- **Text.** `text`, `text-secondary` and `text-disabled`. All three pass 4.5:1 on every surface. Disabled text is exempt from WCAG, but is held to the same minimum anyway, is derived from `text-secondary` toward the surface (about 1.5:1 weaker in the light theme), differs from `border`, and is never the only cue: a disabled control is a native `disabled` element and the pointer is `not-allowed`. `tokens.test.ts` checks these rules.
- **Borders.** `border` separates parts and outlines buttons, pills and cards; it is decorative, since their text or icon identifies them. `border-strong` outlines a part that is only found by its edge (input, select) and passes 3:1. A meter has no border: its value stands as text beside it. In forced colours all of them have a system-colour border.
- **Accent.** One colour, `accent`, for links, the current navigation entry, sparklines and normal meter fills. It is not a status.
- **Semantic roles.** `success`, `information`, `warning`, `critical`, each with `-bg`, `-fg` and `-border`. Warning and critical are reserved for real alerts and real problems (an alert, a lost connection, an unsupported device). `neutral` is not a status: it is for "no link", "unknown" and "not available".
- **Focus.** `focus-ring`, 2 px with a 2 px offset, on every focusable element.

Breakpoints (media queries cannot read custom properties): the shell changes from sidebar to top bar **below 60rem** (960 CSS pixels at the default text size, wider when the text is larger), the header strip wraps **below 40rem**, and **below 40rem** the phone rules apply (below): every interactive target is at least 44 CSS pixels, fields carry 1rem text, and the layout keeps clear of the safe-area insets. The Dashboard measures its own width with container queries (see [Layout rules](#layout-rules-and-breakpoints)). Cards, alert columns and key-value rows are intrinsic grids and wrapping rows.

**Colour**

| Token | Light | Dark |
|---|---|---|
| `--color-page` | `#f4f7fa` | `#0a0c0e` |
| `--color-surface` | `#ffffff` | `#191d24` |
| `--color-panel` | `#ffffff` | `#12151a` |
| `--color-surface-muted` | `#ecf1f5` | `#12151a` |
| `--color-surface-soft` | `#f8fafc` | `#12151a` |
| `--color-backdrop` | `rgb(15 23 32 / 0.36)` | `rgb(0 0 0 / 0.65)` |
| `--color-text` | `#1b3347` | `#e8ecef` |
| `--color-text-secondary` | `#485e70` | `#a3abb5` |
| `--color-text-disabled` | `#5b6e80` | `#8b939e` |
| `--color-border` | `#dfe5eb` | `#2a2f3a` |
| `--color-border-strong` | `#617485` | `#8b939e` |
| `--color-accent` | `#006869` | `#2dd4bf` |
| `--color-accent-fg` | `#ffffff` | `#0a0c0e` |
| `--color-accent-subtle-bg` | `#eafbfa` | `#123b3a` |
| `--color-accent-subtle-fg` | `#045050` | `#5eead4` |
| `--color-accent-hover` | `#045050` | `#5eead4` |
| `--color-focus-ring` | `#0e8a8c` | `#5eead4` |
| `--color-logo-ink` | `#1b3347` | `#e8ecef` |
| `--color-qr-ink` | `#000000` | `#000000` |
| `--color-qr-paper` | `#ffffff` | `#ffffff` |
| `--color-success-bg` | `#ebfbf3` | `#10352b` |
| `--color-success-fg` | `#0c6b4d` | `#34d399` |
| `--color-success-border` | `#1f7a5a` | `#34d399` |
| `--color-information-bg` | `#f1f7ff` | `#10333d` |
| `--color-information-fg` | `#1f5b9f` | `#22d3ee` |
| `--color-information-border` | `#2f6db5` | `#22d3ee` |
| `--color-warning-bg` | `#fff5ea` | `#3d2f12` |
| `--color-warning-fg` | `#7e4f02` | `#fbbf24` |
| `--color-warning-border` | `#9c640d` | `#fbbf24` |
| `--color-critical-bg` | `#fef4f3` | `#411d29` |
| `--color-critical-fg` | `#9e2d28` | `#fd8798` |
| `--color-critical-border` | `#c8443c` | `#fb7185` |
| `--color-neutral-bg` | `#ecf1f5` | `#252a31` |
| `--color-neutral-fg` | `#485e70` | `#8b939e` |
| `--color-neutral-border` | `#617485` | `#8b939e` |

**Spacing**

| Token | Light | Dark |
|---|---|---|
| `--space-1` | `0.25rem` | same |
| `--space-2` | `0.5rem` | same |
| `--space-3` | `0.75rem` | same |
| `--space-4` | `1rem` | same |
| `--space-5` | `1.5rem` | same |
| `--space-6` | `2rem` | same |
| `--space-7` | `3rem` | same |
| `--space-8` | `4rem` | same |
| `--grid-gap` | `0.875rem` | same |

**Radius**

| Token | Light | Dark |
|---|---|---|
| `--radius-sm` | `9px` | same |
| `--radius-md` | `14px` | same |
| `--radius-lg` | `20px` | same |
| `--radius-full` | `999px` | same |

**Font** (system fonts only: no web font and no download, D-C71. MiB and the German number format stay as the UI already shows them, in both languages.)

| Token | Light | Dark |
|---|---|---|
| `--font-sans` | `system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif` | same |
| `--font-mono` | `ui-monospace, 'SF Mono', SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace` | same |

**Text size**

| Token | Light | Dark |
|---|---|---|
| `--text-xs` | `0.75rem` | same |
| `--text-sm` | `0.8125rem` | same |
| `--text-md` | `0.9375rem` | same |
| `--text-lg` | `1.125rem` | same |
| `--text-xl` | `1.25rem` | same |
| `--text-2xl` | `1.75rem` | same |
| `--text-3xl` | `2.25rem` | same |

**Weight**

| Token | Light | Dark |
|---|---|---|
| `--weight-regular` | `400` | same |
| `--weight-medium` | `500` | same |
| `--weight-semibold` | `600` | same |
| `--weight-bold` | `700` | same |

**Line height**

| Token | Light | Dark |
|---|---|---|
| `--leading-tight` | `1.2` | same |
| `--leading-snug` | `1.35` | same |
| `--leading-normal` | `1.5` | same |

**Elevation**

| Token | Light | Dark |
|---|---|---|
| `--shadow-card` | `0 1px 2px rgb(15 23 32 / 0.04), 0 4px 16px rgb(15 23 32 / 0.05)` | `0 1px 2px rgb(0 0 0 / 0.4)` |
| `--shadow-raised` | `0 20px 60px rgb(15 23 32 / 0.28)` | `0 20px 60px rgb(0 0 0 / 0.5)` |

**Focus**

| Token | Light | Dark |
|---|---|---|
| `--focus-ring-width` | `2px` | same |
| `--focus-ring-offset` | `2px` | same |

**Motion**

| Token | Light | Dark |
|---|---|---|
| `--duration-fast` | `120ms` | same |
| `--duration-base` | `200ms` | same |
| `--ease-standard` | `cubic-bezier(0.2, 0, 0, 1)` | same |

**State**

| Token | Light | Dark |
|---|---|---|
| `--opacity-stale` | `0.85` | same |

**Layout**

| Token | Light | Dark |
|---|---|---|
| `--sidebar-width` | `15.5rem` | same |
| `--content-max` | `80rem` | same |
| `--target-min` | `1.5rem` | same; below 40rem it is `var(--target-touch)` (phone) |
| `--target-touch` | `2.75rem` | same; 44 CSS px, the touch target on a phone (WCAG 2.5.5, Apple HIG) |

## Components

All components are Svelte 5 with TypeScript and no dependency. They hold no UI text; texts come from `lib/locales`. Interactive elements are always native (`a`, `button`, `summary`).

| Component | Purpose | Props | States and behaviour |
|---|---|---|---|
| `AppShell` | Skip link, banner with brand, administration-mode bar, navigation in groups and the version line, main area. Below 60rem the sidebar is a top bar. The user menu and the update notice are handed to the header strip of the page. | `items` (navigation entries, each with an optional `group`), `current` (id), `account` (the user menu), `notice` (the update notice), `children` | Current entry has `aria-current="page"`, a tint and a bar, so it is not shown by colour alone. The skip link moves focus to `main` and never changes the address. A group with no entry is not shown. |
| `AuthShell` | The frame before sign-in (checking, setup, login) and of the power status: the brand and one centred card. No navigation, no device data. | `children` | One `main` landmark; the page inside has the `h1`. |
| `BrandMark` | The Oarfish mark in the sidebar header, decorative. It draws the paths of the owner's mark, `frontend/src/assets/oarfish-mark-mono.svg`, in a single colour: `currentColor`, set to `--color-logo-ink`. A test compares the paths with the file. The favicon is not changed. | none | `aria-hidden`; the brand name next to it is the text. |
| `LanguageSwitch` | Two buttons, Deutsch and English, on the settings page (SET1; before in the sidebar footer). | none | A `group` named "Sprache" or "Language"; the chosen button has `aria-pressed="true"` and a bar, so it is not shown by colour alone. Each button names its language in that language (`lang` attribute). Native buttons: Tab, Enter and Space. |
| `ThemeChoice` | Three buttons, Hell, Dunkel and Automatisch, on the settings page (VR1a). | none | A `group` named "Darstellung" or "Appearance"; the chosen button has `aria-pressed="true"` and a bar. |
| `VersionLine` | The Oarfish version in the sidebar footer, from `/healthz`. | none | Shows nothing while the request runs and nothing when it fails or answers something that is not a version: no error banner. Not a live region. |
| `UpdateNotice` | "Version <version> ist verfügbar." with a link to the Update page, directly below the header strip (SET1, moved by VR1a). | `part` (`load`: ask once, mounted with the signed-in app; `show`: the notice itself) | Nothing while the switch is off, nothing newer exists or a request fails. Not a live region. |
| `UserMenu` | The signed-in user in the shell: a native `details` whose `summary` is the user name; the menu drops down over the page without moving it, with the link to Konto, turning the administration mode on (the password dialog) or off, Abmelden, and Neu starten and Herunterfahren (`ActivityPower` in its menu form, with its confirmation dialog). A click outside or Escape closes it, but not while the dialog is open. | `username`, `accountHref`, `current`, `onLogout`, `busy` | The summary's accessible name is "Benutzermenü: <name>". Opened with Enter or Space. Not a live region. |
| `FormField` | Label, optional help, input and the field's own error, tied together with `for`, `aria-describedby` and `aria-invalid`. | `id`, `label`, `value` (bindable), `type` (`text`, `password`), `autocomplete`, `help`, `error`, `disabled`, `input` (bindable element) | Always `autocapitalize="off"` and `spellcheck="false"`. An error adds a 2 px critical border and the error text below the field, never colour alone. |
| `FormMessage` | The message area of a form. | `tone`, `testid` | `role="alert"` for `critical` (announced at once), `role="status"` otherwise. A new error is a new node, so the same sentence is announced again. |
| `StepLine` | The five steps of the first start above the card's title (ONB1). | `label`, `steps` (names), `current` (index) | An ordered list; the current step has `aria-current="step"`, weight and a thicker bar, so it is not shown by colour alone. Not interactive. |
| `NetworkAccess` | The settings of the page Netzwerk (D-C171): LAN access with certificate and host name, tailnet access, the own certificate authority and the notice of a change that was taken back. | none | It reads `GET /api/v1/settings` once when shown; see [Network settings](#network-settings-d-c171). |
| `DeviceName` | The device name, its change and the 3 minutes in which the change waits (ONB2), on the first start and in the card "Hostname & lokaler Zugriff". | `view` (the settings answer with `hostname`), `onview`, `onreload` | The dialog is `Dialog`; a wrong name is an error of its field and takes the focus. After the change the focus goes to the heading of the waiting part, after "Namen behalten" to the button "Ändern". The seconds are not announced. |
| `PageHeader` | The header strip of a page: the one `h1`, an optional small aside (the connection indicator), the user menu, and below it the update notice. | `title`, `aside`, `holdFocus` | Not sticky. After a page change the focus goes to the `h1`, which gets `tabindex="-1"` only then. Below 40rem the title is on its own line. |
| `Card` | A labelled section with a heading (`<id>-heading`), an icon and a body. | `id`, `title`, `icon`, `stale`, `wide`, `sub`, `aside`, `tile` (a tile: smaller heading), `plain` (the heading is only for a screen reader, until the card is stale) | `stale`: the body is dimmed to `--opacity-stale` (contrast is tested at that opacity, including the tinted alerts) and the header shows the Veraltet badge. Every card of Dashboard, the alerts card included, uses it. |
| `Badge` | A short status word. | `tone` (`neutral`, `success`, `information`, `warning`, `critical`), `icon` | The text is the meaning; the icon and colour only support it. |
| `Notice` | A sentence or two that explains a state, with an icon. Not a live region. | `tone` | Used for the lost-connection explanation and the support explanation. |
| `AlertList` | The alerts, grouped by level with a count per level. The only live region (`aria-live="polite"`). | `alerts`, `stale` | No alerts: one calm line (the Dashboard shows it to screen readers only). With `stale` the line says what was true at the last reading, in secondary text with a neutral clock icon instead of the green check. |
| `ActionRow` | One line of a list of settings or actions: a title with one short sentence on the left, the control on the right, a rule above. | `title`, `text`, the control as content | The lines stand directly below each other; the list sets no gap. The control is named by its own words or label. |
| `AdminBar` | The state of the administration mode in the header column while it is open: one quiet line "Admin · N Min." (minutes rounded up, at least 1) with the short button "Beenden" (accessible name "Administrationsmodus beenden"). | none | Nothing is shown while the mode is closed. A named `section`; the state is text, not colour. |
| `AdminDialog` | The password dialog of the administration mode, in a `Dialog`; opened by `ensureAdmin()` of `lib/admin.svelte.ts`, mounted once in `AppShell` and once in the first-start assistant, which is outside it. | none | See [Administration mode](#administration-mode-tr1b-1): focus on the title, Escape and "Abbrechen" cancel, the password only in the input. |
| `Dialog` | The frame of every modal dialog: a native `dialog` with a title (`h2`). | `id`, `title`, `open`, `busy`, `onclose`, `returnFocus`, `wide`, `children` | Focus on the title on opening; the page behind is inert; Escape closes it unless `busy`; a click on the backdrop does not. On closing the focus goes back to the opener, also when that was disabled for the moment. |
| `TrashCard` | Card Dateien on Einstellungen: the share of the storage a trash may take (0, 1, 2, 5, 10, 15, 20 %; 0 is off). Changing it needs the administration mode; hidden where there are no files. | none | See [Files](#files). |
| `AdminTimeCard` | Card Admin-Modus on Einstellungen: how long the mode stays on after the password (5, 10, 15, 30, 60 minutes or until sign-out; ADR 0014 A15). Changing it needs the administration mode and applies from the next opening; with "until sign-out" one sentence names the risk. Hidden while the installed components do not know the choice. | none | The header and the account page then show no minutes. |
| `MenuList` | The open list of a menu of the page Dateien: one level, arrow keys, Escape and a press outside close it. | `label`, `entries`, `at`, `onclose` | See [Files page](#files-page-adr-0017-f2-f3-and-a4). |
| `TextEditor` | Editing a text file of at most 1 MiB in a plain text field; saving names the size and time of the opened file and keeps line endings. Closing with changes is asked a second time. | `root`, `path`, `name`, `size`, `mtime`, `onclose` | See [Files page](#files-page-adr-0017-f2-f3-and-a4). |
| `UserChoice` | The choice of a user of the hardware (ORB-ONB-007, ADR 0021): one that exists or a new one, on the first start and on the page Konto. The names are read after a click, in the administration mode. After a choice the own folder becomes the start folder, unless one was chosen before | `onlinked` | See [First start](#access-states-gate-g51) |
| `HardwareUserCard` | Konto: the linked user with "Verknüpfung lösen" (with a second question) and the own folder with "Ordner öffnen", or `UserChoice`; below them the start folder of the file manager (the page's row, only while Files is on). Not shown while the root side lacks the operations; the start folder then has a card of its own | `wide`, `children` | ADR 0021, section 6 |
| `NetworkConfig` | Netzwerk, Einstellungen: address and DNS per interface, further Wi-Fi networks, "Wi-Fi off with cable" (ORB-NET-006 to -009). | none | See [Network settings](#network-settings-adr-0028-w3-w5). |
| `SshSettings` | Netzwerk, Einstellungen: the two SSH cards side by side; without a linked user the keys card says so and links to Konto. | none | See [SSH access](#ssh-access-adr-0028-w7). |
| `SshAccessCard` | Netzwerk: SSH on and off, sign-in with a password, installation of the server (ORB-NET-010, -011). | `onchange` | Closed, installing, off, on, not installed. Every change asks in a dialog |
| `SshKeysCard` | Netzwerk: the SSH keys of the linked user (ORB-AUTH-006), read in the administration mode. Remove asks a second time, with a warning for the last key when password sign-in is off. The dialog takes a pasted key or a `.pub` file, refuses a private key before anything is sent, shows name and fingerprint, and asks for the password with a warning when the user can become root | `user` | ADR 0021, sections 4 and 5 |
| `MfaCard` | Konto: the row "Zwei-Faktor" of the card "Anmeldung", the second factor of the sign-in (ORB-AUTH-004, ADR 0024): set up with a QR code, a link to open the app and the key as text; the recovery codes are shown once; switching off and new codes need the password and a code. | `onchange` | Off, password, scan, recovery codes, on. A wrong code is said above the form |
| `FilePane` | One pane of the page Dateien: choice of the place, path line, entries as a list or tiles, marks. | `pane`, `active`, `hidden`, `shares`, `match`, `selecting`, `view`, `detail`, `onactive`, `onview`, `onplace`, `oninfo`, `oncontext`; `selection()`, `marks()`, `where()`, `goTo()`, `reload()` | See [Files page](#files-page-adr-0017-f2-f3-and-a4). A listing is one tab stop with arrow keys. |
| `ConfirmDialog` | One confirmation of an action that changes something (specification 7.1), in a `Dialog`: target, effect, permission and what comes after, then "Abbrechen" and the confirm button. Used by restart and shutdown. | `id`, `open`, `title`, `target`, `effect`, `permission`, `fallback`, `confirmLabel`, `busyLabel`, `danger`, `busy`, `error`, `onconfirm`, `onclose`, `returnFocus`, `children` | While `busy` both buttons are disabled. `danger` frames the confirm button. An error is an alert. |
| `AlertItem` | One alert: level icon, short title (if the rule has one), then cause, impact and next step in columns. | `alert` | Columns stack on a narrow card. The level is told by icon shape, heading text and colour. |
| `MetricValue` | The big number of a Dashboard tile: number, unit and the rest of a formatted value in three sizes. | `text` | The text is unchanged, so it is read as one value. |
| `Meter` | A usage bar. A native `progress` element with an accessible name. | `value`, `label`, `level` (`ok`, `relevant`, `critical`) | `ok` is the accent; the other two use warning and critical, like the storage alerts. The fill does not animate. |
| `Sparkline` | A small inline-SVG line of the last minutes. | `values`, `min`, `max`, `label` | An image with a text alternative. Fewer than two values: the text "Noch kein Verlauf". It is redrawn only when new data arrives. |
| `FoldCard` | A card that is closed at first: a native `details` whose `summary` holds the heading. For details few people need (Diagnose on the page Hardware). | `id`, `title`, `aside`, `children` | A named region also while it is closed; `aside` is seen in both states. |
| `Switch` | One setting that is on or off (the update notice). | `checked`, `label`, `disabled`, `onchange`, `testid` | A native checkbox with `role="switch"`, its visible label, and the word "Ein" or "Aus" beside the track. It shows the stored value until the new one has arrived. |
| `StepList` | The steps of a running task (the update). | `label`, `steps` (`id`, `text`), `current` | An ordered list; the current step has `aria-current="step"`; the state of each step is a word. No spinner and no estimate. |
| `KeyValueList` | Label and value pairs as a definition list; with `lined`, one line between rows; with `aligned`, the values start at one left edge. | `items` (`label`, `value`, `note`, `mono`, `placeholder`, `title`, `testid`, `badge`, `truncate`, `link`), `lined`, `aligned` | Never collapses (see [Layout rules](#layout-rules-and-breakpoints)). `null` shows a neutral placeholder. `truncate` cuts to one line with the full text in `title`. |
| `DiagnosisCard` | The closed card "Diagnose" on the page Hardware: the capability checks and what the host inventory found (`GET /api/v1/host`), in framed parts with a tinted head (Prüfungen, Netzwerk und System, Software, a table of the open ports). Its head says how many checks are ok and how many ports are open. Read only. | `capabilities`, `matchedBy` | The inventory loads on its own: `role="status"` while it reads, `role="alert"` with "Angaben zum Host neu laden" when the read fails; a kind that could not be read says "Nicht lesbar", never "Keine gefunden". See [Diagnosis card](#diagnosis-card-on-the-hardware-page). |
| `DashboardMore` | The last row of the Dashboard: the card "Arbeitsspeicher" (the five services and running apps that occupy most memory) and the card "Status" (updates of Oarfish and of the system, backup, the last three changes). | `stale`, `everyMs` | Each list is text; the coloured dot only repeats the text beside it. |
| `ConnectionIndicator` | A small pill at the top right of Dashboard. | `state` | `live`, `connecting`, `reconnecting`, `stale`, `paused`, each with its own text. Not a live region. |
| `InstallHint` | Card above the tab bar of a phone that proposes to install the app (D-C174). | none | With the browser button or with the steps in words; gone in the installed app and after "Nicht jetzt". |
| `CopyButton` | A small button beside an address that copies it (page Netzwerk, D-C132). | `value`, `testid` | Says "Kopiert" after a copy; when the browser refuses, it stays "Kopieren". Named "<value> kopieren". |
| `EmptyState` | A state without data: loading, error, or "nothing found". | `icon`, `tone`, `title`, `description`, `compact`, `role` | Full size on a page, `compact` inside a card. Only an error state gets `role="alert"`. |
| `Icon` | One of the own icons, decorative (`aria-hidden`). | `name` | Sizes with the text (`1.25em`), colour is `currentColor`. |

Icons: `home`, `device`, `chip`, `memory`, `thermometer`, `drive`, `folder`, `file`, `link`, `up`, `download`, `network`, `wifi`, `ethernet`, `info`, `warning`, `critical`, `success`, `clock`, `user`, `lock`, `update` (two arrows in a circle, for the Update entry and its cards, G6.8), `activity` (two service rows, each with a state dot and a name line, for the Aktivität entry and its card, G7.4), `settings` (two sliders, SET1), `puzzle` (a puzzle piece, for Erweiterungen, VR1a), `gear` (a cog wheel, for the choice of the drive on the Dashboard). They are 24 by 24 outline paths drawn for this project, so there is no icon library and no third-party licence. The icon for an interface follows the API field `kind` (`wifi`, `ethernet`, else the generic `network`).

### Shell, navigation and language (task U1)

**Navigation (specification 7.2, D-C135).** The menu is one flat list without group headings (D-C135 replaces the groups of D-C71). The first entry is "Dashboard" (it was "Home"; the address `#/` did not change). An entry exists only when its function exists (specification 7.1). Today there are seven entries, in this order: Dashboard (`#/`, `pages/Dashboard.svelte`), Hardware (`#/hardware`, `pages/Device.svelte`; it was "Gerät" on `#/device` until D-C135, and nobody keeps a bookmark), Speicher (`#/storage`, `pages/Storage.svelte`, task ST1), Netzwerk (`#/network`, `pages/Network.svelte`, task N1), Aktivität (`#/activity`, `pages/Activity.svelte`, step G7.4), Erweiterungen (`#/plugins`; only while a plugin fits the device) and Einstellungen (`#/settings`, `pages/Settings.svelte`, step SET1). Update is not an entry: it is an area of the page Einstellungen (see [Settings page](#settings-page-step-set1)), and the update notice links straight to it. A plugin gets no entry unless the core specifies it (D-C135 item 6; Apps of G10 is the planned exception and is not built); a plugin's page (or its section on Netzwerk) is reached with "Öffnen" in the row of the plugin on Erweiterungen, keeps its address `#/x/<id>/<view>`, and while it is shown the entry Erweiterungen is the current one. The account page `#/account` is reached from the user menu in the header strip and is not an entry. The page names Speicher / Storage and Netzwerk / Network follow specification 7.2; the page name Aktivität / Activity is a proposal for the owner's review. A page that comes later adds one entry to `routes.ts`; there are no groups.

**Language (ORB-GEN-006, D-C77).** German and English have the same keys; a test proves it. The start language follows the first language of `navigator.languages` that is German or English; anything else is English. The Deutsch and English buttons on the settings page change the language at once, without a reload, and set `html lang`. The choice is kept in `localStorage` under the key `oarfish.lang`; only the code `de` or `en` is stored, and any other stored value is ignored. A store that cannot be read or written (private window, blocked site data) does not break the app: it starts from the browser language and does not remember. Components read `t`, `msg` and `fmt` from `lib/i18n.ts` where they show them, so a change reaches the whole page. Numbers keep the German format and units stay binary (MiB) in both languages. The choice stays in the browser and is not part of the device's settings (D-C77); the sign-in and setup pages follow the stored choice or the browser.

**Version line.** The sidebar footer shows "Version <version>" from the `version` member of `/healthz` (a public route). The value is shown only if it consists of letters, digits and `. _ + -` (at most 64 characters). Besides the Update page, only `lib/updateNotice.svelte.ts` uses an update route, the notice route, and only while its switch is on (D-C119); `shell.test.ts` fails if another frontend source names it.

**Sidebar footer.** It holds the version line, centred. Below 60rem it sits at the right of the first line of the top bar.

**Header strip (VR1a).** The first row of the content holds the page title, the connection indicator on pages with a stream and the user menu; the update notice is directly below it. It holds no search field, no notifications and no other status (D-C125 item 4). After a page change the focus moves to the `h1`.

### Theme choice (VR1a)

D-C82. "Hell", "Dunkel" and "Automatisch" in the row "Modus" of the card "Darstellung" on the settings page (a segmented control, D-C131); the default is "Automatisch", which follows the system, also while the page is open. "Hell" and "Dunkel" set `data-theme` on `html` and are kept in `localStorage` under `oarfish.theme`; "Automatisch" sets no attribute and keeps no value. `public/theme.js`, a classic script in `head`, applies the kept choice before the first paint, because the policy `default-src 'self'` allows no inline script. Nothing is sent to the service: no request, no setting, no audit entry. A store that cannot be read or written does not break the app; the choice then holds until the next load. The sign-in and setup pages follow the kept choice. Tests: `lib/theme.test.ts`.

### Phone layout (D-C174)

Below 40rem the app behaves like an app, not like the wide page made narrow. The wide layout is not changed by any of this.

- **Page Apps:** one line per app: mark and name, then start or stop, restart, update and remove as icons (44 by 44 CSS pixels; the word stays for a screen reader and as `title`), then "Öffnen" (below 26rem an icon too). A name that does not fit is cut with "…"; what is marked ("Nicht geprüft", "gestoppt") stands below the name. The confirmations are those of the wide layout. Checked in headless Chromium at 375, 390, 430 and 1280 CSS pixels with synthetic values, not on a phone.
- **Tab bar** at the bottom: Dashboard, Apps (without it Speicher), Dateien (without it Netzwerk), Aktivität and "Mehr" (`lib/phoneNav.ts`). "Mehr" (`#/more`, `pages/More.svelte`) lists the account, every page that is not a tab, and Über Oarfish.
- **One top bar** that stays in place: a back link on pages without a tab (to "Mehr", from a plugin's page to Erweiterungen), the title, the connection dot (words only when not live) and the avatar. Its menu, the menus of Dateien and every dialog are sheets from the bottom edge. Restart and shutdown are in the avatar menu; the page Aktivität does not repeat them.
- **One type scale:** page and dialog titles 17 px, card titles and text 15 px, labels and notes 12 to 13 px, the number of a tile 24 px. No spaced capitals.
- **Compact content:** the Dashboard tiles stand two by two with one fact each; an alert is one row that opens on a tap; a service is two lines; the switch between areas and the tools of Dateien are one line that slides sideways.

### Installable web app (PWA)

On a phone, after sign-in, a card above the tab bar proposes to install the app (`components/InstallHint.svelte`): with the button of the browser where it offers one (Android over a trusted HTTPS connection), else with the steps in words. It does not appear in the installed app. "Nicht jetzt" is kept in `localStorage` under `oarfish.install`; the page "Mehr" shows the card again.

The app can be added to the home screen and opened standalone: `index.html` links `public/manifest.json` (`display: standalone`, `start_url` and `scope` `/`, the icons), an `apple-touch-icon`, the `apple-mobile-web-app-*` tags and two `theme-color` tags (the page colour of each system theme; a kept theme choice sets their content to the page colour of the choice, read from the tokens, and "Automatisch" restores them — `lib/theme.svelte.ts`, tested in `lib/theme.test.ts`). The icons are the mark of `src/assets/oarfish-mark-mono.svg` in white on the accent colour, full bleed; `public/icon.svg` is the source, the PNGs are rendered from it (192 and 512, a maskable 512 with the mark inside the safe zone, and the 180 pixel apple-touch-icon). Everything is served from the same origin; no external resource is loaded (D-C71), and the manifest is a `.json` file because the embedded file server answers `.json` with `application/json`, which every browser accepts — no backend change. There is no service worker and no offline caching: installed, the app needs the device reachable, exactly as in the browser. The rules are pinned by `mobile.test.ts`.

## Layout rules and breakpoints

**Use of the width (D-C131).** Lists of like entries (filesystems, other mounts, device capabilities) are tiles side by side (`.tile-list` in `base.css`, at least 19rem each, one column when narrow). The Update page puts its cards in two columns when each gets 30rem. The account form is at most 36rem wide. The page heading draws no focus ring: it takes the focus after a page change only so that it is announced, and it cannot be operated.

- **Shell.** At 60rem and wider: a 15.5rem sidebar (14rem up to 85rem window width; brand, administration-mode bar, navigation in groups, and the footer with the version line at its bottom) and the content area, which starts next to the sidebar and is at most 80rem wide (`--content-max`). Below 60rem: a top bar with the brand, the administration-mode bar and the version in one line and the navigation entries without icons below (one row from about 48rem, wrapping when narrower), and the content below. The top bar scrolls away; nothing is `sticky` in the narrow layout, so a focused element is never hidden behind it (WCAG 2.4.11). The wide sidebar does not overlap content.
- **Laptop window: as little scrolling as possible.** The target is that a page fits a window of 1470 × 800 CSS pixels (a MacBook) without scrolling. At least 60rem wide and at most 56rem high, the gaps, the card padding, the page title (with the facts beside it) and the rows of lists and alerts are tighter. From 75rem wide, the page Netzwerk shows address, Wi-Fi and SSH in one row below the home network, and a drive problem shows its steps beside its text. On the page Konto the local user and the recent activity stand side by side. While the second confirmation of an update is open, its card shows only what belongs to the confirmation. Cards beside each other still begin and end on one line. Long content (a long list of replaced components, many drives or apps, a small window) can still scroll.
- **Wide windows.** The content is centred in the space next to the sidebar and at most `--content-max` wide (the Dashboard allows more). The header strip is as wide as the window: the title starts at the left edge of the content, the connection indicator and the user menu sit at the top right edge, as in most web apps. The maximum width keeps the cards and the text lines readable. `components.test.ts` "AppShell layout rule" pins the rule in the source. (Changed 2026-12-18; the earlier rule "not centred" is withdrawn.)
- **Cards.** An intrinsic grid: as many columns as fit, each at least 20rem (or the whole width when that is less). A wide card spans the row.
- **Dashboard (VR1a, structure of mockup V3.1).** The alerts over the full width, only while there is one; then four tiles: CPU (usage, load, clock and the processor temperature in one tile), memory, storage and network (the active interface, its address and, when a mesh VPN plugin provides one, its state), in 1, 2 or 4 columns (content width below 34rem, from 34rem, from 58rem); then one row with the cards of plugins first and the card Hardware last, side by side from 58rem (each plugin or apps card 1.6 parts, hardware 1), all as high as the tallest. Without a plugin card the Hardware card takes the whole row; a Hardware card from 44rem wide runs its rows in two columns. No style counts the cards, because they arrive after the first paint. Below that row stands the last one (`DashboardMore`), side by side from 58rem and flush. "Arbeitsspeicher" lists the five services and running apps that occupy most memory, with the value of the page Aktivität (`GET /api/v1/services/usage`, every 10 s while the page is seen); the unit of the user manager is left out, because it holds the containers of the apps. "Status" shows only what Oarfish already knows, read once when the page opens: the last update check of Oarfish, the package lists of the system, whether the backup holds the present state, and the last three changes that are not sign-ins. The system lists containers one request at a time, so both cards of the Dashboard share one request and ask again when the answer is "busy" (`dashboardContainers`). In a low laptop window the two cards of this row get shorter and their lists scroll inside, so the page itself does not; the apps card then has closer rows. It starts no check. Where something is not known it says so and never "Aktuell". A mesh VPN plugin (a provider of `network.connectivity`) has no card here: its state and address are rows of the network tile, and its `dashboard.card` is not drawn on the Dashboard. The row is where the apps card of the container plugin (G10) will stand (at most four apps, those using most memory and CPU, so that it is not higher than the Hardware card; name, state, engine, CPU and memory of now, and at the right of its head how many of all run; the others are on the page Apps; a narrow window shows name and state only), as `dashboard.card` (contract 2.2): the core draws nothing for a plugin that is not there. No fixed card height. Container queries, not window widths, so the columns follow the space beside the sidebar.
- **Look of the Dashboard (VR1a).** The sizes follow the owner's design so that the page fits a window of 1470 × 800 CSS pixels with up to three alerts. A tile has a small heading in capitals, a big number with a small unit, a caption and, at its foot, the bar and the link to its page; the bars of the tiles stand in one line. No tile folds open (D-C193). CPU and memory have the line of the last minutes above the bar (not on a phone). Swap, further sensors and governor are on the page Hardware, further file systems on the page Speicher. The storage tile names the file system it shows ("Systemlaufwerk" or the mount point, never a sum); with more than one drive a gear at its top right opens a dialog that chooses it (`DashboardDrive`, kept in this browser under `oarfish.dashboardDrive`). An alert is one running paragraph: a tinted round icon, the level word, the title, cause, impact and next step; the terms "Ursache" and "Auswirkung" are read by screen readers only. The group headings per level stay for screen readers. Cards have no visible border (they keep one in forced colours).
- **Label and value.** `KeyValueList` is a wrapping row, not a grid with fixed columns. Label and value sit side by side when they fit; when they do not, the value moves below the label. Neither is ever squeezed into a thin column. Long words break (`overflow-wrap: anywhere`) rather than overflow.
- **Grids inside grids** always declare `minmax(0, 1fr)` tracks, so a long unbreakable name can never widen a card.
- **Long names** (host name, interface, mount point, sensor) are one line with an ellipsis and the full text in `title`. Everything else wraps.
- **Units** are binary (`KiB`, `MiB`, `GiB`), never `MB` or `GB`. The one exception is the memory a device has, in the Hardware card of the Dashboard, which reads as it is sold (`512 MB`, `4 GB`): the next usual size above what the system reports, or that value itself when it is below 78 percent of it. Numbers use tabular figures (`.num`) in the text face; the monospace face is for strings read letter by letter, such as addresses.
- **Text size** is in `rem`, so the page follows the browser's text size. Nothing has a fixed height.
- **Phone (below 40rem, which covers 375 to 430 CSS pixels).** Every interactive target is at least 44 CSS pixels (`--target-touch`; `--target-min` is raised to it in `tokens.css`, and the element defaults in `base.css` and the few components with a literal size raise their own in a phone block): buttons, navigation entries, `summary`, the segmented controls, the menu entries and the icon buttons. Fields and selects carry `1rem` text, so that iOS does not zoom the page when a field takes the focus. The viewport is `viewport-fit=cover`, and the shell, the access frame and the dialogs pad by `env(safe-area-inset-*)` through `max()` with their normal padding, so a notched display in standalone mode keeps clear of the notch and the home indicator; where the insets are zero (every desktop window) nothing changes. The wide layout (60rem and up) is untouched by all of this.

Checked at 320, 390, 768, 1280 and 1920 CSS pixels with a headless Chrome script (not part of the repository), for Dashboard with a normal device, a device with the largest lists (8 interfaces, 8 mounts, 16 sensors, very long names, an unknown interface kind), a device with unknown values, Generic Mode, a lost connection and the Gerät page; and again at 320, 390 and 1280 with WCAG 1.4.12 text spacing (line height 1.5, letter spacing 0.12em, word spacing 0.16em, paragraph spacing 2em) and with the text size at 200 percent. Result: no horizontal scroll, no element outside the window, no clipped text, no label or value collapsed into a column narrower than 4rem, no interactive element smaller than 24 by 24 CSS pixels (links inside running text excepted). 320 CSS pixels is 400 percent zoom on a 1280 pixel window (WCAG 1.4.10).

## States

Each state is designed and has a test (`pages/Dashboard.states.test.ts`, `pages/Dashboard.test.ts`, `pages/Device.test.ts`).

| State | What the user sees | Test |
|---|---|---|
| Loading (first paint) | Page header, an `EmptyState` with "Werte werden geladen …", the indicator "Verbindet …". | `Dashboard.states.test.ts` "state loading" |
| Live | Indicator "Live", values in place, no notice, no Veraltet. | "state live" |
| Connection lost | The last values stay, dimmed; every card (the alerts card and the card Gerät too) says "Veraltet"; a notice says what happened and when the last update was. | "state connection lost", "gap 1" tests |
| Reconnecting | Indicator "Verbindet neu …". Without any data yet the page says "Verbindung wird aufgebaut …". Network rates show the last value (dimmed) or "Nicht verfügbar", never "wird ermittelt …". | "state reconnecting", "state reconnecting without data" |
| Open but silent | Indicator "Keine neuen Werte" and a notice, after 7 seconds without a value. | "state open but silent" |
| Paused | Indicator "Pausiert" (the tab was hidden; no stream is open). | "state paused" |
| Tab shown again | The old values are marked "Veraltet" (every card, the alerts card and the card Gerät included) from the first frame on, with the indicator "Verbindet …" and no lost-connection notice, until the first new value arrives. The alert list then says only what was true at the last reading. | "gap 2" tests |
| Load error | `EmptyState` with the error, a hint and a retry button. | "state load error" |
| No alerts | No box: the alerts card is not shown (it stays in the page for a screen reader, so that the live region exists before the first alert). It holds one calm line inside the live region. While live it says "Keine Hinweise. Alles in Ordnung." with the green check icon. While the values are stale, the connection is lost or reconnecting, or the stream has not delivered a value since the tab was shown, it says only "Beim letzten Abruf gab es keine Hinweise." with a neutral clock icon in secondary text. | "state no alerts", "empty alert list", "gap 3" in `Dashboard.states.test.ts` |
| One alert per level | Three groups with counts; each alert with icon, short title, cause, impact and next step. | "state one alert per level" |
| No sensors, no storage, no interfaces | One plain line in the card. | "state no sensors, no storage, no interfaces" |
| Unknown values | A neutral placeholder ("Unbekannt", "Nicht verfügbar"), never an empty field, `null` or `NaN`. | "state unknown values" |
| Generic Mode | Neutral status badge, the informational alert, no board claim. | "state Generic Mode" |
| Very long host name | One line, ellipsis, full name as `title`. | "state very long host name" |
| Link states | `up` is a green "Verbunden". "Kein Link", "Unbekannt" and any state this version does not know are neutral grey, never a warning. | "shows a link state honestly" |
| Support tier | `verified` success, `compatible` information, `experimental` warning, `unsupported` critical, everything else neutral. | "colours the support status by tier" |
| Default route and DNS (task N0) | On the page Netzwerk (the network tile of the Dashboard shows none of it since mockup V3.1), also when no interface is listed: the heading "Standardroute und DNS" (`h3`) and three rows. A route reads "192.0.2.1 über wlan0", an IPv6 link-local next hop with its interface ("fe80::abcd%wlan0 über wlan0"), a route without gateway "direkt über wg0", a gateway built from a hardware address "Router über wlan0 (Adresse verborgen, sie enthält eine Hardwareadresse)". DNS: the servers in file order, a loopback server marked "(lokal)" with the note that the servers behind it are not visible here, and a count of hidden servers. Empty states: "Keine" (no default route), "Keiner eingetragen" (no nameserver line), "Nicht verfügbar" (the file could not be read, or a status this version does not know). A service that sends no routing part (before N0) shows none. Nothing is said by colour. | `Network.test.ts` (routing cases); earlier `Dashboard.routing.test.ts` (both languages, every empty state) |
| Installed memory on Gerät (task N0) | Where the board profile names the installed memory: "Arbeitsspeicher 512 MiB (406 MiB nutzbar)" and the limitation "512 MiB Arbeitsspeicher". Where it does not (an unknown board, or a service before N0): the usable memory only ("7970 MiB"), and a limitation `memory_512mb` keeps "Etwa 512 MiB Arbeitsspeicher". No size is ever rounded from the usable memory. | `Device.test.ts` "Gerät page: installed memory (task N0)" |

### Access states (Gate G5.1)

The app shows nothing of the dashboard until `GET /api/v1/session` has answered (ADR 0009). Tests: `pages/Auth.test.ts`, `lib/session.test.ts`, `App.test.ts`.

| State | What the user sees | Test |
|---|---|---|
| Checking the session | `AuthShell` with "Sitzung wird geprüft …"; no navigation, no request for device data, no stream. | `Auth.test.ts` "shows nothing of the dashboard before the session state is known" |
| Oarfish unreachable | "Oarfish ist nicht erreichbar." with the hint and "Erneut versuchen". | "says so when Oarfish cannot be reached, and tries again" |
| Setup required | Einrichten: setup code with the command `sudo cat /var/lib/oarfish/setup-token`, user name, password twice. It says nothing about reachability; the next step does (owner, 2026-12-22). Focus starts on the first field, or on the user name when the token came with the setup link: `#/setup?token=<hex>` fills the field and is taken out of the address bar at once (ADR 0012 N4, `lib/setupLink.ts`). | "names the command for the token and has accessible fields" |
| Setup rule broken | The broken rule in the message area and at the field, the field marked invalid and focused, both password fields cleared. Nothing is sent. | "checks the rules before sending and names the broken one" |
| Setup token wrong | "Der Einrichtungscode stimmt nicht. …", focus on the setup code. | "shows the server answer for a wrong token, then sets up and opens the app" |
| First start, steps 2 to 6 | After the account is created in this browser, one flow with the step line Konto, Lokaler Benutzer, Erreichbarkeit, Hardware, Erweiterungen, Fertig (ORB-ONB-001). Lokaler Benutzer: `UserChoice` (ORB-ONB-007); while no user is linked the button says "Ohne Verknüpfung weiter", which is "later", with one sentence that nothing changes then. "Einrichtung beenden" leaves the assistant from any step. Erreichbarkeit: the LAN addresses while LAN access is on (`GET /api/v1/settings`), otherwise "this device only"; a link to Einstellungen, no switch. Hardware: the device name with "Ändern" (`DeviceName`, ONB2; only shown where it cannot be changed), model, operating system and support tier with its sentence (`GET /api/v1/device`); a link to Hardware. Erweiterungen: the plugins that fit this device with summary and state (`GET /api/v1/plugins?fresh=1`); nothing is installed there. Each step says when it is loading or cannot be read, and never blocks the next. "Zurück" and "Weiter" between steps 2 to 5, "Überspringen" or a link leaves. The new step's heading gets the focus. Nothing is kept: a reload, a later sign-in or another browser does not show the flow. | `Onboarding.test.ts` |
| Login | Anmelden: user name (`autocomplete="username"`), password (`current-password`); focus on the user name. | "has labelled fields with the right autocomplete and the focus on the user name" |
| Login failed | One sentence for a wrong user name and a wrong password; the password is cleared, the user name kept, focus on the password. | "gives the same sentence for a wrong user name and a wrong password, and clears the password" |
| Rate limited | "Zu viele Versuche. Warten Sie 8 Sekunden …" ("eine Sekunde" for one, minutes from two minutes on). | "shows the wait time when rate limited" |
| Session ended | Back on Anmelden with "Die Sitzung ist beendet. Melden Sie sich erneut an." after any 401, after the stream's last `session` event, or when a refused stream finds the session gone. The stream is closed and not reopened. | "returns to the login page with "session ended" on a 401, without a reconnect loop", "returns to the login page when the server ends the stream with the session event", "asks for the session before reconnecting a refused stream, and stops when it is gone" |
| Signed out | Back on Anmelden with "Sie sind abgemeldet."; the stream is closed. | "has a user menu with the account page and Abmelden, and logs out" |
| Account | Konto, in this order, two equally high cards per row on a wide window: the name; "Anmeldung" (password, second factor, administration mode) beside "Angemeldete Browser"; the local user with the start folder beside the SSH keys; "Letzte Aktivität" with five entries and "Alle anzeigen". "Passwort ändern" opens a dialog with the form current / new / repeat. Errors as above; success: "Das Passwort ist geändert. Alle anderen Sitzungen sind beendet." | "changes the password on the account page" |
| No secret in the browser | The CSRF token is in a module variable; neither it nor a password is in `localStorage`, `sessionStorage`, `document.cookie`, the address, the title or the page. | "signs in, keeps the token out of browser storage and the address, and sends no CSRF-free change", `session.test.ts` "reads the session state and keeps the CSRF token in memory only" |

Where stale values could read as a current claim (checked for the wording fix; only wording and marking were changed):

| Place | While stale, lost or reconnecting | Result |
|---|---|---|
| Empty alert list | "Beim letzten Abruf gab es keine Hinweise." | Fixed |
| Network rates | Last rate, dimmed with the card, or "Nicht verfügbar"; "wird ermittelt …" only while live | Fixed |
| Link badge "Verbunden" and addresses | Inside a dimmed card that says "Veraltet" | Marked by the card, unchanged |
| Meters, values, sparklines | Same, and the sparkline text says "zuletzt" | Marked by the card, unchanged |
| Card Gerät | Dimmed, "Veraltet" badge | Marked, unchanged |
| Alerts that exist | Shown as they were at the last reading, in the alerts card, which is dimmed and marked Veraltet like the others | Fixed (known-gaps task) |
| Tab shown again after a pause | Old values are marked Veraltet from the first frame until the first new value arrives | Fixed (known-gaps task) |
| No-alerts icon | Neutral clock instead of the green check while stale | Fixed (known-gaps task) |

The alert rules themselves (including the rule "no interface has a link") are unchanged and described in [`DASHBOARD.md`](DASHBOARD.md#alerts). The UI shows no alert for a single interface without a link.

### Update page (step G6.8)

`pages/Update.svelte`, shown as the area Update of the page Einstellungen on `#/settings/update` (D-C135; it was the page `#/update` in the group System; the content, the behaviour and the tests are unchanged, and the page Einstellungen carries the one `h1`, which is why the component takes `embedded`) (specification 7.2 and 9.5; ADR 0010 U3, U9, A11 and A12). It reads `GET /api/v1/update` and sends `POST /api/v1/update/check`, `/apply` and `/discard` through `lib/update.ts`, with the CSRF token of `lib/session.ts` (`postJSON`). It does not call the notice route of A11.1 itself (see [Settings page](#settings-page-step-set1)). Rules:

- **Layout (OSU1, D-C162).** Two cards of the same height on a wide window, one column below 64 rem. Left the card "Oarfish": the check state as a badge in its head, the installed and the available version, the facts of the release, the check buttons, then the progress, failure, second confirmation and last update; the available version carries a link "Release Notes" that opens them in a dialog, without starting anything; below them "Apps" (apps with a newer version, each with "Aktualisieren", and the search for a newer app list), "Erweiterungen" (updated together with Oarfish; Tailscale has its own button when its package has an update) and, at the foot, the switch of the update notice. Right the card "Betriebssystem".
- **Operating system.** `lib/os.svelte.ts` reads `GET /api/v1/os`, sends `POST /api/v1/os/action` (`refresh`, `apply` with the plan and the group `security`, `all` or `tailscale`, `repair`) and follows `GET /api/v1/os/operation` every 2 seconds while an operation runs. Packages are listed by name in three folded groups: security, other, kernel and firmware; the last one is shown only. Lists older than a day are "Stand unbekannt". A finished check says in words what it found; the download size is shown only when there is something to install. Installing asks once and says that updates of the operating system cannot be taken back.
- **Quiet after an update.** The page's own check does not run while the helper is still at work, and a `busy` or `cooldown` answer to it is not shown. The cooldown notice appears only when it holds back the version on offer.
- **Landing after an update (`lib/version.ts`).** An accepted update keeps the version of the page in `sessionStorage` (`oarfish.updatingFrom`). After the next sign-in, if another version runs, the person lands on the Dashboard; after a rollback the address stays.
- **Checks.** On opening, the page sends `POST check {}` only when the State says `check.state` is `never` or `next_check_at` has passed; otherwise it only reads. "Jetzt prüfen" sends `{"force":true}` and is then disabled for 60 seconds with a visible countdown ("Eine neue Prüfung ist in 42 Sekunden möglich."). A `rate_limited` or `cooldown` answer, and a `rate_limited` check error in the State with `retry_after_seconds`, lock it for that long; `check.throttled` is said in words. The countdown is a one-second interval that exists only while the button is locked and sends nothing. No timer runs while the page is closed.
- **Polling.** `GET /api/v1/update` every 2 seconds, only while `job.running` is true or while the page waits for the restart after `activating`; the component's cleanup stops it when the page is left.
- **Restart.** When reads fail during or after `activating`, the live region says "Der Dienst startet neu. Danach melden Sie sich erneut an." (before `activating` it says only "Oarfish antwortet gerade nicht. Die Seite fragt alle zwei Sekunden erneut.") and the page keeps reading every 2 seconds for at most 3 minutes; then it says "Der Dienst hat drei Minuten lang nicht geantwortet. Öffnen Sie die Seite später erneut." with "Erneut laden". A 401 takes the existing session-loss path to Anmelden; after signing in, the address `#/update` shows the page again with `last_result`. The page shows what the State says and claims nothing else about the process or its health.
- **Reload after an update (task N0, ADR 0011 A8.8).** The page remembers the version of the service that served it (the first `GET /healthz` after it loaded, `lib/version.ts`). While it waits for the switch after `activating`, each poll first reads `/healthz`; as soon as it reports another version, the page loads itself again (`location.reload()`), before the State is read and the 401 of the new process takes the session-loss path. The new page then asks for the login and, after it, shows the Dashboard. On opening, the page compares the versions once more, so a page that is still the old one after signing in again is reloaded too, and a rollback to the page's own version causes no reload. A reload is done once per version (`sessionStorage`, key `oarfish.reloadedFor`); if the page still differs after it, or the browser keeps no session storage, the page says in one sentence "Laden Sie die Seite neu, damit sie Version … zeigt." When a version cannot be read, nothing happens. The service sends `index.html` and every file without a content hash with `Cache-Control: no-cache`, hashed files of Vite with `public, max-age=31536000, immutable` ([`DEVELOPMENT.md`](DEVELOPMENT.md)).
- **Confirmation.** An inline panel in place of the release's rows, not a modal dialog: from and to version, channel, size, signature status, the rollback sentence, and the sentence that the service restarts and everybody is signed out. Since TR1b-1 there is no password field: the click on the confirm button is the one click, and the administration mode is the proof ([Administration mode](#administration-mode-tr1b-1)); when it is not open, its dialog asks for the password once and the update goes on. The focus moves to the confirm button on opening and back to "Aktualisieren" on closing; Escape and "Abbrechen" close it.
- **Before the update.** "Aktualisieren" opens a dialog with the versions, "Was ist neu" (the release notes, as text), the facts of the release and the buttons. Nothing starts without the second click there.
- **Untrusted text.** Release notes, versions, component names and codes from the API are text nodes only. The notes are one text node in a box with `white-space: pre-wrap`, at most 20rem high and scrollable. The server's English messages and the installer instruction of the service are never shown: every code has its own sentence (`lib/updateErrors.ts`), `http_<three digits>` shares one, and an unknown code gets "Das hat nicht funktioniert. Versuchen Sie es erneut."
- **Network check (TR1c-3, ADR 0012 N9).** A successful result with the reason code `lan_untested` or `lan_broken_before` keeps the result card; it, and a rollback with `lan_failed`, add one sentence under the result (`updResultLanUntested`, `updResultLanBrokenBefore`, `updResultLanFailed`, German and English); the code stays in the details.
- **Shape checks.** `lib/update.ts` checks every answer at run time. A wrong structure, a step outside the closed set of the service or another schema version is a load error. A helper phase or a result outcome that this version does not know is kept and shown neutrally ("Unbekannt").

| State | What the user sees | Test (`pages/Update.test.ts`) |
|---|---|---|
| Loading | "Update-Zustand wird geladen …" as a status. | "state loading" |
| Load failed | "Der Update-Zustand konnte nicht geladen werden." with the hint and "Erneut versuchen"; an answer of an unknown shape is the same error. | "state load failed" (two tests) |
| Helper not present | A warning notice: the update function needs the update helper of the installation, the installation guide, and the sentence of the helper's error code. No "Aktualisieren"; "Jetzt prüfen" works. | "state helper not present" |
| Never checked | The badge "Noch nicht geprüft"; the page sends one check on opening. | "state never checked" |
| Up to date | Installed version, the check state, the time of the check, and "Dieses Gerät war bei der letzten Prüfung auf dem neuesten Stand." | "state up to date" |
| Update available | Version, channel badge (with text), download size, "Vorab geprüft", the rollback sentence, the link "Release Notes" beside the version (a dialog), "Aktualisieren". | "state update available (verified)", "… stable and without notes" |
| Not verified | "Nicht bestätigt", the sentence of `verify_error` and, unless that sentence already says that the version is not installed, "Diese Version wird nicht angeboten."; no button. | "state update available but not verified" |
| Check running | "Wird geprüft …" as a status, "Jetzt prüfen" disabled, reading every 2 seconds until the job ends. | "state check running" |
| Check failed | "Die Prüfung ist fehlgeschlagen." with the sentence of the code (for `tls_failure`: check date and time of the device), and the retry hint from `retry_after_seconds`. | "state check failed", "state check rate limited" |
| Throttled | "Es wurde gerade erst geprüft. Sie sehen das Ergebnis der letzten Prüfung." | "state throttled" |
| Apply running | The steps as an ordered list; the current one has `aria-current="step"` and "läuft …", the others "erledigt" or "ausstehend"; a polite live region "Aktueller Schritt: …". No spinner. | "state apply running" |
| Awaiting components confirmation (G6.10 step c) | The card "Neue Bestandteile bestätigen": "Diese Version ersetzt auch privilegierte Bestandteile von Oarfish:" and a list of `job.differs`, each in plain words with its file name in `code` ("Update Helper (oarfish-update-helper)", …, "Dienstdefinition von Oarfish (oarfish.service)"; a name this version does not know is shown as the name only); the restart sentence; the failure sentence (with a helper file: the previous version is restored and a new helper that passed its check stays; with `oarfish.service` alone, D6: the previous version is restored with its service definition); when the socket unit is listed, that it takes effect after the next restart of the device (D4); a password field whose help text says that the password is asked once more (D7); "Bestätigen und aktualisieren" and "Verwerfen". When the staged release expires meanwhile, the card goes and the failed job says to check again and start once more. | "state awaiting components confirmation …", "the second confirmation names every staged component in plain words (de)" and "(en)", "oarfish.service alone (D6) …", "a name this version does not know …", "\"Verwerfen\" in the second confirmation …", "the staged release expires while the dialog waits …", "the second confirmation sends …" |
| Components being replaced (F4) | While the page watches an update whose helper is in a component phase, or which the service reports as `handing_over` (the helper between its two processes, at most 60 s, ADR 0010 A17), the live region of the progress card says "Die Bestandteile des Update Helpers werden ersetzt. Er startet dabei kurz neu."; the warning "helper not present" is not shown then. Without `handing_over` the warning comes back. | "F4: a component phase …", "F4: an unreachable helper inside the bound …", "F4: past the bound …", "F4: the course after the second confirmation …" |
| Installer required (F1) | A warning notice: "Installer nötig. Diese Version lässt sich nicht von dieser Seite aus installieren." and a reason sentence of the code (`installer_required`, `key_changed`, `unit_rejected`, `requirements_not_met`; without a code: `installer_required`); then download `install.sh` from the release page of the version, read it, run it on the device with sudo (the fixed command `sudo sh install.sh`); settings and account are kept; the installation guide; for `installer_required` the differing component names. No button. | "state installer required", "F1, <code>: …" (four tests), "F1: an installer view without a code …" |
| Apply failed before activation | "Das Update auf Version … wurde nicht ausgeführt." with the sentence of the code. | "state apply failed before activation" |
| Finished | A plain success shows no card (the installed version says it). Every other result, and a success with `lan_untested` or `lan_broken_before`, shows the card "Letztes Update": a badge in words (Erfolgreich, Zurückgerollt, Bestandteile zurückgerollt, Wiederherstellung fehlgeschlagen, Abgebrochen; an unknown outcome reads "Unbekannt"), a sentence with both versions, the finish time, and the reason code under "Technische Einzelheiten". Since G6.10 step c: with `components_updated` one more sentence (success: the helper and its units were replaced as well; rolled back or aborted, F31: the new helper passed its check and stays); `components_rolled_back` with one sentence per reason group (the new helper failed its check: `helper_mismatch`, `key_changed`, `protocol_mismatch`; interrupted: `interrupted`; the state could not be read: `state_unreadable`; a step of the switch failed: `switch_failed`, `state_write_failed`, `reload_failed`; an unknown reason gets none); `rollback_failed` with `known_good_damaged`: its own sentence and that a person with a shell is needed, naming INSTALL.md; `aborted` with `state_rebuilt` (no versions, F3): its own sentence. | "state finished, …", "… with an outcome this version does not know", "success with components_updated …", "F31: …", "aborted with components_updated …", "components_rolled_back, <reason>: …" (eight tests), "… a reason this version does not know …", "rollback_failed with known_good_damaged …", "F3: a rebuilt state …" |
| Socket unit pending (D4) | An information notice "Die neue Socket-Unit des Update Helpers wird erst nach dem nächsten Neustart des Geräts wirksam." while `helper.socket_restart_pending` is true. | "success with components_updated …" |
| Cooldown | "Version … ist vor Kurzem zurückgerollt worden. Ein neuer Versuch ist in … möglich."; no button for that version. | "state cooldown" |
| Helper needs attention | A critical notice with the next step (run the installer again, as the installation guide describes). | "state helper needs attention" |
| Staged release waiting | "Version … ist vorbereitet und wartet. …" with "Verwerfen"; no "Aktualisieren" while it waits (the helper would answer `busy`). | "state staged release waiting" |
| Restarting, and no answer for 3 minutes | See "Restart" above. | the tests under "restart" |
| Reload after an update (task N0) | See "Reload after an update" above: no visible state while the reload works; the one-sentence notice when it cannot be done. | the tests under "reload after an update" |

**Accessibility of the second confirmation (G6.10 step c).** The component names are a native list (`ul`), each file name a `code` element; the password field has a visible label and its help text is tied with `aria-describedby`; the two buttons are native `button` elements; nothing carries meaning by colour alone (the hand-over is said in the live region, the outcome badge is a word). The F4 text is spoken by the existing polite live region; no new live region was added. Checked in jsdom; not with a screen reader.

Every fixture state also renders without a load error ("every state of the fixtures renders …"). The development scenario mode shows each of them in a browser ([`DEVELOPMENT.md`](DEVELOPMENT.md#update-page-and-its-scenario-mode-gate-g6-step-g68)).

### Activity page (step G7.4)

The page has four tabs, each with its own address (D-C164): "Protokoll" (`#/activity/journal`), "Dienste" (`#/activity`, the service list below), "Prozesse" (`#/activity/processes`) and "Änderungen" (`#/activity/changes`). Only the open tab reads anything. On a window at least 60rem wide and 38rem high the page has the height of the window and its whole width: the box below the tabs is equally large on every tab, and only its list scrolls. "Protokoll" and "Änderungen" draw 50 entries first and 50 more per "Mehr anzeigen". The tabs are links (`aria-current`), with restart and shutdown at the right of the same line; "Dienste" carries the number of failed services once the list has been read.

- **Protokoll** (`components/activity/Journal.svelte`, ORB-LOG-001, ADR 0027): `POST /api/v1/journal` on opening, on a change of a filter and with "Aktualisieren"; it does not follow along. Filters: time range, level, source (all, kernel or a service) and text. At most 200 entries come in one answer; "Mehr anzeigen" draws them and then asks for the next. A row opens to the whole message. Messages are shown as text only; recognised secrets arrive masked. The session is enough.
- **Prozesse** (`components/activity/Processes.svelte`, ORB-PRC-001): `GET /api/v1/processes/all` every 3 s while the page is visible. At most 15 rows: name, what it belongs to (service, "Container", "Anmeldung" or "System"), user, PID, CPU, memory and a bar. A click on "CPU" or "Arbeitsspeicher" sorts. A process is not ended here.
- **Änderungen** (`components/activity/Changes.svelte`, ORB-SEC-006): `GET /api/v1/changes` once on opening, the newest 500 entries of the audit file without reads of files and refused requests: time, account, what, target, "ausgeführt" or "nicht ausgeführt". A select filters by kind; 50 rows, then "Mehr anzeigen" for 50 more. Nothing can be edited or deleted.

`components/activity/Services.svelte` (the tab "Dienste"), on the page after Netzwerk in the flat menu (specification 7.2; ORB-SVC-001, ORB-SVC-002, ORB-SVC-003; ADR 0011 B2, B3, B4 and amendment A5). It reads `GET /api/v1/services` and `GET /api/v1/services/action` and sends `POST /api/v1/services/action` through `lib/services.ts`, with the CSRF token of `lib/session.ts` (`postJSON`). Rules:

- **Reads.** The list is read on opening, on "Aktualisieren" and once after an action has ended. The service caches the unit list for 5 s device-wide and keeps the start modes apart (ADR 0011 A9): "Gelesen: …" below the list shows the time of the unit list; the time of the start modes is not shown. While the start modes are pending (`start_modes` is `pending`), the page says "Die Startmodi werden noch gelesen. Die Liste ist vielleicht unvollständig: Dienste, die nicht geladen sind, fehlen noch." and reads the list again 3 s after each answer, at most 10 times in a row (any other read starts the count again; leaving the page stops it). When they could not be read (`unavailable`, or a word this version does not know), it says "Die Startmodi konnten nicht gelesen werden. …" and every start mode is "Unbekannt"; the list stays usable, and no button depends on the start mode. Otherwise there is no automatic refresh and no timer while nothing runs.
- **The list.** A plain list (`ul`), one line per service as in an operating system's service view (D-C131): name in `code` with the description (or "Keine Beschreibung") below, the state as a `Badge` with a word, the start mode, and "Aktionen". On a window of at least 60 × 38 rem the list scrolls inside its card and the column heads stay in place, so the page itself does not scroll. Column heads are drawn above it; below 48rem the values stand under the name. "Kritischer Dienst: <kind>" and, for a restricted row, "Nur Neustart" or "Nicht von Oarfish verwaltet" stand under the description; the reason is read by a screen reader and, for "Nur Neustart", stands in the action panel. At most 100 rows are rendered; "Mehr anzeigen" adds the next 100, and a new filter starts at 100 again. A count line says how many services there are and how many are active, failed and inactive; "<n> von <m> Diensten angezeigt." appears when a filter is set or rows are held back.
- **Groups and load (task manager).** The rows stand in four groups that open and close: Oarfish, Netzwerk und Zugriff, Freigaben und Apps, System (`lib/serviceGroups.ts`); Oarfish, the network group and groups with a failed service start open. The filter is Alle, Aktive (default), Fehlgeschlagen, Inaktiv. Each row and each group head show CPU (share of all processors) and memory, rows are sorted by memory, and the filter bar shows the totals of the hardware. The values come from `GET /api/v1/services/usage` about every 3 s; reading them does not extend the session. They pause while the page is hidden or a row's actions are open. Memory per service is one number: the service's data and its program code in memory, independent of which program read a file first; file cache is not counted. Where the kernel does not measure memory per service (Raspberry Pi OS by default), it is added up from the processes and the page says it is estimated. The button of a row reads ⋯; its accessible name stays "Aktionen für <name>".
- **Filter.** A labelled search field matches the name and the description (case ignored); a group of four radio inputs ("Zustand": Alle, Aktiv, Fehlgeschlagen, Inaktiv) matches the active state.
- **Actions.** A row that is not denied has one native button "Aktionen" (its accessible name is "Aktionen für <name>"). It opens an inline panel below the row, not a modal: per offered action its effect sentence and its button (Start, Stop, Neustart), the note of the critical kind if any, and "Schließen". Only one panel is open at a time. The focus moves into the panel (the panel itself, `tabindex="-1"`, named by its `h3`) and back to the row's button when the panel closes; Escape and "Schließen" close it. A click on an action button is the one confirmation of D-C87 item 7; there is no password. The panel then closes, and while the action runs every action button is disabled.
- **Which buttons.** The service sends the offered actions per row and the page shows those it knows: Start when the state is not active; Stop when it is active, activating or reloading and the row is not restart only; Neustart for every row that is not denied. A restart-only row offers Neustart only (ADR 0011 A1.2, A3.4 rule 11) and says "Diesen Dienst können Sie nur neu starten. Ein Stopp würde den Zugang zum Gerät trennen." A denied row (rule 10) has no button and says "Nicht von Oarfish verwaltet. Diesen Dienst verwaltet Oarfish nicht. Er wird für Oarfish selbst oder für den Systemstart gebraucht." The broker decides again for every request; these buttons are a convenience, not the boundary.
- **Known limit: one-shot and transient units.** The read path does not know the type of a unit (one-shot) and knows a transient unit only from its unit-file state. Such a unit gets buttons; the broker refuses the action with `unit_oneshot` or `unit_transient`, and the page says the sentence of that code (ADR 0011 A3.3, A3.4 rules 7 and 8).
- **Progress and result.** After the request was accepted (202), the page reads `GET /api/v1/services/action` every 2 s until the step is `done`; the component's cleanup stops it. One polite live region (`role="status"`) says "<Aktion> für <name> läuft …" and then "<Aktion> für <name>." with the sentence of the result. Success says "Die Aktion wurde ausgeführt. Zustand jetzt: <Zustand>. Ein späterer Ausfall wird nicht geprüft." (A3.3). An action that runs when the page opens is followed the same way. Every code has its own sentence (`lib/serviceErrors.ts`); the server's English message is never shown, and an unknown code gets "Das hat nicht funktioniert. Versuchen Sie es erneut."
- **Broker not reachable.** When the service reports no broker socket (`broker_available` false), the list stays, a warning notice says the sentence of `unavailable`, and no action button works (they are disabled and the click handler refuses as well).
- **Untrusted text.** Names, descriptions, state words and codes from the API are text nodes only. A state word, a start mode or a kind that this version does not know is shown neutrally ("Unbekannt", "Sonstiges").
- **Shape checks.** `lib/services.ts` checks every answer at run time. A wrong structure, another schema version or a step outside `running` and `done` is a load error.
- **Session loss.** A 401 takes the existing session-loss path to Anmelden (`handleUnauthorized`).

| State | What the user sees | Test (`pages/Activity.test.ts`) |
|---|---|---|
| Loading | "Die Dienste werden gelesen …" as a status. | "state loading" |
| Load error | "Die Dienste konnten nicht gelesen werden." as an alert, the hint and "Erneut versuchen"; an answer of an unknown shape, `services_read_failed` and a server error are the same. | "state load error" (two tests) |
| systemd not available | `EmptyState` "Auf diesem System gibt es keine Dienstverwaltung durch systemd." with the hint; no list. | "state systemd unavailable" |
| List | One `h1`, the card "Dienste", the rows, the count line, "Gelesen: …". | "state list" |
| List with failed services | "fehlgeschlagen" in a critical badge; the count line names them. | "state list with failed services" |
| Rows in transition | A row in another state than active, failed or inactive (`reloading`, `activating`, `deactivating`, `maintenance`, `refreshing`) is counted in its own group: the count line ends with "… und <n> im Übergang" when there are any, so its numbers add up to the total (G7-FIX1); the state filter "Im Übergang" shows exactly those rows, and "Aktiv", "Fehlgeschlagen" and "Inaktiv" keep showing exactly their own state. | "state list in transition …", "the count line adds up for every active state of the closed set" |
| Critical and restricted rows | "Kritischer Dienst: <kind>", the restart-only note, the denied note and no button. | "marks critical and restricted rows" |
| Broker not reachable | The warning notice; the panel repeats the sentence and its buttons are disabled; nothing is sent. | "state broker unavailable" |
| Untrusted and unknown text | Markup shown as text; unknown state, start mode and kind shown neutrally. | "shows names, descriptions and unknown words as text only" |
| No services | "Das System meldet keine Dienste." | "says so when the system reports no services" |
| Filtered, nothing matches | "Kein Dienst passt zum Filter." | "filters by name and description, and by state", "the empty filter state of the scenario list-filtered-empty" |
| More than 100 rows | 100 rows, "Mehr anzeigen", "<n> von <m> Diensten angezeigt." | "renders at most 100 rows" |
| Refresh | One read per click; none by itself; a failed refresh keeps the list and says so in the message area. | "\"Aktualisieren\" reads once", "a failed refresh keeps the list" |
| Start modes known | No note; no re-read. | "activity start modes": "known …" |
| Start modes pending | The note, every start mode "Unbekannt", the units that are not loaded missing, the count line counts what is shown; a re-read 3 s after each answer, at most 10 in a row. | "activity start modes": "pending …" (three tests) |
| Start modes unavailable | The note, "Unbekannt", the list and its buttons usable; no re-read. | "activity start modes": "unavailable …", "a start-mode state this version does not know …" |
| Panel | Effect texts, critical note, the buttons the row allows; focus in and back; Escape; one panel at a time. | "offers the buttons the row allows", "moves the focus into the panel and back" |
| Action running | "<Aktion> für <name> läuft …"; reads every 2 s; every action button disabled. | "confirms with one click …", "follows an action that runs already" |
| Action result | The sentence of the code (every code), success with the not-verified sentence; one new read of the list; polling stops. | "confirms with one click …", "says every result code as its own sentence" |
| Refused by the route | `busy`, `unavailable` (the list is read again), `invalid_request`, a CSRF refusal, no answer. | "answers of the action route itself" |
| Page left | The polling stops. | "the component cleanup stops the polling" |
| Session lost | Anmelden with "Die Sitzung ist beendet. …". | "a 401 takes the existing session-loss path" |
| English | The same page in English. | "English: the same page in the other language" |

Every scenario of the development scenario mode renders in jsdom ("activity scenario mode"; the scenarios are in [`DEVELOPMENT.md`](DEVELOPMENT.md#activity-page-and-its-scenario-mode-gate-g7-step-g74)).

**Accessibility of the Activity page.** Native elements only: buttons, one labelled `input type="search"` and a `fieldset` of four labelled radio inputs with a `legend`; no `role="button"`, no `select`, no modal in the services part (the confirmation of restart and shutdown, G7.5, is a native modal dialog; see [Restart and shutdown](#restart-and-shutdown-step-g75)). One `h1`, the card's `h2`, an `h3` in the open panel. The row button has a visible label ("Aktionen") and an accessible name that starts with it ("Aktionen für <name>"), `aria-expanded` and, while open, `aria-controls`. Targets are at least 24 by 24 CSS pixels (`--target-min`). The state is a word in a badge, never colour alone. Nothing animates. One polite live region for the action; a load error is an alert in the `EmptyState`, a failed refresh an alert in a `FormMessage`. No new colour pair: the page uses existing tokens only. Checked in jsdom only; not with a screen reader, a real keyboard, forced colours or at 320 CSS pixels in a real browser.

### Restart and shutdown (step G7.5)

`pages/ActivityPower.svelte` stands above the services on `#/activity` (VR1b) (specification 7.2; ORB-PWR-001, ORB-PWR-002; ADR 0011 B4, B6 and amendment A6). It reads `GET /api/v1/power` and sends `POST /api/v1/power` through `lib/power.ts`; after an accepted request `App.svelte` shows `pages/PowerStatus.svelte` instead of the shell. Rules:

- **The buttons.** A named section "Neustart und Herunterfahren" (its `h2` is for a screen reader) with two native buttons at the right, "Neu starten" and "Herunterfahren". It reads `GET /api/v1/power` once when the page opens, for `broker_available`. When that is false, one line says "Der Privilege Broker ist nicht erreichbar. Neustart und Herunterfahren sind nicht möglich." and both buttons are disabled; the click handler refuses as well. The card is there also when the service list cannot be read or systemd is missing.
- **The confirmation is a modal dialog**, since VR1a the shared `ConfirmDialog` (the Update page and the services panel are inline on purpose). The rule: a native `dialog` opened with `showModal()`, so the browser keeps the focus inside it and makes the rest of the page inert; the focus goes to its title (`h2`, `tabindex="-1"`, the dialog's name by `aria-labelledby`) on opening; Escape and "Abbrechen" close it while no request runs (the `cancel` event of the browser is routed the same way); the focus goes back to the button that opened it. Where a browser has no `showModal`, the `open` attribute is set instead (no focus trap then).
- **What the dialog says** (ADR 0011 amendment A11). The title names the hardware by its host name and address: "<name> (<address>) neu starten?" or "… herunterfahren?". The address is the IPv4 address the page was opened with; opened over loopback or by a name, the one of the interface with the default route (`powerHost` in `lib/power.ts`, from `GET /api/v1/metrics`, read when the dialog opens). Without an answer the name is "Hardware". Below, without a table of labels, the facts of specification 7.1 as short sentences: the effect (`pwrRebootBody`, `pwrPoweroffBody`), what comes after (`pwrRebootAfter`, `pwrPoweroffAfter`; over loopback followed by `pwrTunnel`) and "Nur im Admin-Modus." (`ConfirmDialog` with `plain`). The list of waiting actions is shown only when something waits, or when it could not be read; nothing is said while it loads. The buttons are "Abbrechen" and the confirm button named like the action. The shutdown body names the power supply for every board until a hardware profile says otherwise (ADR 0011 B6, assumption A-07).
- **Waiting actions.** One sentence per item of the closed set of the service: a prepared update that is discarded, an update that runs, a service action that runs, the number of other Oarfish sessions that end, the number of open live views (Dashboard streams) that lose their connection; one and many have their own sentences. A kind this version does not know reads "Eine weitere Aktion wartet." Login sessions of the device are not counted (D-C87 item 11).
- **The proof.** Since TR1b-1 the dialog has no password field. The confirm button is the one click; it needs the administration mode, and when that is not open the password dialog of the mode opens on top once and the request goes on when it is open ([Administration mode](#administration-mode-tr1b-1)). The confirm button is disabled while the request runs; then "Abbrechen" is disabled too and the button says "Wird gesendet …".
- **Errors.** The dialog stays open. One sentence per code in the dialog, as an alert; the focus goes to the title. `rate_limited` uses the sentence of the account and update pages; `update_running`, `already_requested`, `busy`, `unavailable`, `job_failed`, `timeout`, `internal`, `bad_request`, `admin_required` and `too_early` (no reboot or shutdown in the first three minutes after the start, ADR 0014 S8) have their own (`lib/powerErrors.ts`); a CSRF or Origin refusal and an unreadable request use the update page's sentences; anything else gets "Das hat nicht funktioniert. Versuchen Sie es erneut." The server's English message is never shown. `unavailable` also disables the card's buttons. A 401 takes the existing session-loss path.
- **After accepted: the status view** (ADR 0011 amendment A11). The status view replaces the app shell (no navigation, no user menu, no page), so nothing else polls, navigates or sends a request. It has one `h1` ("<name> (<address>) startet neu" or "… fährt herunter") that takes the focus, one polite live region with the current sentence and, over loopback, the tunnel sentence. It asks `GET /healthz` (public, no session) every 3 s, each try given up after 4 s. Restart: it counts down 120 seconds (not announced by the live region); the first answer after a failed one opens the sign-in by itself (a new load of the start page), with the link "Zur Anmeldung" beside it; after 120 seconds without that it says that the hardware does not answer yet, stops asking and offers "Erneut versuchen". An answer after the 120 seconds counts even without a failed one, for a tab that slept through the restart. Shutdown: at the first failed answer the expected sentence, and the polling stops. The texts say what is expected, not what happened. The polling also stops in the component's cleanup. The page reconnects under the address it was opened with: an address that changes at the restart is not found.

| State | What the user sees | Test (`pages/ActivityPower.test.ts`) |
|---|---|---|
| Buttons | `h2`, two buttons; one read of `GET /api/v1/power`. | "one named section with its h2 …", "on the Activity page: above the services …" |
| Broker not reachable | The notice; both buttons disabled; nothing opens or is sent. | "broker unavailable: …" |
| Dialog, restart and shutdown | Host name and address in the title, two sentences and the admin line; focus on the title. | "reboot: a native modal dialog …", "shutdown: its own title …" |
| No password field | The dialog has no input; the mode is the proof. | "no password field …" |
| Waiting list | Only the items, or the read error. | "the waiting list is read when the dialog opens …", "… names every kind in words …", "… could not be read …" |
| Confirm button | Enabled; disabled while the request runs. | "the confirm button is enabled …" |
| Closing | Abbrechen, Escape and the browser's cancel close it and return the focus; not while a request runs. | "Abbrechen and Escape close it …", "Escape does nothing while the request runs" |
| Sent | One request with the action only; the dialog closed; accepted reported. | "sends the action alone …" |
| Refused | One sentence per code in the dialog; the dialog stays open. | "every refusal is one sentence …", "unavailable from the route …", "a 401 takes …" |
| No secret kept | No password or grant is requested, stored or shown; one POST with the action. | "nothing of a password or a grant …" |
| Status view, restart | The countdown, the sign-in by itself, the stop after 120 s and the retry. | "restart: named heading …", "restart: after 120 s …", "restart never seen as gone …" |
| Status view, shutdown | "fährt herunter", then the expected sentence; the polling stops. | "shutdown: …" |
| Only `/healthz` | After accepted, the shell is gone and every request is `GET /healthz`. | "the status view replaces the shell …" |
| Page left | The polling stops (cleanup). | "the component cleanup stops the polling" |
| English | The same dialog and view in English. | "English: the same dialog …", "English: the same view …" |

Every power scenario of the development scenario mode renders in jsdom without a request leaving the mock ("power scenario mode"; the scenarios are in [`DEVELOPMENT.md`](DEVELOPMENT.md#reboot-and-shutdown-scenarios-gate-g7-step-g75)).

**Accessibility of restart and shutdown.** Native elements only: buttons, a native `dialog`, a `form` without an input; no `role="button"`, no `aria-modal` (the native modal dialog has it). One `h1` per view: the page's, or the status view's; the card's `h2`; the dialog's `h2` and its `h3` "Wartende Aktionen". Visible labels on every button; targets at least 24 by 24 CSS pixels. No meaning by colour alone; nothing animates. The error is an alert in the dialog; the status view has one polite live region and announces each change once. Checked in jsdom only; jsdom has no `showModal`, so the tests use a stand-in that sets the `open` attribute: the browser's focus trap and inert background are not tested.

### Administration mode (TR1b-1)

Since TR1b-1 every action that changes something on the device needs the administration mode (ADR 0014 S3; the service actions, restart and shutdown, the Oarfish update and its second confirmation). `lib/adminState.svelte.ts` holds whether it is open and until when (from the session status and the answers of `/api/v1/admin`), `lib/admin.svelte.ts` opens and ends it and has the one rule of an action: `withAdmin(run, refused)` runs the action at once when the mode is open; otherwise `AdminDialog` asks for the password once and the action goes on. A dialog that already asks for a confirmation has the password inside it (`AdminField`), so no second dialog follows; when the service says the mode ended on the way (`admin_required`), the dialog opens once more and the action is sent again. A cancelled dialog sends nothing. The page never sees a grant: the service keeps it in the memory of the session.

- **The header.** `AdminBar` in the header column, above the navigation, while the mode is open: "Admin · 12 Min." ("Admin-Modus an" when it was opened until sign-out) and the button "Beenden" (accessible name "Administrationsmodus beenden"). The counter follows the service's estimate and closes at its end; the broker's deadline is the one that counts.
- **The dialog.** A native modal dialog (`showModal()`; the same rules as the dialog of restart and shutdown: the focus goes to the title, back to the element that was focused on closing; Escape, "Abbrechen" and the browser's cancel close it while no request runs). Title "Administrationsmodus öffnen", a sentence that says what the mode is (how long it lasts is chosen on Einstellungen, ADR 0014 A15), one labelled `input type="password"` (`autocomplete="current-password"`) with its help text, "Abbrechen" and "Öffnen". The password is only in the input element and in the one request; the code reads it from the element and clears it on close, on every error and on success. No variable, store, log, fixture or URL holds it.
- **Errors.** One sentence in the dialog as an alert, the field cleared and focused, marked invalid: a wrong password, a wait ("Zu viele Versuche. Versuchen Sie es in … erneut."), too many sessions with the mode open, the broker not reachable, an internal error, no mode in this build, two different passwords (account and administration), too many attempts at the broker (the last two also on the account page's password form) (`lib/adminErrors.ts`, own sentences in both languages). On the pages, a refusal `admin_required` after the second try uses the sentence of the page's route.
- **Tests.** `lib/admin.test.ts` (the state, the two requests, the rule of an action), `components/Admin.test.ts` (the header, the dialog with focus, cancel, errors, no password kept), and the scenarios `power-admin-closed` and `admin-dialog` of the development mode. Checked in jsdom only, with a stand-in for `showModal`; not in a real browser, with a screen reader, in forced colours or on a device.

### Network page (task N1)

`pages/Network.svelte` on `#/network` (specification 7.2; ORB-NET-001, ORB-NET-002 in part; ADR 0008, amendment "N1 and ST1 as implemented"; compact layout of D-C132). It uses the Dashboard's data path through `lib/live.svelte.ts`: one `GET /api/v1/metrics` for the first paint, then the `metrics` events, which the service samples only while a page watches; the connection indicator and the stale marks work as on the Dashboard. Nothing in the overview changes the device; the changes are in its area "Einstellungen". With the test data and Tailscale connected, the page fits a window of 1470 × 800 and of 1280 × 720 CSS pixels without scrolling (checked in headless Chromium with the "Erweitert" area closed).

- **Three cards in a row** (one below the other on a narrow window). "Heimnetz": the interface that carries the default route (else the first connected one) with kind, name and link state, large its first IPv4 address without the prefix and a "Kopieren" button, then the gateway and the IPv4 name servers. "Fernzugriff": see below. "Datenverkehr": the current receive and send rate of the same interface, large, and its totals since the start. No card stores a history, and no value stands in two upper cards.
- **IPv4 in front, IPv6 under "Erweitert"** (D-C132). The upper cards and the tabs show IPv4 only. IPv6 addresses, the IPv6 default route and the IPv6 name servers stand in the closed area "Erweitert" (a native `details`) of the card "Schnittstellen". A device without an IPv4 default route shows its IPv6 address and route in front instead. The notes of the local resolver stay with the servers in front.
- **Schnittstellen** (one card, an `h2`): one tab per interface (`role="tablist"`, the arrow keys, Home and End move the choice and the focus; with one interface there are no tabs). A plugin with a section has a tab here too, see below. A tab says "Ethernet", "WLAN" or "Tailscale" where there is one interface of that kind; with several it adds the system name ("WLAN · wlan1"), and any other interface shows its system name. The same names stand in the heads of the upper cards. The tab of the interface with the default route is chosen first; the choice stays when new values arrive. Two columns: link state (a `Badge` with a word), the Wi-Fi signal, the IPv4 addresses with their prefix, the gateway (only at the interface of the default route); the speed (only when known), receive and send rate, the totals. Then the actions of plugins on the interface ("Weitere Aktionen"), then "Erweitert" at the foot of the card. From a window width of 75rem every tab has the same minimum height, so the card does not jump. Where the provider of a plugin's interface is not connected, the state shows the provider's word ("Getrennt") instead of the link state, which stays up for a tunnel; such an interface does not count as connected.
- **Mesh-VPN** (contract 11.1, D-C132). The core asks `GET /api/v1/plugins/connectivity` once when the page opens and again when the plugin list changes; there is no timer. One row per plugin that provides `network.connectivity` or has a section on this page: its name, its state as a word ("Verbunden", "Verbindet", "Anmeldung nötig", "Getrennt", "Nicht installiert", "Bereits vorhanden", "Fehler", "Nicht lesbar"), its first IPv4 address with "Kopieren", and the link "Verwalten ›" to its tab in the card "Schnittstellen" (`#/network/<plugin id>`). After a change in that tab the core asks again. Software that Oarfish did not set up and nobody confirmed says "Bereits vorhanden", which is no fault (seen as "Fehler" in G9.3). Without any: "Kein Fernzugriff eingerichtet." and, while a plugin fits the device, the link "Erweiterungen ansehen". Local access stays complete without a provider (ORB-NET-004).
- **Tab of a plugin** (D-C156). A plugin with a section on this page is managed in the card "Schnittstellen": in the tab of its interface (the one its provider names, else `<plugin id><number>`), below the values of the interface; while that interface is not there (not installed, not signed in), in a tab with the plugin's name. Three columns side by side: the values of the interface in one list, then under `h3` headings, each with a line below it, the plugin's name with its section (`Framed` with `bare`) and "Verwaltung" with the core's controls for its software (`HostUse`, `HostControl`, `HostPackage`); above them the notice when rights wait for a confirmation. The lines under "Verwaltung" carry no explaining sentence (each dialog says what it does), both removals share the line "Programm", and the result of an action ("Getrennt.") stands in its own line. The part is loaded when the tab is opened and stays when the interface appears, so an open sign-in is not lost. `#/network/<plugin id>` opens the page with this tab; without such a section the tab of the default route is chosen.
- **Names of drives.** Where a place on a drive below `/mnt` is chosen or named (Speicherort of apps, folders of an own container, backup and restore, the place line of Dateien, the storage tile of the Dashboard), the drive is named by the name of its folder with a capital first letter, then its kind and, only for an array, its level: "Daten (NVME RAID 1)", "Stick (USB)" (`lib/driveNames.svelte.ts`, from `GET /api/v1/storage`). While the drives have not answered, the folder name stands alone.
- **Page Apps, "Einstellungen"** (D-C157, ADR 0019 A16). The card "Verbrauch je App" (`AppsUsage.svelte`: a table with one line per app of Podman: CPU, memory with its limit, disk space and how much of it is data, and a last line for all apps; seven apps fit a laptop window without scrolling, a phone shows the name above the values; read every 3 seconds while shown, disk space once), then side by side "Neue Apps" (`AppLimits.svelte`: place, log, free space; "Übernehmen" appears with a change) and "Podman" (the plugin's view and the engine's actions). The name of an app, in the list and in this table, opens its window. The counts of apps stand on "Apps" only.
- **Window of an app** (D-C207, D-C208, ADR 0019 A30 to A32). One window for every container (`AppDetails.svelte`): mark, name, state and "Verified" in its head, then tabs of one height (`role="tablist"`, the arrow keys, Home and End), and one line of buttons at the foot. "Übersicht" (`AppOverview.svelte`): address, place, size, use, one line per image, then the updates. "Einstellungen" (`AppFields.svelte`): how the app is reached on the left, what it may take on the right. "Ordner" (`AppFolders.svelte`): each folder with its place on the drive, in the container, and the access; an app of the list keeps the folders the list sets, marked "von der App vorgegeben", and can get up to four existing ones below them. "Variablen" (`AppVariables.svelte`): name and value; lines of NAME=value can be pasted; an own container also has its arguments here. "Protokoll" (`AppLog.svelte`): how the container runs and the end of its log. Ports, folders and variables use one table (`AppTable.svelte`) with a round button to remove a line; a phone shows its columns below each other. An app of the list and an own container are changed here with one "Speichern" for all tabs; a tab with a mistake has a dot, and a refused change keeps what was typed. Any other container is shown in the same form without fields; its variables are not read. The folders of an app of the list are shown so too while the system does not know folders of the person, or the right to create containers is missing. Every tab but the first is read when it is opened, in the administration mode, one question after the other. The round settings button in the list opens the window on "Einstellungen". Checked in headless Chromium with German texts: at 1470 × 800 the window fits without scrolling (an open choice of a folder scrolls inside it), and at 390 × 844 nothing is wider than the screen.
- **Wi-Fi signal** (only for an interface of kind `wifi`): "-52 dBm, Linkqualität 58" and a plain word in parentheses. **The word is a proposal** (thresholds not measured): "gut" from -60 dBm, "mittel" from -70 dBm, "schwach" below. Without a level in dBm there is no word; without a signal line "Nicht verfügbar". The link quality is the driver's number.
- **Hidden addresses** (task SF1 as changed by D-C132). An IPv6 address, a gateway or a server that contains a hardware address is never shown, and no note says so: a hidden router reads "Router über wlan0", a hidden address is left out.
- **Not on the page:** any hardware address (decision 9), Bluetooth, a history over 24 hours, switches, an empty Ethernet card. The name of the wireless network is a row of its interface, read once per visit; without a name there is no row.
- **Dashboard.** The network tile shows the kind, name and address of the active interface and the mesh VPN state, and ends with the link "Details auf der Seite Netzwerk"; the default route and the name servers are on that page.

| State | What the user sees | Test (`pages/Network.test.ts`) |
|---|---|---|
| Loading | "Die Netzwerkdaten werden gelesen …" as a status. | "loading, and a failed first read …" |
| Load error | "Die Netzwerkdaten konnten nicht gelesen werden." as an alert with "Erneut versuchen", when the first read failed and the stream is down. | "loading, and a failed first read …" |
| Wi-Fi | The three cards, the interface with its IPv4 address with prefix and the signal with its word. | "shows the three upper cards …" |
| IPv6 | Only under "Erweitert", closed; in front only without IPv4. | "shows IPv4 only in front …", "a device without IPv4 …" |
| Several interfaces | One tab each, keyboard, choice kept. | "several interfaces …", "the tabs follow the arrow keys …" |
| Ethernet only | No signal row; speed. | "Ethernet only …" |
| Older service | The plain addresses, the signal "Nicht verfügbar". | "an answer from a service before N1 …" |
| Hidden addresses | Nothing about them. | "hidden addresses and a hidden router …" |
| Resolver stub | The servers behind it with the note. | "the servers behind a local resolver …" |
| Remote access | Name, word, address, link; every state; none. | "remote access card" |
| Tab of a plugin | Interface values, section, "Verwaltung"; a tab of its own without the interface. | "the tab of a plugin …" |
| No interface | "Keine Netzwerkschnittstellen gefunden." | "no network interface: the empty state" |
| Live | A new signal replaces the old one. | "follows the stream …" |
| Privacy | No hardware address. | "shows no hardware address and no SSID" |
| English | The same page in English. | "shows the same in English" |

**Accessibility of the page.** One `h1`, an `h2` per card; the tabs are native buttons with `role="tab"`, `aria-selected`, a roving `tabindex` and one `tabpanel` named by its tab; "Erweitert" is a native `details`; every state word is text; the copy buttons are named "<Adresse> kopieren". Checked in jsdom and in headless Chromium at 1470, 1280 and 390 CSS pixels; not with a screen reader, Safari, Firefox or a device.

### Network settings (D-C171)

`components/NetworkAccess.svelte`, the area "Einstellungen" of the page Netzwerk on `#/network/settings`. The page has two areas as a list of links under the heading: "Übersicht" (`#/network`, the values) and "Einstellungen". The values are sampled only while the overview is shown. Two columns: "Hostname & lokaler Zugriff" and "Zugriff über Tailnet" where it exists; the own certificate. Cards beside each other begin and end on one line: the last card of a column grows (owner rule, 2026-12-27). Without the certificate the tailnet card takes the second column, and a single card takes the whole width. These cards were on the page Einstellungen until D-C171.

- **LAN access.** State, the addresses with an open listener as `https://<address>:8484`, and both fingerprints (certificate, public key) in upper case with colons, closed at first and open while a new certificate waits. Switching on or off and "Neues Zertifikat" run through `withAdmin` (see [Administration mode](#administration-mode-tr1b-1)). In a session from the local network "Zugriff ausschalten" is not offered; one sentence says that it needs the device itself or an SSH tunnel.
- **Waiting change.** The seconds left after which the change is taken back (counted down in the page, not announced every second), and "Änderung bestätigen". A waiting LAN off has no button in a session from the local network. When the time is over the page reads the state once. No other change is offered while one waits.
- **New certificate.** A confirmation first, which says that the browser will warn again. From the local network the request ends its own connection, so its answer can be lost; the page then says to reload and confirm within 3 minutes. While the change waits, the new fingerprints are shown with the sentence to compare them. A comparison made over the very connection that is being checked does not prove its origin.
- **Rolled-back change.** Kind and time, with "Hinweis schließen".
- **Refusals.** One sentence each (`lib/settingsErrors.ts`): `path_required`, `change_pending`, `nothing_pending`, `already_in_state`, `lan_off`, `admin_required`, `apply_failed`, `io_error`, `settings_unavailable`, `tailnet_on`, `tailnet_unavailable` (G9.4), `hostname_invalid`, `hostname_unavailable`, `hostname_failed`, `rate_limited`, `update_running`, `busy` (ONB2), no answer, unknown. After a refusal the state is read again.
- **Access through the tailnet (G9.4, [ADR 0012 A6](adr/0012-lan-access-https.md#amendment-a6-reachability-through-the-tailnet-g94)).** A card "Zugriff über Tailnet", only when the settings answer has the member `tailnet` (a service before G9.4 has none). Off by default. While it cannot be switched on the card says why in one sentence (LAN access off, the system parts of Oarfish before the next component set, the extension Tailscale not active, a Tailscale that Oarfish did not set up, not connected) and offers no button. "Zugriff über Tailnet einschalten" first shows the confirmation of A6 T-6 (SSH and other services become reachable from the tailnet, the access rules of the tailnet limit that, the certificate warning comes once more, a firewall of the device can block it, confirm within 3 minutes); the change then waits in this card like any other. On, the card lists the tailnet addresses as `https://<address>:8484`. Off is sent at once without a confirmation and is not offered in a session that came over the tailnet. A refusal is shown in this card; `tailnet_on` (LAN off while it is on) in the LAN card.
- **Device name (ONB2, [ADR 0012 A7](adr/0012-lan-access-https.md#amendment-a7-a-new-device-name-onb2)).** A row of the card "Hostname & lokaler Zugriff" below the fingerprints, the same part as on the first start (`DeviceName`). "Ändern" opens one dialog: the new name with its rule (`lib/hostname.ts`, tested with the shared vector; what is typed is sent in lower case), then only what is true here: the new address where a responder for `.local` runs, the addresses that stay, the new browser warning (also when the old name comes back), the name in the tailnet, and the 3 minutes. While the change waits, the part counts the seconds down with "Namen behalten"; no other change is offered. When the time is over, the button goes away and the part says that the old name comes back and offers "Seite neu laden": the certificate changes with the name, so the open page may not reach the service until the browser has accepted it again. A page opened under the old name is refused by the service from then on, so it shows links to the addresses that work in place of the button. Where the name cannot be changed (system service does not answer, system parts before the next component set, no `hostnamectl`), it is shown with one sentence. A refusal is shown in the dialog. The rollback notice has its own sentence, also when the old name could not be brought back.

**Status.** Tested in jsdom (`components/NetworkAccess.test.ts`); not checked in a browser or on a device since the move.

#### Network settings (ADR 0028 W3, W5)

`components/NetworkConfig.svelte`, below the cards of the network settings and above SSH. Two cards side by side: "Adresse und DNS" (one block per physical interface) and "WLAN" ("WLAN deaktivieren bei aktivem LAN" and the further networks). `GET /api/v1/network/config` reads them without the administration mode.

- **Address.** Automatic, or a private IPv4 address with prefix, router and DNS servers. The dialog names the address of the page afterwards. An address fixed by the system itself is shown and not offered for change.
- **DNS.** The servers of the network, or up to three own addresses.
- **Trial.** A change of address, DNS or "Wi-Fi off with cable" holds for 3 minutes. A line above the cards counts down with "Behalten" and "Zurücknehmen"; no other change is offered meanwhile. The hardware takes the change back by itself.
- **Test.** `POST /api/v1/network/test`: does each DNS server answer a query, does the hardware resolve a name, does a connection to the internet open (all for `github.com`, where updates come from). The result is a dialog, so that the page does not grow: it opens by itself once while a change waits, and from "Verbindung testen" in the card head otherwise. It only informs; keeping and taking back stay with the person.
- **Wi-Fi.** Adding asks for name and password; the active connection stays. Under networkd the new network counts from the next restart. Only networks added here are listed and removed.

**Status.** Tested in jsdom (`components/NetworkConfig.test.ts`); not checked on a device.

#### SSH access (ADR 0028 W7)

`components/SshSettings.svelte`, below the cards of the network settings. Two cards that begin and end on one line: "SSH-Zugang" and "SSH-Schlüssel" (from the page Konto, where one row links here). `GET /api/v1/network/ssh` says whether the hardware offers it; the state is read in the administration mode.

- **On and off.** Switching on asks for the password of the administrator in the dialog; switching off says that open sessions and the web interface stay.
- **No server.** The dialog says that Oarfish installs it; "Anmeldung mit Passwort erlauben" is unchecked. While the installation runs the card asks again every 5 seconds, as long as the administration mode is open.
- **Password sign-in.** Allowed or not. "Verbieten" is greyed out while the linked user has no key, with the reason. "Erlauben" warns and asks for the password.

**Status.** Tested in jsdom (`components/SshAccessCard.test.ts`); not checked on a device.

#### Own certificate (ADR 0012 A9)

The component `OwnCertificateCard` (card `own-ca`) stands in the network settings while LAN access is on. One switch in the administration mode. While on: every address the certificate is valid for, and one tab per system (Mac, iPhone, Windows, Linux, Android), preset from the browser. Mac, Windows and Linux offer a command to copy that carries the certificate (`lib/caCommands.ts`); the iPhone tab has a QR code with the plain HTTP address of `/ca.crt` and the steps; every system can download the file. Below, the fingerprint of the authority. Switching off asks once. While the authority is on, the access card shows neither the fingerprints of the certificate nor "new certificate". Tests: `components/OwnCertificateCard.test.ts`.

### Page Hardware

`pages/Device.svelte` on `#/hardware`, built after the owner's design (D-C153). It reads `GET /api/v1/device` once; the load of the moment comes from the live values, as on the page Netzwerk; the busiest processes come from `GET /api/v1/processes` every 3 s while the page is open and visible. Under the heading: model and system. The host name is on the dashboard.

- **First card, three columns** (one on a narrow window): the profile with the support level in one line and a drawing of the board; the hardware (model, SoC, processor with cores and clock, installed memory, boot medium with the disk of `/`, CPU temperature with "im Normalbereich" below 70 °C, else "erhöht"); the operating system (system, kernel, architecture, uptime) with the known limitations below it. Container engines are not part of the system; they are in the diagnostics. The sentence about the support level is on the badge; it is shown in words only for Generic and Unsupported.
- **Board drawings** (`assets/boards/<profile id>.svg`, else `generic-arm64.svg`): drawn for Oarfish (Apache-2.0), without logos, transparent around the board, so they need no frame in either theme. The drawing stands in the middle of the space below the profile line.
- **"Auslastung jetzt":** four tiles (two or one on a narrower window): CPU (percent, load, governor, one bar per core), Arbeitsspeicher (used of total, cache, available, swap), Top-Prozesse (five: name, CPU, memory), Laufwerke (with one drive: read and write rate, load, requests since start, mean response time; with more: every drive by its kernel name with its load, read (↓) and write rate (↑); from four drives on one line each with the load, and below it the rates of all drives together).
- **Closed at first** (`FoldCard`): Diagnose (`DiagnosisCard`), whose foot also names the recognised system adapter, vendor and revision code. Then the plugin sections.
- The page has no button besides "Erneut laden" after a failed read.

Tests: `pages/Device.test.ts`.

### Diagnosis card on the Hardware page

`components/DiagnosisCard.svelte`, the last card of the core on the page Hardware, a `FoldCard` that is closed at first. It holds the capability checks of the detection (name, source, and the reason where one is not available) and the host inventory (ADR 0015 P10 H1, H2; amendment A4). The inventory is read once from `GET /api/v1/host` when the page opens, apart from the device information, so the rest of the page neither waits for it nor fails with it. **Read only:** no button that changes anything; the only button is the reload after an error.

- **Rows** (`lib/host.ts`, `hostRows`), in this order: Netzwerkverwaltung, Namensauflösung, Firewall, Standardroute, Virtuelle Netzwerkschnittstellen, Offene Ports, Kernel-Funktionen, Container-Engines, Andere Verwaltungsprogramme; Dienste and Pakete only when the software table names something (in G8.2 it is empty, so they are not shown). A tool is named with "aktiv" or "nicht aktiv"; a port as one table row (Port, Erreichbar von, Programm), the same port over IPv4 and IPv6 once. No address, host name or user name is shown: a port has a scope ("nur dieses Gerät", "alle Adressen", "eine Adresse") and an owner ("System", "Oarfish", "anderes Programm").
- **Unknown is not none.** A kind the core could not read shows "Nicht lesbar"; "Keine gefunden" only when it was read and nothing was there.
- **Bound.** At most 64 facts per kind; when the core cut a list, the card says "Es gibt mehr Einträge, als hier gezeigt werden."
- **Texts.** The labels and states are in the table below (`host…` keys); the words of the inventory (`hostField.*`, `hostBackend.*`, `hostFirewall.*`, `hostManager.*`, `hostResolver.*`, `hostIf.*`, `hostFeature.*`, `hostState.*`, `hostScope.*`, `hostOwner.*`) are in the API group, with the same keys in both languages.

| State | What the user sees | Test (`components/DiagnosisCard.test.ts`) |
|---|---|---|
| Loading | "Die Angaben zum Host werden gelesen …" (`role="status"`). | "shows a loading state, then the facts in plain words" |
| Facts | The rows above; the ports in "Ports anzeigen". | the same |
| Kind not readable | "Nicht lesbar" in its row. | the same |
| Error | "Die Angaben zum Host konnten nicht geladen werden." with "Angaben zum Host neu laden" (`role="alert"`). | "shows an error with a way to load again" |
| Cut list | The sentence about more entries. | "says when a kind has more entries than shown" |
| English | The same rows in English. | "speaks English with the same rows" |

**Accessibility of the card.** A named `section` (`h2` "Diagnose") with named parts (`h3`), lists, a definition list and a native table for the ports; every state is text; no colour carries meaning; the card reflows with the others (checked in jsdom only, not in a real browser or with a screen reader).

### Storage page (task ST1)

`pages/Storage.svelte` on `#/storage`, a page of its own in the flat menu (specification 7.2; ORB-STO-001 to -003, the low-capacity part of -004, -005, -006; ADR 0008, amendment "N1 and ST1 as implemented"). The same live data path as the page Netzwerk; the boot medium comes from `GET /api/v1/device` (read once). **Read-only** in this form: no button that changes a medium, no health value, no write-load hint. It is what the page shows while the root side cannot manage drives; otherwise the part [Managed drives](#managed-drives-adr-0018-st2) takes its place.

- **Dateisysteme** (card): the kind of the boot medium under the heading ("Bootmedium: SD-/MMC-Karte", NVME, USB-Datenträger, "Unbekannt"); one row per real file system with its mount point (`h3`), its marks, the device and the file system, and at the right the used percent, a `Meter` and "… von … frei". The device is the kernel name the service sent, else "Unbekannt"; never a UUID, a label or the mount source.
- **Marks** (badges with a word): the file systems on the disk of `/` are marked as the boot medium and are never called removable; a removable or USB disk is marked as removable.
- **Low-capacity warning:** the existing alert's sentence and impact as one line under the row, above 85 % (relevant, warning tone) and above 95 % (critical), for real file systems only; thresholds as in [`DASHBOARD.md`](DASHBOARD.md).
- **Weitere Einhängepunkte** (card, only when there are any): memory, overlay and network mounts of the device by their kind (never a bind mount of the service's own sandbox, task SF1; on the reference image only `/tmp`), as a badge; memory also says that its content is lost at a restart. A share has no size, and none is shown.
- **Bound:** at most 16 real file systems and 16 other mounts (ADR 0008 ST1.2, raised with ST2).

| State | What the user sees | Test (`pages/Storage.test.ts`) |
|---|---|---|
| Loading, load error | "Die Speicherdaten werden gelesen …"; "Die Speicherdaten konnten nicht gelesen werden." with "Erneut versuchen". | "loading, and a failed first read …" |
| Reference layout | Root and boot on the card, both marked as the boot medium; `/tmp` as memory. | "the reference layout …" |
| Removable medium | A USB stick marked removable; the boot medium never, even with its flag set. | "a USB stick is marked removable; the boot medium never is" |
| Unknown device | "Unbekannt", no mark. | "a file system with no known disk …" |
| Other mounts | By kind; a share without size; an unknown kind neutral. | "other mounts are shown by kind …" |
| Nearly full | The warning with the alert's thresholds. | "a nearly full file system shows the low-capacity warning …" |
| Empty | "Keine Dateisysteme gefunden."; no card for other mounts. | "no file system: the empty state …" |
| Older service | The file systems with "Unbekannt". | "an answer before ST1 …" |
| Device summary unreadable | "Nicht verfügbar" for the boot medium. | "the device summary is unreadable …" |
| Live, read-only | Follows the stream; no button. | "follows the stream", "offers no action …" |
| English | The same page in English. | "the same in English" |

**Accessibility of the page.** One `h1`, a card `h2` each, an `h3` per mount; native lists; the meter is a native `progress` with a label; marks and warnings are text; the page reflows at 390 CSS pixels (checked in jsdom only, not in a real browser).

### Managed drives (ADR 0018, ST2)

`components/storage/ManagedStorage.svelte` on the page Speicher, when `GET /api/v1/storage` answers with drives ([ADR 0018](adr/0018-storage-management.md) ST-8; ORB-STO-005, -006, -008 to -012). An older root side gets one line and the read-only page above; a failed read gets a line with "Erneut versuchen".

- **Tabs** "Übersicht" and "Arrays" (`role="tablist"`, arrow keys), and "Neu laden", which also asks the drives for their health again.
- **A failing drive** (`DriveAlert`, `lib/driveFaults.ts`, ADR 0018 A4): a box above the tabs with what is wrong, "Das ist zu tun" in numbered steps, "Laufwerk ersetzen" only when an array that still works misses one, and "Log anzeigen" with the kernel's lines and a copy button. Several problems give several boxes; the drives of an array are told of with it. A box can be folded to its title and closed to one line with "Anzeigen", which stays while the problem does; this is kept in the browser (`localStorage`, key `oarfish.driveAlerts`) for this one failure, and a later one is shown in full again.
- **Four tiles:** Nutzbarer Platz (the sizes of the mounted file systems, so the drives of a RAID 1 count once and a drive without a mounted file system does not count, nor does the file system of an array that stopped), Belegt, Arrays, SMART ("Alle gesund", "1 auffällig", "Keine Werte").
- **Cards:** "Aktive Laufwerke" (each running array with its members, then single mounted drives), "Verfügbar" (one button per drive: "Einhängen" when it has a file system, else "Formatieren"; "Neues Array" from two drives on, or "RAID-Unterstützung installieren"), "System & Boot" (lock, only "Details") and "Nicht verfügbar" (drives that cannot be used, and an array that does not run, without its use; only when there is one). From 64rem on they stand in two equal columns; with "Nicht verfügbar" all four are equally large, without it "System & Boot" takes the whole row. While the system drive is the only one, "Aktive Laufwerke" and "Verfügbar" are left out. "Weitere Einhängepunkte" stands below, closed.
- **Row** (`DriveRow`): kernel name, state as one word, one line with kind, size, content, temperature and SMART; at the right the bar with percent when mounted; the menu "…" (`RowMenu`: arrow keys, Escape). A mounted volume below `/mnt` links to Files.
- **Tab "Arrays"** (ADR 0018 A3): one card for each array with its use, its members, "Letzte Prüfung" and its actions as buttons: "Einhängen" or "Aushängen", "Prüfen" or "Prüfung stoppen" (the progress stands beside the name), "Laufwerk ersetzen" while a drive is missing, "Neu formatieren" and "Array auflösen". The last two open a dialog with the tick "Daten löschen" or the warning.
- **Dialogs** (`StorageDialog`, one form for all questions): a line that names the drive, the fields, at most one warning, two buttons. A drive that is not empty needs the tick "Daten löschen" before the button works. The administration mode is asked for when the button is pressed.
- **A change** is followed every 2 s until it ends; its step stands in one line (`role="status"`), the buttons are off meanwhile, and the drives are read again at the end. A change that runs when the page opens is followed too.
- **Reading:** when the page opens, after a change and on reload. Used space, missing members and the progress of an array come with the live data. The temperature comes with the health reading.

Tests: `pages/StorageManaged.test.ts`. Scenarios: `drives-empty`, `drives-stick`, `drives-raid`, `drives-sync`, `drives-degraded`, `drives-lost`, `drives-broken`, `drives-no-tools`. Seen in Chromium at 1280 (light, dark) and 390 pixels without sideways scrolling; not with a screen reader, in forced colours, Safari or Firefox.

### Files page (ADR 0017, F2, F3 and A4)

`pages/Files.svelte` on `#/files`, after Speicher in the flat menu ([ADR 0017](adr/0017-files.md) A4; ORB-FIL-001 to -011). It is the page of the plugin **Files**, which is off after an installation and after an update: without the plugin there is no entry, and the address shows the first page. The entry follows `GET /api/v1/files` (`filesAvailable()`), read after sign-in and again whenever the page "Erweiterungen" reads its list. `#/x/files/manager` leads to the same page. While the plugin is off, the card Papierkorb on Einstellungen, the start folder and "Ordner öffnen" on Konto are not shown; their values stay.

**Tabs** (pills): "Freigaben" and "Datei-Manager". Every opening of the page starts in the file manager. The manager stays in the page while the other tab is shown, so a transfer goes on.

**Datei-Manager** (`components/files/FileManager.svelte`), one card:

- **First line:** "Neuer Ordner", "Hochladen", "Freigabe verbinden", "Kopieren", "Verschieben"; at the right the switch "Details", list or tiles, and the search. Without the administration mode the page reads and changes nothing: "Ändern freischalten" stands in place of the buttons that change something.
- **Second line:** "Auswählen" (selection mode: a press on an entry marks it; its end drops the marks), "Sichtbare auswählen", how many are marked; at the right "Filter", "1/2 verbunden" (leads to the tab Freigaben; only when there is a share), "Papierkorb" and "Mehr" (new file, link, invert the selection, hidden entries, order, columns, one pane, way up, refresh). With marks, a bar offers what can be done with them.
- **Two panes** (`FilePane`): the choice of the place (the four folders and the connected shares), "Aktiv" or the state of the connection, the path line ("Pfad: /srv/oarfish-apps", each part leads to its folder; none at the list of the four folders), the storage the folder lies on ("Speicherort: SD-Karte (Systemlaufwerk)" or "Speicherort: Laufwerk daten"; `lib/fileStorage.ts`, from the mounted file systems, read when the page opens; not said when unknown, on a share, or for `/mnt` and `/media` themselves), the entries, and a foot line with the count and, on a share, its server. A click or the focus makes a pane the active one (accent border). Between them is only a narrow gap. Both are as tall as the window leaves room for, and each listing scrolls on its own. Where the card is narrower than 40rem one pane is shown and two buttons ("1: …", "2: …") choose it.
- **An entry:** icon by the kind or the ending, name (cut, full in the title), size or kind, day (not in a narrow pane), "…" with the functions of the entry, and the sign for its details. "Eine Ebene höher" comes first, then folders before files. 200 entries at a time with "Weitere laden". A link or a special file leads nowhere. Where entries are left out, "Versteckte anzeigen" below the list shows the hidden ones in both panes; key stores and secret names stay left out and are not mentioned.
- **Search and filter** (`FilterPanel`: kind by the ending, size, date) narrow what both panes have loaded and read nothing. A folder stays visible with size and date. A pane that has not loaded its whole folder says "Nur die geladenen Einträge sind durchsucht." What is hidden by them is never acted on, marked or not.
- **Details** (`FileDetails`): the folder of the active pane, or the entry whose sign was pressed, with its properties and functions; these are about that entry alone, whatever is marked. What a folder holds is counted only on request. Beside the panes from 55rem of the card, below them otherwise; closed at first.
- **Changes** (ADR 0017 A3): copy, move, pack and delete are counted first and confirmed with the numbers (`ChangeDialog`), with the other pane as the target of copy and move; a change runs on the hardware, the page shows its progress and may stop it, and both panes are read again at its end. The trash is `TrashDialog`.
- **Keyboard:** the entries of a pane are one tab stop (`role="grid"`, moving `tabindex`): the arrow keys, Home, End, Page up and Page down move, in the list the right arrow reaches "…" and the details, Enter opens, Backspace goes one level up and returns to the folder one came from, Space and Insert mark. Tab is never caught. F2 rename, F3 view, F4 edit, F5 copy, F6 move, F7 new folder, F8 delete, F9 every function as a menu. A right click, a long press or the menu key on an entry opens its functions; dragging to the other pane opens the dialog of the copy (Shift: move), dropping files uploads them.

**Freigaben** (`components/files/SharesTab.svelte`): one card for each share of another computer with name, kind, address and the state as a word; "Im Datei-Manager öffnen" for a connected one, "Verbinden" for one that is not, and "…" with connect, disconnect and remove (asked a second time). `ShareForm` connects a new one; a missing program can be installed from it. The password is sent once and not kept. Oarfish offers no shares of its own.

- **View:** the core's dialog in its wide form with the text in a `pre`; a file that is not text or is larger than 1 MiB says so and offers the download.
- **Download:** the request that names the file gets a ticket, and the browser saves the file itself; the page never holds it. One file at a time.
- **Untrusted input:** names and content are text nodes only. A path is in a request body, never in an address; the position is kept in memory while the app is open and forgotten at sign-out.

| State | What the user sees | Test (`pages/Files.test.ts` unless named) |
|---|---|---|
| Plugin off | No entry; the address shows the first page. | `shell.test.ts`: "is not there while the extension is off …" |
| Start | The fixed folders in both panes. | "starts with the fixed folders in both panes …" |
| Large folder | 200 entries and "Weitere laden". | "loads a large folder in pages" |
| Empty folder, no folder at all | "Dieser Ordner ist leer."; "Auf dieser Hardware gibt es keinen der festen Ordner." | "empty folder, no folders …" |
| Refused, busy, too large | The sentence of the code; an unknown code gets the general sentence. | "a refused folder shows the sentence …", "a download that is too large …" |
| Search in a part of a folder | What was found and that only the loaded entries were searched. | "searches what is loaded in both panes …" |
| Not text | The sentence in the dialog, with "Herunterladen". | "a file that is not text offers the download" |
| Read-only | No control that changes something. | "offers nothing that changes the hardware" |
| Silent server | "Server antwortet nicht", no way in. | `components/files/ShareForm.test.ts` |
| Switched off, a share in use | The shares that are still connected, by name, on "Erweiterungen". | `PluginsPage.test.ts`: "names the shares that are still connected …" |

### Plugins: renderer, extension points and the page "Erweiterungen" (G8.3)

What a plugin contributes is drawn by the core with its own components (ADR 0015 P5, P6; [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md) sections 2, 3, 6 and 10; amendment A5). A plugin sends elements, never markup, style, script or an address of its own.

- **Code layout.** `lib/plugins.svelte.ts` holds the overview (one shared read of `GET /api/v1/plugins` after sign-in, dropped at sign-out), the requests, the plugin texts and the closed checks (`fieldProblem`, `parsePluginHash`). The main chunk has only `components/plugin/Lazy.svelte` (loads the renderer once, on first use), `PluginParts.svelte` and `PluginObjectActions.svelte`. Everything else is the chunk `components/plugin/lazy/` (`Elements`, `Form`, `Part`, `Framed`, `ObjectView`, `PluginPage`, `PluginsPage`, `MonitorPage`, `Dialog`), loaded only when a plugin part or the page "Erweiterungen" is shown. Without an active plugin no plugin request is made and the chunk is not loaded.
- **Renderer** (`Elements.svelte`). All 16 elements of contract table C-4: `text`, `status` (the core's badge and words), `key_value`, `table` (a native table; on a narrow screen a list of rows; a row may link to a view or carry actions; "Weitere laden" sends the cursor), `meter` (the core's meter), `notice`, `empty`, `group` (a heading one level below the frame), `action`, `form`, `plan`, `progress`, `output` (preformatted text), `value_copy` (with its own copy button), `link_external` (only through the dialog "Sie verlassen Oarfish", which names the address; the link opens with `noopener`, `noreferrer` and no referrer), `link_internal` (core pages and the plugin's own views only). Every label is a key of the plugin's texts in the chosen language; a value from the host is text.
- **Forms** (`Form.svelte`). The fields of the contract with their native inputs; the closed validators checked before sending, the first wrong field focused; a secret field is write-only (`autocomplete="new-password"`, emptied after sending) with the core's line "Dieses Feld gehört zur Erweiterung name."
- **Frame** (`Framed.svelte`, `Part.svelte`). A section, a dashboard card and a settings section are the core's card with the plugin's title and, under it, the line "Erweiterung: name". Status elements that follow each other stand in one line; pairs have the lines of the core's lists. Loading, error with "Erneut versuchen", "fehlgeschlagen" with a link to the page "Erweiterungen", and "nicht verfügbar" are the core's states (contract section 6); a failing or slow part never blocks the page around it. A card keeps its last answer and shows "Veraltet" when the next read fails; it reads again every 60 s while the tab is visible.
- **Actions.** An action button sends its name, its point and the fixed arguments, nothing else. A confirmation level from the contract opens the core's confirmation dialog; an action that needs the administration mode opens the core's password dialog first (`withAdmin`). The result is shown in the part (`role="status"`), then the part reads its view again.
- **Extension points.** `section` on Gerät (after the host card), Netzwerk and Speicher; `dashboard.card` on the Dashboard; `settings.section` on Einstellungen in an area "Erweiterungen"; object actions ("Weitere Aktionen") on a network interface, a file system, a service row of Aktivität and an alert. At most four parts in one place; more give the line "Weitere Erweiterungen" to the page "Erweiterungen". An object action opens a dialog with the plugin's view of that object. Its button is the plugin's label with "(Erweiterung name)", or the label alone when it already names the plugin.
- **Plugin pages.** `#/x/<id>/<view>`, with no menu entry of their own (D-C135): the entry Erweiterungen is the current one while a plugin page is shown, and the page has the link "Zurück zu Erweiterungen" under the heading. The exceptions are **Files** (D-C158), whose page is the core page [Dateien](#files-page-adr-0017-f2-f3-and-a4), **Apps** (D-C141): while the containers plugin is active its page has the menu entry Apps before Speicher, no back link, and shows the containers of all engines (counts, a filter, one row per container) with the plugin's view and the engine's installation behind the tab Einstellungen, and **Monitoring** (D-C202), which is an area of the page Aktivität ([Monitoring](#monitoring-adr-0031-d-c202)). Only while the plugin is active or failed and contributes that page; any other address of that form shows the first page. The heading is the plugin's name. A failed plugin keeps its page and its parts, each with "fehlgeschlagen" and the link to the page "Erweiterungen", and is not started (contract section 6). While the emergency switch is set, no plugin part, page or object action is shown.
- **Page "Erweiterungen"** (`#/plugins`; in the navigation only while at least one plugin fits the device). It is the one page where all plugins are managed. It reads the registry fresh when it opens. One card per plugin in one grid, three in a row on a laptop (VR1b): name, publisher and version, the state as a badge, the purpose, the reason in the core's words, and the buttons of its state: "Installieren", "Rechte bestätigen", "Einschalten", "Ausschalten", "Entfernen", "Erneut versuchen" (the last without the administration mode), and for an active plugin that contributes a page the button "Öffnen" (a link drawn as `a.open-button`; its accessible name names the plugin). A plugin without a page that has a section on the page Netzwerk (Tailscale) gets the same button, which leads to its tab there (`#/network/<id>`). The install and approval dialog of specification 7.3 (`GrantDialog.svelte`, D-C154): one short sentence per capability in the core's words, after an update only the new ones, and the line that only what the person starts is changed. Behind "Details", closed at first: purpose, publisher and version, every capability with the plugin's reason and its id, platforms, packages, effects, host facts (or "nicht lesbar"), the size of the data, and what removal does. A host fact says of a unit only whether its service runs ("UFW (Dienst läuft)"), because a firewall can be off while its service runs. An extension that may install software later (`package.install:…`) says that no package comes now and that the device changes only with that step of its own. Below the cards one line says that extensions come only from signed Oarfish releases. Removal asks whether to delete the data (ticked by default). A plugin in the state `needs_approval` runs with the granted capabilities: its page, sections, cards and buttons stay in their places, and its page (Apps included) and its sections show the notice "Bestätigung nötig" with the button "Rechte bestätigen …", which opens the same dialog there (`ApprovalNotice.svelte`, `GrantDialog.svelte`). An active plugin that provides `diagnostic.probe` shows the self-test row on its entry only. The diagnostic plugin `probe` is not offered: it is shown only where an earlier version installed it, until it is removed (D-C151). When the broker says plugins are switched off, or cannot be reached, the page says so and offers no change (fail closed).

| State | What the user sees | Test |
|---|---|---|
| No active plugin | Nothing on any page; no entry "Erweiterungen" when no plugin fits; no request. | `Points.test.ts`: "draws nothing and asks nothing without an active plugin", "has no entry …" |
| Section | The core's card with the plugin's title and "Erweiterung: name". | "shows a section as a card of the core with the plugin name, after asking for its view" |
| Part fails or hangs | The core's error inside the card, with "Erneut versuchen"; the page stays complete. | "keeps a failing section inside its card …", "keeps the Gerät page complete when the section hangs or fails" |
| Plugin failed | Every part and the plugin page stay, with "fehlgeschlagen" and a link to "Erweiterungen"; no request. | "starts nothing for a failed plugin and links to the page Erweiterungen", "keeps the parts of a failed plugin in place …", "keeps the plugin page of a failed plugin …" |
| More than four parts | Four, then "Weitere Erweiterungen". | "shows at most four plugin parts in one place, then …" |
| Card read fails | The last answer with "Veraltet". | "keeps the last card answer with …" |
| Object action | After the core's actions; its view in a dialog; the plugin's name once. | "lists object actions after the core actions …", "names the plugin once when the label …" |
| Plugin page address | The page while active; otherwise the first page. | "has the entry while a plugin fits …", "shows the first page for the address of an inactive plugin" |
| Every element | The core's components; markup in data shows as text. | `Renderer.test.ts`: "draws every element kind with core components …" |
| External link | Only after the dialog. | "opens an external address only through the dialog …" |
| Secret field | Write-only, with the core's line. | "keeps a secret field write-only …" |
| Form validation | The closed validators; first wrong field focused. | "checks form values with the closed validators" |
| Page "Erweiterungen" | States, reasons, buttons, dialogs, removal choice, retry, self-test. | `PluginsPage.test.ts`, seven tests |
| Switched off | "Erweiterungen sind abgeschaltet", no buttons; no part elsewhere. | "says that extensions are switched off and offers no change (fail closed)", "shows no part at all while the emergency switch is set" |

**Accessibility.** Each frame is a named `section` with a heading at the right level; dialogs are native modal dialogs with focus kept inside and Escape; states are text (`role="status"` or `role="alert"`), never colour alone; tables are native tables with header cells (checked in jsdom only).

### Tailscale: section, card and dialogs (G9.1, G9.2)

The first plugin that is a product ([ADR 0016](adr/0016-tailscale-plugin.md)). Its plugin draws the facts with the elements of the renderer; everything that changes the device is the core's own, below the plugin's elements in the same card on the page Netzwerk.

| Part | What it shows |
|---|---|
| Section on Netzwerk | From the plugin: the state, the origin ("von Oarfish eingerichtet" or already present), the network's name, the device's name and addresses, the version, at most four notes of the daemon |
| Dashboard card | From the plugin: the state and the first address. Never the network's name |
| Confirmation of use and takeover (`HostUse.svelte`) | A foreign installation: "Übernehmen …" (package installations) and "Nur verwenden …", one already in use: "Übernehmen …"; each with a dialog that says what Oarfish reads and does. "Alles entfernen …" stands with the installation buttons (`HostPackage.svelte`) |
| Package (`HostPackage.svelte`) | Each action is a line of a list (`ActionRow`), like those of the sign-in and the connection. "installieren …" reads a plan and shows one row per fact before the click: source, packages with versions, sizes, service, logs to the vendor, network, access, firewall, `iptables`; "entfernen …" says what stays. The phases follow as text. While signed in, the removal dialog offers "Zuerst abmelden" |
| Control (`HostControl.svelte`) | "Anmelden", "Verbinden", "Trennen", "Abmelden", only those that fit the state and the origin, each with a dialog of the core |
| Sign-in view | "Anmeldung offen": the address as text, the button "Anmeldeseite öffnen …", which opens it only through the dialog "Sie verlassen Oarfish" (contract 4.4), "Kopieren", the host the address leads to, "Abbrechen". The state is asked every 5 s, at most 60 times, not while the tab is hidden; then "Die Anmeldung ist abgelaufen". "Verbunden" appears only when the state says so with an address |

Every step that changes something needs the administration mode. A refusal shows one sentence in the card. The sign-in address is not stored and not part of any other view.

| State of the daemon | Installed by Oarfish | Foreign, use confirmed |
|---|---|---|
| Not signed in | Anmelden | nothing |
| Disconnected | Verbinden, Abmelden | Verbinden |
| Connected, connecting, waiting for approval | Trennen, Abmelden | Trennen |

**Checked for G9.1 and G9.2, not Verified, class C only:** in jsdom, the confirmation of use, the plan, installation and removal with their refusals, every button rule, the dialogs, the sign-in view and its end, both languages (`HostUse.test.ts`, `HostPackage.test.ts`, `HostControl.test.ts`). **Not checked:** every part in a real browser and on a device, a real sign-in through the interface, Safari, Firefox, a screen reader, forced colours, a narrow screen.

### Monitoring (ADR 0031, D-C202)

`components/plugin/lazy/MonitorPage.svelte`, the area `#/activity/monitoring` of the page Aktivität, shown while the first-party plugin **Monitoring** is active ([ADR 0031](adr/0031-monitoring-plugin.md), ORB-MON-008, -019). The old address `#/x/monitor/overview` leads there, as does "Öffnen" on the page Erweiterungen. The user menu stays top right in the page header; the controls of the area stand in a row below the tabs: "Hinweise: n", "In Ordnung: n", the range "24 Stunden / 30 Tage" (only while the history is on) and "Einstellungen".

- **Hardware.** Tiles for temperature, fan, power and the memory of the apps, and one large chart of the chosen series with the warning limits of the service.
- **Speicher.** The states of Speicherplatz, RAID-Zustand and Laufwerksgesundheit, then one group per drive or RAID (`MonitorStorage.svelte`) with its folders and their fill. A group with a fault says so in words and names the affected folders; a full folder says "läuft voll" and, with enough history, in about how many days. A round button with a magnifier per drive (name and tooltip "SMART-Werte") opens a dialog with what the drive reports. Where the same action repeats down a list, it is an icon button, not the same text button over and over.
- **Updates und Software.** One row per check with its state and, where there is something to do, a round magnifier link ("Ansehen").
- Each part names its last run and has one "Jetzt prüfen" for its checks, at most once a minute per job. The intervals, the switch "Verlauf aufzeichnen" and the warning limits for temperature and storage (ORB-MON-021) are in the dialog "Einstellungen"; saving needs the administration mode.

**Status.** Tested in jsdom (`MonitorPage.test.ts`) and viewed as screenshots against the scenario mode at 1440 × 900, 1440 × 800 and phone width. Not checked: a device, a real service, Safari, Firefox, a screen reader, forced colours.

## Settings page (step SET1)

`pages/Settings.svelte` on `#/settings`, the last entry of the menu, for a signed-in user. Two areas, as a labelled list of links under the heading (not a second `nav` landmark): "Allgemein" (`#/settings`, everything below) and "Update" (`#/settings/update`, the update controls of [Update page](#update-page-step-g68), D-C135). The area is the address, so the update notice in the header strip and on the Dashboard links straight to it; the area is not a route of its own, and Einstellungen stays the current menu entry in both. It reads `GET /api/v1/settings` and `GET /api/v1/about` once on opening and uses the settings routes of [ADR 0012 A5](adr/0012-lan-access-https.md#amendment-a5-tr1c-3-as-implemented). No privileged operation, no change to the helper or the broker.

- **Layout.** Two columns of cards: "Darstellung" (mode, language), the administration time and the trash; "Über Oarfish" and the plugin sections. The settings of the network are on the page Netzwerk ([Network settings](#network-settings-d-c171)).
- **Appearance.** The card "Darstellung" with `ThemeChoice` (VR1a, see [Theme choice](#theme-choice-vr1a)); the choice stays in the browser.
- **Language.** The `LanguageSwitch` in the card "Darstellung"; the choice stays in the browser (D-C77).
- **Update notice.** One `Switch` in the card "Darstellung", stored on the device (default on, D-C119), no administration mode. While it is on, the app asks the notice route once when it opens; the service asks GitHub at most once in 24 hours (ADR 0010 A11.1). The area Update shows the time of the last check.
- **About.** Version, build date and board profile; under "Technische Einzelheiten" architecture, commit and the ids of the valid release keys of the key list the service has verified. The update helper checks on its own; its list is not read here.

**Status.** Tested in jsdom (`pages/Settings.test.ts`, `components/UpdateNotice.test.ts`) and viewed as screenshots from headless Chrome on one Mac against the scenario mode, at 320, 390 and 1280 CSS pixels, light and dark. Not checked: a device, a real service, Safari, Firefox, Chrome beyond these screenshots, a screen reader, forced colours.

**Device result (2026-12-05, class D, not Verified).** On the Raspberry Pi OS card with `v0.1.0-alpha.20`, one browser: over an SSH tunnel, LAN off with confirmation, LAN on without one (taken back after 3 minutes, notice shown and dismissed) and LAN on with confirmation; over the local network, a new certificate with confirmation, with the same certificate fingerprint in the file, from the service, on the page and in the browser warning; the update notice switched off and on. The LAN off switch was not offered in the session from the local network. Not checked: other browsers, a screen reader, forced colours, Ubuntu, and the shown update notice (no newer release existed).

**The administration mode in the sidebar (SET1-FIX1).** Its button wraps inside the frame at the type size of the other buttons. Measured in headless Chrome with German texts at 320, 390, 960, 1024, 1280 and 1920 CSS pixels; seen as screenshots in light and dark.

**The switch of the update notice** stands in the area Update, in its own card "Hinweis auf neue Versionen" below the update controls.

The settings page has two columns of its own, so that a tall card leaves no gap beside it, and both end on one line. Below 70rem the columns become one.

## Areas of a page, and the page Apps

- A page with more than one area (Einstellungen, Apps, Dateien) switches between them with the same control, the class `areas` in `styles/base.css`: one rounded track with the chosen entry raised.
- "Öffnen" of an app is a button-like link (`a.open-button`).
- The engine of an app (Podman, Docker) is named by a small coloured tag, and only when the page shows both engines.
- A new app is chosen in a list of all apps by name, with a search field and a list of categories; apps already there are marked and cannot be chosen. The marks of the apps come from Simple Icons (`lib/appMarks.ts`); an app without one shows its first letter.
- The place for app data is chosen in a dialog ("Speicherort"): one row for each drive with its free space and the folder that is made there. The name of the folder is fixed (`oarfish-apps`), so that the root side touches only that one. The dialog opens from the settings, and before the first app when nothing is chosen yet. Apps that are installed stay where they are.
- The daily check for a newer app list says nothing when it fails; only the button "Nach Updates suchen" shows why.
- The system drive as a place for app data is called "System-microSD" when it is one, otherwise "Systemlaufwerk", with the share that is free.
- The memory of an app on the page Apps does not count the file cache.
- The settings of the page Apps list the images of Podman with their version, size and the apps that use them; one nothing uses can be deleted, and "Aktualisieren" updates the app of an image.

## Visual refresh (VR1)

**Status: VR1a and VR1b are built and described in the sections above. The device check of VR1b is open.**

VR1 gives the interface a new look and adds a theme choice. It adds no function and no write path (D-C122, D-C125).

**The rule for text (VR1b, owner's wish of 2026-12-22).** A card shows values, states and controls. It has no sentence that explains what the card is, repeats a value or says what does not happen. A sentence stays where it changes what a person does next: a warning, a refusal, a confirmation, an empty or failed state.

**Not built from the design record:** the headed groups "Installiert" and "Verfügbar" on Erweiterungen (one grid with a state badge instead), the footer note about one-time tasks on Aktivität, the line "nothing is installed automatically" on Update, and name, password and network links on Einstellungen (the user menu and the main menu have them).

The design record is [`UI_REFRESH.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UI_REFRESH.md): the class of every mockup element, the token changes, the components, the pages, the API fields and the build plan. A VR1 step moves what it builds into the sections of this file.

## State and label texts

All texts the interface says about itself are in one group, `deUi` in [`frontend/src/lib/locales/de.ts`](../frontend/src/lib/locales/de.ts), with the same keys as `enUi` in `en.ts`. Lift this group in one piece. The sentences the API selects by key (alerts, support explanations, limitations, capabilities, and the short alert titles) are in the second group, `deApi`; they are not listed here. The start language follows the browser (see [Shell, navigation and language](#shell-navigation-and-language-task-u1)); German is the language of the source texts.

| Key | Deutsch | English |
|---|---|---|
| `brandName` | Oarfish | Oarfish |
| `skipLink` | Zum Inhalt springen | Skip to content |
| `navLabel` | Hauptnavigation | Main navigation |
| `navDashboard` | Dashboard | Dashboard |
| `navMore` | Mehr | More |
| `navBack` | Zurück | Back |
| `installTitle` | Oarfish als App installieren | Install Oarfish as an app |
| `installText` | Oarfish bekommt ein eigenes Symbol und startet ohne Browserleiste. | Oarfish gets its own icon and opens without the browser bars. |
| `installIos` | Tippen Sie im Browser auf „Teilen“ und dann auf „Zum Home-Bildschirm“. | In the browser, tap "Share" and then "Add to Home Screen". |
| `installMenu` | Wählen Sie im Browser-Menü „Zum Startbildschirm hinzufügen“. | In the browser menu, choose "Add to Home screen". |
| `installNow` | Installieren | Install |
| `installLater` | Nicht jetzt | Not now |
| `navHardware` | Hardware | Hardware |
| `langLabel` | Sprache | Language |
| `langGerman` | Deutsch | Deutsch |
| `langEnglish` | English | English |
| `versionLine` | Version {version} | Version {version} |
| `dashboardTitle` | Dashboard | Dashboard |
| `deviceTitle` | Hardware | Hardware |
| `connIndicatorLive` | Live | Live |
| `connIndicatorConnecting` | Verbindet … | Connecting … |
| `connIndicatorReconnecting` | Verbindet neu … | Reconnecting … |
| `connIndicatorStale` | Keine neuen Werte | No new values |
| `connIndicatorPaused` | Pausiert | Paused |
| `dashboardLoading` | Werte werden geladen … | Loading values … |
| `dashboardLoadError` | Die Werte konnten nicht geladen werden. | The values could not be loaded. |
| `dashboardLoadErrorHint` | Prüfen Sie, ob Oarfish auf der Hardware läuft, und versuchen Sie es noch einmal. | Check that Oarfish is running on the hardware, then try again. |
| `dashboardRetry` | Erneut versuchen | Try again |
| `connConnecting` | Verbindung wird aufgebaut … | Connecting … |
| `connLost` | Die Verbindung ist unterbrochen. Die Werte sind veraltet. Oarfish verbindet sich automatisch neu. | The connection is lost. The values are out of date. Oarfish reconnects by itself. |
| `connStale` | Seit einigen Sekunden kommen keine neuen Werte an. Die Werte sind vielleicht veraltet. | No new values have arrived for a few seconds. The values may be out of date. |
| `connLastUpdate` | Letzte Aktualisierung: {time} | Last update: {time} |
| `staleBadge` | Veraltet | Out of date |
| `unknownValue` | Unbekannt | Unknown |
| `unavailableValue` | Nicht verfügbar | Not available |
| `technicalDetails` | Technische Einzelheiten | Technical details |
| `sumNetwork` | Netzwerk | Network |
| `pwrPermission` | Nur im Admin-Modus. | Only in administration mode. |
| `confirmTarget` | Ziel | Target |
| `confirmEffect` | Auswirkung | Effect |
| `confirmPermission` | Berechtigung | Permission |
| `confirmFallback` | Danach | Afterwards |
| `themeHeading` | Darstellung | Appearance |
| `themeLight` | Hell | Light |
| `themeDark` | Dunkel | Dark |
| `themeAuto` | Automatisch | Automatic |
| `setThemeMode` | Modus | Mode |
| `sumHost` | Hostname | Host name |
| `sumBoard` | Board | Board |
| `sumSoc` | SoC | SoC |
| `sumOs` | Betriebssystem | Operating system |
| `sumUptime` | Laufzeit | Uptime |
| `sumSupport` | Supportstatus | Support status |
| `sumDeviceLink` | Details auf der Seite Hardware | Details on the Hardware page |
| `uptimeDaysHours` | {days} T {hours} Std. | {days} d {hours} h |
| `uptimeHoursMinutes` | {hours} Std. {minutes} Min. | {hours} h {minutes} min |
| `uptimeMinutes` | {minutes} Min. | {minutes} min |
| `alertsHeading` | Hinweise | Alerts |
| `alertsNone` | Keine Hinweise. Alles in Ordnung. | No alerts. Everything is in order. |
| `alertsNoneStale` | Beim letzten Abruf gab es keine Hinweise. | There were no alerts at the last reading. |
| `alertCause` | Ursache | Cause |
| `alertImpact` | Auswirkung | Impact |
| `alertNext` | Nächster Schritt | Next step |
| `alertMeasured` | Gemessen {read_at} | Measured {read_at} |
| `monIntro` | Sie prüft Hardware, Laufwerke, Apps und Updates nach einem Zeitplan. Befunde stehen bei den Hinweisen. | It checks hardware, drives, apps and updates on a schedule. Findings appear with the alerts. |
| `monLimits` | Warnschwellen | Warning limits |
| `monLimitTempHint` | Temperatur: Hinweis ab (°C) | Temperature: finding from (°C) |
| `monLimitTempCritical` | Temperatur: kritisch ab (°C) | Temperature: critical from (°C) |
| `monLimitStorageHint` | Speicherplatz: Hinweis über (%) | Storage: finding above (%) |
| `monLimitStorageCritical` | Speicherplatz: kritisch über (%) | Storage: critical above (%) |
| `monLimitsInvalid` | Kritisch muss über dem Hinweis liegen. Möglich sind 40 bis 90 °C und 50 bis 99 %. | Critical must be above the finding. Possible are 40 to 90 °C and 50 to 99 %. |
| `monAffected` | Betroffen: {folders}. | Affected: {folders}. |
| `monAffectedNone` | Auf diesem Laufwerk ist kein Ordner eingebunden. | No folder is mounted from this drive. |
| `monArrayBroken` | Im RAID fehlt ein Laufwerk. | A drive is missing from the RAID. |
| `monDriveBad` | Fehler am Laufwerk {drives}. | Errors on drive {drives}. |
| `monFillingUp` | läuft voll | filling up |
| `monNoFolders` | Keine Ordner eingebunden | No folders mounted |
| `monSmart` | SMART-Werte | SMART values |
| `monSmartFor` | SMART-Werte von {name} | SMART values of {name} |
| `monSmartTitle` | SMART-Werte {name} | SMART values {name} |
| `monSmartNone` | Dieses Laufwerk meldet keine SMART-Werte. | This drive reports no SMART values. |
| `monClose` | Schließen | Close |
| `monHints` | Hinweise: {n} | Findings: {n} |
| `monGood` | In Ordnung: {n} | In order: {n} |
| `monRange` | Zeitraum | Range |
| `monRangeDay` | 24 Stunden | 24 hours |
| `monRangeMonth` | 30 Tage | 30 days |
| `monAreaHardware` | Hardware | Hardware |
| `monAreaStorage` | Speicher | Storage |
| `monAreaSoftware` | Updates und Software | Updates and software |
| `monAppsMemory` | Speicher der Apps | Memory of the apps |
| `monCelsius` | {n} °C | {n} °C |
| `monRpm` | {n} U/min | {n} rpm |
| `monPercent` | {n} % | {n} % |
| `monPowerStable` | stabil | stable |
| `monLimitRelevant` | Hinweis ab {value} | Finding from {value} |
| `monLimitCritical` | kritisch ab {value} | critical from {value} |
| `monChartLabel` | Verlauf {name}, zuletzt {value} | History of {name}, last {value} |
| `monShowChart` | Verlauf von {name} zeigen | Show the history of {name} |
| `monStripLabel` | {name}: {total} Werte, davon mit Hinweis: {count} | {name}: {total} values, with a finding: {count} |
| `monAgoDay` | vor 24 Stunden | 24 hours ago |
| `monAgoMonth` | vor 30 Tagen | 30 days ago |
| `monNow` | jetzt | now |
| `monNoValues` | Noch keine Werte. Sie kommen mit den nächsten Prüfungen. | No values yet. They come with the next checks. |
| `monHistoryOff` | Der Verlauf ist aus. Sie können ihn in den Einstellungen einschalten. | The history is off. You can switch it on in the settings. |
| `monHistorySwitch` | Verlauf aufzeichnen | Record a history |
| `monHistoryHelp` | 24 Stunden im Arbeitsspeicher, 30 Tage mit einem Wert je Tag. Ausschalten löscht den Verlauf. | 24 hours in memory, 30 days with one value a day. Switching off deletes the history. |
| `monPlace` | Speicherort | Storage location |
| `monPlaceSystem` | Systemlaufwerk | System drive |
| `monPlaceFolder` | Ordnername | Folder name |
| `monPlacePath` | Gespeichert in {path}. | Saved in {path}. |
| `monPlaceCopy` | Er wird einmal am Tag dorthin geschrieben, eine Kopie bleibt auf dem Systemlaufwerk. | It is written there once a day; a copy stays on the system drive. |
| `monPlaceInvalid` | Erlaubt sind Buchstaben, Ziffern, Punkt, Bindestrich und Unterstrich; am Anfang ein Buchstabe oder eine Ziffer. | Letters, digits, dot, hyphen and underscore; start with a letter or a digit. |
| `monPlaceUnusable` | Dieses Laufwerk kann nicht genutzt werden. | This drive cannot be used. |
| `monPlaceTaken` | Dort gibt es schon einen Ordner mit diesem Namen. Wählen Sie einen anderen Namen. | A folder of this name is already there. Choose another name. |
| `monFullIn` | bei diesem Tempo in etwa {n} Tagen voll | at this rate full in about {n} days |
| `monVersionThere` | Version {version} ist da | Version {version} is available |
| `monCountWaiting` | Warten: {count} | Waiting: {count} |
| `monAppsCount` | Installiert: {count} | Installed: {count} |
| `monAppsFaults` | Installiert: {count}, mit Fehler: {faults} | Installed: {count}, with a fault: {faults} |
| `monStripHelp` | Verlauf der Prüfungen: grün ohne Fehler, rot mit Hinweis | History of the checks: green without a fault, red with a finding |
| `monAutoWindow` | nachts zwischen 3 und 5 Uhr | at night between 3 and 5 |
| `monView` | Ansehen | View |
| `monViewFor` | {name} ansehen | View {name} |
| `monSettings` | Einstellungen | Settings |
| `monSettingsTitle` | Einstellungen des Monitorings | Monitoring settings |
| `monSettingsIntro` | Wählen Sie je Bereich, ob er regelmäßig prüft und wie oft. | Choose for each area whether it checks regularly and how often. |
| `monEveryLabel` | Intervall | Interval |
| `monSave` | Speichern | Save |
| `monCancel` | Abbrechen | Cancel |
| `monSaveError` | Die Einstellungen konnten nicht gespeichert werden. | The settings could not be saved. |
| `monLoadError` | Das Monitoring konnte nicht geladen werden. | Monitoring could not be loaded. |
| `monRunError` | Die Prüfung konnte nicht gestartet werden. | The check could not be started. |
| `monRunning` | Prüft … | Checking … |
| `monRunNow` | Jetzt prüfen | Check now |
| `monNever` | Noch nie geprüft | Never checked |
| `monLastRun` | Zuletzt {at} | Last {at} |
| `monEveryMinutes` | Alle {n} Minuten | Every {n} minutes |
| `monEveryHour` | Jede Stunde | Every hour |
| `monEveryHours` | Alle {n} Stunden | Every {n} hours |
| `monEveryDay` | Täglich | Daily |
| `monEveryDays` | Alle {n} Tage | Every {n} days |
| `level.critical` | Kritisch | Critical |
| `level.relevant` | Wichtig | Important |
| `level.informational` | Information | Information |
| `cpuHeading` | CPU | CPU |
| `cpuUsage` | Auslastung | Usage |
| `cpuLoad` | Last (1 Min.) | Load (1 min) |
| `cpuFreq` | Takt | Clock |
| `cpuFreqOfMax` | {current} von {max} | {current} of {max} |
| `cpuGovernor` | Taktregelung | Governor |
| `memHeading` | Arbeitsspeicher | Memory |
| `memUsed` | Belegt | In use |
| `memAvailable` | Verfügbar | Available |
| `memTotal` | Gesamt | Total |
| `memSwap` | Auslagerungsspeicher (Swap) | Swap |
| `memSwapShort` | Swap | Swap |
| `memSwapNone` | Nicht eingerichtet | Not set up |
| `memUsedOf` | {used} von {total} | {used} of {total} |
| `tempHeading` | Temperatur | Temperature |
| `tempNone` | Keine Temperatursensoren gefunden. | No temperature sensors found. |
| `tempSoc` | SoC / CPU | SoC / CPU |
| `tempSensorId` | Sensor | Sensor |
| `tempSource.thermal_zone` | Thermal Zone | Thermal zone |
| `tempSource.hwmon` | Hardware-Monitor | Hardware monitor |
| `storageHeading` | Speicherplatz | Storage |
| `storageNone` | Kein Speicherplatz gefunden. | No storage found. |
| `storageUsedOf` | {used} von {total} belegt | {used} of {total} used |
| `storageHeading` | Speicherplatz | Storage |
| `storageNone` | Kein Speicherplatz gefunden. | No storage found. |
| `storageUsedOf` | {used} von {total} belegt | {used} of {total} used |
| `navFiles` | Dateien | Files |
| `filesReadOnly` | Nur lesen | Read-only |
| `filesPane` | Fenster {n} | Pane {n} |
| `filesPaneChoice` | Angezeigtes Fenster | Shown pane |
| `filesRoots` | Ordner | Folders |
| `filesPath` | Pfad | Path |
| `filesRoot.home` | Persönliche Ordner | Home folders |
| `filesRoot.media` | Wechseldatenträger | Removable drives |
| `filesRoot.mnt` | Weitere Laufwerke | Further drives |
| `filesRoot.srv` | Apps und Dienste | Apps and services |
| `filesUp` | Eine Ebene höher | One level up |
| `filesHidden` | Versteckte anzeigen | Show hidden |
| `filesLoading` | Wird gelesen … | Reading … |
| `filesNoRoots` | Auf dieser Hardware gibt es keinen der festen Ordner. | None of the fixed folders exists on this hardware. |
| `filesEmpty` | Dieser Ordner ist leer. | This folder is empty. |
| `filesMore` | Weitere laden | Load more |
| `filesView` | Ansehen | View |
| `filesDownload` | Herunterladen | Download |
| `filesKind.directory` | Ordner | Folder |
| `filesKind.file` | Datei | File |
| `filesKind.link` | Verknüpfung | Link |
| `filesKind.other` | Sonstiges | Other |
| `filesErr.files_too_large` | Die Datei ist zu groß für die Ansicht. Sie können sie herunterladen. | The file is too large to view. You can download it. |
| `filesErr.files_too_large_download` | Die Datei ist größer als 1 GiB und kann nicht heruntergeladen werden. | The file is larger than 1 GiB and cannot be downloaded. |
| `filesErr.files_not_text` | Diese Datei ist kein Text. Sie können sie herunterladen. | This file is not text. You can download it. |
| `filesErr.files_blocked` | Dieser Eintrag ist gesperrt. | This entry is blocked. |
| `filesErr.files_not_found` | Diesen Eintrag gibt es nicht mehr. | This entry no longer exists. |
| `filesErr.files_root_missing` | Diesen Ordner gibt es auf der Hardware nicht. | This folder does not exist on the hardware. |
| `filesErr.files_directory_too_large` | Der Ordner hat zu viele Einträge. | The folder has too many entries. |
| `filesErr.files_read_failed` | Der Eintrag konnte nicht gelesen werden. | The entry could not be read. |
| `filesErr.busy` | Es läuft bereits eine Übertragung. Versuchen Sie es gleich erneut. | A transfer is already running. Try again in a moment. |
| `filesErr.unavailable` | Die Dateien können gerade nicht gelesen werden. | The files cannot be read right now. |
| `filesErr.plugin_inactive` | Dateien ist ausgeschaltet. Schalten Sie es unter „Erweiterungen“ ein. | Files is switched off. Switch it on under “Extensions”. |
| `filesToolbar` | Änderungen an den Dateien | Changes of the files |
| `filesUnlock` | Ändern freischalten | Unlock changes |
| `filesReadOnlyHint` | Ändern ist gesperrt. Schalte es frei, um Dateien anzulegen, umzubenennen, zu kopieren, zu verschieben oder zu löschen. | Changes are locked. Unlock them to create, rename, copy, move or delete. |
| `filesFnNew` | Neuer Ordner | New folder |
| `filesFnRename` | Umbenennen | Rename |
| `filesFnCopy` | Kopieren | Copy |
| `filesFnMove` | Verschieben | Move |
| `filesFnDelete` | Löschen | Delete |
| `filesSelectedCount` | {n} ausgewählt | {n} selected |
| `filesSelectFirst` | Wähle zuerst einen Eintrag aus. | Select an entry first. |
| `filesOneRoot` | Öffne zuerst in beiden Fenstern einen Ordner. | Open a folder in both panes first. |
| `filesSelectToggle` | {name} auswählen | Select {name} |
| `filesDlgName` | Name | Name |
| `filesDlgNewTitle` | Neuer Ordner | New folder |
| `filesDlgCreate` | Anlegen | Create |
| `filesDlgRenameTitle` | Umbenennen | Rename |
| `filesDlgRename` | Umbenennen | Rename |
| `filesDlgCopyTitle` | In das andere Fenster kopieren | Copy to the other pane |
| `filesDlgMoveTitle` | In das andere Fenster verschieben | Move to the other pane |
| `filesDlgDeleteTitle` | Löschen | Delete |
| `filesDlgCopy` | Kopieren | Copy |
| `filesDlgMove` | Verschieben | Move |
| `filesDlgDelete` | Löschen | Delete |
| `filesDlgCancel` | Abbrechen | Cancel |
| `filesDlgReplace` | Ersetzen | Replace |
| `filesDlgTaken` | „{name}“ gibt es schon. Ersetzen? | "{name}" already exists. Replace it? |
| `filesDlgTakenMany` | „{name}“ gibt es schon. Alle Einträge mit gleichem Namen ersetzen? | "{name}" already exists. Replace all entries with the same name? |
| `filesUpload` | Hochladen | Upload |
| `filesUploading` | Lade {name} hoch ({i} von {n}) | Uploading {name} ({i} of {n}) |
| `filesUploaded` | Fertig: {n} Dateien hochgeladen. | Done: {n} files uploaded. |
| `filesUploadNoPlace` | Hochladen geht innerhalb eines Ordners, zum Beispiel im eigenen Benutzerordner. | Uploading works inside a folder, for example in your own home folder. |
| `filesSkip` | Überspringen | Skip |
| `filesTrashSetting` | Papierkorb: höchstens | Trash: at most |
| `filesTrashShare` | {p} % des Speichers | {p} % of the storage |
| `filesTrashOff` | Aus (sofort endgültig löschen) | Off (delete for good) |
| `filesMenu` | Menü | Menu |
| `filesMenuFile` | Datei | File |
| `filesMenuView` | Ansicht | View |
| `filesMenuGo` | Gehe zu | Go to |
| `backupPassword` | Passwort der Sicherung | Password of the backup |
| `backupPasswordAgain` | Wiederholen | Repeat |
| `backupPasswordHelp` | Mindestens 12 Zeichen. Ohne dieses Passwort lässt sich die Datei nicht öffnen. | At least 12 characters. Without this password the file cannot be opened. |
| `backupCreate` | Sicherung herunterladen | Download backup |
| `backupBusy` | Sicherung wird erstellt … | Making the backup … |
| `backupDone` | Die Sicherung wurde heruntergeladen. | The backup was downloaded. |
| `backupMismatch` | Die beiden Passwörter sind nicht gleich. | The two passwords differ. |
| `backupErr.weak_password` | Das Passwort braucht mindestens 12 Zeichen. | The password needs at least 12 characters. |
| `backupErr.backup_unavailable` | Die Sicherung ist nicht verfügbar. Erweiterung einschalten und Komponenten aktualisieren. | The backup is not available. Switch on the extension and update the components. |
| `backupErr.backup_failed` | Die Sicherung konnte nicht erstellt werden. | The backup could not be made. |
| `backupErr.busy` | Gerade läuft schon eine Sicherung. | A backup is already being made. |
| `backupErr.rate_limited` | Zu viele Versuche. Kurz warten. | Too many tries. Wait a moment. |
| `backupErr.admin_required` | Dafür ist der Verwaltungsmodus nötig. | This needs the administration mode. |
| `backupHeading` | Sichern | Back up |
| `restoreHeading` | Wiederherstellen | Restore |
| `restoreFile` | Sicherungsdatei | Backup file |
| `restoreCheck` | Datei prüfen | Check the file |
| `restoreSettings` | Einstellungen | Settings |
| `restoreShares` | Netzwerk-Freigaben | Network shares |
| `restoreShareExists` | schon vorhanden | already there |
| `restoreLoginPassword` | Passwort aus der Sicherung | Password from the backup |
| `restoreCurrentPassword` | Ihr jetziges Passwort | Your current password |
| `restoreNetworkHint` | In der Sicherung war der Zugriff über das Netzwerk eingeschaltet. Er wird nicht geändert, stellen Sie ihn bei Bedarf auf der Netzwerkseite ein. | In the backup, access over the network was switched on. It is not changed; set it on the network page if you need it. |
| `restoreStart` | Wiederherstellen | Restore |
| `restoreBusy` | Wird wiederhergestellt … | Restoring … |
| `restoreDone` | wiederhergestellt | restored |
| `restoreFailed` | nicht wiederhergestellt | not restored |
| `restoreSignIn` | Melden Sie sich neu an, mit Name und Passwort aus der Sicherung. | Sign in again, with the name and password from the backup. |
| `restoreSignInButton` | Zur Anmeldung | To the sign-in |
| `backupReason` | {text} Grund: {code} | {text} Reason: {code} |
| `backupErr.csrf_failed` | Die Seite ist nicht mehr gültig angemeldet. Laden Sie die Seite neu. | The page is no longer signed in properly. Reload the page. |
| `backupErr.backup_no_broker` | Der Verwaltungsdienst von Oarfish antwortet nicht. | The administration service of Oarfish does not answer. |
| `backupErr.backup_no_worker` | Das Hilfsprogramm der Sicherung hat nicht geantwortet. Details stehen unter Aktivität, Protokoll. | The backup helper did not answer. Details are under Activity, Log. |
| `backupNoApps` | Dateien auf Laufwerken und Freigaben sind nie in der Sicherung. Apps und ihre Daten noch nicht, nur ihre Einstellungen. | Files on drives and shares are never in the backup. Apps and their data are not yet, only their settings. |
| `restoreAppCount` | Apps: {count}, davon hier vorhanden: {there} | Apps: {count}, of these here: {there} |
| `restoreAppsHint` | Geändert werden nur Apps, die schon hinzugefügt sind. Sie starten dabei neu. Apps und ihre Daten sind nicht in der Sicherung; bei eigenen Containern bleiben die Ordner wie hier. | Only apps that are already added are changed. They restart. Apps and their data are not in the backup; folders of own containers stay as they are here. |
| `restoreMonitoring` | Monitoring | Monitoring |
| `restoreApp.done` | wiederhergestellt | restored |
| `restoreApp.exists` | unverändert | unchanged |
| `restoreApp.failed` | nicht wiederhergestellt | not restored |
| `restoreApp.not_added` | nicht hinzugefügt. Erst hinzufügen, dann die Sicherung noch einmal einspielen. | not added. Add it first, then restore the backup again. |
| `restoreApp.apps_off` | nicht geändert, die Erweiterung „Apps“ ist nicht bereit | not changed, the extension Apps is not ready |
| `restoreApp.other_image` | nicht geändert, hier läuft ein anderes Image | not changed, another image runs here |
| `restoreApp.no_folders` | wiederhergestellt, aber ohne die eingebundenen Ordner | restored, but without the folders it used |
| `restoreApp.monitor_off` | nicht geändert, erst „Monitoring“ einschalten | not changed, switch on Monitoring first |
| `restoreAppFailed` | nicht wiederhergestellt. Grund: {code} | not restored. Reason: {code} |
| `backupWhere` | Wohin? | Where to? |
| `backupWhereDownload` | Herunterladen | Download |
| `backupWherePlace` | Laufwerk oder Netzwerkordner | Drive or network folder |
| `backupPlace` | Ordner wählen | Choose a folder |
| `backupPlaceNoFile` | Keine Sicherungsdatei in diesem Ordner. | No backup file in this folder. |
| `backupNoPlace` | Wählen Sie zuerst einen Ordner. | Choose a folder first. |
| `backupDrive` | Laufwerk | Drive |
| `backupFolderName` | Ordnername | Folder name |
| `backupOtherFolder` | Anderer Ordner … | Other folder … |
| `backupGoesTo` | Gespeichert wird in {place} | Saved in {place} |
| `backupHomeFolder` | Persönlicher Ordner | Home folder |
| `backupCardHint` | Fällt die SD-Karte aus, ist auch diese Sicherung weg. | If the SD card fails, this backup is lost too. |
| `backupSystemHint` | Fällt das Systemlaufwerk aus, ist auch diese Sicherung weg. | If the system drive fails, this backup is lost too. |
| `backupShare` | {name} (Netzwerk) | {name} (network) |
| `backupBadFolder` | Der Ordnername darf kein „/“ enthalten und nicht mit einem Punkt beginnen. | A folder name has no “/” and does not start with a dot. |
| `backupNoHome` | Kein persönlicher Ordner bestimmbar. Verknüpfen Sie auf der Seite „Konto“ einen Benutzer. | No home folder can be chosen. Link a user on the page “Account”. |
| `backupStore` | Sicherung speichern | Save the backup |
| `backupStored` | Gespeichert in {place} als {name}. | Saved in {place} as {name}. |
| `backupNotSaved` | Einstellungen noch nicht gesichert | Settings not saved yet |
| `backupNoticeSwitch` | Hinweis „noch nicht gesichert“ | Notice “not saved yet” |
| `restoreFromPlace` | Von Laufwerk oder Netzwerk | From a drive or network |
| `backupPlaceNeedsFiles` | Für Laufwerk oder Netzwerk muss die Erweiterung „Dateien“ aktiv sein. | For drives and network folders the extension “Files” must be active. |
| `restorePreviousAt` | Stand vor der letzten Wiederherstellung vom {date}, mit demselben Passwort. | State before the last restore, from {date}, with the same password. |
| `restorePreviousLoad` | Laden | Load |
| `restorePreviousName` | Stand vor der Wiederherstellung | State before the restore |
| `backupErr.no_safety_copy` | Der jetzige Stand konnte nicht vorher gesichert werden. Nichts wurde geändert. | The current state could not be saved first. Nothing was changed. |
| `backupErr.no_such_backup` | Diese Sicherung gibt es nicht mehr. | This backup is not there any more. |
| `backupErr.backup_not_kept` | Das konnte nicht gespeichert werden. | That could not be stored. |
| `backupErr.not_a_backup` | Das ist keine Sicherung von Oarfish. | This is not a backup of Oarfish. |
| `backupErr.wrong_backup_password` | Das Passwort passt nicht, oder die Datei ist beschädigt. | The password is wrong, or the file is damaged. |
| `backupErr.backup_newer` | Die Sicherung ist aus einer neueren Version. Aktualisieren Sie zuerst Oarfish. | The backup is from a newer release. Update Oarfish first. |
| `backupErr.backup_invalid` | Der Inhalt der Sicherung ist nicht gültig. | The content of the backup is not valid. |
| `backupErr.wrong_login_password` | Das ist nicht das Anmeldepasswort aus der Sicherung. | This is not the sign-in password of the backup. |
| `backupErr.wrong_password` | Ihr jetziges Passwort ist falsch. | Your current password is wrong. |
| `restorePassword` | Passwort dieser Sicherung | Password of this backup |
| `backupSubtitle` | Einstellungen sichern und wiederherstellen | Back up and restore settings |
| `backupMakeSub` | Verschlüsselte Datei herunterladen | Download an encrypted file |
| `backupWhat` | Was sichern? | What to back up? |
| `backupPartAccount` | Anmeldekonto | Sign-in account |
| `backupPartAccountText` | Name, Passwort, Anzeigename | Name, password, display name |
| `backupPartSettingsText` | Hinweise, Papierkorb, Grenzen für Apps, Monitoring | Notices, trash, limits for apps, Monitoring |
| `backupPartSharesText` | Mit Zugangsdaten | With sign-in data |
| `backupPartApps` | App-Einstellungen | App settings |
| `backupPartAppsText` | Port, Speicher, Variablen, Auto-Update | Port, memory, variables, automatic updates |
| `backupPartAppData` | App-Daten | App data |
| `backupPartAppDataText` | Die Dateien in den Apps | The files inside the apps |
| `backupLater` | später | later |
| `restoreSub` | Aus einer Sicherungsdatei | From a backup file |
| `restoreSummary` | Sicherung von {hardware}, {date} | Backup of {hardware}, {date} |
| `restoreSteps` | Schritte beim Wiederherstellen | Steps of the restore |
| `restoreStepFile` | Datei | File |
| `restoreStepChoose` | Auswahl | Choice |
| `restoreStepDone` | Fertig | Done |
| `restoreDrop` | Sicherungsdatei hierher ziehen | Drag the backup file here |
| `restoreChoose` | Datei wählen | Choose file |
| `restoreWhat` | Was wiederherstellen? | What to restore? |
| `restoreShareCount` | Freigaben: {count}, schon vorhanden: {there} | Shares: {count}, already there: {there} |
| `restoreThenSignIn` | Danach melden Sie sich neu an. | You sign in again afterwards. |
| `restoreCancel` | Abbrechen | Cancel |
| `restoreAgain` | Fertig | Done |
| `sharesTitle` | Netzwerk-Freigaben | Network shares |
| `sharesNone` | Noch keine Freigabe verbunden. | No share connected yet. |
| `sharesOn` | Verbunden | Connected |
| `sharesOff` | Getrennt | Disconnected |
| `sharesSilent` | Server antwortet nicht | Server does not answer |
| `sharesConnect` | Verbinden | Connect |
| `sharesDisconnect` | Trennen | Disconnect |
| `sharesRemove` | Entfernen | Remove |
| `sharesRemoveAsk` | „{name}“ entfernen? Die Dateien auf dem Server bleiben. | Remove “{name}”? The files on the server stay. |
| `sharesAdd` | Freigabe verbinden | Connect a share |
| `sharesKind` | Art | Kind |
| `sharesKindSmb` | Windows-Freigabe (SMB) | Windows share (SMB) |
| `sharesKindNfs` | NFS | NFS |
| `sharesName` | Name (klein, ohne Leerzeichen) | Name (lower case, no spaces) |
| `sharesHost` | Server | Server |
| `sharesShare` | Name der Freigabe | Share name |
| `sharesPath` | Pfad auf dem Server | Path on the server |
| `sharesUser` | Benutzer (leer = Gast) | User (empty = guest) |
| `sharesPassword` | Kennwort | Password |
| `sharesWorking` | Läuft … | Working … |
| `sharesInstall` | Programm installieren | Install program |
| `sharesInstallFailed` | Die Installation hat nicht geklappt. | The installation did not work. |
| `sharesErr.shares_unavailable` | Netzwerk-Freigaben sind noch nicht verfügbar. Dafür müssen die Komponenten aktualisiert werden. | Network shares are not available yet. The components need an update. |
| `sharesErr.share_host_not_allowed` | Nur Server im eigenen Netzwerk sind erlaubt. | Only servers in your own network are allowed. |
| `sharesErr.share_unreachable` | Der Server antwortet nicht. | The server does not answer. |
| `sharesErr.share_mount_failed` | Verbinden nicht möglich. Freigabe, Benutzer und Kennwort prüfen. | Could not connect. Check share, user and password. |
| `sharesErr.share_tool_missing` | Dafür fehlt ein Programm auf der Hardware. | A program is missing on the hardware. |
| `sharesErr.share_unknown` | Diese Freigabe gibt es nicht mehr. | This share no longer exists. |
| `sharesErr.share_failed` | Das hat nicht geklappt. | That did not work. |
| `sharesErr.name_taken` | Der Name ist schon vergeben. | The name is already taken. |
| `sharesErr.name_invalid` | Name: klein, mit Buchstabe beginnen, nur Buchstaben, Ziffern und Bindestrich. | Name: lower case, start with a letter, letters, digits and hyphen only. |
| `sharesErr.bad_request` | Die Eingaben prüfen. | Check what you entered. |
| `sharesErr.volume_in_use` | Die Freigabe wird gerade benutzt. | The share is in use. |
| `sharesErr.busy` | Es läuft gerade etwas anderes. Gleich noch einmal versuchen. | Something else is running. Try again in a moment. |
| `sharesErr.os_busy` | Das System ist gerade beschäftigt. | The system is busy. |
| `sharesErr.admin_required` | Dafür ist der Verwaltungsmodus nötig. | This needs the administration mode. |
| `sharesErr.plugin_inactive` | Die Erweiterung ist ausgeschaltet. | The extension is switched off. |
| `sharesErr.capability_not_granted` | Der Erweiterung fehlt die Zustimmung für Freigaben. Bestätigen Sie sie unter „Erweiterungen“. | The extension has no approval for shares. Approve it under “Extensions”. |
| `filesErr.share_unreachable` | Der Server dieser Freigabe antwortet nicht. | The server of this share does not answer. |
| `filesTabShares` | Freigaben | Shares |
| `filesTabManager` | Datei-Manager | File manager |
| `filesActive` | Aktiv | Active |
| `filesPlace` | Ort | Place |
| `filesStorage` | Speicherort: {where} | Stored on: {where} |
| `filesOnSystem` | {kind} (Systemlaufwerk) | {kind} (system drive) |
| `filesOnSystemDrive` | Systemlaufwerk | System drive |
| `filesOnDrive` | Laufwerk {name} | Drive {name} |
| `filesDetails` | Details | Details |
| `filesDetailsOf` | Details zu {name} | Details of {name} |
| `filesDetailsClose` | Details schließen | Close details |
| `filesDetailsHint` | Das Info-Zeichen zeigt die Details eines Eintrags. | The info sign shows the details of an entry. |
| `filesActions` | Aktionen | Actions |
| `filesActionsOf` | Aktionen für {name} | Actions for {name} |
| `filesChosen` | Ausgewählter Eintrag | Chosen entry |
| `filesCurrentFolder` | Aktueller Ordner | Current folder |
| `filesCount` | Inhalt zählen | Count content |
| `filesFoot` | {n} Einträge, davon {d} Ordner | {n} entries, {d} of them folders |
| `filesFootOne` | 1 Eintrag, davon {d} Ordner | 1 entry, {d} of them folders |
| `filesFootPart` | {n} von {total} Einträgen geladen | {n} of {total} entries loaded |
| `filesViewList` | Als Liste | As a list |
| `filesViewTiles` | Als Kacheln | As tiles |
| `filesSearch` | Suchen … | Search … |
| `filesSearchBoth` | In beiden Fenstern suchen | Search in both windows |
| `filesSelect` | Auswählen | Select |
| `filesSelectDone` | Auswahl beenden | End selection |
| `filesSelectVisible` | Sichtbare auswählen | Select visible |
| `filesSelectNone` | Keine Auswahl | Nothing selected |
| `filesSelectClear` | Auswahl aufheben | Clear selection |
| `filesOpenFirst` | Öffnen Sie zuerst einen Ordner. | Open a folder first. |
| `filesFilterCount` | Filter ({n}) | Filter ({n}) |
| `filesFilterAny` | Alle | All |
| `filesFilterFolders` | Nur Ordner | Folders only |
| `filesFilterFiles` | Nur Dateien | Files only |
| `filesFilterSmall` | Bis 1 MiB | Up to 1 MiB |
| `filesFilterMedium` | 1 bis 100 MiB | 1 to 100 MiB |
| `filesFilterLarge` | Über 100 MiB | Over 100 MiB |
| `filesFilterToday` | Heute | Today |
| `filesFilterWeek` | Letzte 7 Tage | Last 7 days |
| `filesFilterOlder` | Älter | Older |
| `filesFilterReset` | Zurücksetzen | Reset |
| `filesFilterHint` | Gilt für die geöffneten Ordner in beiden Fenstern. Ordner bleiben bei Größe und Datum sichtbar. | Applies to the open folders in both windows. Folders stay visible with size and date. |
| `filesFilterPart` | Nur die geladenen Einträge sind durchsucht. | Only the loaded entries are searched. |
| `filesType.doc` | Dokument | Document |
| `filesType.image` | Bild | Image |
| `filesType.music` | Musik | Music |
| `filesType.video` | Video | Video |
| `filesType.archive` | Archiv | Archive |
| `filesType.text` | Text oder Code | Text or code |
| `filesConnected` | {n}/{total} verbunden | {n}/{total} connected |
| `filesMoreMenu` | Mehr | More |
| `filesMenuNew` | Neu | New |
| `filesMenuSelection` | Auswahl | Selection |
| `sharesIntro` | Ordner anderer Computer im eigenen Netzwerk. | Folders of other computers in your network. |
| `sharesOpenManager` | Im Datei-Manager öffnen | Open in the file manager |
| `sharesAllGood` | Alle Freigaben sind erreichbar. | All shares can be reached. |
| `filesProperties` | Eigenschaften | Properties |
| `filesUsed` | Wird von {apps} benutzt | Used by {apps} |
| `filesUsedByOne` | einer App | an app |
| `filesUsedByMany` | mehreren Apps | several apps |
| `filesUsedFolder` | Dieser Ordner wird von {apps} benutzt. Er lässt sich deshalb nicht löschen, umbenennen oder verschieben. | This folder is used by {apps}. That is why it cannot be deleted, renamed or moved. |
| `filesUsedFile` | Diese Datei wird von {apps} benutzt. Sie lässt sich deshalb nicht löschen, umbenennen oder verschieben. | This file is used by {apps}. That is why it cannot be deleted, renamed or moved. |
| `filesPropKind` | Art | Kind |
| `filesPropInside` | Inhalt | Contains |
| `filesSelectAll` | Alles auswählen | Select all |
| `filesInvert` | Auswahl umkehren | Invert selection |
| `filesFilter` | Filter | Filter |
| `filesFilterNone` | Kein Eintrag passt zu Suche und Filter. | No entry matches search and filter. |
| `filesSortName` | Nach Name sortieren | Sort by name |
| `filesSortSize` | Größe | Size |
| `filesSortTime` | Geändert | Changed |
| `filesColumnSize` | Spalte Größe | Column size |
| `filesColumnTime` | Spalte Geändert | Column changed |
| `filesSinglePane` | Nur ein Fenster | One pane only |
| `filesRefresh` | Aktualisieren | Refresh |
| `filesOtherPane` | Anderes Fenster | Other pane |
| `filesSelectFile` | Wählen Sie zuerst eine Datei. | Choose a file first. |
| `filesBySize` | Nach Größe sortieren | Sort by size |
| `filesByTime` | Nach Datum sortieren | Sort by date |
| `filesEdit` | Bearbeiten | Edit |
| `filesNewFile` | Neue Datei | New file |
| `filesLink` | Verknüpfung | Link |
| `filesLinkTarget` | Ziel der Verknüpfung | Target of the link |
| `filesPack` | Einpacken | Pack |
| `filesPackName` | Name des Archivs (.zip, .tar oder .tar.gz) | Name of the archive (.zip, .tar or .tar.gz) |
| `filesUnpack` | Auspacken | Unpack |
| `filesRights` | Rechte | Permissions |
| `filesRightRead` | Lesen | Read |
| `filesRightWrite` | Schreiben | Write |
| `filesRightRun` | Ausführen | Run |
| `filesRightOwner` | Besitzer | Owner |
| `filesRightGroup` | Gruppe | Group |
| `filesRightOthers` | Alle anderen | Everyone else |
| `filesRightNew` | Die Häkchen zeigen nicht den jetzigen Stand, sondern was neu gelten soll. | The ticks do not show the current rights but what shall apply from now. |
| `filesRightRunHint` | Ausführen erlaubt, eine Datei als Programm zu starten oder einen Ordner zu betreten. | Run allows starting a file as a program or entering a folder. |
| `filesRightRecursive` | Auch in Unterordnern | In subfolders too |
| `filesDlgApply` | Übernehmen | Apply |
| `filesSave` | Speichern | Save |
| `filesSaved` | Gespeichert. | Saved. |
| `filesSavedNoOld` | Gespeichert. Die alte Fassung wurde nicht aufgehoben. | Saved. The old version was not kept. |
| `filesEditDiscard` | Die Änderungen sind noch nicht gespeichert. | The changes are not saved yet. |
| `filesEditDiscardButton` | Verwerfen | Discard |
| `filesEditMixed` | Diese Datei mischt zwei Arten von Zeilenenden. Sie wird hier nicht bearbeitet. | This file mixes two kinds of line endings. It is not edited here. |
| `filesErr.files_archive_bomb` | Das Archiv wird beim Auspacken viel zu groß. Es wurde nicht ausgepackt. | The archive gets far too large when unpacked. It was not unpacked. |
| `filesErr.files_archive_invalid` | Das ist kein Archiv, das ausgepackt werden kann. | This is not an archive that can be unpacked. |
| `filesTrash` | Papierkorb | Trash |
| `filesTrashNoPlace` | Den Papierkorb gibt es innerhalb eines Ordners, zum Beispiel im eigenen Benutzerordner. | There is a trash inside a folder, for example in your own home folder. |
| `filesTrashNothing` | Der Papierkorb ist leer. | The trash is empty. |
| `filesTrashRestore` | Wiederherstellen | Restore |
| `filesTrashClear` | Papierkorb leeren | Empty trash |
| `filesTrashSure` | Alles im Papierkorb wird endgültig gelöscht. | Everything in the trash is deleted for good. |
| `filesTrashEmptied` | Der Papierkorb ist geleert. | The trash is empty now. |
| `filesRestored` | Wiederhergestellt: {entries}. | Restored: {entries}. |
| `filesRestoredElsewhere` | {n} davon unter anderem Namen oder Ort. | {n} of them under another name or place. |
| `filesDlgCounting` | Zähle … | Counting … |
| `filesDlgCount` | {entries} Einträge, {size} | {entries} entries, {size} |
| `filesDlgCountSkipped` | {n} Verknüpfungen oder Sonderdateien werden ausgelassen. | {n} links or special entries are left out. |
| `filesDlgToTrash` | Sie kommen zuerst in den Papierkorb. Alte Einträge dort können dabei verschwinden. | They go to the trash first. Old entries there may be removed for this. |
| `filesDlgForGood` | Sie werden endgültig gelöscht. | They are deleted for good. |
| `filesDlgPermanent` | Das passt nicht in den Papierkorb. Endgültig löschen? | This does not fit in the trash. Delete for good? |
| `filesDlgPermanentBtn` | Endgültig löschen | Delete for good |
| `filesDlgTarget` | Ziel: {place} | Target: {place} |
| `filesRunning` | Arbeite … | Working … |
| `filesProgress` | {done} von {total} Einträgen, {size} | {done} of {total} entries, {size} |
| `filesStop` | Anhalten | Stop |
| `filesFinished` | Fertig. | Done. |
| `filesFinishedCounts` | Fertig: {entries} Einträge. | Done: {entries} entries. |
| `filesFinishedTrash` | Fertig: {entries} Einträge sind im Papierkorb. | Done: {entries} entries are in the trash. |
| `filesFinishedSkipped` | {n} Einträge wurden ausgelassen. | {n} entries were left out. |
| `filesStopped` | Angehalten. Was schon getan ist, bleibt so. | Stopped. What was done stays as it is. |
| `filesErr.files_write_not_allowed` | Dieser Ordner kann hier nicht geändert werden. | This folder cannot be changed here. |
| `filesErr.files_exists` | Ein Eintrag mit diesem Namen gibt es schon. | An entry with this name exists already. |
| `filesErr.files_is_directory` | Ein Ordner kann nicht ersetzt werden. | A folder cannot be replaced. |
| `filesErr.files_owner_differs` | Die beiden Ordner gehören verschiedenen Benutzern. Kopiere stattdessen. | The two folders belong to different users. Copy instead. |
| `filesErr.files_is_mount` | Dieser Eintrag ist ein anderes Laufwerk oder eine Freigabe. Öffne ihn und ändere, was darin liegt. | This entry is another drive or share. Open it and change what is inside. |
| `filesErr.files_in_use` | Mindestens ein Eintrag wird von einer App benutzt. Er lässt sich nicht löschen, umbenennen oder verschieben. | At least one entry is used by an app. It cannot be deleted, renamed or moved. |
| `filesErr.files_invalid_target` | Dieses Ziel geht nicht. Ein Ordner kann nicht in sich selbst. | This target does not work. A folder cannot go into itself. |
| `filesErr.files_too_many` | Das ist zu viel für einen Schritt: bis zu 10.000 Einträge und 8 GiB. | That is too much for one step: up to 10,000 entries and 8 GiB. |
| `filesErr.files_changed` | Der Inhalt hat sich inzwischen geändert. Lade neu und versuche es noch einmal. | The content changed in the meantime. Reload and try again. |
| `filesErr.files_no_space` | Es ist nicht genug Platz. | There is not enough space. |
| `filesErr.files_needs_permanent` | Das passt nicht in den Papierkorb. | This does not fit in the trash. |
| `filesErr.files_would_lose` | Verschieben würde Verknüpfungen oder Sonderdateien verlieren. Stattdessen kopieren. | Moving would lose links or special files. Copy instead. |
| `filesErr.files_cancelled` | Angehalten. Was schon getan ist, bleibt so. | Stopped. What was done stays as it is. |
| `filesErr.files_write_failed` | Die Änderung hat nicht geklappt. Versuche es noch einmal. | The change did not work. Try again. |
| `filesErr.files_path_invalid` | Dieser Name oder Pfad ist nicht erlaubt. | This name or path cannot be used. |
| `filesErr.admin_required` | Ändern ist gesperrt. Schalte es zuerst frei. | Changes are locked. Unlock them first. |
| `filesErr.change_unknown` | Diese Änderung ist nicht mehr bekannt. Lade den Ordner neu. | This change is not known any more. Reload the folder. |
| `navStorage` | Speicher | Storage |
| `storagePageTitle` | Speicher | Storage |
| `stoPageLoading` | Die Speicherdaten werden gelesen … | Reading the storage data … |
| `stoPageLoadError` | Die Speicherdaten konnten nicht gelesen werden. | The storage data could not be read. |
| `stoPageLoadErrorHint` | Versuchen Sie es in einigen Sekunden erneut. | Try again in a few seconds. |
| `stoFsHeading` | Dateisysteme | File systems |
| `stoBootMedium` | Bootmedium: {medium} | Boot medium: {medium} |
| `stoFreeOf` | {free} von {total} frei | {free} of {total} free |
| `stoOtherHeading` | Weitere Einhängepunkte | Other mounts |
| `stoNone` | Keine Dateisysteme gefunden. | No file systems found. |
| `stoUsed` | Belegt | Used |
| `stoMarkBoot` | Bootmedium | Boot medium |
| `stoMarkRemovable` | Wechselmedium | Removable |
| `stoKind.memory` | Im Arbeitsspeicher | In memory |
| `stoKind.overlay` | Überlagerung | Overlay |
| `stoKind.network` | Netzwerkfreigabe | Network share |
| `stoKind.other` | Sonstige | Other |
| `stoKindNote.memory` | Der Inhalt geht beim Neustart verloren. | The content is lost on a restart. |
| `drvTabs` | Ansicht | View |
| `drvTabOverview` | Übersicht | Overview |
| `drvTabArrays` | Arrays | Arrays |
| `drvReload` | Neu laden | Reload |
| `drvReason_needs_component_set` | Laufwerke verwalten geht mit dem nächsten Update der Systemteile von Oarfish. | Managing drives comes with the next update of the system parts of Oarfish. |
| `drvReadError` | Die Laufwerke konnten nicht gelesen werden. | The drives could not be read. |
| `drvCapacity` | Nutzbarer Platz | Usable space |
| `drvArraysCount` | {count} aktiv | {count} active |
| `drvArraysNone` | Keins | None |
| `drvSmartAll` | Alle gesund | All healthy |
| `drvSmartOne` | 1 auffällig | 1 warning |
| `drvSmartMany` | {count} auffällig | {count} warnings |
| `drvSmartNone` | Keine Werte | No values |
| `drvSmartInstall` | SMART-Unterstützung installieren | Install SMART support |
| `drvRaidInstall` | RAID-Unterstützung installieren | Install RAID support |
| `drvRaidUnsupported` | Dieses System kann keine Arrays anlegen. | This system cannot create arrays. |
| `drvActive` | Aktive Laufwerke | Active drives |
| `drvActiveNone` | Keine aktiven Laufwerke. | No active drives. |
| `drvSingles` | Einzeln | Single |
| `drvFree` | Verfügbar | Available |
| `drvFreeNone` | Kein freies Laufwerk. | No free drive. |
| `drvSystem` | System & Boot | System & boot |
| `drvOff` | Nicht verfügbar | Not available |
| `drvMore` | {count} weitere Laufwerke werden nicht angezeigt. | {count} more drives are not shown. |
| `drvLocked` | Geschützt | Protected |
| `drvNewArray` | Neues Array | New array |
| `drvManageArray` | Array verwalten | Manage array |
| `drvArraysEmpty` | Kein Array. | No array. |
| `drvInArray` | Im Array · {name} | In array · {name} |
| `drvState.system` | Bootmedium | Boot medium |
| `drvState.empty` | Leer | Empty |
| `drvState.available` | Nicht eingehängt | Not mounted |
| `drvState.other` | Belegt | Occupied |
| `drvState.mounted` | Eingehängt | Mounted |
| `drvState.array` | Im Array | In array |
| `drvState.busy` | In Benutzung | In use |
| `drvState.failed` | Nicht verfügbar | Not available |
| `drvReason.held` | Wird vom System benutzt | Used by the system |
| `drvReason.no_medium` | Kein Medium | No medium |
| `drvReason.read_only` | Schreibgeschützt | Write-protected |
| `drvReason.unreadable` | Nicht lesbar | Not readable |
| `drvReason.system_unknown` | Systemlaufwerk nicht erkannt | System drive not recognised |
| `drvKind.nvme` | NVME | NVME |
| `drvKind.sata` | SATA | SATA |
| `drvKind.usb` | USB | USB |
| `drvKind.sd` | SD-Karte | SD card |
| `drvKind.emmc` | eMMC | eMMC |
| `drvKind.virtual` | Virtuell | Virtual |
| `drvKind.unknown` | Laufwerk | Drive |
| `drvFs.ext4` | ext4 | ext4 |
| `drvFs.exfat` | exFAT | exFAT |
| `drvFs.vfat` | FAT | FAT |
| `drvFs.ntfs` | NTFS | NTFS |
| `drvFs.btrfs` | Btrfs | Btrfs |
| `drvFs.xfs` | XFS | XFS |
| `drvFsChoice.ext4` | ext4 (empfohlen) | ext4 (recommended) |
| `drvFsChoice.exfat` | exFAT · für Windows und Mac | exFAT · for Windows and Mac |
| `drvFsChoice.btrfs` | Btrfs · mit Prüfsummen | Btrfs · with checksums |
| `drvFsChoice.xfs` | XFS · für große Dateien | XFS · for large files |
| `drvContent.gpt` | Partitionstabelle | Partition table |
| `drvContent.dos` | Partitionstabelle | Partition table |
| `drvContent.linux_raid_member` | Teil eines Arrays | Part of an array |
| `drvContent.unknown` | Unbekannter Inhalt | Unknown content |
| `drvQuoted` | „{label}“ | “{label}” |
| `drvArrayOk` | Synchron | In sync |
| `drvArraySync` | Abgleich | Syncing |
| `drvArrayRebuild` | Wird aufgebaut | Rebuilding |
| `drvArrayDegraded` | Laufwerk fehlt | Drive missing |
| `drvArrayOff` | Nicht aktiv | Not active |
| `drvArrayBroken` | Nicht lesbar | Not readable |
| `drvBrokenTitle` | „{name}“ ist nicht lesbar | “{name}” cannot be read |
| `drvBrokenSilent` | Mehrere Laufwerke antworten seit {time} nicht mehr: {drives}. Fallen sie gleichzeitig aus, liegt es meist am Anschluss oder am Strom. | Several drives stopped answering at {time}: {drives}. When they fail together, the connection or the power is the usual cause. |
| `drvBrokenText` | Das System kann das Array nicht mehr lesen. | The system can no longer read the array. |
| `drvMissingTitle` | „{name}“: ein Laufwerk fehlt | “{name}”: a drive is missing |
| `drvMissingText` | Die Daten sind noch lesbar. Fällt noch ein Laufwerk aus, sind sie verloren. | The data can still be read. If another drive fails, it is lost. |
| `drvSilentTitle` | {drive} antwortet nicht | {drive} does not answer |
| `drvSilent` | {drive} antwortet seit {time} nicht mehr. | {drive} stopped answering at {time}. |
| `drvAwayTitle` | {drive} war kurz weg | {drive} was gone for a moment |
| `drvAwayText` | Das Laufwerk hat um {time} nicht geantwortet. Jetzt antwortet es wieder. | The drive did not answer at {time}. It answers again now. |
| `drvIoTitle` | Fehler beim Zugriff auf {drive} | Errors on {drive} |
| `drvIoText` | Das System konnte Daten nicht lesen oder schreiben, zuerst um {time}. | The system could not read or write data, first at {time}. |
| `drvTodo` | Das ist zu tun | What to do |
| `drvCheckConnection` | Prüfen Sie die Verbindung der Laufwerke. | Check how the drives are connected. |
| `drvStepPower` | Fahren Sie die Hardware herunter und trennen Sie sie eine Minute vom Strom. | Shut down the hardware and unplug its power for one minute. |
| `drvStepPlug` | Stecken Sie Laufwerke, Adapter und Kabel neu fest. | Reseat the drives, the adapter and the cables. |
| `drvStepStart` | Schalten Sie wieder ein und öffnen Sie diese Seite. Kommt der Fehler wieder, tauschen Sie Kabel, Adapter oder Netzteil. | Switch it on again and open this page. If the error returns, replace the cable, the adapter or the power supply. |
| `drvStepBackup` | Sichern Sie jetzt die Daten. | Back up the data now. |
| `drvStepReplace` | Fehlt das Laufwerk danach noch, ersetzen Sie es. | If the drive is still missing afterwards, replace it. |
| `drvStepCheckPlug` | Prüfen Sie Kabel, Adapter und Netzteil. | Check the cable, the adapter and the power supply. |
| `drvStepReplaceIfAgain` | Kommt der Fehler wieder, ersetzen Sie das Laufwerk. | If the error returns, replace the drive. |
| `drvLog` | Log anzeigen ({count}) | Show log ({count}) |
| `drvLogLabel` | Log des Systems | System log |
| `drvAlertFold` | Einzelheiten | Details |
| `drvAlertClose` | Hinweis schließen | Close this alert |
| `drvArrayUse` | {used} von {total} belegt · {percent} | {used} of {total} used · {percent} |
| `drvUsed` | Belegt | Used |
| `drvFreeSpace` | Frei | Free |
| `drvSize` | Größe | Size |
| `drvMembers` | Laufwerke | Drives |
| `drvSmartOk` | SMART in Ordnung | SMART OK |
| `drvSmartWarning` | SMART auffällig | SMART warning |
| `drvMenu` | Aktionen für {name} | Actions for {name} |
| `drvDetails` | Details | Details |
| `drvMount` | Einhängen | Mount |
| `drvUnmount` | Aushängen | Unmount |
| `drvFormat` | Formatieren | Format |
| `drvReplace` | Laufwerk ersetzen | Replace drive |
| `drvDissolve` | Array auflösen | Dissolve array |
| `drvReformat` | Neu formatieren | Format again |
| `drvCheck` | Prüfen | Check |
| `drvCheckStop` | Prüfung stoppen | Stop check |
| `drvArrayCheck` | Wird geprüft | Checking |
| `drvLastCheck` | Letzte Prüfung | Last check |
| `drvCheckNone` | Seit dem Neustart keine | None since the restart |
| `drvCheckClean` | {date} · keine Abweichungen | {date} · no differences |
| `drvCheckFound` | {date} · {count} Abweichungen | {date} · {count} differences |
| `drvCheckStopped` | {date} · abgebrochen | {date} · stopped |
| `drvPhase.checking` | Prüfung startet | Starting the check |
| `drvPhase.stopping` | Prüfung wird gestoppt | Stopping the check |
| `drvModel` | Modell | Model |
| `drvKindLabel` | Anschluss | Connection |
| `drvContentLabel` | Inhalt | Content |
| `drvNothing` | Leer | Empty |
| `drvMountPoint` | Eingehängt unter | Mounted at |
| `drvReadOnly` | nur lesen | read-only |
| `drvTemperature` | Temperatur | Temperature |
| `drvSpare` | Reserve | Spare |
| `drvWritten` | Geschrieben | Written |
| `drvHours` | Betriebsstunden | Operating hours |
| `drvStarts` | Starts | Starts |
| `drvUnsafe` | Unsauber ausgeschaltet | Unsafe power-offs |
| `drvMediaErrors` | Lesefehler | Media errors |
| `drvClose` | Schließen | Close |
| `drvName` | Name | Name |
| `drvNameDefault` | daten | data |
| `drvNameInvalid` | Bis zu 11 Zeichen: a bis z und 0 bis 9, am Anfang ein Buchstabe. | Up to 11 characters: a to z and 0 to 9, starting with a letter. |
| `drvFileSystem` | Dateisystem | File system |
| `drvVolume` | Dateisystem auf dem Laufwerk | File system on the drive |
| `drvFormatWarning` | Alle Daten auf dem Laufwerk werden gelöscht. | All data on the drive will be deleted. |
| `drvArrayWarning` | Alle Daten auf diesen Laufwerken werden gelöscht. | All data on these drives will be deleted. |
| `drvDissolveWarning` | Alle Daten im Array werden gelöscht. | All data in the array will be deleted. |
| `drvErase` | Daten löschen | Delete data |
| `drvNoBackup` | Ersetzt kein Backup. | Does not replace a backup. |
| `drvNoOwner` | Kein eindeutiges Benutzerkonto gefunden: Dateien kann hier nur lesen. | No single user account found: Files can only read here. |
| `drvArraySize` | RAID 1 · {size} | RAID 1 · {size} |
| `drvPickTwo` | Wählen Sie mindestens zwei Laufwerke. | Choose at least two drives. |
| `drvPickOne` | Kein passendes Laufwerk frei. | No suitable drive is free. |
| `drvNewDrive` | Neues Laufwerk | New drive |
| `drvCreate` | Array anlegen | Create array |
| `drvInstall` | Installieren | Install |
| `drvInstallRaid` | Installiert das Paket mdadm aus den Quellen des Systems. | Installs the package mdadm from the sources of the system. |
| `drvInstallSmart` | Installiert das Paket smartmontools aus den Quellen des Systems. | Installs the package smartmontools from the sources of the system. |
| `drvStarting` | Wird gestartet … | Starting … |
| `drvStep` | Schritt {step} von {steps} | Step {step} of {steps} |
| `drvDone` | Fertig. | Done. |
| `drvLost` | Der Ausgang ist nicht bekannt. Die Laufwerke wurden neu gelesen. | The outcome is not known. The drives were read again. |
| `drvPhase.mounting` | Wird eingehängt | Mounting |
| `drvPhase.unmounting` | Wird ausgehängt | Unmounting |
| `drvPhase.dissolving` | Array wird aufgelöst | Dissolving the array |
| `drvPhase.installing` | Wird installiert | Installing |
| `drvPhase.preparing` | Laufwerk wird vorbereitet | Preparing the drive |
| `drvPhase.formatting` | Wird formatiert | Formatting |
| `drvPhase.creating` | Array wird angelegt | Creating the array |
| `drvPhase.adding` | Laufwerk wird hinzugefügt | Adding the drive |
| `drvErr.drive_unknown` | Dieses Laufwerk gibt es nicht mehr. | This drive no longer exists. |
| `drvErr.drive_changed` | Das Laufwerk hat sich geändert. Prüfen Sie es und versuchen Sie es erneut. | The drive has changed. Check it and try again. |
| `drvErr.drive_system` | Das ist das Systemlaufwerk. Es ist geschützt. | This is the system drive. It is protected. |
| `drvErr.drive_busy` | Das Laufwerk ist in Benutzung. | The drive is in use. |
| `drvErr.drive_not_empty` | Auf dem Laufwerk sind Daten. | There is data on the drive. |
| `drvErr.drive_too_small` | Das Laufwerk ist zu klein. | The drive is too small. |
| `drvErr.name_invalid` | Bis zu 11 Zeichen: a bis z und 0 bis 9, am Anfang ein Buchstabe. | Up to 11 characters: a to z and 0 to 9, starting with a letter. |
| `drvErr.name_taken` | Diesen Namen gibt es schon. | This name already exists. |
| `drvErr.filesystem_unsupported` | Dieses System unterstützt das Dateisystem nicht. | This system does not support the file system. |
| `drvErr.volume_in_use` | Es sind noch Dateien geöffnet. | Files are still open. |
| `drvErr.array_unsupported` | Dieses System kann keine Arrays anlegen. | This system cannot create arrays. |
| `drvErr.array_too_small` | Das Array braucht mehr Laufwerke. | The array needs more drives. |
| `drvErr.storage_failed` | Das hat nicht geklappt. Prüfen Sie das Laufwerk. | That did not work. Check the drive. |
| `drvErr.already_in_state` | Das ist bereits so. | It is already like that. |
| `drvErr.busy` | Es läuft bereits ein anderer Vorgang. | Another operation is already running. |
| `drvErr.os_busy` | Das System installiert gerade Pakete. Versuchen Sie es später erneut. | The system is installing packages. Try again later. |
| `drvErr.unavailable` | Die Laufwerke können gerade nicht verwaltet werden. | The drives cannot be managed right now. |
| `drvErr.partial` | Der Vorgang wurde nur zum Teil fertig. Prüfen Sie das Laufwerk. | The operation finished only in part. Check the drive. |
| `drvErr.not_enough_space` | Auf dem Systemlaufwerk ist nicht genug Platz. | There is not enough space on the system drive. |
| `drvErr.source_unreachable` | Die Paketquellen sind nicht erreichbar. | The package sources cannot be reached. |
| `drvErr.package_source_unknown` | Das Paket gibt es in den Quellen des Systems nicht. | The sources of the system do not have the package. |
| `drvErr.package_install_failed` | Die Installation ist fehlgeschlagen. | The installation failed. |
| `netHeading` | Netzwerk | Network |
| `netNone` | Keine Netzwerkschnittstellen gefunden. | No network interfaces found. |
| `netInterface` | Schnittstelle | Interface |
| `netAddress` | IP-Adresse | IP address |
| `netMesh` | Mesh-VPN | Mesh VPN |
| `netMeshAddress` | IP im Mesh | Mesh IP |
| `netMeshActive` | Aktiv | Active |
| `netNoAddress` | Keine Adresse | No address |
| `netRx` | Empfang | Receive |
| `netTx` | Senden | Send |
| `netSpeed` | Geschwindigkeit | Speed |
| `netTotals` | Übertragen seit dem Start | Transferred since boot |
| `netRateWaiting` | wird ermittelt … | measuring … |
| `netKind` | Art | Type |
| `netRoutingHeading` | Standardroute und DNS | Default route and DNS |
| `netRouteIPv4` | Standardroute IPv4 | Default route IPv4 |
| `netRouteIPv6` | Standardroute IPv6 | Default route IPv6 |
| `netRouteVia` | {gateway} über {interface} | {gateway} via {interface} |
| `netRouteDirect` | direkt über {interface} | directly via {interface} |
| `netRouteHidden` | Router über {interface} | router via {interface} |
| `netRouteNone` | Keine | None |
| `netDns` | DNS-Server | DNS servers |
| `netDnsNone` | Keiner eingetragen | None configured |
| `netDnsLocalServer` | {address} (lokal) | {address} (local) |
| `netDnsLocal` | lokal heißt: ein Resolver auf der Hardware, die Server dahinter sind hier nicht sichtbar | local means a resolver on the hardware; the servers behind it are not visible here |
| `netPageLink` | Details auf der Seite Netzwerk | Details on the Network page |
| `stoPageLink` | Details auf der Seite Speicher | Details on the Storage page |
| `dashDriveSystem` | Systemlaufwerk | System drive |
| `dashDrivePick` | Laufwerk für diese Karte wählen | Choose the drive for this card |
| `dashDriveTitle` | Angezeigtes Laufwerk | Drive shown |
| `dashDriveSave` | Speichern | Save |
| `navNetwork` | Netzwerk | Network |
| `networkTitle` | Netzwerk | Network |
| `netPageInterfaces` | Schnittstellen | Interfaces |
| `netTraffic` | Datenverkehr | Traffic |
| `netUpCount` | Verbundene Schnittstellen: {count} | Connected interfaces: {count} |
| `netRateNow` | Aktuell | Now |
| `netPageLoading` | Die Netzwerkdaten werden gelesen … | Reading the network data … |
| `netPageLoadError` | Die Netzwerkdaten konnten nicht gelesen werden. | The network data could not be read. |
| `netPageLoadErrorHint` | Versuchen Sie es in einigen Sekunden erneut. | Try again in a few seconds. |
| `netHome` | Heimnetz | Home network |
| `netHomeVia` | über {name} | via {name} |
| `netGateway` | Gateway | Gateway |
| `netCopy` | Kopieren | Copy |
| `netCopied` | Kopiert | Copied |
| `netCopyLabel` | {address} kopieren | Copy {address} |
| `netRemote` | Mesh-VPN | Mesh VPN |
| `netRemoteNone` | Kein Mesh-VPN eingerichtet. | No mesh VPN set up. |
| `netRemoteAdd` | Erweiterungen ansehen | See extensions |
| `netRemoteDetails` | Verwalten | Manage |
| `netRemoteAddress` | Adresse | Address |
| `remoteState.not_installed` | Nicht installiert | Not installed |
| `remoteState.stopped` | Getrennt | Disconnected |
| `remoteState.needs_login` | Anmeldung nötig | Sign-in needed |
| `remoteState.connecting` | Verbindet | Connecting |
| `remoteState.connected` | Verbunden | Connected |
| `remoteState.error` | Fehler | Error |
| `remoteState.foreign` | Bereits vorhanden | Already present |
| `remoteState.unreadable` | Nicht lesbar | Not readable |
| `netRxTotal` | Empfangen seit dem Start | Received since start |
| `netTxTotal` | Gesendet seit dem Start | Sent since start |
| `netState` | Zustand | State |
| `netIPv4` | IPv4-Adresse | IPv4 address |
| `netIPv6` | IPv6-Adressen | IPv6 addresses |
| `netRates` | Empfang / Senden | Receive / send |
| `netTotalsShort` | Seit dem Start | Since start |
| `netAdvanced` | Erweitert | Advanced |
| `netDnsIPv6` | DNS-Server IPv6 | DNS servers IPv6 |
| `netManage` | Verwaltung | Management |
| `netSignal` | Signal | Signal |
| `netSsid` | WLAN-Name | Wi-Fi name |
| `netSignalValue` | {level} dBm, Linkqualität {quality} | {level} dBm, link quality {quality} |
| `netSignalLevel` | {level} dBm | {level} dBm |
| `netSignalQuality` | Linkqualität {quality} | link quality {quality} |
| `netSignalWord.good` | gut | good |
| `netSignalWord.fair` | mittel | fair |
| `netSignalWord.weak` | schwach | weak |
| `linkState.up` | Verbunden | Connected |
| `linkState.down` | Kein Link | No link |
| `linkState.unknown` | Unbekannt | Unknown |
| `linkState.dormant` | Wartet | Waiting |
| `linkState.lowerlayerdown` | Kein Link | No link |
| `linkState.notpresent` | Nicht vorhanden | Not present |
| `linkState.testing` | Wird geprüft | Testing |
| `netKind.ethernet` | Ethernet | Ethernet |
| `netKind.wifi` | WLAN | Wi-Fi |
| `netKind.other` | Sonstige | Other |
| `sparkCpu` | CPU-Auslastung der letzten Minuten, zuletzt {value} | CPU usage over the last minutes, now {value} |
| `sparkMemory` | Belegter Arbeitsspeicher der letzten Minuten, zuletzt {value} | Memory in use over the last minutes, now {value} |
| `sparkNoData` | Noch kein Verlauf | No history yet |
| `deviceLoading` | Hardwareinformationen werden geladen … | Loading hardware information … |
| `deviceError` | Die Hardwareinformationen konnten nicht geladen werden. | The hardware information could not be loaded. |
| `deviceErrorHint` | Prüfen Sie, ob Oarfish auf der Hardware läuft, und laden Sie die Seite noch einmal. | Check that Oarfish is running on the hardware, then reload the page. |
| `deviceReload` | Erneut laden | Reload |
| `diagHeading` | Diagnose | Diagnostics |
| `diagChecks` | {available} von {total} Prüfungen ok | {available} of {total} checks ok |
| `diagPorts` | Ports offen: {count} | Open ports: {count} |
| `diagChecksHeading` | Prüfungen | Checks |
| `diagSystemHeading` | Netzwerk und System | Network and system |
| `diagSoftwareHeading` | Software | Software |
| `diagPort` | Port | Port |
| `diagScope` | Erreichbar von | Reachable from |
| `diagOwner` | Programm | Program |
| `hostLoading` | Die Angaben zum Host werden gelesen … | Reading the host information … |
| `hostError` | Die Angaben zum Host konnten nicht geladen werden. | The host information could not be loaded. |
| `hostReload` | Angaben zum Host neu laden | Reload the host information |
| `hostUnknown` | Nicht lesbar | Could not be read |
| `hostNone` | Keine gefunden | None found |
| `hostTruncated` | Es gibt mehr Einträge, als hier gezeigt werden. | There are more entries than shown here. |
| `hostNamed` | {name} ({state}) | {name} ({state}) |
| `hostIface` | {name} ({kind}) | {name} ({kind}) |
| `hostPortsCount` | {count} offen | {count} open |
| `hostRouteVia` | {family} über {iface} | {family} through {iface} |
| `hostRouteNone` | {family}: keine | {family}: none |
| `hostRouteUnknown` | {family}: nicht lesbar | {family}: could not be read |
| `fieldCpu` | CPU | CPU |
| `cpuLast` | Last | Load |
| `cpuPeriods` | (1 / 5 / 15 Min.) | (1 / 5 / 15 min) |
| `coreName` | Kern {n} | Core {n} |
| `memUsedPercent` | {percent} belegt | {percent} in use |
| `memCache` | Cache | Cache |
| `tempNormal` | im Normalbereich | normal range |
| `tempHigh` | erhöht | high |
| `boardAlt` | Zeichnung: {name} | Drawing: {name} |
| `procHeading` | Top-Prozesse | Top processes |
| `procName` | Prozess | Process |
| `procCpu` | CPU | CPU |
| `procRam` | Belegt | Memory |
| `procNone` | Nicht verfügbar | Not available |
| `ioHeading` | Laufwerke | Drives |
| `ioRead` | ↓ lesen | ↓ read |
| `ioWrite` | ↑ schreiben | ↑ write |
| `ioLoad` | Last | Load |
| `ioRequests` | Zugriffe seit dem Start | Requests since start |
| `ioLatency` | Antwortzeit im Mittel | Mean response time |
| `ioMs` | {value} ms | {value} ms |
| `installed` | Installiert | Installed |
| `hardwareHeading` | Hardware | Hardware |
| `fieldModel` | Modell | Model |
| `boardHeading` | Board und Betriebssystem | Board and operating system |
| `coolingHeading` | Temperaturen und Lüfter | Temperatures and fan |
| `powerSupplyHeading` | Strom und Uhr | Power and clock |
| `sensorRp1` | RP1-Chip | RP1 chip |
| `sensorNvme` | NVME {n} | NVME {n} |
| `fanLabel` | Lüfter | Fan |
| `fanStopped` | Steht | Stopped |
| `fanRpm` | {rpm} U/min | {rpm} rpm |
| `fanStartsAt` | schaltet bei {temperature} ein | switches on at {temperature} |
| `psuLabel` | Netzteil | Power supply |
| `psuAmps` | {amps} A erkannt | {amps} A detected |
| `psuWeak` | Für volle Leistung sind {amps} A nötig | Full power needs {amps} A |
| `undervoltageLabel` | Unterspannung | Undervoltage |
| `undervoltageYes` | Erkannt | Detected |
| `undervoltageNo` | Keine | None |
| `clockBatteryLabel` | Uhr-Batterie | Clock battery |
| `clockBatteryNone` | Nicht angeschlossen | Not connected |
| `loadNowHeading` | Auslastung jetzt | Load now |
| `ofTotal` | von {total} | of {total} |
| `fieldVendor` | Hersteller | Vendor |
| `fieldSoc` | SoC | SoC |
| `fieldArch` | Architektur | Architecture |
| `fieldRevision` | Revisionscode | Revision code |
| `fieldMemory` | Arbeitsspeicher | Memory |
| `memUsableNote` | {usable} nutzbar | {usable} usable |
| `limitationMemoryInstalled` | {installed} Arbeitsspeicher | {installed} of memory |
| `osHeading` | Betriebssystem | Operating system |
| `fieldOs` | System | System |
| `fieldOsAdapter` | Erkannt als | Recognised as |
| `fieldKernel` | Kernel | Kernel |
| `fieldProfile` | Profil | Profile |
| `fieldMatchedBy` | Profil erkannt über | Profile found by |
| `limitationsHeading` | Bekannte Einschränkungen | Known limitations |
| `fieldCpuTemp` | Temperatur | Temperature |
| `fieldBootMedium` | Bootmedium | Boot medium |
| `capAvailable` | Verfügbar | Available |
| `capUnavailable` | Nicht verfügbar | Not available |
| `tier.verified` | Verifiziert | Verified |
| `tier.compatible` | Kompatibel | Compatible |
| `tier.community` | Community | Community |
| `tier.experimental` | Experimentell | Experimental |
| `tier.generic` | Generisch | Generic |
| `tier.unsupported` | Nicht unterstützt | Unsupported |
| `navAbout` | Über Oarfish | About Oarfish |
| `aboutTagline` | GUI-first App- und Container-Management für SBCs. | GUI-first app and container management for SBCs. |
| `aboutNews` | Was ist neu | What’s new |
| `aboutNewsLoading` | Wird geladen … | Loading … |
| `aboutNewsClose` | Schließen | Close |
| `aboutSource` | Quellcode | Source code |
| `aboutDocs` | Dokumentation | Documentation |
| `aboutReport` | Fehler melden | Report a problem |
| `aboutParts` | Open-Source-Bausteine | Open-source components |
| `aboutNotices` | Lizenztexte | Licence texts |
| `navAccount` | Konto | Account |
| `accountTitle` | Konto | Account |
| `userMenuLabel` | Benutzermenü | User menu |
| `logout` | Abmelden | Sign out |
| `sessionLoading` | Sitzung wird geprüft … | Checking the session … |
| `sessionError` | Oarfish ist nicht erreichbar. | Oarfish cannot be reached. |
| `setupTitle` | Oarfish einrichten | Set up Oarfish |
| `setupIntro` | Legen Sie das Administratorkonto an. | Create the administrator account. |
| `setupTokenLabel` | Einrichtungscode | Setup code |
| `setupTokenHelp` | Auf der Hardware mit diesem Befehl anzeigen: | Show it on the hardware with this command: |
| `setupTokenCommand` | sudo cat /var/lib/oarfish/setup-token | sudo cat /var/lib/oarfish/setup-token |
| `usernameLabel` | Benutzername | User name |
| `usernameHelp` | 1 bis 32 Zeichen: Kleinbuchstaben, Ziffern, Punkt, Bindestrich und Unterstrich. | 1 to 32 characters: lower-case letters, digits, dot, hyphen and underscore. |
| `passwordLabel` | Passwort | Password |
| `newPasswordHelp` | Mindestens 12 Zeichen. Mehrere Wörter sind leicht zu merken. | At least 12 characters. Several words are easy to remember. |
| `passwordRepeatLabel` | Passwort wiederholen | Repeat the password |
| `setupSubmit` | Konto anlegen | Create account |
| `setupWorking` | Konto wird angelegt … | Creating the account … |
| `onbStepsLabel` | Schritte | Steps |
| `onbStepAccount` | Konto | Account |
| `onbStepAccess` | Erreichbarkeit | Access |
| `onbStepDevice` | Hardware | Hardware |
| `onbStepPlugins` | Erweiterungen | Extensions |
| `onbStepDone` | Fertig | Done |
| `onbLanOn` | Im lokalen Netz erreichbar unter: | Reachable in the local network at: |
| `onbLanOnNoAddress` | Der Zugriff im lokalen Netz ist eingeschaltet, aber keine Adresse ist aktiv. | Access in the local network is on, but no address is active. |
| `onbLanOff` | Oarfish ist nur auf dieser Hardware erreichbar. | Oarfish is reachable on this hardware only. |
| `onbSettingsLink` | Ändern auf der Seite Netzwerk | Change on the Network page |
| `onbDeviceName` | Hostname | Host name |
| `onbModel` | Modell | Model |
| `onbOs` | Betriebssystem | Operating system |
| `onbSupport` | Unterstützung | Support |
| `onbGeneric` | Generischer Modus: Es gibt nur die sicheren Standardfunktionen. | Generic mode: only the safe standard functions are offered. |
| `onbHardwareLink` | Details unter Hardware | Details under Hardware |
| `onbPluginsLink` | Zu den Erweiterungen | Go to Extensions |
| `onbDoneTitle` | Oarfish ist eingerichtet | Oarfish is set up |
| `onbToDashboard` | Zum Dashboard | Go to Dashboard |
| `onbBack` | Zurück | Back |
| `onbNext` | Weiter | Next |
| `onbNextNoUser` | Ohne Verknüpfung weiter | Go on without a link |
| `onbUserLater` | Ohne Verknüpfung bleibt alles, wie es ist. Sie können das später auf der Seite Konto nachholen. | Without a link everything stays as it is. You can do this later on the page Account. |
| `onbSkip` | Einrichtung beenden | End the setup |
| `onbLoading` | Wird geladen … | Loading … |
| `onbError` | Diese Angaben sind gerade nicht lesbar. | This information cannot be read right now. |
| `loginTitle` | Anmelden | Sign in |
| `loginIntro` | Melden Sie sich mit dem Administratorkonto an. | Sign in with the administrator account. |
| `loginSubmit` | Anmelden | Sign in |
| `loginWorking` | Anmeldung läuft … | Signing in … |
| `loginExpired` | Die Sitzung ist beendet. Melden Sie sich erneut an. | The session has ended. Sign in again. |
| `loginLoggedOut` | Sie sind abgemeldet. | You are signed out. |
| `accountSignedInAs` | Angemeldet als {user}. | Signed in as {user}. |
| `accProfileSince` | Anmeldename {user} · Administrator · Konto seit {date} | Sign-in name {user} · Administrator · account since {date} |
| `accRename` | Konto benennen | Name the account |
| `accNameLabel` | Name des Kontos | Account name |
| `accNameHelp` | Wird oben rechts angezeigt. Zum Anmelden bleibt der Anmeldename. | Shown at the top right. Signing in still uses the sign-in name. |
| `accSave` | Speichern | Save |
| `accCancel` | Abbrechen | Cancel |
| `accSaveFailed` | Das wurde nicht gespeichert. Versuchen Sie es erneut. | That was not saved. Try again. |
| `accSignIn` | Anmeldung | Sign-in |
| `accTwoFactor` | Zwei-Faktor | Two-factor |
| `accActivityMore` | Alle anzeigen | Show all |
| `accActivityLess` | Weniger anzeigen | Show fewer |
| `accPassword` | Passwort | Password |
| `accAdmin` | Admin-Modus | Admin mode |
| `accAdminOn` | an, noch {min} Min. | on, {min} min left |
| `accAdminOff` | aus | off |
| `accAdminOnSession` | an, bis zum Abmelden | on, until sign-out |
| `accBrowsers` | Angemeldete Browser | Signed-in browsers |
| `accThisBrowser` | Dieser Browser | This browser |
| `accBrowser` | Anderer Browser | Another browser |
| `accVia.local` | über diese Hardware oder ssh | from the hardware or over ssh |
| `accVia.lan` | im Heimnetz | on the home network |
| `accVia.tailnet` | über Mesh-VPN | over Mesh VPN |
| `accLastSeen` | zuletzt {time} | last seen {time} |
| `accEnd` | Abmelden | Sign out |
| `accEndOthers` | Alle anderen abmelden | Sign out all others |
| `accFiles` | Dateien | Files |
| `accStartFolder` | Startordner | Start folder |
| `accStartFolderHelp` | Hier öffnet der Dateimanager. | The file manager opens here. |
| `accStartNone` | Übersicht aller Ordner | Overview of all folders |
| `accActivity` | Letzte Aktivität | Recent activity |
| `accActivityNone` | Noch nichts verzeichnet. | Nothing recorded yet. |
| `accFailedMark` | nicht erfolgreich | not successful |
| `accTimes` | {count}-mal | {count} times |
| `accAct.setup_completed` | Konto angelegt | Account created |
| `accAct.login_succeeded` | Angemeldet | Signed in |
| `accAct.login_failed` | Anmeldung fehlgeschlagen | Sign-in failed |
| `accAct.logout` | Abgemeldet | Signed out |
| `accAct.password_changed` | Passwort geändert | Password changed |
| `accAct.password_change_failed` | Passwort ändern fehlgeschlagen | Password change failed |
| `accAct.profile_changed` | Konto geändert | Account changed |
| `accAct.session_ended` | Anderen Browser abgemeldet | Signed another browser out |
| `accAct.admin_opened` | Admin-Modus eingeschaltet | Admin mode turned on |
| `accAct.admin_failed` | Admin-Modus nicht geöffnet | Admin mode not opened |
| `accAct.service_start` | Dienst gestartet | Service started |
| `accAct.service_stop` | Dienst gestoppt | Service stopped |
| `accAct.service_restart` | Dienst neu gestartet | Service restarted |
| `accAct.system_reboot` | Neustart | Restart |
| `accAct.system_poweroff` | Heruntergefahren | Shutdown |
| `accAct.setting_changed` | Einstellung geändert | Setting changed |
| `accAct.update_started` | Update gestartet | Update started |
| `accStartOwn` | Eigener Ordner | Own folder |
| `onbStepUser` | Lokaler Benutzer | Local user |
| `huTitle` | Lokaler Benutzer | Local user |
| `huIntro` | Ihr Konto gilt nur für Oarfish. Sie können es mit einem lokalen Benutzer verknüpfen: Der Dateimanager startet dann in dessen Ordner, und auf der Seite Konto verwalten Sie dessen SSH-Schlüssel. | Your account is only for Oarfish. You can link it to a local user. The file manager then starts in that user’s folder, and the page Account manages that user’s SSH keys. |
| `huUseExisting` | Vorhandenen lokalen Benutzer verknüpfen | Link an existing local user |
| `huUseExistingHelp` | Passt, wenn Sie sich schon per SSH anmelden. Ordner, Dateien und Schlüssel bleiben, wie sie sind. | Fits if you already sign in with SSH. The folder, files and keys stay as they are. |
| `huCreateNew` | Neuen lokalen Benutzer anlegen | Make a new local user |
| `huCreateNewHelp` | Passt, wenn Sie Ihre Dateien getrennt halten wollen. Eigener leerer Ordner, keine Systemrechte, kein Passwort. | Fits if you want to keep your files separate. An empty folder of its own, no system rights, no password. |
| `huNoUsers` | Es gibt keinen passenden Benutzer. | There is no suitable user. |
| `huUser` | Benutzer | User |
| `huNewName` | Name des neuen Benutzers | Name of the new user |
| `huNewNameHelp` | Kleinbuchstaben, Ziffern und Bindestrich. | Lower-case letters, digits and hyphen. |
| `huLink` | Verwenden | Use |
| `huCreate` | Anlegen | Create |
| `huWorking` | Einen Moment … | One moment … |
| `huLinked` | Verknüpft mit {name}. | Linked with {name}. |
| `huMadeShort` | von Oarfish angelegt | made by Oarfish |
| `huOpenFolder` | Ordner öffnen | Open folder |
| `huUnlink` | Verknüpfung lösen | Remove link |
| `huUnlinkYes` | Lösen | Remove |
| `huUnlinkAsk` | Benutzer, Ordner und SSH-Schlüssel bleiben erhalten. | The user, the folder and the SSH keys stay. |
| `huNeedsSet` | Dafür fehlt noch ein Update der Komponenten. | This needs an update of the components first. |
| `huUnavailable` | Das ist gerade nicht verfügbar. | This is not available right now. |
| `huErr.account_name_invalid` | Dieser Name geht nicht. Erlaubt sind Kleinbuchstaben, Ziffern und Bindestrich, am Anfang ein Buchstabe. | This name does not work. Use lower-case letters, digits and hyphen, starting with a letter. |
| `huErr.account_name_taken` | Diesen Namen gibt es schon. | This name already exists. |
| `huErr.account_user_unknown` | Diesen Benutzer gibt es nicht mehr. Lösen Sie die Verknüpfung. | This user no longer exists. Remove the link. |
| `huErr.account_linked` | Es ist schon ein Benutzer verknüpft. Laden Sie die Seite neu. | A user is linked already. Reload the page. |
| `huErr.account_not_linked` | Es ist kein Benutzer verknüpft. Laden Sie die Seite neu. | No user is linked. Reload the page. |
| `huErr.account_create_failed` | Der Benutzer konnte nicht angelegt werden. | The user could not be created. |
| `huErr.account_home_unsafe` | Der Ordner des Benutzers ist für andere beschreibbar oder gehört jemand anderem. SSH würde die Schlüssel dort nicht annehmen. | The folder of the user can be written by others or belongs to somebody else. SSH would not accept the keys there. |
| `huErr.account_key_invalid` | Das ist kein gültiger öffentlicher SSH-Schlüssel. | This is not a valid public SSH key. |
| `huErr.account_key_weak` | Dieser Schlüssel ist zu schwach. RSA braucht mindestens 3072 Bit. | This key is too weak. RSA needs at least 3072 bits. |
| `huErr.account_keys_changed` | Die Schlüssel haben sich inzwischen geändert. Prüfen Sie die Liste. | The keys have changed meanwhile. Check the list. |
| `huErr.account_keys_full` | Es sind schon zu viele Schlüssel eingetragen. | There are too many keys already. |
| `huErr.account_key_unknown` | Diesen Schlüssel gibt es nicht mehr. | This key no longer exists. |
| `huErr.account_ssh_unsupported` | SSH ist auf dieser Hardware anders eingerichtet. Oarfish ändert dort nichts. | SSH is set up differently on this hardware. Oarfish changes nothing there. |
| `huErr.already_in_state` | Dieser Schlüssel ist schon eingetragen. | This key is there already. |
| `huErr.password_required` | Geben Sie Ihr Passwort ein. | Enter your password. |
| `huErr.wrong_password` | Das Passwort ist falsch. | The password is wrong. |
| `huErr.open_rate_limited` | Zu viele Versuche. Warten Sie einige Minuten. | Too many attempts. Wait a few minutes. |
| `huErr.busy` | Oarfish arbeitet gerade an etwas anderem. Versuchen Sie es gleich noch einmal. | Oarfish is busy with something else. Try again in a moment. |
| `huErr.os_busy` | Gerade wird Software installiert. Versuchen Sie es danach noch einmal. | Software is being installed. Try again afterwards. |
| `skTitle` | SSH-Schlüssel | SSH keys |
| `skIntro` | Mit diesen Schlüsseln kann sich ein Computer per SSH anmelden. | With these keys a computer can sign in over SSH. |
| `skShow` | Anzeigen | Show |
| `skOff` | SSH ist auf dieser Hardware ausgeschaltet. | SSH is turned off on this hardware. |
| `skNone` | Noch kein Schlüssel eingetragen. | No key yet. |
| `skNoName` | Ohne Namen | Without a name |
| `skAdded` | von Oarfish hinzugefügt | added by Oarfish |
| `skOptions` | mit Einschränkungen | with restrictions |
| `skRemove` | Entfernen | Remove |
| `skRemoveName` | {name} entfernen | Remove {name} |
| `skRemoveYes` | Wirklich entfernen | Really remove |
| `skRemoveLast` | Letzten Schlüssel entfernen | Remove the last key |
| `skLastWarning` | Danach kann sich niemand mehr per SSH als {name} anmelden. Oarfish bleibt erreichbar. | Nobody can sign in over SSH as {name} afterwards. Oarfish stays reachable. |
| `skNotStandard` | SSH ist hier anders eingerichtet. Die Schlüssel werden nur angezeigt. | SSH is set up differently here. The keys are only shown. |
| `skLimited` | SSH lässt auf dieser Hardware nur bestimmte Benutzer zu. | SSH allows only certain users on this hardware. |
| `skOther` | Es gibt weitere Schlüssel in einer zweiten Datei (authorized_keys2). | There are more keys in a second file (authorized_keys2). |
| `skAdd` | Schlüssel hinzufügen | Add key |
| `skAddSubmit` | Hinzufügen | Add |
| `skKeyLabel` | Öffentlicher Schlüssel | Public key |
| `skKeyHelp` | Der Inhalt der Datei mit der Endung .pub. | The content of the file that ends in .pub. |
| `skFile` | Datei wählen | Choose file |
| `skHowTitle` | Wie bekomme ich einen Schlüssel? | How do I get a key? |
| `skHow` | Geben Sie auf Ihrem Computer im Terminal diesen Befehl ein. Danach liegt der öffentliche Schlüssel im Ordner .ssh in der Datei id_ed25519.pub. | Enter this command in the terminal of your computer. The public key is then in the folder .ssh, in the file id_ed25519.pub. |
| `skPrivate` | Das war ein privater Schlüssel. Er wurde nicht gesendet. Nehmen Sie die Datei mit der Endung .pub. | That was a private key. It was not sent. Use the file that ends in .pub. |
| `skInvalid` | Das ist noch kein öffentlicher SSH-Schlüssel. | This is not a public SSH key yet. |
| `skFor` | für {name} | for {name} |
| `skWarning` | Ein Computer mit diesem Schlüssel bekommt vollen Zugriff auf das System. | A computer with this key gets full access to the system. |
| `accAct.account_user_linked` | Benutzer der Hardware verknüpft | User of the hardware linked |
| `accAct.account_user_created` | Benutzer der Hardware angelegt | User of the hardware created |
| `accAct.account_user_unlinked` | Verknüpfung mit dem Benutzer gelöst | Link with the user removed |
| `dnsTitle` | DNS-Server | DNS servers |
| `dnsNeedsUpdate` | Dafür müssen die Komponenten auf dieser Hardware aktualisiert werden. | The components on this hardware need an update for this. |
| `dnsUnavailable` | Die DNS-Server lassen sich hier gerade nicht ändern. | The DNS servers cannot be changed here right now. |
| `dnsUnsupported` | Auf dieser Hardware verwaltet Oarfish das Netzwerk nicht. | Oarfish does not manage the network on this hardware. |
| `dnsCable` | Kabel | Cable |
| `dnsWifi` | WLAN | Wi-Fi |
| `dnsNone` | Keine | None |
| `dnsAutomatic` | Vom Netzwerk | From the network |
| `dnsOwn` | Selbst gewählt | Chosen here |
| `dnsChange` | Ändern | Change |
| `dnsChangeFor` | DNS-Server von {name} ändern | Change the DNS servers of {name} |
| `dnsDialogTitle` | DNS-Server von {name} | DNS servers of {name} |
| `dnsUseAutomatic` | Die Server des Netzwerks verwenden | Use the servers of the network |
| `dnsUseOwn` | Eigene Server verwenden | Use your own servers |
| `dnsServers` | Adressen | Addresses |
| `dnsServersHint` | Bis zu drei IP-Adressen, durch Kommas getrennt. | Up to three IP addresses, separated by commas. |
| `dnsTrial` | Die Änderung gilt zunächst 3 Minuten. Wenn Sie sie nicht behalten, nimmt die Hardware sie selbst zurück. | The change holds for 3 minutes at first. If you do not keep it, the hardware takes it back by itself. |
| `dnsApply` | Übernehmen | Apply |
| `dnsPending` | Die neuen DNS-Server von {name} gelten auf Probe. Noch {time} Minuten. | The new DNS servers of {name} are on trial. {time} minutes left. |
| `dnsKeep` | Behalten | Keep |
| `dnsRevert` | Zurücknehmen | Take back |
| `dnsExpired` | Die Änderung wurde nicht bestätigt und deshalb zurückgenommen. | The change was not confirmed and has been taken back. |
| `dnsErr.admin_required` | Schalten Sie den Admin-Modus ein. | Switch on the administration mode. |
| `dnsErr.busy` | Es läuft schon eine Änderung. Versuchen Sie es gleich noch einmal. | A change is already running. Try again in a moment. |
| `dnsErr.already_in_state` | Es wartet keine Änderung. | No change is waiting. |
| `dnsErr.network_unsupported` | Auf dieser Hardware verwaltet Oarfish das Netzwerk nicht. | Oarfish does not manage the network on this hardware. |
| `dnsErr.network_interface_unknown` | Diese Netzwerkschnittstelle gibt es nicht mehr. | This network interface is no longer there. |
| `dnsErr.network_address_unusable` | Diese Adresse lässt sich nicht verwenden. | This address cannot be used. |
| `dnsErr.network_dns_overridden` | Eine andere Einstellung auf der Hardware hat Vorrang. Die Änderung wurde zurückgenommen. | Another setting on the hardware wins. The change was taken back. |
| `dnsErr.network_failed` | Das hat nicht geklappt. | That did not work. |
| `dnsErr.network_change_pending` | Es wartet schon eine Änderung. | A change is already waiting. |
| `dnsErr.network_change_expired` | Die Zeit ist abgelaufen. Die Änderung wird zurückgenommen. | The time is over. The change is being taken back. |
| `accAct.network_dns_changed` | DNS-Server geändert | DNS servers changed |
| `accAct.network_confirmed` | Netzwerk-Änderung behalten | Network change kept |
| `accAct.network_reverted` | Netzwerk-Änderung zurückgenommen | Network change taken back |
| `accAct.network_failed` | Netzwerk ändern fehlgeschlagen | Changing the network failed |
| `ipTitle` | Adresse und DNS | Address and DNS |
| `ipAddress` | IP-Adresse | IP address |
| `ipFixed` | Fest eingestellt | Fixed |
| `ipLocked` | Fest durch das System | Fixed by the system |
| `ipChangeFor` | IP-Adresse von {name} ändern | Change the IP address of {name} |
| `ipDialogTitle` | IP-Adresse von {name} | IP address of {name} |
| `ipUseAutomatic` | Automatisch vom Netzwerk beziehen | Get it from the network |
| `ipUseFixed` | Feste Adresse verwenden | Use a fixed address |
| `ipPrefix` | Präfix (meist 24) | Prefix (usually 24) |
| `ipRouter` | Router | Router |
| `ipNewPage` | Danach erreichen Sie diese Seite unter {address}. Melden Sie sich dort an und wählen Sie „Behalten“. | Afterwards this page is at {address}. Sign in there and choose “Keep”. |
| `ipBackToAutomatic` | Die Adresse kann sich dadurch ändern. Suchen Sie die Hardware dann unter ihrem Namen. | The address may change. Look for the hardware under its name then. |
| `ipPending` | Die neue Adresse von {name} gilt auf Probe. Noch {time} Minuten. | The new address of {name} is on trial. {time} minutes left. |
| `wfUnavailable` | WLAN lässt sich hier gerade nicht verwalten. | Wi-Fi cannot be managed here right now. |
| `wfNone` | Diese Hardware hat kein WLAN. | This hardware has no Wi-Fi. |
| `wfCable` | WLAN deaktivieren bei aktivem LAN | Disable Wi-Fi while LAN is active |
| `wfNeedsCable` | Zum Einschalten muss ein Kabel mit Netzwerk stecken. | To switch this on, a cable with a network must be connected. |
| `wfFurther` | Weitere Netze | Further networks |
| `wfEmpty` | Noch keine hinterlegt. | None saved yet. |
| `wfAddTitle` | WLAN hinzufügen | Add a Wi-Fi network |
| `wfAdd` | Hinzufügen | Add |
| `wfName` | Name des Netzes | Network name |
| `wfPassword` | WLAN-Passwort | Wi-Fi password |
| `wfPasswordHint` | 8 bis 63 Zeichen. | 8 to 63 characters. |
| `wfKeepsActive` | Die aktive Verbindung bleibt, wie sie ist. Das neue Netz wird genutzt, wenn sie nicht erreichbar ist. | The active connection stays as it is. The new network is used when it cannot be reached. |
| `wfAfterRestart` | Die aktive Verbindung bleibt, wie sie ist. Das neue Netz gilt ab dem nächsten Neustart. | The active connection stays as it is. The new network counts from the next restart. |
| `wfForget` | Entfernen | Remove |
| `wfForgetFor` | WLAN {name} entfernen | Remove the Wi-Fi network {name} |
| `wfForgetTitle` | WLAN {name} entfernen | Remove {name} |
| `wfForgetText` | Die Hardware verbindet sich dann nicht mehr mit diesem Netz. | The hardware no longer connects to this network. |
| `wfCableOnTitle` | WLAN bei Kabel ausschalten | Switch Wi-Fi off with cable |
| `wfCableOffTitle` | WLAN immer eingeschaltet lassen | Keep Wi-Fi on |
| `wfCableOnText` | Solange ein Kabel steckt, ist das WLAN getrennt. Ohne Kabel und nach einem Neustart ist es wieder an. | While a cable is connected, Wi-Fi is disconnected. Without a cable and after a restart it is on again. |
| `wfCableOffText` | Das WLAN bleibt dann auch mit Kabel verbunden. | Wi-Fi then stays connected with a cable too. |
| `wfPendingCable` | Das WLAN ist auf Probe getrennt. Noch {time} Minuten. | Wi-Fi is disconnected on trial. {time} minutes left. |
| `ncBadInput` | Prüfen Sie die Eingaben. | Check what you entered. |
| `dnsErr.network_config_foreign` | Die Adresse ist durch eine andere Einstellung fest vorgegeben. Oarfish ändert dort nichts. | The address is fixed by another setting. Oarfish changes nothing there. |
| `dnsErr.network_dns_needed` | Zu einer festen Adresse gehört mindestens ein DNS-Server. | A fixed address needs at least one DNS server. |
| `dnsErr.network_no_wifi` | Diese Hardware hat kein WLAN. | This hardware has no Wi-Fi. |
| `dnsErr.network_no_cable` | Es steckt kein Kabel mit Netzwerk. | No cable with a network is connected. |
| `dnsErr.network_wifi_exists` | Dieses Netz ist schon hinterlegt. | This network is saved already. |
| `dnsErr.network_wifi_full` | Es sind schon acht Netze hinterlegt. | Eight networks are saved already. |
| `dnsErr.network_wifi_unknown` | Dieses Netz ist nicht mehr hinterlegt. | This network is no longer saved. |
| `dnsErr.network_wifi_active` | Über dieses Netz ist die Hardware gerade verbunden. | The hardware is connected through this network right now. |
| `accAct.network_ipv4_changed` | IP-Adresse geändert | IP address changed |
| `accAct.network_cable_only_on` | WLAN bei Kabel aus eingeschaltet | Wi-Fi off with cable switched on |
| `accAct.network_cable_only_off` | WLAN bei Kabel aus ausgeschaltet | Wi-Fi off with cable switched off |
| `accAct.network_wifi_added` | WLAN hinzugefügt | Wi-Fi network added |
| `accAct.network_wifi_removed` | WLAN entfernt | Wi-Fi network removed |
| `ntTitle` | Verbindungstest | Connection test |
| `ntShow` | Test ansehen | Show test |
| `ntClose` | Schließen | Close |
| `ntRun` | Verbindung testen | Test the connection |
| `ntAgain` | Erneut testen | Test again |
| `ntRunning` | Die Verbindung wird getestet … | Testing the connection … |
| `ntNone` | Der Test hat keine Antwort geliefert. | The test gave no answer. |
| `ntOk` | Klappt | Works |
| `ntFail` | Fehler | Failed |
| `ntServer` | DNS-Server {address} antwortet | DNS server {address} answers |
| `ntResolve` | Namen auflösen | Look up a name |
| `ntInternet` | Internet erreichbar | Internet reachable |
| `ntGood` | Alles klappt. Sie können die Änderung behalten. | Everything works. You can keep the change. |
| `ntBad` | Nicht alles klappt. Nehmen Sie die Änderung besser zurück. | Not everything works. Better take the change back. |
| `ntOnTrial` | Auf Probe | On trial |
| `sshTitle` | SSH-Zugang | SSH access |
| `sshIntro` | Mit SSH melden Sie sich von einem Computer aus an der Kommandozeile an. | With SSH you sign in to the command line from a computer. |
| `sshShow` | Anzeigen | Show |
| `sshState` | SSH | SSH |
| `sshSwitchOn` | Einschalten | Switch on |
| `sshSwitchOff` | Ausschalten | Switch off |
| `sshPasswordLogin` | Anmeldung mit Passwort | Sign-in with a password |
| `sshAllowed` | Erlaubt | Allowed |
| `sshNotAllowed` | Nicht erlaubt | Not allowed |
| `sshUnknown` | Unbekannt | Unknown |
| `sshAllow` | Erlauben | Allow |
| `sshForbid` | Verbieten | Forbid |
| `sshNeedsKey` | Um die Anmeldung mit Passwort zu verbieten, fügen Sie zuerst einen SSH-Schlüssel hinzu. | To forbid sign-in with a password, add an SSH key first. |
| `sshNobody` | Noch kann sich niemand mit SSH anmelden. Fügen Sie einen SSH-Schlüssel hinzu. | Nobody can sign in with SSH yet. Add an SSH key. |
| `sshNeedsUpdate` | Dafür müssen die Komponenten auf dieser Hardware aktualisiert werden. | The components on this hardware have to be updated for this. |
| `sshUnavailable` | SSH lässt sich hier gerade nicht verwalten. | SSH cannot be managed here right now. |
| `sshInstalling` | Der SSH-Server wird installiert. Das kann einige Minuten dauern. | The SSH server is being installed. This can take a few minutes. |
| `sshAgain` | Erneut prüfen | Check again |
| `sshOnTitle` | SSH einschalten | Switch SSH on |
| `sshOnText` | Danach kann sich anmelden, wer einen passenden Schlüssel oder ein erlaubtes Passwort hat. | Afterwards anyone with a matching key or an allowed password can sign in. |
| `sshInstallText` | Der SSH-Server ist noch nicht installiert. Oarfish installiert ihn und schaltet ihn ein. | The SSH server is not installed yet. Oarfish installs it and switches it on. |
| `sshAllowPassword` | Anmeldung mit Passwort erlauben | Allow sign-in with a password |
| `sshAddKeyNext` | Fügen Sie danach einen SSH-Schlüssel hinzu, sonst kann sich niemand anmelden. | Add an SSH key afterwards, otherwise nobody can sign in. |
| `sshPasswordWarning` | Wer das Passwort eines Benutzers errät, kann sich anmelden. Hat der Benutzer volle Rechte, gehört ihm damit die Hardware. | Whoever guesses the password of a user can sign in. If that user has full rights, the hardware is theirs. |
| `sshPasswordOnTitle` | Anmeldung mit Passwort erlauben | Allow sign-in with a password |
| `sshPasswordOffTitle` | Anmeldung mit Passwort verbieten | Forbid sign-in with a password |
| `sshPasswordOffText` | Danach geht die Anmeldung nur noch mit Schlüssel. Wer sich bisher mit Passwort anmeldet, auch Skripte, kommt nicht mehr hinein. | Afterwards sign-in works with a key only. Whoever signs in with a password now, scripts too, cannot get in any more. |
| `sshOffTitle` | SSH ausschalten | Switch SSH off |
| `sshOffText` | Neue Anmeldungen mit SSH sind dann nicht mehr möglich. Offene Sitzungen bleiben bestehen, die Weboberfläche auch. | No new SSH sign-ins are possible then. Open sessions stay, and so does the web interface. |
| `sshNoUser` | Verknüpfen Sie zuerst einen Benutzer der Hardware. | Link a user of the hardware first. |
| `sshToAccount` | Zur Seite Konto | Go to Account |
| `sshKeysUnavailable` | Die Schlüssel sind hier gerade nicht verfügbar. | The keys are not available here right now. |
| `sshKeysMoved` | Stehen beim SSH-Zugang unter Netzwerk. | They are with SSH access under Network. |
| `sshKeysOpen` | Öffnen | Open |
| `sshErr.password_required` | Geben Sie Ihr Passwort ein. | Enter your password. |
| `sshErr.wrong_password` | Das Passwort ist falsch. | The password is wrong. |
| `sshErr.admin_required` | Schalten Sie den Admin-Modus ein. | Turn on admin mode. |
| `sshErr.busy` | Es läuft schon eine Änderung. Versuchen Sie es gleich noch einmal. | A change is already running. Try again in a moment. |
| `sshErr.os_busy` | Gerade läuft eine Installation oder ein Update. Versuchen Sie es später noch einmal. | An installation or an update is running. Try again later. |
| `sshErr.already_in_state` | Das ist schon so eingestellt. | It is set like that already. |
| `sshErr.ssh_not_installed` | Der SSH-Server ist nicht installiert. | The SSH server is not installed. |
| `sshErr.ssh_config_invalid` | Die Einstellungen des SSH-Servers sind fehlerhaft. Es wurde nichts geändert. | The settings of the SSH server have an error. Nothing was changed. |
| `sshErr.ssh_config_overridden` | Eine andere Einstellung auf der Hardware hat Vorrang. Die Änderung wurde zurückgenommen. | Another setting on the hardware wins. The change was taken back. |
| `sshErr.ssh_no_key` | Fügen Sie zuerst einen SSH-Schlüssel hinzu. | Add an SSH key first. |
| `sshErr.ssh_failed` | Das hat nicht geklappt. | That did not work. |
| `sshErr.source_unreachable` | Die Paketquellen sind nicht erreichbar. Prüfen Sie die Internetverbindung. | The package sources cannot be reached. Check the internet connection. |
| `sshErr.not_enough_space` | Dafür ist nicht genug Speicherplatz frei. | There is not enough free space for this. |
| `sshErr.package_install_failed` | Der SSH-Server ließ sich nicht installieren. | The SSH server could not be installed. |
| `sshErr.partial` | Der SSH-Server wurde nur teilweise eingerichtet. | The SSH server was only partly set up. |
| `sshErr.ended_without_result` | Die Installation wurde unterbrochen. Versuchen Sie es noch einmal. | The installation was interrupted. Try again. |
| `accAct.ssh_install_started` | SSH-Server installieren gestartet | Installing the SSH server started |
| `accAct.ssh_enabled` | SSH eingeschaltet | SSH switched on |
| `accAct.ssh_disabled` | SSH ausgeschaltet | SSH switched off |
| `accAct.ssh_password_on` | SSH-Anmeldung mit Passwort erlaubt | SSH sign-in with a password allowed |
| `accAct.ssh_password_off` | SSH-Anmeldung mit Passwort verboten | SSH sign-in with a password forbidden |
| `accAct.ssh_failed` | SSH ändern fehlgeschlagen | Changing SSH failed |
| `accAct.ssh_key_added` | SSH-Schlüssel hinzugefügt | SSH key added |
| `accAct.ssh_key_removed` | SSH-Schlüssel entfernt | SSH key removed |
| `accountPasswordHeading` | Passwort ändern | Change password |
| `currentPasswordLabel` | Aktuelles Passwort | Current password |
| `newPasswordLabel` | Neues Passwort | New password |
| `newPasswordRepeatLabel` | Neues Passwort wiederholen | Repeat the new password |
| `accountSubmit` | Passwort ändern | Change password |
| `accountWorking` | Passwort wird geändert … | Changing the password … |
| `accountChanged` | Das Passwort ist geändert. Alle anderen Sitzungen sind beendet. | The password is changed. All other sessions have ended. |
| `errorCredentials` | Benutzername oder Passwort ist falsch. | The user name or the password is wrong. |
| `errorRateLimitedOneSecond` | Zu viele Versuche. Warten Sie eine Sekunde und versuchen Sie es dann erneut. | Too many attempts. Wait one second, then try again. |
| `errorRateLimitedSeconds` | Zu viele Versuche. Warten Sie {seconds} Sekunden und versuchen Sie es dann erneut. | Too many attempts. Wait {seconds} seconds, then try again. |
| `errorRateLimitedMinutes` | Zu viele Versuche. Warten Sie {minutes} Minuten und versuchen Sie es dann erneut. | Too many attempts. Wait {minutes} minutes, then try again. |
| `errorSetupToken` | Der Einrichtungscode stimmt nicht. Lesen Sie ihn auf der Hardware erneut aus. | The setup code is wrong. Read it again on the hardware. |
| `errorSetupDone` | Das Administratorkonto ist schon eingerichtet. Melden Sie sich an. | The administrator account exists already. Sign in. |
| `errorUsername` | Dieser Benutzername ist nicht erlaubt. Erlaubt sind 1 bis 32 Kleinbuchstaben, Ziffern, Punkt, Bindestrich und Unterstrich. | This user name is not allowed. Allowed are 1 to 32 lower-case letters, digits, dot, hyphen and underscore. |
| `errorPasswordShort` | Das Passwort ist zu kurz. Es braucht mindestens 12 Zeichen. | The password is too short. It needs at least 12 characters. |
| `errorPasswordLong` | Das Passwort ist zu lang. Es darf höchstens 128 Zeichen haben. | The password is too long. It may have at most 128 characters. |
| `errorPasswordCommon` | Dieses Passwort ist zu verbreitet. Wählen Sie ein anderes. | This password is too common. Choose another one. |
| `errorPasswordInvalid` | Das Passwort enthält ein Zeichen, das nicht erlaubt ist. | The password contains a character that is not allowed. |
| `errorPasswordMismatch` | Die beiden Passwörter sind nicht gleich. | The two passwords are not the same. |
| `errorCurrentPassword` | Das aktuelle Passwort ist falsch. | The current password is wrong. |
| `errorRequired` | Dieses Feld ist leer. | This field is empty. |
| `mfaTrust` | Diesem Browser 30 Tage vertrauen | Trust this browser for 30 days |
| `mfaTrusted` | Vertraut | Trusted |
| `mfaTrustedUntil` | bis {date} | until {date} |
| `mfaUntrust` | Entfernen | Remove |
| `accAct.mfa_browser_trusted` | Browser als vertraut gemerkt | Browser trusted |
| `accAct.mfa_browser_untrusted` | Vertrauten Browser entfernt | Trusted browser removed |
| `mfaTitle` | Zwei-Faktor-Anmeldung | Two-factor sign-in |
| `mfaOff` | Aus. Zum Anmelden genügt das Passwort. | Off. The password is enough to sign in. |
| `mfaOn` | An · {count} Codes übrig | On. Recovery codes left: {count} |
| `mfaSetup` | Einrichten | Set up |
| `mfaContinue` | Weiter | Continue |
| `mfaEnable` | Einschalten | Switch on |
| `mfaDisable` | Ausschalten | Switch off |
| `mfaNewCodes` | Neue Codes | New codes |
| `mfaScan` | Scannen Sie den QR-Code mit Ihrer Authenticator-App, zum Beispiel Apple Passwörter. Geben Sie dann den 6-stelligen Code ein. | Scan the QR code with your authenticator app, for example Apple Passwords. Then enter the 6-digit code. |
| `mfaQrLabel` | QR-Code für die Authenticator-App | QR code for the authenticator app |
| `mfaOpenApp` | Direkt in der App öffnen | Open in the app |
| `mfaSecretLabel` | Oder Schlüssel von Hand eingeben: | Or type the key by hand: |
| `mfaCodeLabel` | 6-stelliger Code | 6-digit code |
| `mfaAnyCodeLabel` | Code aus der App oder Wiederherstellungscode | Code from the app or recovery code |
| `mfaCodesIntro` | Bewahren Sie diese Codes sicher auf. Jeder gilt einmal, falls das Handy fehlt. Sie werden nur jetzt angezeigt. | Keep these codes somewhere safe. Each works once if the phone is missing. They are shown only now. |
| `mfaCodesSaved` | Ich habe sie gespeichert | I have saved them |
| `mfaDisableIntro` | Danach genügt zum Anmelden wieder das Passwort. | After this the password is enough to sign in again. |
| `mfaRecoveryIntro` | Die bisherigen Codes gelten dann nicht mehr. | The previous codes stop working. |
| `mfaLoginIntro` | Geben Sie den Code aus Ihrer Authenticator-App ein. | Enter the code from your authenticator app. |
| `errorCode` | Der Code stimmt nicht. Er gilt nur kurz; prüfen Sie auch die Uhrzeit von Handy und Hardware. | The code is not right. It is valid only briefly; also check the time of the phone and the hardware. |
| `errorCodeExpired` | Die Anmeldung hat zu lange gedauert. Melden Sie sich erneut an. | The sign-in took too long. Sign in again. |
| `errorCodeClock` | Der Code stimmt nicht. Die Uhr der Hardware weicht um etwa {minutes} Min. von der Uhr in diesem Browser ab. Warten Sie, bis die Hardware die Uhrzeit aus dem Netz geholt hat, oder nutzen Sie einen Wiederherstellungscode. | The code is not right. The clock of the hardware differs from the clock of this browser by about {minutes} min. Wait until the hardware has got the time from the network, or use a recovery code. |
| `errorMfaState` | Das passt nicht mehr zum aktuellen Stand. Laden Sie die Seite neu. | This no longer matches the current state. Reload the page. |
| `accAct.mfa_enabled` | Zwei-Faktor eingeschaltet | Two-factor switched on |
| `accAct.mfa_disabled` | Zwei-Faktor ausgeschaltet | Two-factor switched off |
| `accAct.mfa_recovery_codes_replaced` | Neue Wiederherstellungscodes | New recovery codes |
| `accAct.mfa_recovery_code_used` | Wiederherstellungscode benutzt | Recovery code used |
| `accAct.mfa_failed` | Falscher Code | Wrong code |
| `errorNetwork` | Oarfish ist nicht erreichbar. Prüfen Sie die Verbindung und versuchen Sie es erneut. | Oarfish cannot be reached. Check the connection and try again. |
| `errorGeneric` | Das hat nicht funktioniert. Versuchen Sie es erneut. | That did not work. Try again. |
| `updateTitle` | Update | Update |
| `updLoading` | Update-Zustand wird geladen … | Loading the update state … |
| `updLoadError` | Der Update-Zustand konnte nicht geladen werden. | The update state could not be loaded. |
| `updVersionHeading` | Oarfish | Oarfish |
| `updInstalledVersion` | Installiert | Installed |
| `updCheckState.never` | Noch nicht geprüft | Not checked yet |
| `updCheckState.ok` | Aktuell | Up to date |
| `updCheckState.error` | Prüfung fehlgeschlagen | Check failed |
| `updCheckedAt` | Zuletzt geprüft | Last checked |
| `updNever` | Noch nie | Never |
| `updCheckNow` | Jetzt prüfen | Check now |
| `updChecking` | Wird geprüft … | Checking … |
| `updUpToDate` | Bei der letzten Prüfung gab es keine neuere Version. | The last check found no newer version. |
| `updCheckFailed` | Die Prüfung ist fehlgeschlagen. | The check failed. |
| `updThrottled` | Gerade erst geprüft. | Checked just now. |
| `updCheckLocked` | Eine neue Prüfung ist in {duration} möglich. | A new check is possible in {duration}. |
| `updRetryHint` | Ein neuer Versuch ist frühestens in {duration} möglich. | A new attempt is possible in {duration} at the earliest. |
| `durOneSecond` | einer Sekunde | one second |
| `durSeconds` | {n} Sekunden | {n} seconds |
| `durMinutes` | {n} Minuten | {n} minutes |
| `updHelperMissing` | Die Update-Funktion braucht den Update Helper der Installation. Er ist auf dieser Hardware nicht erreichbar. | The update function needs the update helper of the installation. It cannot be reached on this hardware. |
| `updHelperMissingHint` | Die Installationsanleitung beschreibt, wie der Installer ihn einrichtet. | The installation guide describes how the installer sets it up. |
| `updNeedsAttention` | Der Update Helper meldet einen Zustand, der Aufmerksamkeit braucht. Prüfen Sie die Hardware, bevor Sie ein weiteres Update starten. | The update helper reports a state that needs attention. Check the hardware before you start another update. |
| `updRerunHint` | Die Installationsanleitung beschreibt, wie Sie den Installer erneut ausführen. | The installation guide describes how to run the installer again. |
| `updCooldown` | Version {version} ist vor Kurzem zurückgerollt worden. Ein neuer Versuch ist in {duration} möglich. | Version {version} was rolled back a short time ago. A new attempt is possible in {duration}. |
| `updCooldownAny` | Ein neues Update ist in {duration} möglich. | A new update is possible in {duration}. |
| `updStaged` | Version {version} ist vorbereitet und wartet. Eine vorbereitete Version verfällt nach 30 Minuten von selbst. | Version {version} is prepared and waiting. A prepared version expires by itself after 30 minutes. |
| `updDiscard` | Verwerfen | Discard |
| `updDiscardWorking` | Wird verworfen … | Discarding … |
| `updDiscarded` | Die vorbereitete Version ist verworfen. | The prepared version is discarded. |
| `updAvailableHeading` | Verfügbar | Available |
| `updAvailableBadge` | Update verfügbar | Update available |
| `updVersionLabel` | Version | Version |
| `updChannel` | Kanal | Channel |
| `updChannel.stable` | Stabil | Stable |
| `updChannel.prerelease` | Vorabversion | Prerelease |
| `updChannel.dev` | Dev | Dev |
| `updChannelChoice` | Update-Kanal | Update channel |
| `updChannelName.stable` | Stabil | Stable |
| `updChannelName.preview` | Vorschau | Preview |
| `updChannelName.dev` | Dev (ungetestet) | Dev (untested) |
| `updChannelHelp` | Erklärung | Explain |
| `updChannelHelpTitle` | Update-Kanäle | Update channels |
| `updChannelShort.stable` | Stabil | Stable |
| `updChannelShort.preview` | Vorschau | Preview |
| `updChannelShort.dev` | Dev | Dev |
| `updChannelHelp.stable` | Nur fertige Versionen, zum Beispiel 0.1.0. Nie Vorschau oder Dev. | Finished versions only, for example 0.1.0. Never previews or dev. |
| `updChannelHelp.preview` | Vorschauen (0.1.0-preview.4) und fertige Versionen. Nie Dev. | Previews (0.1.0-preview.4) and finished versions. Never dev. |
| `updChannelHelp.dev` | Alles: ungetestete Dev-Versionen (0.1.1-dev.1), Vorschauen und fertige Versionen. Dev-Versionen erscheinen nur hier. | Everything: untested dev versions (0.1.1-dev.1), previews and finished versions. Dev versions appear only here. |
| `updChannelHelpNewest` | Angeboten wird immer nur die höchste Version des Kanals, die neuer ist als die installierte. | Only the highest version of the channel that is newer than the installed one is offered. |
| `updChannelHelpBack` | Ein Kanalwechsel geht nie zurück. Beispiel: Mit 0.1.1-dev.1 bietet „Stabil“ erst wieder etwas ab 0.1.1 an. | Changing the channel never goes back. Example: with 0.1.1-dev.1 installed, “Stable” offers nothing below 0.1.1. |
| `updChannelHelpScope` | Der Kanal gilt nur für Oarfish, nicht für Betriebssystem und Apps. | The channel applies to Oarfish only, not to the operating system or apps. |
| `updChannelHelpClose` | Schließen | Close |
| `updDownloadSize` | Größe | Size |
| `updSignature` | Signatur | Signature |
| `updSignatureChecked` | Vorab geprüft | Checked in advance |
| `updSignatureFailed` | Nicht bestätigt | Not confirmed |
| `updSignatureFailedNote` | Diese Version wird nicht angeboten. | This version is not offered. |
| `updDuring` | Während des Updates | During the update |
| `updRollbackLabel` | Wenn es schiefgeht | If it goes wrong |
| `updRollbackText` | Oarfish kehrt von selbst zur bisherigen Version zurück. | Oarfish returns to the previous version by itself. |
| `updNotesHeading` | Release Notes | Release notes |
| `updNotesEmpty` | Keine Release Notes. | No release notes. |
| `updWhatsNew` | Was ist neu | What is new |
| `updApply` | Aktualisieren | Update |
| `updConfirmHeading` | Update bestätigen | Confirm the update |
| `updConfirmFromTo` | Von Version {from} auf Version {to} | From version {from} to version {to} |
| `updConfirmRestart` | Oarfish startet neu, alle werden abgemeldet. | Oarfish restarts and everybody is signed out. |
| `updWrongPassword` | Das Passwort ist falsch. | The password is wrong. |
| `updReloadHint` | Laden Sie die Seite neu, damit sie Version {version} zeigt. | Reload the page so that it shows version {version}. |
| `updConfirmWorking` | Update wird gestartet … | Starting the update … |
| `updCancel` | Abbrechen | Cancel |
| `updComponentsHeading` | Neue Bestandteile bestätigen | Confirm new components |
| `updComponentsText` | Diese Version ersetzt auch privilegierte Bestandteile von Oarfish: | This version also replaces privileged components of Oarfish: |
| `updComponentsFail` | Schlägt das Update fehl, stellt Oarfish die bisherige Version wieder her. Ein neuer Update Helper, der seine Prüfung bestanden hat, bleibt installiert. | If the update fails, Oarfish restores the previous version. A new update helper that has passed its check stays installed. |
| `updComponentsSubmit` | Bestätigen und aktualisieren | Confirm and update |
| `updComponent.oarfish-update-helper` | Update Helper | Update helper |
| `updComponent.oarfish-update-helper.socket` | Socket-Unit des Update Helpers | Socket unit of the update helper |
| `updComponent.oarfish-update-helper.service` | Dienst-Unit des Update Helpers | Service unit of the update helper |
| `updComponent.oarfish-update-recover.service` | Wiederherstellungs-Unit des Update Helpers | Recovery unit of the update helper |
| `updComponent.oarfish-broker` | Privilege Broker | Privilege broker |
| `updComponent.oarfish-broker.socket` | Socket-Unit des Privilege Brokers | Socket unit of the privilege broker |
| `updComponent.oarfish-broker.service` | Dienst-Unit des Privilege Brokers | Service unit of the privilege broker |
| `updComponent.oarfish.service` | Dienstdefinition von Oarfish | Service definition of Oarfish |
| `updComponentsFilesText` | Der Bestandteile-Satz dieser Version unterscheidet sich in diesen Dateien: | The component set of this version differs in these files: |
| `updSetChange.added` | Neue Datei {name}, Modus {mode} | New file {name}, mode {mode} |
| `updSetChange.removed` | Datei {name} entfällt | File {name} is removed |
| `updSetChange.mode` | Datei {name} erhält den Modus {mode} | File {name} gets mode {mode} |
| `updComponentsFailService` | Schlägt das Update fehl, stellt Oarfish die bisherige Version mit ihrer Dienstdefinition wieder her. | If the update fails, Oarfish restores the previous version with its service definition. |
| `updComponentsReplacing` | Die Bestandteile des Update Helpers werden ersetzt. Er startet dabei kurz neu. | The components of the update helper are being replaced. It restarts briefly meanwhile. |
| `updSocketPending` | Die neue Socket-Unit des Update Helpers wird erst nach dem nächsten Neustart der Hardware wirksam. | The new socket unit of the update helper takes effect only after the next restart of the hardware. |
| `updProgressHeading` | Fortschritt | Progress |
| `osTitle` | Betriebssystem | Operating system |
| `osLoading` | Wird gelesen … | Reading … |
| `osLoadError` | Die Updates des Betriebssystems konnten nicht gelesen werden. | The updates of the operating system could not be read. |
| `osNoBroker` | Updates des Betriebssystems sind hier nicht möglich. | Updates of the operating system are not possible here. |
| `osNeedsSet` | Dafür fehlt noch ein Teil von Oarfish. Aktualisieren Sie zuerst Oarfish. | A part of Oarfish is missing for this. Update Oarfish first. |
| `osWorking` | Läuft … | Working … |
| `osUnknown` | Stand unbekannt | State unknown |
| `osCount` | {n} Updates | {n} updates |
| `osCountOne` | 1 Update | 1 update |
| `osCurrent` | Aktuell | Up to date |
| `osCheckedAt` | Zuletzt geprüft | Last checked |
| `osFree` | Freier Speicher | Free space |
| `osReboot` | Neustart nötig | Restart needed |
| `osYes` | Ja | Yes |
| `osNo` | Nein | No |
| `osSecurity` | Sicherheit | Security |
| `osRegular` | Übrige | Other |
| `osSystem` | Kernel und Firmware | Kernel and firmware |
| `osSystemNote` | Startprogramm und Boot-Firmware werden nur angezeigt, weil es für sie keinen Rückweg gibt. WLAN- und andere Firmware wird nur mit Netzwerkkabel installiert. | Boot loader and boot firmware are shown only, because there is no way back for them. Wi-Fi and other firmware is installed only with a network cable. |
| `osKernel` | Kernel | Kernel |
| `osSystemNoFallback` | Wird nur angezeigt. Diese Hardware kann nicht von selbst zum alten Kernel zurück. | Shown only. This hardware cannot go back to the previous kernel by itself. |
| `osKernelBadge` | Kernel-Update | Kernel update |
| `osApplyKernel` | Kernel installieren | Install kernel |
| `osKernelConfirm` | Beim nächsten Neustart wird der neue Kernel getestet. Funktioniert er nicht, startet die Hardware wieder mit dem alten. | The new kernel is tested at the next restart. If it does not work, the hardware starts with the old one again. |
| `osKernelRisk` | Selten bleibt die Hardware beim Start hängen. Dann muss jemand kurz den Strom trennen. | Rarely, the hardware hangs while it starts. Then somebody has to unplug the power for a moment. |
| `osKernelWaiting` | Der neue Kernel ist installiert. Er wird beim nächsten Neustart getestet. | The new kernel is installed. It is tested at the next restart. |
| `osKernelFailed` | Der neue Kernel hat nicht funktioniert. Die Hardware läuft wieder mit dem alten. | The new kernel did not work. The hardware runs with the old one again. |
| `osFoundKernel` | Geprüft: Es gibt ein Kernel-Update. | Checked: there is a kernel update. |
| `osErrNoFallback` | Ein neuer Kernel kann gerade nicht sicher installiert werden. Prüfen Sie neu. | A new kernel cannot be installed safely right now. Check again. |
| `osApplyKernelFirmware` | Kernel und Firmware installieren | Install kernel and firmware |
| `osDirectConfirm` | Nach der Installation müssen Sie die Hardware neu starten. | You have to restart the hardware after the installation. |
| `osDirectRisk` | Sie können dieses Update nicht rückgängig machen. Startet die Hardware danach nicht mehr, muss jemand die SD-Karte an einem Computer reparieren. Installieren Sie deshalb nur, wenn jemand vor Ort ist. | You cannot undo this update. If the hardware no longer starts afterwards, somebody has to repair the SD card on a computer. So install only when somebody is there. |
| `osDirectWaiting` | Das Update wird erst nach einem Neustart aktiv. Starten Sie nur neu, wenn jemand vor Ort ist. | The update takes effect after a restart. Restart only when somebody is there. |
| `osErrBootRestored` | Die neuen Startdateien waren unvollständig. Die bisherigen sind wieder eingesetzt. | The new start files were incomplete. The previous ones are in place again. |
| `osShownOnly` | Nur Anzeige | Shown only |
| `osKeptBack` | Zurückgehalten: {n} | Kept back: {n} |
| `osNotYet` | Noch nicht geprüft. | Not checked yet. |
| `osRefresh` | Neu prüfen | Check again |
| `osApplySecurity` | Nur Sicherheit installieren | Install security only |
| `osApplyAll` | Alle installieren | Install all |
| `osInstall` | Installieren | Install |
| `osRepair` | Reparieren | Repair |
| `osIncomplete` | Eine Paketquelle hat nicht geantwortet. Die Liste kann unvollständig sein. | A package source did not answer. The list may be incomplete. |
| `osConfirm` | Anzahl der Pakete: {n}. Download: {size}. | Number of packages: {n}. Download: {size}. |
| `osNoRollback` | Sie können diese Updates nicht rückgängig machen. | You cannot undo these updates. |
| `osStep` | Schritt {step} von {steps}: {what} | Step {step} of {steps}: {what} |
| `osPhase.refreshing` | Paketlisten laden | Loading the package lists |
| `osPhase.planning` | Plan erstellen | Making the plan |
| `osPhase.checking` | Prüfen | Checking |
| `osPhase.installing` | Installieren | Installing |
| `osPhase.verifying` | Nachprüfen | Verifying |
| `osFound` | Geprüft: {n} Updates gefunden. | Checked: {n} updates found. |
| `osFoundOne` | Geprüft: 1 Update gefunden. | Checked: 1 update found. |
| `osFoundNone` | Geprüft: Es gibt keine Updates. | Checked: there are no updates. |
| `osFoundSystem` | Geprüft: Updates gibt es nur für Kernel und Firmware. | Checked: there are updates for the kernel and firmware only. |
| `osFoundTailscale` | Geprüft: Für das Betriebssystem gibt es keine Updates, aber eins für Tailscale. | Checked: no updates for the operating system, but one for Tailscale. |
| `osDoneApply` | Die Updates sind installiert. | The updates are installed. |
| `osDoneRepair` | Repariert. | Repaired. |
| `osNothing` | Es gibt nichts zu tun. | There is nothing to do. |
| `osErrBusy` | Gerade arbeitet schon etwas anderes mit den Paketen. Versuchen Sie es gleich noch einmal. | Something else is working with the packages. Try again in a moment. |
| `osErrPlanChanged` | Die Liste hat sich geändert. Prüfen Sie neu. | The list has changed. Check again. |
| `osErrSpace` | Es ist nicht genug Speicherplatz frei. | There is not enough free space. |
| `osErrNeedsSystem` | Diese Updates brauchen auch Kernel oder Firmware. Installieren Sie zuerst den Kernel, falls er angeboten wird. | These updates also need the kernel or firmware. Install the kernel first, if it is offered. |
| `osErrBroken` | Eine frühere Installation wurde unterbrochen. Reparieren Sie zuerst. | An earlier installation was interrupted. Repair it first. |
| `osErrInstall` | Die Installation ist fehlgeschlagen. | The installation failed. |
| `osErrPartial` | Nicht alle Updates wurden installiert. | Not every update was installed. |
| `osErrOther` | Das hat nicht geklappt ({code}). | That did not work ({code}). |
| `updAppsHeading` | Apps | Apps |
| `updAppsNone` | Keine App hat eine neue Version. | No app has a new version. |
| `updAppsUnknown` | Die Apps konnten nicht gelesen werden. | The apps could not be read. |
| `updAppWorking` | {name} wird aktualisiert … | {name} is being updated … |
| `updAppDone` | {name} ist aktualisiert. | {name} is updated. |
| `updPluginsHeading` | Erweiterungen | Plugins |
| `updPluginsText` | Werden mit Oarfish aktualisiert. | Updated together with Oarfish. |
| `updStepsLabel` | Schritte des Updates | Steps of the update |
| `updStep.checking` | Prüfen | Check |
| `updStep.fetching_metadata` | Release-Daten laden | Load the release data |
| `updStep.downloading` | Herunterladen | Download |
| `updStep.staging` | Vorbereiten | Prepare |
| `updStep.awaiting_components_confirmation` | Auf Bestätigung warten | Wait for confirmation |
| `updStep.activating` | Umschalten | Switch over |
| `updStep.done` | Fertig | Done |
| `updStep.failed` | Fehlgeschlagen | Failed |
| `updStepDone` | erledigt | done |
| `updStepCurrent` | läuft … | running … |
| `updStepPending` | ausstehend | pending |
| `updCurrentStep` | Aktueller Schritt: {step} | Current step: {step} |
| `updRestarting` | Der Dienst startet neu. Danach melden Sie sich erneut an. | The service is restarting. Afterwards, sign in again. |
| `updNoAnswer` | Oarfish antwortet gerade nicht. Die Seite fragt alle zwei Sekunden erneut. | Oarfish is not answering right now. The page asks again every two seconds. |
| `updRestartTimeout` | Der Dienst hat drei Minuten lang nicht geantwortet. Öffnen Sie die Seite später erneut. | The service has not answered for three minutes. Open the page again later. |
| `updJobFailed` | Das Update auf Version {version} wurde nicht ausgeführt. | The update to version {version} was not carried out. |
| `updInstallerTitle` | Installer nötig | Installer needed |
| `updInstallerText` | Diese Version lässt sich nicht von dieser Seite aus installieren. | This version cannot be installed from this page. |
| `updInstallerSteps` | Laden Sie install.sh von der Release-Seite der Version {version} herunter und lesen Sie es. Führen Sie es dann auf der Hardware mit sudo aus: | Download install.sh from the release page of version {version} and read it. Then run it on the hardware with sudo: |
| `updInstallerCommand` | sudo sh install.sh | sudo sh install.sh |
| `updInstallerKept` | Einstellungen und Konto bleiben erhalten. Die Installationsanleitung beschreibt die Schritte. | Your settings and your account are kept. The installation guide describes the steps. |
| `updInstallerDiffers` | Abweichende Bestandteile: | Components that differ: |
| `updInstallerReason.installer_required` | Sie ersetzt privilegierte Teile von Oarfish, die der installierte Update Helper nicht selbst ersetzen kann. | It replaces privileged parts of Oarfish that the installed update helper cannot replace by itself. |
| `updInstallerReason.key_changed` | Sie bringt einen Update Helper mit einem anderen Vertrauensschlüssel mit. Ein Schlüsselwechsel ist nur mit dem Installer möglich. | It brings an update helper with another trusted key. A change of the key is only possible with the installer. |
| `updInstallerReason.unit_rejected` | Eine ihrer Unit-Dateien entspricht nicht den Regeln des installierten Update Helpers. | One of its unit files does not match the rules of the installed update helper. |
| `updInstallerReason.requirements_not_met` | Sie stellt Anforderungen, die diese Hardware mit dem installierten Update Helper nicht erfüllt. | It has requirements that this hardware does not meet with the installed update helper. |
| `updResultHeading` | Letztes Update | Last update |
| `updResult.success` | Das Update auf Version {to} ist abgeschlossen. | The update to version {to} is complete. |
| `updResult.rolled_back` | Version {to} hat die Prüfung nach dem Start nicht bestanden. Oarfish hat Version {from} wiederhergestellt. | Version {to} did not pass the check after its start. Oarfish restored version {from}. |
| `updResult.components_rolled_back` | Die neuen Bestandteile haben nicht funktioniert. Oarfish hat die bisherigen wiederhergestellt. | The new components did not work. Oarfish restored the previous ones. |
| `updResult.rollback_failed` | Das Update auf Version {to} ist fehlgeschlagen, und Version {from} ließ sich nicht wiederherstellen. | The update to version {to} failed, and version {from} could not be restored. |
| `updResult.aborted` | Das Update auf Version {to} wurde abgebrochen. Sie können es erneut starten. | The update to version {to} was cancelled. You can start it again. |
| `updResultUnknown` | Das letzte Update endete mit einem Ergebnis, das diese Version nicht kennt. | The last update ended with a result that this version does not know. |
| `updResultComponentsUpdated` | Der Update Helper und seine Units wurden dabei ebenfalls ersetzt. | The update helper and its units were replaced as well. |
| `updResultComponentsStay` | Der neue Update Helper hat seine Prüfung bestanden und bleibt installiert. | The new update helper passed its check and stays installed. |
| `updResultLanUntested` | Die Seite konnte im lokalen Netz nicht geprüft werden, weil die Adresse der Hardware fehlte. Die Prüfung auf der Hardware selbst war erfolgreich. | The page could not be checked over the local network, because the address of the hardware was not there. The check on the hardware itself passed. |
| `updResultLanBrokenBefore` | Die Seite im lokalen Netz funktionierte schon vor dem Update nicht und tut es weiterhin nicht. Prüfen Sie den Zugriff aus dem lokalen Netz. | The page over the local network did not work before the update and still does not. Check access from the local network. |
| `updResultLanFailed` | Die Seite im lokalen Netz funktionierte mit der neuen Version nicht. | The page over the local network did not work with the new version. |
| `updComponentsReason.check` | Der neue Update Helper hat seine Prüfung beim ersten Start nicht bestanden. | The new update helper did not pass its check at its first start. |
| `updComponentsReason.interrupted` | Der Vorgang wurde unterbrochen, zum Beispiel durch einen Neustart oder einen Stromausfall. | The operation was interrupted, for example by a restart or a power cut. |
| `updComponentsReason.state` | Der gespeicherte Zustand des Update Helpers war nicht lesbar. | The saved state of the update helper could not be read. |
| `updComponentsReason.switch` | Ein Schritt beim Umschalten auf die neuen Bestandteile ist fehlgeschlagen. | A step of the switch to the new components failed. |
| `updKnownGoodDamaged` | Die gesicherten Bestandteile des Update Helpers sind beschädigt. Oarfish hat deshalb nichts umgeschaltet. | The saved components of the update helper are damaged. So Oarfish switched nothing. |
| `updShellNeeded` | Jetzt muss eine Person mit Zugang zur Kommandozeile der Hardware eingreifen. Die Installationsanleitung (INSTALL.md) beschreibt die Schritte. | Now a person with access to the command line of the hardware has to act. The installation guide (INSTALL.md) describes the steps. |
| `updResultRebuilt` | Der Update Helper hat seinen Zustand neu aufgebaut, weil die Zustandsdatei fehlte oder nicht lesbar war. | The update helper rebuilt its state because the state file was missing or could not be read. |
| `updOutcome.success` | Erfolgreich | Successful |
| `updOutcome.rolled_back` | Zurückgerollt | Rolled back |
| `updOutcome.components_rolled_back` | Bestandteile zurückgerollt | Components rolled back |
| `updOutcome.rollback_failed` | Wiederherstellung fehlgeschlagen | Restore failed |
| `updOutcome.aborted` | Abgebrochen | Cancelled |
| `updResultFinishedAt` | Beendet | Finished |
| `updCode` | Code | Code |
| `updErr.bad_request` | Die Anfrage war ungültig. Laden Sie die Seite neu und versuchen Sie es erneut. | The request was not valid. Reload the page and try again. |
| `updErr.busy` | Gerade läuft schon ein anderer Update-Vorgang. Warten Sie, bis er fertig ist. | Another update operation is running. Wait until it has finished. |
| `updErr.not_found` | Die angefragte Version wurde nicht gefunden. Prüfen Sie erneut auf Updates. | The requested version was not found. Check for updates again. |
| `updErr.signature_invalid` | Die Signatur des Releases ist ungültig. Diese Version wird nicht installiert. | The release signature is not valid. This version is not installed. |
| `updErr.checksum_mismatch` | Eine Prüfsumme stimmt nicht. Die Dateien sind beschädigt oder verändert. Diese Version wird nicht installiert. | A checksum does not match. The files are damaged or changed. This version is not installed. |
| `updErr.manifest_invalid` | Die Beschreibung des Releases (Manifest) ist ungültig. Diese Version wird nicht installiert. | The release description (manifest) is not valid. This version is not installed. |
| `updErr.downgrade_refused` | Diese Version ist älter als die installierte. Ein Downgrade ist hier nicht möglich. | This version is older than the installed one. A downgrade is not possible here. |
| `updErr.already_installed` | Diese Version ist schon installiert. | This version is already installed. |
| `updErr.requirements_not_met` | Diese Hardware erfüllt die Anforderungen dieser Version nicht. | This hardware does not meet the requirements of this version. |
| `updErr.helper_too_old` | Der installierte Update Helper ist für diese Version zu alt. Installieren Sie sie mit dem Installer. | The installed update helper is too old for this version. Install it with the installer. |
| `updErr.installer_required` | Diese Version muss mit dem Installer installiert werden. | This version must be installed with the installer. |
| `updErr.confirmation_required` | Diese Version braucht eine zusätzliche Bestätigung. | This version needs an additional confirmation. |
| `updErr.key_changed` | Diese Version ändert den Schlüssel, dem Oarfish vertraut. Das ist nur mit dem Installer möglich. | This version changes the key that Oarfish trusts. That is only possible with the installer. |
| `updErr.unit_rejected` | Eine Unit-Datei dieser Version wurde abgelehnt. Diese Version wird nicht installiert. | A unit file of this version was rejected. This version is not installed. |
| `updErr.components_damaged` | Die installierten Bestandteile des Update Helpers sind beschädigt. Führen Sie den Installer erneut aus. | The installed components of the update helper are damaged. Run the installer again. |
| `updErr.stage_expired` | Die vorbereitete Version ist abgelaufen. Prüfen Sie erneut und starten Sie das Update noch einmal. | The prepared version has expired. Check again and start the update once more. |
| `updErr.no_space` | Es ist nicht genug Speicherplatz frei. | There is not enough free storage space. |
| `updErr.current_unhealthy` | Die installierte Version besteht ihre eigene Prüfung nicht. Deshalb startet kein Update. | The installed version does not pass its own health check. So no update starts. |
| `updErr.cooldown` | Diese Version wurde vor Kurzem zurückgerollt. Versuchen Sie es später erneut. | This version was rolled back a short time ago. Try again later. |
| `updErr.key_list_invalid` | Die Liste der gültigen Release-Schlüssel lässt sich nicht prüfen. Diese Version wird nicht installiert. | The list of valid release keys could not be verified. This version is not installed. |
| `updErr.key_list_old` | Die Liste der Release-Schlüssel ist älter als die auf dieser Hardware. Die Hardware behält ihre Liste. | The list of release keys is older than the one on this hardware. The hardware keeps its list. |
| `updErr.key_list_conflict` | Eine Liste der Release-Schlüssel passt nicht zu der auf dieser Hardware. Die Hardware behält ihre Liste. | A list of release keys does not match the one on this hardware. The hardware keeps its list. |
| `updErr.key_revoked` | Diese Version wurde mit einem Schlüssel signiert, der nicht mehr gültig ist. Sie wird nicht installiert. | This version was signed with a key that is no longer valid. It is not installed. |
| `updErr.key_scope` | Diese Version wurde mit einem Schlüssel signiert, der sie nicht signieren darf. Sie wird nicht installiert. | This version was signed with a key that may not sign it. It is not installed. |
| `updErr.component_set_old` | Diese Version bringt ältere privilegierte Komponenten mit als die auf dieser Hardware. Sie wird nicht installiert. | This version brings older privileged components than the ones on this hardware. It is not installed. |
| `updErr.io_error` | Beim Lesen oder Schreiben auf der Hardware ist ein Fehler aufgetreten. | A read or write error occurred on the hardware. |
| `updErr.internal` | Ein interner Fehler ist aufgetreten. Versuchen Sie es erneut. | An internal error occurred. Try again. |
| `updErr.unavailable` | Der Update Helper ist nicht erreichbar. | The update helper cannot be reached. |
| `updErr.not_checked` | Prüfen Sie zuerst auf Updates. | Check for updates first. |
| `updErr.version_mismatch` | Das ist nicht die Version der letzten Prüfung. Prüfen Sie erneut. | This is not the version of the last check. Check again. |
| `updErr.version_unknown` | Die installierte Version ist keine Release-Version. Updates sind deshalb nicht möglich. | The installed version is not a release version. So updates are not possible. |
| `updErr.too_large` | Eine Datei des Releases ist größer als erlaubt. | A file of the release is larger than allowed. |
| `updErr.cache_error` | Der Zwischenspeicher für den Download ist nicht nutzbar. | The download cache cannot be used. |
| `updErr.bad_response` | Die Antwort war nicht verwendbar. Versuchen Sie es erneut. | The answer could not be used. Try again. |
| `updErr.dns_failure` | Der Name des Update-Servers ließ sich nicht auflösen. Prüfen Sie die Netzwerkverbindung der Hardware. | The name of the update server could not be resolved. Check the network connection of the hardware. |
| `updErr.tls_failure` | Die sichere Verbindung zum Update-Server ist fehlgeschlagen. Prüfen Sie Datum und Uhrzeit der Hardware. | The secure connection to the update server failed. Check the date and time of the hardware. |
| `updErr.timeout` | Der Update-Server hat nicht rechtzeitig geantwortet. Versuchen Sie es später erneut. | The update server did not answer in time. Try again later. |
| `updErr.unreachable` | Der Update-Server ist nicht erreichbar. Prüfen Sie die Netzwerkverbindung der Hardware. | The update server cannot be reached. Check the network connection of the hardware. |
| `updErr.rate_limited` | Der Update-Server nimmt im Moment keine weiteren Anfragen an. | The update server accepts no more requests for now. |
| `updErr.redirect_refused` | Der Update-Server hat auf ein nicht erlaubtes Ziel umgeleitet. Oarfish folgt dem nicht. | The update server redirected to a target that is not allowed. Oarfish does not follow it. |
| `updErr.cancelled` | Der Vorgang wurde abgebrochen. | The operation was cancelled. |
| `updErr.admin_required` | Die Bestätigung ist abgelaufen. Versuchen Sie es noch einmal. | The confirmation has expired. Try again. |
| `updErr.http` | Der Update-Server hat mit einem Fehler geantwortet. Versuchen Sie es später erneut. | The update server answered with an error. Try again later. |
| `updErr.request_rejected` | Die Anfrage wurde abgelehnt. Laden Sie die Seite neu und versuchen Sie es erneut. | The request was refused. Reload the page and try again. |
| `updErr.request_too_large` | Die Anfrage war zu groß. | The request was too large. |
| `updErr.update_unavailable` | Updates sind in dieser Ausgabe von Oarfish nicht verfügbar. | Updates are not available in this build of Oarfish. |
| `navActivity` | Aktivität | Activity |
| `activityTitle` | Aktivität | Activity |
| `actServicesHeading` | Dienste | Services |
| `actLoading` | Die Dienste werden gelesen … | Reading the services … |
| `actLoadError` | Die Dienste konnten nicht gelesen werden. | The services could not be read. |
| `actLoadErrorHint` | Versuchen Sie es in einigen Sekunden erneut. | Try again in a few seconds. |
| `actSystemdMissing` | Auf diesem System gibt es keine Dienstverwaltung durch systemd. | This system has no service management by systemd. |
| `actSystemdMissingHint` | Oarfish zeigt Dienste nur auf Systemen mit systemd an. | Oarfish shows services only on systems with systemd. |
| `actRefresh` | Aktualisieren | Refresh |
| `actRefreshing` | Wird gelesen … | Reading … |
| `actReadAt` | Gelesen: {time} | Read: {time} |
| `actModesPending` | Die Startmodi werden noch gelesen. Nicht geladene Dienste fehlen noch. | The start modes are still being read. Services that are not loaded are missing so far. |
| `actModesUnavailable` | Die Startmodi konnten nicht gelesen werden. Nicht geladene Dienste fehlen. | The start modes could not be read. Services that are not loaded are missing. |
| `actCounts` | {total} Dienste, davon {active} aktiv, {failed} fehlgeschlagen und {inactive} inaktiv. | {total} services: {active} active, {failed} failed and {inactive} inactive. |
| `actCountsTransition` | {total} Dienste, davon {active} aktiv, {failed} fehlgeschlagen, {inactive} inaktiv und {transition} im Übergang. | {total} services: {active} active, {failed} failed, {inactive} inactive and {transition} in transition. |
| `actFilterLabel` | Name oder Beschreibung enthält | Name or description contains |
| `actStateFilterLabel` | Zustand | State |
| `actFilter.all` | Alle | All |
| `actFilter.running` | Aktive | Running |
| `actFilterFailed` | Fehlgeschlagen ({count}) | Failed ({count}) |
| `actGroup.oarfish` | Oarfish | Oarfish |
| `actGroup.network` | Netzwerk und Zugriff | Network and access |
| `actGroup.apps` | Freigaben und Apps | Shares and apps |
| `actGroup.system` | System | System |
| `actMemoryBasis` | Speicher je Dienst: Daten und Programmcode im Arbeitsspeicher. Gemeinsam genutzter Code zählt bei jedem Dienst mit. | Memory per service: its data and program code in memory. Shared code counts for each service. |
| `actMemoryEstimated` | Speicher je Dienst ist hier geschätzt. | Memory per service is an estimate here. |
| `actShown` | {shown} von {total} Diensten angezeigt. | {shown} of {total} services shown. |
| `actNoMatch` | Kein Dienst passt zum Filter. | No service matches the filter. |
| `actNoServices` | Das System meldet keine Dienste. | The system reports no services. |
| `actShowMore` | Mehr anzeigen | Show more |
| `actTabProcesses` | Prozesse | Processes |
| `actTabChanges` | Änderungen | Changes |
| `actTabMonitoring` | Monitoring | Monitoring |
| `actFilter.inactive` | Inaktiv | Inactive |
| `actOwner` | Gehört zu | Belongs to |
| `actUser` | Benutzer | User |
| `actOwnerContainer` | Container | Container |
| `actOwnerSession` | Anmeldung | Sign-in |
| `actOwnerSystem` | System | System |
| `actProcLoading` | Die Prozesse werden gelesen … | Reading the processes … |
| `actProcError` | Die Prozesse konnten nicht gelesen werden. | The processes could not be read. |
| `actProcShown` | {shown} von {total} Prozessen. | {shown} of {total} processes. |
| `actTabJournal` | Protokoll | Journal |
| `actLogSince` | Zeitraum | Time range |
| `actLogWindow.15m` | Letzte 15 Minuten | Last 15 minutes |
| `actLogWindow.1h` | Letzte Stunde | Last hour |
| `actLogWindow.boot` | Seit dem Start | Since start |
| `actLogLevel` | Stufe | Level |
| `actLogPriority.all` | Alles | Everything |
| `actLogPriority.notice` | Ab Wichtig | Important and above |
| `actLogPriority.warning` | Ab Hinweis | Warning and above |
| `actLogPriority.error` | Nur Fehler | Errors only |
| `actLogRow.info` | Info | Info |
| `actLogRow.notice` | Wichtig | Important |
| `actLogRow.warning` | Hinweis | Warning |
| `actLogRow.error` | Fehler | Error |
| `actLogSource` | Quelle | Source |
| `actLogAllSources` | Alle Quellen | All sources |
| `actLogKernel` | Kernel | Kernel |
| `actLogSearch` | Text enthält … | Text contains … |
| `actLogReload` | Aktualisieren | Refresh |
| `actLogLoading` | Das Protokoll wird gelesen … | Reading the journal … |
| `actLogError` | Das Protokoll konnte nicht gelesen werden. | The journal could not be read. |
| `actLogUnavailable` | Für das Protokoll müssen die Bestandteile aktualisiert werden. | Update the components to read the journal. |
| `actLogWait` | Kurz warten und dann aktualisieren. | Wait a moment and refresh. |
| `actLogNone` | Keine Einträge. | No entries. |
| `actLogNoneYet` | Noch keine Treffer. „Mehr anzeigen“ sucht weiter. | No match yet. "Show more" searches on. |
| `actLogMasked` | Geheimnisse unkenntlich gemacht | Secrets masked |
| `actLogNote` | Erkannte Geheimnisse sind unkenntlich. | Recognised secrets are masked. |
| `auditAction.journal_read` | Protokoll gelesen | Journal read |
| `actChangesLoading` | Die Änderungen werden gelesen … | Reading the changes … |
| `actChangesError` | Die Änderungen konnten nicht gelesen werden. | The changes could not be read. |
| `actChangesShown` | {shown} von {total} Einträgen. | {shown} of {total} entries. |
| `actChangesNewest` | {shown} von {total} neuesten Einträgen. | {shown} of the newest {total} entries. |
| `actKindLabel` | Art der Änderung | Kind of change |
| `actKind.all` | Alle Arten | All kinds |
| `actKind.login` | Anmeldung und Konto | Sign-in and account |
| `actKind.apps` | Dienste und Apps | Services and apps |
| `actKind.system` | System und Update | System and update |
| `actColTime` | Zeit | Time |
| `actColAccount` | Konto | Account |
| `actColWhat` | Was | What |
| `actColTarget` | Ziel | Target |
| `actColResult` | Ergebnis | Result |
| `actDone` | ausgeführt | done |
| `actNotDone` | nicht ausgeführt | not done |
| `actSetting.lan` | Zugriff im Heimnetz | Access in the local network |
| `actSetting.certificate` | Zertifikat | Certificate |
| `actSetting.update_notice` | Update-Hinweis | Update notice |
| `actSetting.update_channel` | Update-Kanal | Update channel |
| `actSetting.tailnet` | Tailnet-Zugriff | Tailnet access |
| `actSetting.hostname` | Hostname | Host name |
| `auditAction.request_rejected` | Anfrage abgelehnt | Request refused |
| `auditAction.update_finished` | Update beendet | Update finished |
| `auditAction.admin_closed` | Admin-Modus beendet | Administration mode closed |
| `auditAction.setting_confirmed` | Einstellung bestätigt | Setting confirmed |
| `auditAction.setting_rolled_back` | Einstellung zurückgenommen | Setting taken back |
| `auditAction.files_created` | Neu angelegt (Dateien) | Created (files) |
| `auditAction.files_renamed` | Umbenannt (Dateien) | Renamed (files) |
| `auditAction.files_moved` | Verschoben (Dateien) | Moved (files) |
| `auditAction.files_copied` | Kopiert (Dateien) | Copied (files) |
| `auditAction.files_deleted` | Gelöscht (Dateien) | Deleted (files) |
| `auditAction.files_restored` | Wiederhergestellt (Dateien) | Restored (files) |
| `auditAction.files_uploaded` | Hochgeladen | Uploaded |
| `auditAction.files_saved` | Datei gespeichert | File saved |
| `auditAction.files_mode_changed` | Rechte geändert (Dateien) | Permissions changed (files) |
| `auditAction.files_cancelled` | Dateivorgang abgebrochen | File operation cancelled |
| `auditAction.storage_mounted` | Laufwerk eingehängt | Drive mounted |
| `auditAction.storage_unmounted` | Laufwerk ausgehängt | Drive unmounted |
| `auditAction.storage_formatted` | Laufwerk formatiert | Drive formatted |
| `auditAction.storage_array_created` | RAID angelegt | RAID created |
| `auditAction.storage_array_extended` | RAID erweitert | RAID extended |
| `auditAction.storage_array_removed` | RAID entfernt | RAID removed |
| `auditAction.storage_tool_installed` | Werkzeug für Laufwerke installiert | Drive tool installed |
| `auditAction.storage_failed` | Laufwerk-Vorgang fehlgeschlagen | Drive operation failed |
| `auditAction.storage_array_formatted` | RAID formatiert | RAID formatted |
| `auditAction.storage_array_check_started` | RAID-Prüfung gestartet | RAID check started |
| `auditAction.storage_array_check_stopped` | RAID-Prüfung angehalten | RAID check stopped |
| `auditAction.os_checked` | Nach System-Updates gesucht | Looked for system updates |
| `auditAction.os_updated` | System aktualisiert | System updated |
| `auditAction.os_repaired` | Paketverwaltung repariert | Package manager repaired |
| `auditAction.os_failed` | System-Update fehlgeschlagen | System update failed |
| `auditAction.share_added` | Freigabe hinzugefügt | Share added |
| `auditAction.share_removed` | Freigabe entfernt | Share removed |
| `auditAction.share_mounted` | Freigabe verbunden | Share connected |
| `auditAction.share_unmounted` | Freigabe getrennt | Share disconnected |
| `auditAction.share_failed` | Freigabe-Vorgang fehlgeschlagen | Share operation failed |
| `auditAction.account_user_failed` | Benutzer-Vorgang fehlgeschlagen | User operation failed |
| `auditAction.backup_created` | Sicherung erstellt | Backup created |
| `auditAction.backup_failed` | Sicherung fehlgeschlagen | Backup failed |
| `auditAction.backup_restored` | Einstellungen wiederhergestellt | Settings restored |
| `auditAction.backup_restore_failed` | Wiederherstellen fehlgeschlagen | Restore failed |
| `auditAction.board_list_installed` | Board-Profile installiert | Board profiles installed |
| `auditAction.plugin_installed` | Erweiterung installiert | Plugin installed |
| `auditAction.plugin_approved` | Berechtigungen einer Erweiterung bestätigt | Permissions of a plugin approved |
| `auditAction.plugin_revoked` | Berechtigung einer Erweiterung entzogen | Permission of a plugin revoked |
| `auditAction.plugin_activated` | Erweiterung eingeschaltet | Plugin turned on |
| `auditAction.plugin_deactivated` | Erweiterung ausgeschaltet | Plugin turned off |
| `auditAction.plugin_removed` | Erweiterung entfernt | Plugin removed |
| `auditAction.plugin_data_deleted` | Daten einer Erweiterung gelöscht | Data of a plugin deleted |
| `auditAction.plugin_failed` | Erweiterung fehlgeschlagen | Plugin failed |
| `auditAction.host_use_confirmed` | Nutzung eines Systemobjekts bestätigt | Use of a host object confirmed |
| `auditAction.engine_installed` | Container-Engine installiert | Container engine installed |
| `auditAction.engine_memory_on` | Speichergrenzen für Container eingeschaltet | Container memory limits switched on |
| `auditAction.container_deployed` | App eingerichtet | App set up |
| `auditAction.container_removed` | App entfernt | App removed |
| `auditAction.container_image_removed` | Image gelöscht | Image deleted |
| `auditAction.container_inspected` | App-Details angesehen | App details viewed |
| `auditAction.container_log_read` | Protokoll einer App gelesen | Log of an app read |
| `auditAction.container_updated` | App aktualisiert | App updated |
| `auditAction.container_update_undone` | App auf vorige Version zurückgesetzt | App set back to its previous version |
| `auditAction.container_settings_read` | Einstellungen einer App gelesen | Settings of an app read |
| `auditAction.container_settings_changed` | Einstellungen einer App geändert | Settings of an app changed |
| `auditAction.container_previous_deleted` | Alte Version einer App gelöscht | Old version of an app deleted |
| `auditAction.container_data_removed` | App mit Daten entfernt | App removed with its data |
| `auditAction.container_place_set` | Speicherort für Apps gewählt | Place for apps chosen |
| `auditAction.container_limits_set` | Grenzen für Apps geändert | Limits for apps changed |
| `auditAction.container_auto_on` | Automatische Updates eingeschaltet | Automatic updates switched on |
| `auditAction.container_auto_off` | Automatische Updates ausgeschaltet | Automatic updates switched off |
| `auditAction.registry_added` | Registry-Anmeldung gespeichert | Registry sign-in saved |
| `auditAction.registry_removed` | Registry-Anmeldung entfernt | Registry sign-in removed |
| `auditAction.container_failed` | Container-Aktion fehlgeschlagen | Container step failed |
| `auditAction.container_restarted` | Container neu gestartet | Container restarted |
| `auditAction.container_started` | Container gestartet | Container started |
| `auditAction.container_stopped` | Container gestoppt | Container stopped |
| `auditAction.engine_removed` | Container-Engine entfernt | Container engine removed |
| `auditAction.engine_failed` | Container-Engine-Vorgang fehlgeschlagen | Container engine operation failed |
| `auditAction.tailscale_installed` | Tailscale installiert | Tailscale installed |
| `auditAction.tailscale_removed` | Tailscale entfernt | Tailscale removed |
| `auditAction.tailscale_login_started` | Tailscale-Anmeldung begonnen | Tailscale sign-in started |
| `auditAction.tailscale_connected` | Tailscale verbunden | Tailscale connected |
| `auditAction.tailscale_disconnected` | Tailscale getrennt | Tailscale disconnected |
| `auditAction.tailscale_logged_out` | Von Tailscale abgemeldet | Signed out of Tailscale |
| `auditAction.tailscale_failed` | Tailscale-Vorgang fehlgeschlagen | Tailscale operation failed |
| `actColName` | Dienst | Service |
| `actColNote` | Besonderheit | Note |
| `actStartMode` | Startmodus | Start mode |
| `actNoDescription` | Keine Beschreibung | No description |
| `actActionsFor` | Aktionen für {name} | Actions for {name} |
| `actClose` | Schließen | Close |
| `actStart` | Start | Start |
| `actStop` | Stop | Stop |
| `actRestart` | Neustart | Restart |
| `actEffect.start` | Der Dienst wird gestartet. Der Startmodus ändert sich nicht. | The service is started. Its start mode does not change. |
| `actEffect.stop` | Der Dienst wird beendet. Was von ihm abhängt, kann ausfallen. | The service is stopped. What depends on it can fail. |
| `actEffect.restart` | Der Dienst wird beendet und neu gestartet. Offene Verbindungen zu ihm werden getrennt. | The service is stopped and started again. Open connections to it are closed. |
| `actCritical.network` | Dieser Dienst gehört zum Netzwerk. Ein Neustart kann die Verbindung zur Hardware kurz unterbrechen. | This service is part of the network. A restart can briefly interrupt the connection to the hardware. |
| `actCritical.ssh` | Dieser Dienst ermöglicht den Zugang per SSH. Ein Neustart trennt bestehende SSH-Verbindungen, auch einen SSH-Tunnel zu Oarfish. | This service provides access by SSH. A restart closes existing SSH connections, including an SSH tunnel to Oarfish. |
| `actCritical.sshLan` | Dieser Dienst ermöglicht den Zugang per SSH. Ein Neustart trennt bestehende SSH-Verbindungen. | This service provides access by SSH. A restart closes existing SSH connections. |
| `actCritical.remote_access` | Dieser Dienst ermöglicht den Zugang über Tailscale. Ein Neustart trennt diese Verbindung kurz. | This service provides access through Tailscale. A restart briefly closes this connection. |
| `actCritical.container` | Dieser Dienst führt Container aus. Ein Stopp oder Neustart beendet laufende Container. | This service runs containers. A stop or restart ends running containers. |
| `actCritical.time` | Dieser Dienst hält die Uhrzeit aktuell. Ohne ihn kann die Uhrzeit abweichen. | This service keeps the time current. Without it the time can drift. |
| `actRestartOnlyNote` | Diesen Dienst können Sie nur neu starten. Ein Stopp würde den Zugang zur Hardware trennen. | You can only restart this service. Stopping it would cut the access to the hardware. |
| `actDeniedNote` | Diesen Dienst verwaltet Oarfish nicht. Er wird für Oarfish selbst oder für den Systemstart gebraucht. | Oarfish does not manage this service. It is needed by Oarfish itself or by the system start. |
| `actKind.network` | Netzwerk | Network |
| `actKind.ssh` | SSH | SSH |
| `actKind.remote_access` | Fernzugang | Remote access |
| `actKind.container` | Container | Containers |
| `actKind.time` | Uhrzeit | Time |
| `actKind.other` | Sonstiges | Other |
| `actCriticalRow` | Kritischer Dienst: {kind} | Critical service: {kind} |
| `actRestartOnlyRow` | Nur Neustart | Restart only |
| `actDeniedRow` | Nicht von Oarfish verwaltet | Not managed by Oarfish |
| `actState.active` | aktiv | active |
| `actState.reloading` | lädt neu | reloading |
| `actState.inactive` | inaktiv | inactive |
| `actState.failed` | fehlgeschlagen | failed |
| `actState.activating` | startet | starting |
| `actState.deactivating` | stoppt | stopping |
| `actState.maintenance` | Wartung | maintenance |
| `actState.refreshing` | aktualisiert | refreshing |
| `actMode.enabled` | Automatisch | Automatic |
| `actMode.enabled-runtime` | Automatisch bis zum Neustart | Automatic until the next restart |
| `actMode.disabled` | Manuell | Manual |
| `actMode.static` | Nur bei Bedarf | Only on demand |
| `actMode.masked` | Gesperrt | Blocked |
| `actMode.indirect` | Indirekt | Indirect |
| `actMode.linked` | Verknüpft | Linked |
| `actMode.generated` | Erzeugt | Generated |
| `actMode.transient` | Vorübergehend | Temporary |
| `actRunning` | {action} für {name} läuft … | {action} for {name} is running … |
| `actResultFor` | {action} für {name}. | {action} for {name}. |
| `actResultSuccess` | Die Aktion wurde ausgeführt. Zustand jetzt: {state}. Ein späterer Ausfall wird nicht geprüft. | The action was carried out. State now: {state}. A later failure is not checked. |
| `svcErr.bad_request` | Die Aktion ist fehlgeschlagen. Laden Sie die Seite neu und versuchen Sie es erneut. | The action failed. Reload the page and try again. |
| `svcErr.busy` | Eine andere Aktion läuft noch. Warten Sie, bis sie beendet ist. | Another action is still running. Wait until it has finished. |
| `svcErr.rate_limited` | Zu viele Aktionen in kurzer Zeit. Eine neue Aktion ist in {duration} möglich. | Too many actions in a short time. A new action is possible in {duration}. |
| `svcErr.unit_invalid` | Der Dienstname ist ungültig. | The service name is not valid. |
| `svcErr.unit_unknown` | Das System kennt diesen Dienst nicht mehr. Laden Sie die Liste neu. | The system no longer knows this service. Reload the list. |
| `svcErr.unit_not_canonical` | Dieser Name ist ein weiterer Name eines Dienstes. Wählen Sie den Dienst in der Liste. | This name is another name of a service. Choose the service in the list. |
| `svcErr.unit_denied` | Diesen Dienst verwaltet Oarfish nicht. Er wird für Oarfish selbst oder für den Systemstart gebraucht. | Oarfish does not manage this service. It is needed by Oarfish itself or by the system start. |
| `svcErr.unit_masked` | Dieser Dienst ist gesperrt (maskiert) und lässt sich nicht starten. | This service is masked and cannot be started. |
| `svcErr.unit_transient` | Dieser Dienst wurde nur vorübergehend angelegt. Oarfish verwaltet ihn nicht. | This service was created only temporarily. Oarfish does not manage it. |
| `svcErr.unit_oneshot` | Dieser Dienst führt eine einmalige Aufgabe aus. Oarfish verwaltet solche Aufgaben nicht. | This service runs a one-time task. Oarfish does not manage such tasks. |
| `svcErr.unit_template` | Diese Vorlage lässt sich nicht direkt starten. | This template cannot be started directly. |
| `svcErr.refused_by_unit` | Der Dienst lässt diese Aktion nicht zu. | The service does not allow this action. |
| `svcErr.operation_not_offered` | Diesen Dienst können Sie nur neu starten. Ein Stopp würde den Zugang zur Hardware trennen. | You can only restart this service. Stopping it would cut the access to the hardware. |
| `svcErr.already_in_state` | Der Dienst ist bereits in diesem Zustand. | The service is already in this state. |
| `svcErr.job_failed` | Die Aktion ist fehlgeschlagen. Zustand jetzt: {state}. | The action failed. State now: {state}. |
| `svcErr.timeout` | Die Aktion dauert zu lange. Das System führt sie vielleicht noch aus. Laden Sie die Liste gleich neu. | The action takes too long. The system may still be running it. Reload the list in a moment. |
| `svcErr.state_unexpected` | Die Aktion wurde ausgeführt, aber der Dienst hat nicht den erwarteten Zustand. Zustand jetzt: {state}. | The action ran, but the service is not in the expected state. State now: {state}. |
| `svcErr.internal` | Die Aktion ist fehlgeschlagen. Versuchen Sie es erneut. | The action failed. Try again. |
| `svcErr.unavailable` | Der Privilege Broker ist nicht erreichbar. Die Liste bleibt sichtbar, Aktionen sind nicht möglich. | The privilege broker cannot be reached. The list stays visible; actions are not possible. |
| `svcErr.admin_required` | Die Bestätigung ist abgelaufen. Versuchen Sie es noch einmal. | The confirmation has expired. Try again. |
| `svcErr.invalid_request` | Die Anfrage wurde abgelehnt. Laden Sie die Seite neu und versuchen Sie es erneut. | The request was refused. Reload the page and try again. |
| `pwrHeading` | Neustart und Herunterfahren | Restart and shutdown |
| `pwrReboot` | Neu starten | Restart |
| `pwrPoweroff` | Herunterfahren | Shut down |
| `pwrRebootTitle` | {host} neu starten? | Restart {host}? |
| `pwrRebootBody` | Die Dienste werden gestoppt und starten wieder, sobald {host} neu gestartet ist. | The services stop and start again as soon as {host} has restarted. |
| `pwrPoweroffTitle` | {host} herunterfahren? | Shut down {host}? |
| `pwrPoweroffBody` | {host} schaltet sich aus und startet nicht von selbst wieder. Zum Einschalten trennen Sie kurz den Strom. | {host} switches off and does not start again by itself. To switch it on, disconnect the power for a moment. |
| `pwrTunnel` | Wenn Sie über einen SSH-Tunnel verbunden sind, bauen Sie ihn danach neu auf. | If you are connected through an SSH tunnel, set it up again afterwards. |
| `pwrWaitingHeading` | Wartende Aktionen | Waiting actions |
| `pwrWaitingError` | Die wartenden Aktionen konnten nicht gelesen werden. | The waiting actions could not be read. |
| `pwrWait.update_staged` | Ein vorbereitetes Update wird verworfen. | A prepared update will be discarded. |
| `pwrWait.update_running` | Gerade läuft ein Oarfish-Update. | An Oarfish update is running. |
| `pwrWait.service_action_running` | Eine Dienstaktion läuft noch. | A service action is still running. |
| `pwrWait.other_sessions.one` | Eine weitere Oarfish-Sitzung endet. | One other Oarfish session ends. |
| `pwrWait.other_sessions.many` | {count} weitere Oarfish-Sitzungen enden. | {count} other Oarfish sessions end. |
| `pwrWait.other_views.one` | Eine geöffnete Live-Ansicht verliert die Verbindung. | One open live view loses its connection. |
| `pwrWait.other_views.many` | {count} geöffnete Live-Ansichten verlieren die Verbindung. | {count} open live views lose their connection. |
| `pwrWait.other` | Eine weitere Aktion wartet. | Another action is waiting. |
| `pwrWorking` | Wird gesendet … | Sending … |
| `adminBarLabel` | Administrationsmodus | Administration mode |
| `adminHeader` | Admin · {min} Min. | Admin · {min} min. |
| `adminTime` | Nach dem Passwort eingeschaltet für | Stays on after the password for |
| `adminTimeMinutes` | {n} Minuten | {n} minutes |
| `adminTimeSession` | Bis zum Abmelden | Until sign-out |
| `adminTimeNext` | Gilt ab dem nächsten Einschalten. | Applies from the next time it is turned on. |
| `adminTimeRisk` | Gilt ab dem nächsten Einschalten. Wer dann an diesen Browser kommt, kann ohne Passwort Änderungen machen. | Applies from the next time it is turned on. Whoever gets to this browser can then make changes without the password. |
| `adminHeaderSession` | Admin-Modus an | Admin mode on |
| `adminEnd` | Administrationsmodus beenden | End administration mode |
| `adminEndShort` | Beenden | End |
| `adminDialogTitle` | Passwort bestätigen | Confirm password |
| `adminDialogBody` | Für Änderungen am System braucht es Ihr Anmeldepasswort. | Changes to the system need your sign-in password. |
| `adminPasswordLabel` | Passwort | Password |
| `adminPasswordNeeded` | Geben Sie Ihr Passwort ein. | Enter your password. |
| `adminConfirmLabel` | Zum Bestätigen: Ihr Anmeldepasswort | To confirm: your sign-in password |
| `adminOpen` | Bestätigen | Confirm |
| `adminMenuOn` | Admin-Modus einschalten | Turn on admin mode |
| `adminMenuOff` | Admin-Modus beenden | Turn off admin mode |
| `adminWorking` | Wird geprüft … | Checking … |
| `adminErr.wrong_password` | Das Passwort ist falsch. | The password is wrong. |
| `adminErr.rate_limited` | Zu viele Versuche. Versuchen Sie es in {duration} erneut. | Too many attempts. Try again in {duration}. |
| `adminErr.too_many_grants` | Der Administrationsmodus ist in zu vielen Sitzungen offen. Beenden Sie ihn in einer anderen Sitzung. | The administration mode is open in too many sessions. End it in another session. |
| `adminErr.unavailable` | Der Privilege Broker ist nicht erreichbar. Der Administrationsmodus kann nicht geöffnet werden. | The privilege broker cannot be reached. The administration mode cannot be opened. |
| `adminErr.internal` | Der Administrationsmodus konnte nicht geöffnet werden. Versuchen Sie es erneut. | The administration mode could not be opened. Try again. |
| `adminErr.admin_unavailable` | Der Administrationsmodus gibt es in dieser Ausgabe von Oarfish nicht. | This build of Oarfish has no administration mode. |
| `adminErr.verifier_mismatch` | Das Passwort für die Administration und das Passwort des Kontos sind verschieden. Die Wiederherstellung steht in docs/AUTH.md unter „Lost password“. | The administration password and the account password differ. docs/AUTH.md describes the recovery under “Lost password”. |
| `adminErr.open_rate_limited` | Zu viele Versuche. Versuchen Sie es in einer Minute erneut. | Too many attempts. Try again in a minute. |
| `pwrErr.update_running` | Gerade läuft ein Oarfish-Update. Neustart und Herunterfahren sind erst danach möglich. | An Oarfish update is running. Restart and shutdown are possible only after it. |
| `pwrErr.admin_required` | Die Bestätigung ist abgelaufen. Versuchen Sie es noch einmal. | The confirmation has expired. Try again. |
| `pwrErr.too_early` | Die Hardware ist erst vor Kurzem gestartet. Neustart und Herunterfahren gehen frühestens drei Minuten nach dem Start. | The hardware has only just started. Restart and shutdown are possible three minutes after the start at the earliest. |
| `pwrErr.already_requested` | Neustart oder Herunterfahren wurde bereits angefordert. | A restart or shutdown was already requested. |
| `pwrErr.busy` | Eine andere Aktion läuft noch. Warten Sie, bis sie beendet ist. | Another action is still running. Wait until it has finished. |
| `pwrErr.unavailable` | Der Privilege Broker ist nicht erreichbar. Neustart und Herunterfahren sind nicht möglich. | The privilege broker cannot be reached. Restart and shutdown are not possible. |
| `pwrErr.job_failed` | Das System hat die Aktion nicht angenommen. Versuchen Sie es erneut. | The system did not accept the action. Try again. |
| `pwrErr.timeout` | Das System hat nicht rechtzeitig geantwortet. Die Aktion läuft vielleicht noch. | The system did not answer in time. The action may still be running. |
| `pwrErr.internal` | Die Aktion ist fehlgeschlagen. Versuchen Sie es erneut. | The action failed. Try again. |
| `pwrErr.bad_request` | Die Aktion ist fehlgeschlagen. Laden Sie die Seite neu und versuchen Sie es erneut. | The action failed. Reload the page and try again. |
| `pwrStatusReboot` | Neustart angefordert | Restart requested |
| `pwrStatusPoweroff` | Herunterfahren angefordert | Shutdown requested |
| `pwrAfterReboot` | {host} ist wieder erreichbar. Die Anmeldung wird geöffnet … | {host} can be reached again. Opening the sign-in … |
| `pwrSignIn` | Zur Anmeldung | Go to the sign-in |
| `pwrRebootLate` | {host} antwortet noch nicht. Prüfen Sie Strom und Netzwerk. | {host} does not answer yet. Check the power supply and the network. |
| `pwrDuringPoweroff` | {host} fährt herunter … | {host} is shutting down … |
| `pwrAfterPoweroff` | {host} antwortet nicht mehr. Nach dem Herunterfahren ist das erwartet. | {host} no longer answers. After a shutdown this is expected. |
| `pwrPoweroffAfter` | Bis dahin ist {host} nicht erreichbar. | Until then {host} cannot be reached. |
| `pwrRebootAfter` | Diese Seite verbindet sich von selbst wieder und öffnet die Anmeldung. | This page reconnects by itself and opens the sign-in. |
| `pwrHostUnknown` | Hardware | Hardware |
| `pwrRebootHeading` | {host} startet neu | {host} is restarting |
| `pwrOffHeading` | {host} fährt herunter | {host} is shutting down |
| `pwrSecondsLeft` | Noch {seconds} Sekunden. | {seconds} seconds left. |
| `pwrRetry` | Erneut versuchen | Try again |

**Settings page and update notice (SET1).**

| Key | Deutsch | English |
|---|---|---|
| `navSettings` | Einstellungen | Settings |
| `settingsTitle` | Einstellungen | Settings |
| `netAreasLabel` | Bereiche der Netzwerkseite | Areas of the network page |
| `netAreaOverview` | Übersicht | Overview |
| `netAreaSettings` | Einstellungen | Settings |
| `setAreasLabel` | Bereiche der Einstellungen | Areas of the settings |
| `setAreaGeneral` | Allgemein | General |
| `setAreaUpdate` | Update | Update |
| `setLoading` | Einstellungen werden geladen … | Loading the settings … |
| `setLoadError` | Die Einstellungen konnten nicht geladen werden. | The settings could not be loaded. |
| `setReadFailed` | Der neue Stand konnte nicht gelesen werden. Laden Sie die Seite neu. | The new state could not be read. Reload the page. |
| `setOn` | Ein | On |
| `setOff` | Aus | Off |
| `setLanHeading` | Hostname & lokaler Zugriff | Hostname & local access |
| `setLanState` | Im Heimnetz | Home network |
| `setNoAddress` | Zurzeit keine Adresse. Prüfen Sie die Netzwerkverbindung. | No address at the moment. Check the network connection. |
| `setFingerprints` | Fingerabdrücke (SHA-256) | Fingerprints (SHA-256) |
| `setCertFingerprint` | Zertifikat | Certificate |
| `setKeyFingerprint` | Öffentlicher Schlüssel | Public key |
| `setLanOffHint` | Erreichbar nur auf der Hardware selbst oder über einen SSH-Tunnel. | Reachable only on the hardware itself or through an SSH tunnel. |
| `setLanSwitchOn` | Zugriff einschalten | Switch access on |
| `setLanSwitchOff` | Zugriff ausschalten | Switch access off |
| `setLanOffPath` | Den Zugriff im Heimnetz können Sie nur direkt auf der Hardware oder über einen SSH-Tunnel ausschalten. | You can switch off access in the home network only directly on the hardware or through an SSH tunnel. |
| `setCertNew` | Neues Zertifikat | New certificate |
| `setCertWarning` | Schlüssel und Zertifikat werden neu erstellt. Der Browser warnt danach erneut. | The key and the certificate are made new. The browser will warn again. |
| `setCertFromLan` | Ihre Verbindung endet dabei. Laden Sie die Seite innerhalb von 3 Minuten neu, prüfen Sie, was der Browser anzeigt, und bestätigen Sie die Änderung. | Your connection ends with it. Reload the page within 3 minutes, check the warning and confirm the change. |
| `setCertMake` | Zertifikat erstellen | Make certificate |
| `setCertCompare` | Der Browser warnt erneut. Vergleichen Sie die neuen Fingerabdrücke oben mit denen, die der Browser anzeigt. | The browser will warn again. Compare the new fingerprints above with those in the warning. |
| `setCertConnectionEnded` | Die Verbindung wurde beendet. Laden Sie die Seite neu. Der Browser warnt erneut. Bestätigen Sie die Änderung innerhalb von 3 Minuten, sonst nimmt Oarfish sie zurück. | The connection was ended. Reload the page. The browser will warn again. Confirm the change within 3 minutes, or Oarfish takes it back. |
| `setCancel` | Abbrechen | Cancel |
| `setPendingHeading` | Wartet auf Bestätigung: {change} | Waiting for confirmation: {change} |
| `setPendingSeconds` | Noch {seconds} Sekunden, dann nimmt Oarfish die Änderung zurück. | {seconds} seconds left, then Oarfish takes the change back. |
| `setConfirm` | Änderung bestätigen | Confirm change |
| `setConfirmElsewhere` | Bestätigen Sie auf der Hardware selbst oder über einen SSH-Tunnel, nicht aus dem lokalen Netz. | Confirm on the hardware itself or through an SSH tunnel, not from the local network. |
| `setConfirmed` | Die Änderung ist bestätigt. | The change is confirmed. |
| `setRolledBack` | Eine Änderung wurde zurückgenommen: {change}, {time}. | A change was taken back: {change}, {time}. |
| `setDismiss` | Hinweis schließen | Dismiss notice |
| `setKindLanOn` | Zugriff eingeschaltet | access switched on |
| `setKindLanOff` | Zugriff ausgeschaltet | access switched off |
| `setKindCertificate` | neues Zertifikat | new certificate |
| `setTailnetHeading` | Zugriff über Tailnet | Access through the tailnet |
| `setTailnetState` | Im Tailnet | Tailnet |
| `setTailnetHint` | Hardware in Ihrem Tailnet erreicht Oarfish dann über die Tailnet-Adresse dieser Hardware. Die Anmeldung bleibt nötig. | Hardware in your tailnet then reaches Oarfish at the tailnet address of this hardware. Signing in is still needed. |
| `setTailnetSwitchOn` | Zugriff über Tailnet einschalten | Switch tailnet access on |
| `setTailnetSwitchOff` | Zugriff über Tailnet ausschalten | Switch tailnet access off |
| `setTailnetWarning` | Auch andere Dienste dieser Hardware, die auf allen Adressen lauschen, zum Beispiel SSH, sind dann aus Ihrem Tailnet erreichbar. Beschränken können Sie das in den Zugriffsregeln Ihres Tailnets. | Other services that listen on all addresses, for example SSH, can then be reached from your tailnet too. You can limit that in the access rules of your tailnet. |
| `setTailnetCert` | Das Zertifikat bekommt die Tailnet-Adresse dazu. Der Browser warnt danach einmal erneut, auch im lokalen Netz. | The certificate gets the tailnet address too. The browser then warns once more, on the local network as well. |
| `setTailnetFirewall` | Eine Firewall auf der Hardware kann den Zugriff blockieren. Dann nimmt Oarfish die Änderung nach 3 Minuten zurück. | A firewall on the hardware can block the access. Oarfish then takes the change back after 3 minutes. |
| `setTailnetConfirmHint` | Bestätigen Sie die Änderung innerhalb von 3 Minuten über die neue Adresse oder hier, sonst nimmt Oarfish sie zurück. | Confirm the change within 3 minutes over the new address or here, or Oarfish takes it back. |
| `setTailnetOffPath` | Ausschalten geht nicht über das Tailnet, weil die Verbindung sonst endet. Nutzen Sie das lokale Netz. | Switching off does not work over the tailnet, because the connection would end. Use the local network. |
| `setTailnetNoAddress` | Zurzeit keine Tailnet-Adresse. Prüfen Sie die Verbindung von Tailscale. | No tailnet address at the moment. Check the connection of Tailscale. |
| `setTailnetReasonLan` | Schalten Sie zuerst den Zugriff aus dem lokalen Netz ein. | Switch access from the local network on first. |
| `setTailnetReason_broker_unavailable` | Der Systemdienst von Oarfish antwortet gerade nicht. | The system service of Oarfish does not answer at the moment. |
| `setTailnetReason_needs_component_set` | Das kommt mit dem nächsten Update der Systemteile von Oarfish. | This comes with the next update of the system parts of Oarfish. |
| `setTailnetReason_plugin_inactive` | Die Erweiterung Tailscale ist nicht aktiv. | The extension Tailscale is not active. |
| `setTailnetReason_not_managed` | Nur für ein Tailscale, das Oarfish eingerichtet hat. | Only for a Tailscale that Oarfish set up. |
| `setTailnetReason_not_connected` | Tailscale ist nicht verbunden. | Tailscale is not connected. |
| `setKindTailnetOn` | Zugriff über Tailnet eingeschaltet | tailnet access switched on |
| `setErrTailnetOn` | Schalten Sie zuerst den Zugriff über Tailnet aus. | Switch access through the tailnet off first. |
| `setErrTailnetUnavailable` | Der Zugriff über Tailnet lässt sich gerade nicht einschalten. | Access through the tailnet cannot be switched on at the moment. |
| `hnLabel` | Hostname | Host name |
| `hnChange` | Ändern | Change |
| `hnDialogTitle` | Hostnamen ändern | Change the host name |
| `hnField` | Neuer Name | New name |
| `hnRule` | Kleine Buchstaben, Ziffern und Bindestriche, höchstens 63 Zeichen. | Lower-case letters, digits and hyphens, at most 63 characters. |
| `hnInvalid` | Dieser Name geht nicht. Erlaubt sind kleine Buchstaben, Ziffern und Bindestriche, nicht am Anfang oder Ende und nicht nur Ziffern. | This name does not work. Use lower-case letters, digits and hyphens, no hyphen at the start or end, and not only digits. |
| `hnSame` | Die Hardware heißt schon so. | The hardware already has this name. |
| `hnNewAddress` | Neue Adresse: {url} | New address: {url} |
| `hnAddressesStay` | Weiter erreichbar unter: {addresses} | Still reachable at: {addresses} |
| `hnCertificate` | Der Browser warnt neu, auch wenn der alte Name zurückkommt. Der Fingerabdruck des Schlüssels bleibt gleich. | The browser warns again, also when the old name comes back. The fingerprint of the key stays the same. |
| `hnTailscale` | In Ihrem Tailnet gilt der neue Name erst nach einem Neustart der Hardware. | In your tailnet the new name applies only after a restart of the hardware. |
| `hnConfirmHint` | Bestätigen Sie danach innerhalb von 3 Minuten, sonst kommt der alte Name zurück. | Confirm within 3 minutes afterwards, or the old name comes back. |
| `hnSubmit` | Namen ändern | Change name |
| `hnWorking` | Name wird geändert … | Changing the name … |
| `hnPendingHeading` | Neuer Name: {name} | New name: {name} |
| `hnPendingSeconds` | Noch {seconds} Sekunden, dann kommt der alte Name zurück. | {seconds} seconds left, then the old name comes back. |
| `hnOverHeading` | Die 3 Minuten sind um | The 3 minutes are over |
| `hnOver` | Der alte Name kommt zurück. Laden Sie die Seite neu, wenn hier nichts weitergeht. Der Browser kann dabei noch einmal vor dem Zertifikat warnen, das ist normal. | The old name comes back. Reload the page if nothing happens here. The browser may warn about the certificate once more, that is normal. |
| `hnReload` | Seite neu laden | Reload the page |
| `hnConfirm` | Namen behalten | Keep name |
| `hnConfirmElsewhere` | Der alte Name gilt nicht mehr. Öffnen Sie Oarfish unter einer dieser Adressen, melden Sie sich an und bestätigen Sie den Namen unter Netzwerk, Einstellungen: | The old name no longer works. Open Oarfish at one of these addresses, sign in and confirm the name under Network, Settings: |
| `hnConfirmed` | Der neue Name bleibt. | The new name stays. |
| `hnRolledBack` | Der neue Hostname wurde nicht bestätigt. Der alte Name gilt wieder ({time}). | The new host name was not confirmed. The old name is back ({time}). |
| `hnKept` | Der alte Hostname konnte nicht wiederhergestellt werden. Der neue Name bleibt ({time}). | The old host name could not be restored. The new name stays ({time}). |
| `setKindHostname` | neuer Hostname | new host name |
| `hnReason_broker_unavailable` | Der Name lässt sich gerade nicht ändern, weil der Systemdienst von Oarfish nicht antwortet. | The name cannot be changed at the moment, because the system service of Oarfish does not answer. |
| `hnReason_needs_component_set` | Den Namen ändern geht mit dem nächsten Update der Systemteile von Oarfish. | Changing the name comes with the next update of the system parts of Oarfish. |
| `hnReason_not_supported` | Dieses Betriebssystem kann den Namen nicht über Oarfish ändern. | This operating system cannot change the name through Oarfish. |
| `hnErrUnavailable` | Der Name lässt sich hier gerade nicht ändern. | The name cannot be changed here at the moment. |
| `hnErrFailed` | Der Name konnte nicht geändert werden. Laden Sie die Seite neu und prüfen Sie den Namen. | The name could not be changed. Reload the page and check the name. |
| `hnErrRateLimited` | Der Name wurde zu oft geändert. Warten Sie etwas und versuchen Sie es noch einmal. | The name was changed too often. Wait a while and try again. |
| `hnErrUpdateRunning` | Gerade läuft ein Update. Ändern Sie den Namen danach. | An update is running. Change the name afterwards. |
| `hnErrBusy` | Eine andere Änderung läuft noch. Versuchen Sie es gleich noch einmal. | Another change is still running. Try again in a moment. |
| `setNoticeHeading` | Hinweis auf neue Versionen | New version notice |
| `setNoticeSwitch` | Auf neue Versionen hinweisen | Tell me about new versions |
| `setNoticeHint` | Oarfish fragt dafür höchstens einmal am Tag bei GitHub nach. | For this, Oarfish asks GitHub at most once a day. |
| `updNoticeText` | Version {version} ist verfügbar. | Version {version} is available. |
| `updNoticeLink` | Zum Update | Go to Update |
| `setAboutHeading` | Über Oarfish | About Oarfish |
| `setAboutVersion` | Version | Version |
| `setAboutCommit` | Commit | Commit |
| `setAboutBuilt` | Stand | Built from |
| `setAboutArch` | Architektur | Architecture |
| `setAboutProfile` | Boardprofil | Board profile |
| `setAboutKeys` | Release-Schlüssel | Release keys |
| `setAboutError` | Die Angaben konnten nicht geladen werden. | The details could not be loaded. |
| `setErrPath` | Das geht nur auf der Hardware selbst oder über einen SSH-Tunnel. | This works only on the hardware itself or through an SSH tunnel. |
| `setErrPending` | Eine andere Änderung wartet noch auf Bestätigung. | Another change is still waiting for confirmation. |
| `setErrNothingPending` | Es wartet keine Änderung mehr. Vielleicht wurde sie zurückgenommen. | No change is waiting any more. It may have been taken back. |
| `setErrAlready` | Die Einstellung hat diesen Wert schon. | The setting already has this value. |
| `setErrLanOff` | Der Zugriff aus dem lokalen Netz ist aus. | Access from the local network is off. |
| `setErrAdmin` | Die Bestätigung ist abgelaufen. Es wurde nichts geändert. | The confirmation has expired. Nothing was changed. |
| `setErrApply` | Die Änderung konnte nicht angewendet werden und wurde nicht gemacht. | The change could not be applied and was not made. |
| `setErrStorage` | Die Einstellung konnte nicht gespeichert werden. Prüfen Sie den Speicher der Hardware. | The setting could not be saved. Check the storage of the hardware. |
| `setErrUnavailable` | Die Einstellungen sind zurzeit nicht verfügbar. | The settings are not available at the moment. |
| `setErrNetwork` | Oarfish antwortet nicht. Laden Sie die Seite neu und prüfen Sie den Stand. | Oarfish does not answer. Reload the page and check the state. |
| `setErrUnknown` | Das hat nicht geklappt. Laden Sie die Seite neu. | That did not work. Reload the page. |
| `navPlugins` | Erweiterungen | Extensions |
| `plgIntro` | Erweiterungen kommen nur aus signierten Oarfish-Releases. | Extensions come only from signed Oarfish releases. |
| `costPart` | Teil von Oarfish, nicht einzeln messbar. | Part of Oarfish, not measurable on its own. |
| `costNow` | Jetzt: {memory} Arbeitsspeicher, {cpu} Prozessor. | Now: {memory} memory, {cpu} processor. |
| `costAbout` | ca. | approx. |
| `costAbsent` | nicht vorhanden | not available |
| `costPerApp` | Je App | Per app |
| `costContainers` | Container | Containers |
| `costPlugins` | Erweiterungen: | Extensions: |
| `plgLoading` | Die Erweiterungen werden gelesen … | Reading the extensions … |
| `plgLoadError` | Die Erweiterungen konnten nicht geladen werden. | The extensions could not be loaded. |
| `plgReload` | Neu laden | Reload |
| `plgDisabled` | Erweiterungen sind abgeschaltet | Extensions are switched off |
| `plgDisabledHint` | Auf der Hardware ist der Notschalter gesetzt. Bis er entfernt ist, startet keine Erweiterung. | The emergency switch is set on the hardware. No extension starts until it is removed. |
| `plgUnreachable` | Erweiterungen sind nicht erreichbar | Extensions cannot be reached |
| `plgUnreachableHint` | Der Dienst für Systemänderungen antwortet nicht. Prüfen Sie die Installation von Oarfish. | The service for system changes does not answer. Check the installation of Oarfish. |
| `plgNone` | Für diese Hardware gibt es keine Erweiterung. | There is no extension for this hardware. |
| `plgListHeading` | Alle Erweiterungen | All extensions |
| `plgVersion` | Version | Version |
| `plgPublisher` | Herausgeber | Publisher |
| `plgStateLabel` | Zustand | State |
| `plgFailures` | Fehler in den letzten 10 Minuten | Failures in the last 10 minutes |
| `plgDiagnostic` | Selbsttest | Self-test |
| `plgDiagnosticReady` | Bereit | Ready |
| `plgDiagnosticNone` | Antwortet nicht | Does not answer |
| `plgDetails` | Einzelheiten | Details |
| `plgInstall` | Installieren … | Install … |
| `plgApprove` | Rechte bestätigen … | Confirm permissions … |
| `plgActivate` | Einschalten | Turn on |
| `plgDeactivate` | Ausschalten | Turn off |
| `plgRemove` | Entfernen … | Remove … |
| `plgRetry` | Erneut versuchen | Try again |
| `plgOpenPage` | Öffnen | Open |
| `plgOpenPageOf` | Öffnen: {name} | Open: {name} |
| `plgBackToList` | Zurück zu Erweiterungen | Back to Extensions |
| `plgDone` | Erledigt. | Done. |
| `plgSharesLeft` | Ausgeschaltet. Noch verbunden, weil gerade benutzt: {names}. Schalten Sie Dateien später noch einmal ein und aus. | Switched off. Still connected, because in use: {names}. Switch Files on and off again later. |
| `plgSharesUnknown` | Ausgeschaltet. Ob alle Freigaben getrennt sind, ist nicht bekannt. | Switched off. Whether all shares are disconnected is not known. |
| `plgCancel` | Abbrechen | Cancel |
| `plgClose` | Schließen | Close |
| `plgDialogInstall` | {name} installieren | Install {name} |
| `plgDialogApprove` | Rechte von {name} bestätigen | Confirm the permissions of {name} |
| `plgDialogCan` | {name} darf dann: | {name} may then: |
| `plgDialogNew` | Neu nach dem Update. {name} darf dann auch: | New after the update. {name} may then also: |
| `plgDialogOnlyYou` | Installiert, geändert oder entfernt wird nur, was Sie selbst auslösen. | Only what you start yourself is installed, changed or removed. |
| `plgDialogDetails` | Details | Details |
| `plgDialogPlatforms` | Passt zu | Fits |
| `plgDialogCaps` | Rechte der Erweiterung | Rights of the extension |
| `plgDialogPackages` | Systempakete | System packages |
| `plgDialogNoPackages` | Keine | None |
| `plgDialogLaterPackages` | Jetzt keine. Software installieren Sie in einem eigenen Schritt. | None now. You install software in a step of its own. |
| `plgDialogEffects` | Änderungen | Changes |
| `plgDialogNoEffects` | Nur im eigenen Datenordner | Only in its own data folder |
| `plgDialogLaterEffects` | Jetzt nur im eigenen Datenordner | Now only in its own data folder |
| `plgDialogHost` | Vorgefunden | Found on the hardware |
| `plgDialogUnit` | Dienst {name} | Service {name} |
| `plgDialogNoHost` | Liest keine Angaben zum Host | Reads nothing about the host |
| `plgDialogHostUnknown` | Nicht lesbar. Es kann trotzdem etwas vorhanden sein. | Could not be read. Something may still be present. |
| `plgDialogData` | Daten | Data |
| `plgDialogDataLine` | Höchstens {size} im eigenen Datenordner | At most {size} in its own data folder |
| `plgDialogRemoval` | Beim Entfernen | On removal |
| `plgDialogRemovalLine` | Daten werden gelöscht, wenn Sie nichts anderes wählen. | The data is deleted unless you choose otherwise. |
| `plgDialogRemovalPackages` | Systempakete bleiben installiert. | System packages stay installed. |
| `plgConfirmInstall` | Installieren | Install |
| `plgConfirmApprove` | Bestätigen | Confirm |
| `plgRemoveTitle` | {name} entfernen | Remove {name} |
| `plgRemoveText` | Die Erweiterung wird ausgeschaltet und entfernt. | The extension is switched off and removed. |
| `plgRemoveData` | Daten der Erweiterung löschen | Delete the data of the extension |
| `plgRemoveDataHelp` | Ohne Haken sind sie bei einer neuen Installation wieder da. | Without the tick they are back after a new installation. |
| `plgConfirmRemove` | Entfernen | Remove |
| `plgErrAdmin` | Die Bestätigung ist abgelaufen. Es wurde nichts geändert. | The confirmation has expired. Nothing was changed. |
| `plgErrInactive` | Die Erweiterung ist nicht aktiv. Aktivieren Sie sie unter „Erweiterungen“. | The extension is not active. Activate it on the page Extensions. |
| `plgErrUnavailable` | Erweiterungen sind zurzeit nicht verfügbar. | Extensions are not available at the moment. |
| `plgErrNetwork` | Oarfish antwortet nicht. Laden Sie die Seite neu und prüfen Sie den Stand. | Oarfish does not answer. Reload the page and check the state. |
| `plgErrBusy` | Gerade arbeiten zwei Erweiterungen. Versuchen Sie es in einigen Sekunden erneut. | Two extensions are at work right now. Try again in a few seconds. |
| `plgErrRate` | Erweiterungen wurden zu oft gestartet. Versuchen Sie es in einigen Sekunden erneut. | Extensions were started too often. Try again in a few seconds. |
| `plgErrUnknown` | Das hat nicht geklappt. Laden Sie die Seite neu; der Zustand dort ist aktuell. | That did not work. Reload the page; the state shown there is current. |
| `appsLoadError` | Die App-Liste konnte nicht geladen werden. {reason} | The list of apps could not be loaded. {reason} |
| `plgFrameLine` | Erweiterung: {name} | Extension: {name} |
| `plgPartLoading` | Wird geladen … | Loading … |
| `plgPartError` | Die Erweiterung hat nicht richtig geantwortet. Oarfish selbst ist davon nicht betroffen. | The extension did not answer properly. Oarfish itself is not affected. |
| `plgPartFailed` | Die Erweiterung ist fehlgeschlagen. | The extension has failed. |
| `plgPartUnavailable` | Nicht verfügbar | Not available |
| `plgToPluginsPage` | Zur Seite Erweiterungen | To the page Extensions |
| `plgMore` | Weitere Erweiterungen | More extensions |
| `plgMoreActions` | Weitere Aktionen | More actions |
| `plgActionOf` | {label} (Erweiterung {name}) | {label} (extension {name}) |
| `plgSettingsArea` | Erweiterungen | Extensions |
| `plgSecretLine` | Dieses Feld gehört zur Erweiterung {name}. | This field belongs to the extension {name}. |
| `plgLeaveTitle` | Sie verlassen Oarfish | You are leaving Oarfish |
| `plgLeaveText` | Die Erweiterung {name} verweist auf diese Adresse: | The extension {name} points to this address: |
| `plgLeaveHint` | Die Adresse öffnet sich in einem neuen Tab. Oarfish gibt ihr nichts mit. | The address opens in a new tab. Oarfish gives it nothing. |
| `plgLeaveOpen` | Adresse öffnen | Open the address |
| `plgCopy` | Kopieren | Copy |
| `plgCopied` | Kopiert | Copied |
| `plgLoadMore` | Weitere laden | Load more |
| `plgPlanTitle` | Das wird geändert | This will change |
| `plgConfirmTitle` | Aktion bestätigen | Confirm the action |
| `plgConfirmFrom` | Hinweis der Erweiterung {name}: | Note of the extension {name}: |
| `plgConfirmRun` | Ausführen | Run |
| `plgActionFailed` | Die Aktion hat nicht geklappt. Oarfish selbst ist davon nicht betroffen. | The action did not work. Oarfish itself is not affected. |
| `plgFieldRequired` | Füllen Sie dieses Feld aus. | Fill in this field. |
| `plgFieldTooLong` | Höchstens {n} Zeichen. | At most {n} characters. |
| `plgFieldRange` | Eine ganze Zahl von {min} bis {max}. | A whole number from {min} to {max}. |
| `plgFieldNumber` | Eine ganze Zahl. | A whole number. |
| `plgFieldPattern` | Diese Eingabe passt nicht zur erwarteten Form. | This entry does not have the expected form. |
| `plgReadAt` | Gelesen um {time} | Read at {time} |
| `hostAdoptButton` | Übernehmen … | Take over … |
| `hostAdoptTitle` | {object} übernehmen | Take over {object} |
| `hostAdoptText` | Danach verwaltet Oarfish dieses {object}: anmelden, verbinden, trennen, abmelden und entfernen. Jetzt ändert sich nichts. Beim nächsten Anmelden oder Verbinden ersetzt Oarfish die Einstellungen durch seine festen. | After that, Oarfish manages this {object}: sign in, connect, disconnect, sign out and remove. Nothing changes now. At the next sign-in or connection, Oarfish replaces the settings with its fixed ones. |
| `hostAdoptConfirm` | Übernehmen | Take over |
| `hostUseButton` | Nur verwenden … | Only use it … |
| `hostUseTitle` | Verwendung bestätigen | Confirm use |
| `hostUseRunning` | Auf dieser Hardware läuft bereits {object}, das Oarfish nicht eingerichtet hat. | {object} is already running on this hardware, and Oarfish did not set it up. |
| `hostUseInstalled` | Auf dieser Hardware ist bereits {object} installiert, das Oarfish nicht eingerichtet hat. | {object} is already installed on this hardware, and Oarfish did not set it up. |
| `hostUseText` | Oarfish liest dann den Zustand der Verbindung und kann sie verbinden und trennen. Einstellungen, Anmeldung und Installation bleiben unverändert. | Oarfish then reads the state of the connection and can connect and disconnect it. Settings, sign-in and installation stay unchanged. |
| `hostUseConfirm` | Verwendung bestätigen | Confirm use |
| `pkgInstallButton` | Installieren … | Install … |
| `pkgRemoveButton` | Entfernen … | Remove … |
| `pkgInstallTitle` | {object} installieren | Install {object} |
| `pkgRemoveTitle` | {object} entfernen | Remove {object} |
| `pkgPhaseStart` | Wird gestartet … | Starting … |
| `pkgPhaseChecking` | Die Hardware wird geprüft … | Checking the hardware … |
| `pkgPhaseRefreshing` | Die Paketquelle wird gelesen … | Reading the package source … |
| `pkgPhasePlanning` | Die Pakete werden berechnet … | Working out the packages … |
| `pkgPhaseInstalling` | {object} wird installiert … | Installing {object} … |
| `pkgPhaseRemoving` | {object} wird entfernt … | Removing {object} … |
| `pkgPhaseVerifying` | Das Ergebnis wird geprüft … | Checking the result … |
| `pkgTakesTime` | Das kann einige Minuten dauern. Sie können die Seite verlassen. | This can take a few minutes. You may leave the page. |
| `pkgSource` | Paketverzeichnis des Herstellers (pkgs.tailscale.com) für {distribution}. Oarfish prüft die Signatur und trägt die Quelle im System ein. | The vendor's package directory (pkgs.tailscale.com) for {distribution}. Oarfish checks the signature and adds the source to the system. |
| `pkgPackages` | Pakete | Packages |
| `pkgRowSource` | Quelle | Source |
| `pkgRowSize` | Größe | Size |
| `pkgRowService` | Dienst | Service |
| `pkgRowLogs` | Protokolle | Logs |
| `pkgRowNetwork` | Netzwerk | Network |
| `pkgRowAccess` | Zugriff | Access |
| `pkgRowFirewall` | Firewall | Firewall |
| `pkgRowIptables` | iptables | iptables |
| `pkgRowUser` | Benutzer | User |
| `pkgEngineSource` | Die Paketquellen, die Ihr System schon hat, für {distribution}. Oarfish fügt keine Quelle und keinen Schlüssel hinzu. | The package sources your system already has, for {distribution}. Oarfish adds no source and no key. |
| `pkgEngineUser` | Ein neuer Benutzer ohne Anmeldung, für die Container. Sein Ordner ist privat. | One new user without a login, for the containers. Its folder is private. |
| `pkgEngineSystem` | Keine neue Schnittstelle, keine Route und keine Firewall-Regel. Heimnetz und Namensauflösung bleiben unverändert. | No new interface, no route and no firewall rule. Home network and name resolution stay unchanged. |
| `pkgEngineAutostart` | Kein Hintergrunddienst. Container, die Sie später starten, kommen nach einem Neustart zurück. | No background service. Containers you start later come back after a restart. |
| `pkgEngineRemoveText` | {object} wird entfernt. Die Programme verschwinden; Container, die gerade laufen, halten an. | {object} is removed. The programs go; containers that run now stop. |
| `pkgEngineRemoveKeeps` | Der Benutzer für die Container, seine Abbilder und seine Daten bleiben auf der Hardware. | The user for the containers, its images and its data stay on the hardware. |
| `pkgPhaseWriting` | Die Einstellung wird geschrieben … | Writing the setting … |
| `pkgMemoryButton` | Einschalten … | Switch on … |
| `pkgMemoryTitle` | Speichergrenzen einschalten | Switch on memory limits |
| `pkgMemoryText` | Diese Hardware startet ohne Speichergrenzen für Container. Oarfish fügt der Startzeile zwei Wörter hinzu und behält eine Kopie der Datei. | This hardware starts without memory limits for containers. Oarfish adds two words to the start line, and keeps a copy of the file. |
| `pkgMemoryRestart` | Die Grenzen gelten nach dem nächsten Neustart der Hardware. | The limits work after the next restart of the hardware. |
| `pkgMemoryConfirm` | Einschalten | Switch on |
| `pkgMemoryDone` | Eingeschaltet. Die Grenzen gelten nach dem nächsten Neustart der Hardware. | Switched on. The limits work after the next restart of the hardware. |
| `appsTotal` | Apps | Apps |
| `appsRunning` | Läuft | Running |
| `appsStopped` | Gestoppt | Stopped |
| `appsSettings` | Einstellungen | Settings |
| `appsFilter` | Apps filtern … | Filter apps … |
| `appsAll` | Alle | All |
| `appsStoreSearch` | App suchen … | Search apps … |
| `appsStoreCategory` | Kategorie | Category |
| `appsStoreAll` | Alle Kategorien | All categories |
| `appsCatMedia` | Medien | Media |
| `appsCatNetwork` | Netzwerk | Network |
| `appsCatFiles` | Dateien | Files |
| `appsCatTools` | Werkzeuge | Tools |
| `appsStoreAdded` | Hinzugefügt | Added |
| `appsAdd` | App hinzufügen | Add app |
| `appsExcalidraw` | Zeichenbrett im Browser. | A whiteboard in the browser. |
| `appsUptimeKuma` | Überwacht Webseiten und Dienste. Beim ersten Öffnen legen Sie ein Konto an. | Watches websites and services. You create an account when you first open it. |
| `appsPort` | Port | Port |
| `appsOpenNetwork` | Im Heimnetz ohne Anmeldung erreichbar. | Reachable in the home network without a sign-in. |
| `appsAddConfirm` | Hinzufügen | Add |
| `appsSteps` | Schritte | Steps |
| `appsStepChoose` | App wählen | Choose app |
| `appsStepSetup` | Einrichten | Set up |
| `appsStepReview` | Übersicht | Review |
| `appsNext` | Weiter | Next |
| `appsBack` | Zurück | Back |
| `appsApp` | App | App |
| `appsPortRule` | Von 8080 bis 8099. Vorgeschlagen ist der erste freie. | From 8080 to 8099. The first free one is suggested. |
| `appsEmailHelp` | Damit melden Sie sich in der App an. | You sign in to the app with it. |
| `appsAddress` | Adresse | Address |
| `appsMorePorts` | Weitere Ports | Further ports |
| `appsDataNone` | Speichert nichts auf der Hardware | Stores nothing on the hardware |
| `appsMemory` | Arbeitsspeicher | Memory |
| `appsMemoryMost` | höchstens {n} MiB | {n} MiB at most |
| `appsImageHeading` | Image | Image |
| `appsSafebucketLarge` | Dateien über 64 MiB mit Chrome oder Firefox hochladen. In Safari bleibt der Upload hängen. | Upload files over 64 MiB with Chrome or Firefox. In Safari the upload hangs. |
| `appsReading` | Apps werden gelesen … | Reading the apps … |
| `appsVersion` | Version | Version |
| `appsVersionNone` | nicht angegeben | not stated |
| `appsImageSize` | Größe | Size |
| `appsImage` | Name | Name |
| `appsSource` | Quelle | Source |
| `appsImagePinned` | Oarfish lädt einen fest vorgegebenen Stand und prüft ihn über seine Prüfsumme. | Oarfish downloads one fixed version and checks it by its checksum. |
| `appsPhaseChecking` | Prüfen … | Checking … |
| `appsPhaseDownloading` | Herunterladen … | Downloading … |
| `appsPhaseStarting` | Starten … | Starting … |
| `appsUpdate` | Aktualisieren | Update |
| `appsUpdatesHeading` | Updates | Updates |
| `appsUpdateThere` | Eine neue Version steht bereit. | A new version is available. |
| `appsUpdateNone` | Aktuell (geprüft am {time}). | Up to date (checked {time}). |
| `appsUpdateUnknown` | Noch nicht geprüft. | Not checked yet. |
| `appsAuto` | Automatisch aktualisieren | Update automatically |
| `appsAutoText` | Nachts zwischen 3 und 5 Uhr, nur aus der App-Liste. | At night between 3 and 5, from the app list only. |
| `appsAutoSchedule` | Zeitplan | Schedule |
| `appsAutoHeld` | Diese Version wird nicht von selbst installiert. Sie wurde zurückgenommen oder hat nicht funktioniert. | This version is not installed by itself. It was taken back or did not work. |
| `appsAutoConfirm` | {name} wird künftig nachts von selbst aktualisiert. Der Weg zurück deckt die Einstellungen der App, nicht Fotos, Musik oder andere Inhaltsordner. Nach dem nächsten Update ist die ältere Version weg. | {name} is updated by itself at night from now on. The way back covers the settings of the app, not photos, music or other content folders. After the next update the older version is gone. |
| `appsAutoOn` | Einschalten | Switch on |
| `appsUpdateText` | {name} wird kurz angehalten. Einstellungen werden vorher kopiert, Ihre Dateien nicht. Startet die neue Version nicht, läuft wieder die alte. | {name} stops for a short time. Its settings are copied first, your files are not. If the new version does not start, the old one runs again. |
| `appsPhaseCopying` | Einstellungen kopieren … | Copying settings … |
| `appsPhaseRemoving` | Löschen … | Deleting … |
| `appsPrevious` | Vorige Version | Previous version |
| `appsGoBack` | Zurück zur vorigen Version | Back to the previous version |
| `appsBackText` | {name} wird kurz angehalten. Änderungen an den Einstellungen seit dem Update gehen verloren, Ihre Dateien bleiben. | {name} stops for a short time. Changes to its settings since the update are lost, your files stay. |
| `ownBackText` | {name} wird kurz angehalten. Eigene Ordner werden wie vor dem Update, Änderungen seitdem gehen verloren. Vorhandene Ordner bleiben, wie sie sind. | {name} stops for a short time. Own folders become as they were before the update, changes since then are lost. Existing folders stay as they are. |
| `appsBackConfirm` | Zurückgehen | Go back |
| `appsForget` | Alte Version löschen | Delete old version |
| `appsForgetText` | {name} läuft weiter. Zurück zur vorigen Version geht danach nicht mehr. | {name} keeps running. Going back to the previous version is not possible after that. |
| `appsForgetFrees` | Frei werden bis zu {size}. | This frees up to {size}. |
| `appsForgetConfirm` | Löschen | Delete |
| `hostErr.update_rolled_back` | {object} wurde nicht aktualisiert. Die alte Version läuft wieder. | {object} was not updated. The old version runs again. |
| `hostErr.update_failed` | {object} läuft nicht. Die Kopie der Einstellungen ist aufgehoben. | {object} is not running. The copy of its settings is kept. |
| `hostErr.account_required` | {object} hat noch kein Konto. Legen Sie zuerst eines in der alten Version an; erst dann aktualisiert Oarfish und deaktiviert die Registrierung. | {object} has no account yet. Create one in the old version first; only then does Oarfish update and disable public registration. |
| `ownTitle` | Eigener Container | Own container |
| `ownAbout` | Ein Image Ihrer Wahl, zum Beispiel von Docker Hub. | An image of your choice, for example from Docker Hub. |
| `ownStepImage` | Image wählen | Choose image |
| `ownPartGeneral` | Allgemein | General |
| `ownStepStorage` | Speicher | Storage |
| `ownImageHelp` | Zum Beispiel nginx oder ghcr.io/name/image:tag. | For example nginx or ghcr.io/name/image:tag. |
| `ownNameHelp` | Kleinbuchstaben, Ziffern und Bindestriche. | Lowercase letters, digits and hyphens. |
| `ownUnchecked` | Oarfish hat dieses Image nicht geprüft. Nehmen Sie nur Images, deren Quelle Sie vertrauen. | Oarfish has not checked this image. Only use images from a source you trust. |
| `ownMark` | Nicht geprüft | Not checked |
| `ownPorts` | Ports | Ports |
| `ownPortsHelp` | Auf der Hardware ab 1024. Den Port im Container nennt die Anleitung des Images. | On the hardware from 1024 up. The instructions of the image name the port in the container. |
| `ownPortHost` | Hardware | Hardware |
| `ownPortInside` | Container | Container |
| `ownPortKind` | Art | Type |
| `ownPortUdp` | Port (UDP) | Port (UDP) |
| `ownPortsWrong` | Ein Port fehlt, ist doppelt oder nicht erlaubt. 8484 gehört Oarfish. | A port is missing, used twice or not allowed. 8484 belongs to Oarfish. |
| `ownPortAdd` | Port hinzufügen | Add port |
| `ownFolders` | Ordner | Folders |
| `ownFoldersHelp` | Optional, bis zu 4. Nur nötig, wenn der Container Daten behalten oder lesen soll. | Optional, up to 4. Only needed if the container is to keep or read data. |
| `ownFolderInside` | Pfad im Container | Path in the container |
| `ownFolderNew` | Neuen Ordner erstellen | Create a new folder |
| `ownFolderExisting` | Vorhandenen Ordner einbinden | Use an existing folder |
| `ownFolderWrite` | Darf ändern und löschen | May change and delete |
| `ownFolderWriteWarn` | Dieses ungeprüfte Image kann alle Dateien in diesem Ordner ändern und löschen. | This unchecked image can change and delete all files in this folder. |
| `ownFolderOwnAt` | Eigener Ordner ({place}) | Own folder ({place}) |
| `ownReads` | nur lesen | read only |
| `ownWrites` | ändern und löschen | change and delete |
| `ownPickDrive` | Laufwerk wählen | Choose a drive |
| `ownPickLoading` | Ordner werden gelesen … | Reading folders … |
| `ownPickNoDrive` | Kein Laufwerk eingerichtet. | No drive is set up. |
| `ownPickEmpty` | Noch keine Ordner. | No folders yet. |
| `ownMore` | Weitere Einstellungen | More settings |
| `ownVariables` | Variablen | Variables |
| `ownVariableAdd` | Variable hinzufügen | Add variable |
| `ownVariablesWrong` | Ein Name fehlt, ist doppelt oder enthält ein nicht erlaubtes Zeichen. | A name is missing, used twice or has a character that is not allowed. |
| `ownValue` | Wert | Value |
| `ownArguments` | Argumente | Arguments |
| `ownArgumentsHelp` | Für das Programm im Container, je Feld eines. | For the program in the container, one per field. |
| `ownArgumentAdd` | Argument hinzufügen | Add argument |
| `ownBoot` | Nach einem Neustart der Hardware wieder starten | Start again after a restart of the hardware |
| `ownYes` | Ja | Yes |
| `ownNo` | Nein | No |
| `ownArch` | Architektur | Architecture |
| `ownDigest` | Prüfsumme | Checksum |
| `ownNetwork` | Im Heimnetz erreichbar, unverschlüsselt. Ob die App eine Anmeldung hat, prüft Oarfish nicht. | Reachable in the home network, not encrypted. Oarfish does not check whether the app has a sign-in. |
| `ownChecking` | Wird bei der Registry geprüft … | Checking with the registry … |
| `ownEnded` | Der Container hat sich gleich wieder beendet und wurde entfernt. Oft fehlt eine Variable oder ein Ordner. | The container ended at once and was removed. Often a variable or a folder is missing. |
| `ownExists` | Einen Container mit diesem Namen gibt es schon. | A container with this name already exists. |
| `ownImageWrong` | Das ist kein gültiger Name eines Images. | This is not a valid name of an image. |
| `ownRefused` | Das lässt Oarfish nicht zu. Prüfen Sie Ihre Eingaben. | Oarfish does not allow this. Check your entries. |
| `ownUpdateText` | Gibt es eine neue Version, wird {name} kurz angehalten. Eigene Ordner werden vorher kopiert, vorhandene Ordner nicht. Startet die neue Version nicht, läuft wieder die alte. | If there is a new version, {name} stops for a moment. Own folders are copied first, existing folders are not. If the new version does not start, the old one runs again. |
| `ownCurrent` | {name}: Es gibt keine neuere Version. | {name}: There is no newer version. |
| `regTitle` | Registry-Anmeldungen | Registry sign-ins |
| `regSub` | Für private Images und mehr Downloads bei Docker Hub | For private images and more downloads from Docker Hub |
| `regAdd` | Anmeldung hinzufügen | Add sign-in |
| `regAddShort` | Hinzufügen | Add |
| `regRegistry` | Registry | Registry |
| `regRegistryHelp` | Für Docker Hub: docker.io | For Docker Hub: docker.io |
| `regToken` | Zugangstoken | Access token |
| `regTokenHelp` | Nehmen Sie ein Token, das nur lesen darf, nicht Ihr Passwort. Bei Docker Hub unter Account settings, Personal access tokens. | Use a token that may only read, not your password. On Docker Hub under Account settings, Personal access tokens. |
| `regSave` | Prüfen und speichern | Check and save |
| `regConfirmRemove` | Anmeldung bei {name} entfernen? Das Token bleibt bei der Registry gültig, bis Sie es dort löschen. | Remove the sign-in at {name}? The token stays valid at the registry until you delete it there. |
| `hostErr.image_rate_limited` | Die Registry lässt im Moment keine weiteren Downloads zu. Versuchen Sie es in einigen Stunden noch einmal oder melden Sie sich dort an. | The registry allows no more downloads right now. Try again in a few hours or sign in there. |
| `hostErr.image_auth_required` | Die Registry gibt das Image nicht ohne Anmeldung heraus, oder es gibt es dort nicht mehr. | The registry does not hand out the image without a sign-in, or it is no longer there. |
| `hostErr.image_login_failed` | Die Registry hat Benutzer oder Token nicht angenommen. | The registry did not accept the user or the token. |
| `hostErr.image_not_found` | Das Image gibt es dort nicht, oder es ist privat. | The image does not exist there, or it is private. |
| `hostErr.image_arch_mismatch` | Dieses Image gibt es nicht für diese Hardware. | This image does not exist for this hardware. |
| `hostErr.registry_unreachable` | Die Registry antwortet nicht. Prüfen Sie die Internetverbindung der Hardware oder versuchen Sie es später noch einmal. | The registry does not answer. Check the internet connection of the hardware or try again later. |
| `hostErr.registry_tls` | Das Zertifikat der Registry ist ungültig. Prüfen Sie auch die Uhrzeit der Hardware. | The certificate of the registry is not valid. Also check the time of the hardware. |
| `hostErr.registry_limit` | Mehr als acht Anmeldungen gehen nicht. | More than eight sign-ins are not possible. |
| `hostErr.registry_unknown` | Diese Anmeldung gibt es nicht mehr. | This sign-in no longer exists. |
| `hostErr.plan_unknown` | Die Übersicht ist abgelaufen. Legen Sie den Container noch einmal an. | The overview has expired. Create the container once more. |
| `hostErr.folder_not_readable` | Der Container darf einen gewählten Ordner nicht lesen. | The container may not read a chosen folder. |
| `hostErr.folder_not_writable` | Der Container darf in einen gewählten Ordner nicht schreiben. | The container may not write to a chosen folder. |
| `appsOpen` | Öffnen | Open |
| `appsRemove` | Entfernen | Remove |
| `appsRemoveTitle` | {name} entfernen | Remove {name} |
| `appsRemoveText` | Die App wird gestoppt und entfernt. | The app is stopped and removed. |
| `appsRemoveData` | Auch die Daten der App löschen | Also delete the data of the app |
| `appsRemoveKept` | Die Daten bleiben. Fügen Sie die App wieder hinzu, sind sie wieder da. | The data stays. Add the app again and it is back. |
| `appsRemoveKeptOwn` | Die Ordner bleiben auf der Hardware. Was sonst im Container gespeichert ist, geht verloren. | The folders stay on the hardware. What else is stored in the container is lost. |
| `appsRemoveGone` | Die Daten werden endgültig gelöscht. Das lässt sich nicht rückgängig machen. | The data is deleted for good. This cannot be undone. |
| `appsRemoveGiven` | Ordner auf Laufwerken, die Sie selbst ausgewählt haben, bleiben. | Folders on drives that you chose yourself stay. |
| `appsRemoveNoData` | Was in der App gespeichert ist, geht verloren. | What is stored in the app is lost. |
| `appsRemoveWithData` | App und Daten löschen | Delete app and data |
| `appsAllow` | Zum Hinzufügen erst die neue Berechtigung erlauben: | To add apps, allow the new permission first: |
| `appsPortInUse` | Der Port ist belegt. Wählen Sie einen anderen. | The port is in use. Choose another one. |
| `appsExists` | Diese App gibt es schon. | This app is there already. |
| `appsNoMatch` | Nichts passt zum Filter. | Nothing matches the filter. |
| `appsPlace` | Speicherort | Place |
| `appsPlaceText` | Neue Apps legen ihre Daten hier ab. Installierte Apps bleiben, wo sie sind. | New apps keep their data here. Installed apps stay where they are. |
| `appsPlaceRoom` | {free} von {size} frei | {free} of {size} free |
| `appsPlaceUnset` | Noch nicht gewählt | Not chosen yet |
| `appsPlaceSystem` | Systemlaufwerk | System drive |
| `appsPlaceCard` | System-microSD | System microSD |
| `appsPlaceFree` | {name} ({percent} % frei) | {name} ({percent}% free) |
| `appsPlaceNoDrive` | Kein Laufwerk eingerichtet. Eine microSD hat wenig Platz und nutzt sich beim Schreiben ab. | No drive is set up. A microSD card has little room and wears with writing. |
| `appsPlaceSetup` | Laufwerk einrichten | Set up a drive |
| `appsPlaceSave` | Übernehmen | Use this |
| `appsPlaceChange` | Ändern | Change |
| `appsLimits` | Neue Apps | New apps |
| `appsLimitLog` | Protokoll je App | Log per app |
| `appsLimitFree` | Freier Platz | Free space |
| `appsLimitsNew` | Gilt für neu hinzugefügte Apps. | Applies to apps added from now on. |
| `appsMiB` | {n} MiB | {n} MiB |
| `appsGiB` | {n} GiB | {n} GiB |
| `appsCardRunning` | {running} von {all} laufen | {running} of {all} running |
| `appsName` | Name | Name |
| `appsEngineName` | Engine | Engine |
| `appsState` | Status | State |
| `appsPlaceDead` | nicht lesbar | not readable |
| `appsFolder` | Ordner | Folder |
| `appsPlaceNamed` | Laufwerk {name} | Drive {name} |
| `driveTitle.disk` | {name} ({kind}) | {name} ({kind}) |
| `driveTitle.array` | {name} ({kind} {level}) | {name} ({kind} {level}) |
| `driveTitle.arrayMixed` | {name} ({level}) | {name} ({level}) |
| `driveTitle.sd` | {name} (SD-Karte) | {name} (SD card) |
| `driveTitle.emmc` | {name} (eMMC) | {name} (eMMC) |
| `driveTitle.other` | {name} (Laufwerk) | {name} (drive) |
| `appsPlaceWhere` | Der Speicherort lässt sich in den Einstellungen der Seite Apps ändern. | The place can be changed in the settings of the page Apps. |
| `ownFolderNumber` | Ordner {n} | Folder {n} |
| `ownFolderMore` | Weiterer Ordner: | Another folder: |
| `ownFolderOn` | Liegt auf {place} | Stored on {place} |
| `ownPlaceDefault` | Standard aus den Apps-Einstellungen | Default from the settings of Apps |
| `ownPickUp` | Eine Ebene höher | One level up |
| `ownPickDriveLabel` | Laufwerk | Drive |
| `ownPickFolderLabel` | Ordner | Folder |
| `ownPickNone` | Noch keiner gewählt | None chosen yet |
| `ownPickOtherDrive` | Anderes Laufwerk | Other drive |
| `appsPlaceLook` | Seite Speicher öffnen | Open the page Storage |
| `appsSignInLook` | Registry-Anmeldungen öffnen | Open registry sign-ins |
| `appsFailedAdd` | {name} wurde nicht hinzugefügt. | {name} was not added. |
| `appsFailedUpdate` | {name} wurde nicht aktualisiert. | {name} was not updated. |
| `appsFailedStep` | Der Schritt für {name} hat nicht geklappt. | The step for {name} did not work. |
| `appsVerified` | Verified | Verified |
| `appsTestedOn` | Getestet auf {hardware}, {system}, am {date} | Tested on {hardware}, {system}, on {date} |
| `appsTestedNot` | Auf dieser Hardware nicht getestet | Not tested on this hardware |
| `appsCardAll` | Alle Apps verwalten | Manage all apps |
| `appsCardBusy` | Installation läuft … | Installation in progress … |
| `moreMemTitle` | Arbeitsspeicher | Memory |
| `moreMemAll` | Alle Dienste anzeigen | Show all services |
| `moreEstimated` | Werte geschätzt | Values estimated |
| `moreKindApp` | App | App |
| `moreKindService` | Dienst | Service |
| `moreCheckTitle` | Status | Status |
| `moreOs` | System-Updates | System updates |
| `moreBackup` | Sicherung | Backup |
| `moreRecent` | Letzte Änderungen | Recent changes |
| `moreRecentAll` | Alle Änderungen | All changes |
| `moreUpdateAvailable` | Version {version} verfügbar | Version {version} available |
| `moreNotChecked` | Noch nicht geprüft | Not checked yet |
| `moreNotCheckedSince` | Zuletzt geprüft am {day} | Last checked on {day} |
| `moreCurrent` | Aktuell | Up to date |
| `moreCurrentAsOf` | Aktuell (geprüft {day}) | Up to date (checked {day}) |
| `moreOsOpen` | {n} verfügbar | {n} available |
| `moreOsOpenOne` | 1 verfügbar | 1 available |
| `moreOsOpenSecurity` | {n} verfügbar, davon {security} Sicherheit | {n} available, {security} for security |
| `moreOsReboot` | Neustart nötig | Restart needed |
| `moreOsBroken` | Reparatur nötig | Repair needed |
| `moreBackupOff` | Nicht eingeschaltet | Not switched on |
| `moreBackupUnchecked` | Kein Stand bekannt | State not known |
| `moreBackupPending` | Änderungen nicht gesichert | Changes not saved |
| `moreBackupDone` | Gesichert | Saved |
| `moreBackupDoneOn` | Gesichert (erstellt {day}) | Saved (made {day}) |
| `appsSyncthing` | Gleicht Ordner zwischen Ihren Rechnern ab. Legen Sie beim ersten Öffnen ein Passwort fest. | Keeps folders in step between your computers. Set a password when you first open it. |
| `appsVaultwarden` | Passwörter für alle Ihre Rechner und Telefone, mit den Bitwarden-Apps. Beim ersten Öffnen legen Sie ein Konto an. | Passwords on all your computers and phones, with the Bitwarden apps. You create an account when you first open it. |
| `appsVaultwardenNote` | Nur über HTTPS im Heimnetz. Die Bitwarden-Apps verbinden sich erst, wenn Ihr Telefon oder Rechner dem eigenen Zertifikat von Oarfish vertraut (Netzwerk, Einstellungen). Wer Ihr Heimnetz nutzt, kann dort auch ein Konto anlegen. | Over HTTPS in the home network only. The Bitwarden apps connect once your phone or computer trusts the own certificate of Oarfish (Network, Settings). Anyone in your home network can create an account there too. |
| `appsSafebucket` | Dateien teilen. Braucht Hardware mit mindestens 1 GiB Arbeitsspeicher. | Share files. Needs hardware with at least 1 GiB of memory. |
| `appsEmail` | E-Mail | E-mail |
| `appsPassword` | Passwort | Password |
| `appsPasswordRule` | Mindestens 12 Zeichen, ohne Leerzeichen und Umlaute. | At least 12 characters, no spaces or accented letters. |
| `appsSafebucketAddress` | Im Heimnetz erreichbar, unverschlüsselt. Hochladen geht nur über die Adresse, die Sie jetzt benutzen. | Reachable in the home network, not encrypted. Uploads work only over the address you use now. |
| `hostErr.hardware_too_small` | Diese Hardware hat zu wenig Arbeitsspeicher für {object}. | This hardware has too little memory for {object}. |
| `hostErr.app_setup_failed` | {object} konnte nicht eingerichtet werden. | {object} could not be set up. |
| `appsAudiobookshelf` | Hörbücher und Podcasts. Konto beim ersten Öffnen. | Audiobooks and podcasts. Account at first open. |
| `appsJellyfin` | Filme und Serien. Braucht 2 GiB Arbeitsspeicher. Konto beim ersten Öffnen. | Films and series. Needs 2 GiB of memory. Account at first open. |
| `appsNavidrome` | Musik streamen. Konto beim ersten Öffnen. | Music streaming. Account at first open. |
| `appsAdguard` | Filtert Werbung per DNS. Konto beim ersten Öffnen, Port 80 dort lassen. Danach die Adresse der Hardware im Router als DNS-Server eintragen. | Filters ads by DNS. Account at first open, keep port 80 there. Then enter the address of the hardware as DNS server in your router. |
| `appsPhotoprism` | Fotos ansehen und ordnen. Braucht Hardware mit mindestens 4 GiB Arbeitsspeicher. | View and sort photos. Needs hardware with at least 4 GiB of memory. |
| `appsFirstPassword` | Mindestens 12 Zeichen, ohne Leerzeichen und Umlaute. Gibt es schon Daten, bleibt die alte Anmeldung. | At least 12 characters, no spaces or accented letters. With existing data the old sign-in stays. |
| `appsUserRule` | Damit melden Sie sich in der App an. Kleinbuchstaben und Ziffern. | You sign in to the app with it. Lower-case letters and digits. |
| `appsUserMissing` | Geben Sie einen Benutzernamen ein, nur Kleinbuchstaben, Ziffern, Punkt, Bindestrich oder Unterstrich. | Enter a user name: lower-case letters, digits, dot, hyphen or underscore. |
| `appsPasswordMissing` | Geben Sie ein Passwort mit mindestens 12 Zeichen ein. | Enter a password of at least 12 characters. |
| `appsEmailMissing` | Geben Sie eine E-Mail-Adresse ein. | Enter an e-mail address. |
| `appsHomeAssistant` | Das Zuhause steuern, auch mit Zigbee-Stick. Geräte im WLAN findet es nicht selbst. Braucht 2 GiB Arbeitsspeicher. Konto beim ersten Öffnen. | Control your home, also with a Zigbee stick. It does not find devices on the Wi-Fi by itself. Needs 2 GiB of memory. Account at first open. |
| `appsStick` | Funk-Stick (Zigbee, Z-Wave) | Radio stick (Zigbee, Z-Wave) |
| `appsStickNone` | Ohne Stick | Without a stick |
| `appsStickSearch` | Neu suchen | Search again |
| `appsStickHelp` | Optional, nur für Zigbee oder Z-Wave. Nur dieser Stick wird für die App freigegeben. Später ändern: App entfernen und neu hinzufügen, die Daten bleiben. | Optional, only for Zigbee or Z-Wave. Only this stick is opened to the app. To change it later, remove the app and add it again; the data stays. |
| `appsStickFound0` | Kein Stick gefunden. Stecken Sie ihn ein und wählen Sie „Neu suchen“. | No stick found. Plug it in and choose “Search again”. |
| `appsStickUse` | In Home Assistant steht der Stick unter /dev/ttyUSB0. Ohne eingesteckten Stick startet die App nicht; nach erneutem Einstecken starten Sie sie neu. | In Home Assistant the stick is at /dev/ttyUSB0. Without the stick plugged in the app does not start; after plugging it in again, restart the app. |
| `appsAffine` | Notizen, Dokumente und Whiteboards. Braucht 4 GiB Arbeitsspeicher. Das erste Konto legen Sie bei der Einrichtung an, mit höchstens 32 Zeichen Passwort. Die öffentliche Registrierung ist deaktiviert. Gibt es schon Daten, bleibt die alte Anmeldung. | Notes, documents and whiteboards. Needs 4 GiB of memory. You create the first account during setup, with a password of at most 32 characters. Public registration is disabled. With existing data the old sign-in stays. |
| `appsPasswordShortRange` | Geben Sie ein Passwort mit 12 bis 32 Zeichen ein. | Enter a password of 12 to 32 characters. |
| `appsImmich` | Fotos vom Telefon sichern. Ohne Gesichtserkennung und Suche nach Bildinhalten. Braucht 4 GiB Arbeitsspeicher. Konto beim ersten Öffnen. | Back up the photos of your phone. Without face recognition and search by content. Needs 4 GiB of memory. Account at first open. |
| `appsLibrechat` | Mit Sprachmodellen chatten, mit Ihrem eigenen API-Schlüssel. Braucht 2 GiB Arbeitsspeicher. Das erste Konto legen Sie bei der Einrichtung an. Die öffentliche Registrierung ist deaktiviert. Gibt es schon Daten, bleibt die alte Anmeldung. | Chat with language models, with your own API key. Needs 2 GiB of memory. You create the first account during setup. Public registration is disabled. With existing data the old sign-in stays. |
| `appsPaperless` | Dokumente ablegen und durchsuchen. Braucht 2 GiB Arbeitsspeicher. | File and search documents. Needs 2 GiB of memory. |
| `appsPihole` | Filtert Werbung per DNS. Startpasswort auf der Seite Dateien unter oarfish-apps/pihole/passwort.txt. Danach die Adresse der Hardware im Router als DNS-Server eintragen. | Filters ads by DNS. First password on the page Files at oarfish-apps/pihole/passwort.txt. Then enter the address of the hardware as DNS server in your router. |
| `hostErr.app_folder_unusable` | Der Speicherort ist nicht nutzbar. Prüfen Sie das Laufwerk oder wählen Sie einen anderen. | The place cannot be used. Check the drive or choose another. |
| `hostErr.app_data_kept` | Die App ist entfernt, ihre Daten ließen sich aber nicht löschen. | The app is removed, but its data could not be deleted. |
| `cntDockerFound` | Auf dieser Hardware ist schon Docker. Oarfish zeigt seine Container erst, wenn Sie es erlauben. | Docker is already on this hardware. Oarfish shows its containers only when you allow it. |
| `hostErr.stick_missing` | Der Funk-Stick wurde nicht gefunden. Stecken Sie ihn ein und versuchen Sie es erneut. | The radio stick was not found. Plug it in and try again. |
| `hostErr.dns_app_exists` | Es läuft schon ein DNS-Filter. Entfernen Sie ihn zuerst. | A DNS filter is already set up. Remove it first. |
| `cntDockerFound` | Auf dieser Hardware ist schon Docker. Oarfish zeigt seine Container erst, wenn Sie es erlauben. | Docker is already on this hardware. Oarfish shows its containers only when you allow it. |
| `cntUseButton` | Docker verwenden | Use Docker |
| `cntUseText` | Oarfish darf die Container von Docker ansehen, starten, stoppen und neu starten. Es installiert, ändert und entfernt an Docker nichts. | Oarfish may see, start, stop and restart the containers of Docker. It installs, changes and removes nothing of Docker. |
| `cntUseConfirm` | Verwenden | Use |
| `cntNone` | Noch keine Apps. | No apps yet. |
| `cntMore` | Es werden nur die ersten 64 gezeigt. | Only the first 64 are shown. |
| `cntStart` | Starten | Start |
| `cntStop` | Stoppen | Stop |
| `cntRestart` | Neu starten | Restart |
| `cntConfirmStart` | {name} starten? | Start {name}? |
| `cntConfirmStop` | {name} stoppen? Was er anbietet, ist bis zum nächsten Start nicht erreichbar. | Stop {name}? What it offers is not reachable until it is started again. |
| `cntConfirmRestart` | {name} neu starten? Was er anbietet, ist kurz weg. | Restart {name}? What it offers is away for a moment. |
| `cntRunning` | läuft | running |
| `cntStopped` | gestoppt | stopped |
| `cntOther` | anderes | other |
| `hostErr.memory_limit_unavailable` | Auf dieser Hardware sind Speichergrenzen aus. Schalte sie unter Apps, Einstellungen ein und starte neu. | Memory limits are off on this hardware. Switch them on under Apps, Settings, and restart. |
| `hostErr.image_download_failed` | {object} ließ sich nicht herunterladen. Versuchen Sie es später noch einmal. | {object} could not be downloaded. Try again later. |
| `hostErr.container_gone` | Diesen Container gibt es nicht mehr. Die Liste wurde neu geladen. | This container is no longer there. The list was loaded again. |
| `hostErr.engine_cli_failed` | Podman hat den Schritt nicht ausgeführt. | Podman did not carry out the step. |
| `hostErr.engine_output_invalid` | Die Antwort von Podman konnte nicht gelesen werden. | The answer of Podman could not be read. |
| `pkgNew` | {name} {version} (neu) | {name} {version} (new) |
| `pkgUpgrade` | {name} {version} (Aktualisierung) | {name} {version} (upgrade) |
| `pkgSizes` | {download} MB laden, {installed} MB belegen, {free} MB frei | {download} MB to download, {installed} MB used, {free} MB free |
| `pkgIptables` | Werkzeug für Firewall-Regeln, das {object} braucht. Es lädt keine Regeln. | Tool for firewall rules that {object} needs. It loads no rules. |
| `pkgAutostart` | Startet sofort und bei jedem Start der Hardware | Starts at once and at every start of the hardware |
| `pkgLogs` | Betriebsprotokolle gehen an den Hersteller. Oarfish kann das nicht abschalten. | Operating logs go to the vendor. Oarfish cannot switch that off. |
| `pkgSystem` | Neue Schnittstelle tailscale0 mit eigenen Regeln zur Wegewahl. Heimnetz und Namensauflösung bleiben unverändert. | New interface tailscale0 with its own routing rules. Home network and name resolution stay unchanged. |
| `pkgSettings` | Aus dem Tailnet ist an der Hardware nichts erreichbar. | Nothing on the hardware can be reached from the tailnet. |
| `pkgFirewall` | Bleibt unverändert | Stays unchanged |
| `pkgInstallConfirm` | Installieren | Install |
| `pkgRemoveText` | {object} wird gestoppt und entfernt. Eine Verbindung über {object} bricht ab. | {object} is stopped and removed. A connection over {object} ends. |
| `pkgRemoveKeeps` | Die Anmeldung und iptables bleiben auf der Hardware. Ohne Abmeldung steht sie weiter in der Verwaltung Ihres Tailnets. Nur Sie können sie dort entfernen. | The sign-in and iptables stay on the hardware. Without signing out, it stays listed in the administration of your tailnet. Only you can remove it there. |
| `pkgRemoveMasked` | Der Dienst wird gesperrt. Eine spätere Installation gibt ihn wieder frei. | The service is locked. A later installation unlocks it. |
| `pkgPurgeButton` | Alles entfernen … | Remove everything … |
| `pkgPurgeTitle` | {object} vollständig entfernen | Remove {object} completely |
| `pkgPurgeText` | {object} wird gestoppt und mit Anmeldung, Einstellungen, Paketquelle und Schlüssel von der Hardware gelöscht. Eine Verbindung über {object} bricht ab, auch Ihr eigener Zugriff. | {object} is stopped and deleted from the hardware with its sign-in, settings, package source and key. A connection through {object} ends, your own access too. |
| `pkgPurgeAfter` | Nach einer neuen Installation müssen Sie die Hardware neu anmelden. | After a new installation you have to sign in the hardware again. |
| `pkgPurgeConfirm` | Vollständig entfernen | Remove completely |
| `pkgRemoveConfirm` | Entfernen | Remove |
| `pkgInstalled` | {object} ist installiert. | {object} is installed. |
| `pkgRemoved` | {object} ist entfernt. | {object} is removed. |
| `ctlLink` | Verbindung | Connection |
| `ctlAccount` | Anmeldung | Sign-in |
| `ctlLoginHint` | Nimmt diese Hardware in Ihr Tailnet auf. | Adds this hardware to your tailnet. |
| `ctlLogoutHint` | Die Hardware verlässt Ihr Tailnet. | The hardware leaves your tailnet. |
| `ctlUpHint` | Verbindet diese Hardware mit Ihrem Tailnet. | Connects this hardware to your tailnet. |
| `ctlDownHint` | Beendet die Verbindung. Die Anmeldung bleibt. | Ends the connection. The sign-in stays. |
| `pkgProgram` | Programm | Program |
| `pkgInstallHint` | {object} ist noch nicht installiert. | {object} is not installed yet. |
| `pkgRemoveHint` | Entfernt {object}. Die Anmeldung bleibt gespeichert. | Removes {object}. The sign-in is kept. |
| `pkgEngineRemoveHint` | Entfernt {object}. Laufende Apps halten an, Daten bleiben. | Removes {object}. Running apps stop, data stays. |
| `pkgPurgeRow` | Programm und alle Daten | Program and all data |
| `pkgPurgeHint` | Löscht auch Anmeldung und Einstellungen. | Also deletes the sign-in and the settings. |
| `pkgMemoryRow` | Speichergrenzen | Memory limits |
| `pkgMemoryHint` | Nötig, um Apps hinzuzufügen. Gelten nach einem Neustart. | Needed to add apps. They apply after a restart. |
| `hostAdoptRow` | Mit Oarfish verwalten | Manage with Oarfish |
| `hostAdoptHint` | Oarfish übernimmt Anmeldung, Verbindung und Entfernen. | Oarfish takes over sign-in, connection and removal. |
| `hostUseRow` | Nur ansehen und verbinden | View and connect only |
| `hostUseHint` | Einstellungen und Installation bleiben, wie sie sind. | Settings and installation stay as they are. |
| `appsDetails` | Details | Details |
| `appsDetailData` | Größe der Daten | Size of the data |
| `appsSettingsOf` | Einstellungen: {name} | Settings: {name} |
| `appsSettingsHost` | Adresse | Address |
| `appsSettingsHostHint` | Name oder IP-Adresse, unter der {name} geöffnet wird. | The name or IP address {name} is opened with. |
| `appsSettingsPortHint` | Von 8080 bis 8099. | From 8080 to 8099. |
| `appsSettingsMemory` | Arbeitsspeicher | Memory |
| `appsSettingsMemoryHint` | So viel nimmt die App höchstens. | The app takes at most this much. |
| `appsSettingsDefault` | Vorgabe | default |
| `appsSettingsLogHint` | Ältere Zeilen werden verworfen. | Older lines are dropped. |
| `appsEnvLine` | Ungültiger Eintrag: {text} | Not a valid entry: {text} |
| `appsEnvTwice` | {text} steht zweimal da. | {text} is there twice. |
| `appsEnvLocked` | {text} setzt Oarfish selbst. | Oarfish sets {text} itself. |
| `appsEnvLong` | Zu viele oder zu lange Variablen. | Too many or too long variables. |
| `appsSettingsNote` | Beim Speichern wird die App kurz angehalten und neu angelegt. Ihre Daten bleiben. Antwortet sie danach nicht, gelten wieder die alten Werte. | Saving stops the app briefly and creates it anew. Its data stays. If it does not answer then, the old values return. |
| `appsSettingsBack` | Die neuen Werte wurden nicht übernommen. Die App läuft wieder mit den alten. | The new values were not taken. The app runs with the old ones again. |
| `appsSettingsBroken` | Die App läuft nicht. Öffne ihre Details und lies das Protokoll. | The app is not running. Open its details and read the log. |
| `appsFailedSettings` | Einstellungen von {name} nicht geändert | Settings of {name} not changed |
| `hostErr.variable_locked` | Eine Variable setzt Oarfish selbst. | Oarfish sets one of the variables itself. |
| `hostErr.folder_locked` | In diesem Ordner im Container liegen die Daten der App. Wählen Sie dort einen anderen Ordner. | The app keeps its data in this folder in the container. Choose another one there. |
| `hostErr.folder_missing` | Ein eingebundener Ordner ist nicht erreichbar. Prüfen Sie das Laufwerk. | A folder the app uses cannot be reached. Check the drive. |
| `appsSettingsSave` | Speichern | Save |
| `appsDetailClose` | Schließen | Close |
| `appsListChecked` | Zuletzt geprüft: {time}. | Last checked: {time}. |
| `appsHealth` | Selbsttest | Health check |
| `appsHealthy` | Bestanden | Passed |
| `appsUnhealthy` | Fehlgeschlagen | Failed |
| `appsStarting` | Läuft an | Starting |
| `appsHealthNone` | Keiner | None |
| `appsRestart` | Neustart von selbst | Restarts by itself |
| `appsRestartAlways` | Immer | Always |
| `appsRestartUnless` | Immer, außer nach Stoppen | Always, except after Stop |
| `appsRestartFailure` | Nach einem Fehler | After a failure |
| `appsRestartNever` | Nie | Never |
| `appsRestarted` | {n}-mal neu gestartet | restarted {n} times |
| `appsStarted` | Gestartet | Started |
| `appsExitCode` | Beendet mit Code | Ended with code |
| `appsNetwork` | Netzwerk | Network |
| `appsPorts` | Ports | Ports |
| `appsNone` | Keine | None |
| `appsMemoryLimit` | Grenze für Arbeitsspeicher | Memory limit |
| `appsMemoryNow` | Arbeitsspeicher jetzt | Memory now |
| `appsCpuNow` | CPU jetzt | CPU now |
| `appsLog` | Protokoll | Log |
| `appsLogMore` | Mehr Zeilen | More lines |
| `appsLogEmpty` | Das Protokoll ist leer. | The log is empty. |
| `appsLogCut` | Ältere Zeilen fehlen hier. | Older lines are missing here. |
| `appsLogSecrets` | Erkannte Passwörter sind mit •••••• verdeckt. Prüfen Sie den Text trotzdem, bevor Sie ihn weitergeben. | Passwords that were recognised are hidden with ••••••. Check the text before you pass it on. |
| `appsDisk` | Speicherplatz | Disk space |
| `appsReach` | Erreichbarkeit | Access |
| `appsOperation` | Betrieb | Operation |
| `appsPortsNone` | Kein Port nach außen geöffnet. | No port is open to the outside. |
| `appsPortAt` | erreichbar über Port {port} | reached at port {port} |
| `appsPortClosed` | nur im Container | inside the container only |
| `appsBoot` | Automatisch starten | Start automatically |
| `appsBootHint` | Nach einem Neustart der Hardware. | After a restart of the hardware. |
| `appsColHost` | Auf dem Laufwerk | On the drive |
| `appsColInside` | Im Container | In the container |
| `appsColAccess` | Zugriff | Access |
| `appsAccessRead` | Nur lesen | Read only |
| `appsAccessWrite` | Lesen und schreiben | Read and write |
| `appsFolderOwn` | Eigener Ordner | Folder of its own |
| `appsFolderPick` | Ordner wählen | Choose a folder |
| `appsFolderMemory` | Nur im Arbeitsspeicher | In memory only |
| `appsFolderVolume` | Internes Volume | Internal volume |
| `appsFoldersFixed` | Diese Ordner gibt die App vor. | The app sets these folders. |
| `appsFolderByApp` | von der App vorgegeben | set by the app |
| `appsFolderTaken` | Hier liegen die Daten der App. Wählen Sie einen anderen Ordner im Container. | The app keeps its data here. Choose another folder in the container. |
| `appsFolderWriteWarn` | Die App kann alle Dateien in diesem Ordner ändern und löschen. | The app can change and delete every file in this folder. |
| `appsFoldersNone` | Keine Ordner eingebunden. | No folders. |
| `appsVarsNone` | Keine eigenen Variablen. | No variables of your own. |
| `appsVarsHint` | Die Namen stehen in der Anleitung der App. Zeilen mit NAME=Wert lassen sich im Feld Name einfügen. | The names are in the app’s manual. Lines of NAME=value can be pasted into the field Name. |
| `appsViewOnly` | Nicht über Oarfish eingerichtet, daher hier nicht änderbar. | Not set up through Oarfish, so it cannot be changed here. |
| `appsPreviousSizeMost` | Belegt bis zu {size}. | Takes up to {size}. |
| `ownUpdateHint` | Neue Version des Images suchen und installieren. | Look for a new version of the image and install it. |
| `appsTabReading` | Wird gelesen … | Reading … |
| `appsTabLocked` | Dafür ist das Anmeldepasswort nötig. | This needs your sign-in password. |
| `appsTabUnlock` | Anzeigen | Show |
| `appsTabFault` | Eingabe prüfen | Check the entry |
| `appsReload` | Neu laden | Reload |
| `appsDiscard` | Verwerfen | Discard |
| `appsDiskParts` | davon Daten {data} | {data} of it data |
| `appsMeasuring` | wird analysiert … | analysing … |
| `appsUse` | Verbrauch je App | Use per app |
| `appsUseAll` | Alle Apps | All apps |
| `appsUseNone` | Noch keine App. Sobald eine läuft, sehen Sie hier CPU, Arbeitsspeicher und Speicherplatz. | No app yet. Once one runs, you see its CPU, memory and disk space here. |
| `appsUseDocker` | Container von Docker misst Oarfish nicht. | Oarfish does not measure containers of Docker. |
| `appsLimitLogHint` | Ältere Einträge fallen weg. | Older entries are dropped. |
| `appsLimitFreeHint` | Sonst wird sie nicht hinzugefügt. | Otherwise it is not added. |
| `appsEngine` | Container-Engine | Container engine |
| `appsUpdates` | App-Updates | App updates |
| `appsUpdatesSignIns` | Updates und Anmeldungen | Updates and sign-ins |
| `appsImages` | Images | Images |
| `appsImagesAt` | Gespeichert auf: {place} | Stored on: {place} |
| `appsImagesReading` | Images werden gelesen … | Reading images … |
| `appsImagesNone` | Keine Images. | No images. |
| `appsImageUnused` | Nicht verwendet | Not used |
| `appsImageDelete` | Löschen | Delete |
| `appsImageDeleteText` | {name} löschen? Frei werden bis zu {size}. Beim nächsten Gebrauch wird es neu geladen. | Delete {name}? Up to {size} becomes free. It is downloaded again when needed. |
| `appsImagesUsed` | Genutzt | In use |
| `appsImagesUnusedSection` | Ungenutzt | Unused |
| `appsImagesDeleteAll` | Alle löschen | Delete all |
| `appsImagesDeleteAllText` | Alle {count} ungenutzten Images löschen? Frei werden bis zu {size}. | Delete all {count} unused images? Up to {size} becomes free. |
| `appsImageDeleting` | Wird gelöscht … | Deleting … |
| `appsImagesDeleteStep` | Image {n} von {total}: {name} | Image {n} of {total}: {name} |
| `appsImagesKeepOpen` | Lassen Sie diese Seite offen. | Keep this page open. |
| `appsImagesDeleteAllFailed` | {count} Images konnten nicht gelöscht werden. | {count} images could not be deleted. |
| `appsList` | App-Liste | App list |
| `appsListHint` | Neue Versionen der Apps suchen. | Look for new versions of the apps. |
| `appsListCheck` | Nach Updates suchen | Check for updates |
| `appsListCurrent` | Die App-Liste ist aktuell. | The app list is up to date. |
| `appsListMissing` | Die App-Liste konnte nicht geladen werden. | The app list could not be downloaded. |
| `appsListRefused` | Die App-Liste im Internet ist gerade nicht gültig. Ihre Apps sind nicht betroffen. | The app list on the internet is not valid at the moment. Your apps are not affected. |
| `appsListLater` | Gleich noch einmal versuchen. | Try again in a moment. |
| `appsListUnavailable` | Die Suche ist gerade nicht möglich. | The check is not possible right now. |
| `ctlLogin` | Anmelden … | Sign in … |
| `ctlUp` | Verbinden … | Connect … |
| `ctlDown` | Trennen … | Disconnect … |
| `ctlLogout` | Abmelden … | Sign out … |
| `ctlLoginConfirm` | Anmelden | Sign in |
| `ctlUpConfirm` | Verbinden | Connect |
| `ctlDownConfirm` | Trennen | Disconnect |
| `ctlLogoutConfirm` | Abmelden | Sign out |
| `ctlLoginTitle` | {object} anmelden | Sign in to {object} |
| `ctlUpTitle` | {object} verbinden | Connect {object} |
| `ctlDownTitle` | {object} trennen | Disconnect {object} |
| `ctlLogoutTitle` | Von {object} abmelden | Sign out of {object} |
| `ctlLoginJoin` | Diese Hardware wird Teil eines Tailnets. Wer sich mit der folgenden Adresse anmeldet, bestimmt, zu welchem Tailnet sie gehört. Hardware in diesem Tailnet kann sie erreichen, sobald Sie das erlauben. | This hardware becomes part of a tailnet. Whoever signs in with the following address decides which tailnet it belongs to. Hardware in that tailnet can reach it once you allow it. |
| `ctlSettings` | Oarfish setzt dabei seine festen Einstellungen. Aus dem Tailnet ist an der Hardware nichts erreichbar. Namensauflösung, Wege und Firewall bleiben unverändert. Es gibt keine Anmeldung per SSH und keine Weiterleitung für andere Hardware. Andere Einstellungen von {object} werden zurückgesetzt. | Oarfish applies its fixed settings. Nothing on the hardware can be reached from the tailnet. Name resolution, routes and firewall stay unchanged. There is no sign-in over SSH and no forwarding for other hardware. Other settings of {object} are reset. |
| `ctlInstalled` | Installiert: {object} {version} | Installed: {object} {version} |
| `ctlUpText` | Die Hardware verbindet sich mit dem Tailnet, an dem sie angemeldet ist. | The hardware connects to the tailnet it is signed in to. |
| `ctlUpKeeps` | Oarfish verbindet mit den vorhandenen Einstellungen und ändert keine. | Oarfish connects with the existing settings and changes none. |
| `ctlDownText` | Die Verbindung über {object} endet. Was darüber läuft, bricht ab, auch Ihr eigener Zugriff. Die Anmeldung bleibt erhalten. | The connection over {object} ends. Whatever runs over it stops, your own access too. The sign-in is kept. |
| `ctlLogoutText` | Die Hardware wird abgemeldet und verlässt das Tailnet. Was darüber läuft, bricht ab, auch Ihr eigener Zugriff. | The hardware is signed out and leaves the tailnet. Whatever runs over it stops, your own access too. |
| `ctlListed` | In der Verwaltung Ihres Tailnets bleibt die Hardware aufgeführt. Nur Sie können sie dort entfernen. | The hardware stays listed in the administration of your tailnet. Only you can remove it there. |
| `ctlLoginOpen` | Anmeldung offen | Sign-in open |
| `ctlLoginText` | Öffnen Sie die Adresse hier oder auf anderer Hardware und melden Sie sich an. | Open the address here or on other hardware and sign in. |
| `ctlLoginLink` | Adresse zur Anmeldung | Sign-in address |
| `ctlLoginOpenPage` | Anmeldeseite öffnen … | Open the sign-in page … |
| `ctlLoginHost` | Die Adresse führt zu {host}. | The address leads to {host}. |
| `ctlLoginWaiting` | Die Adresse wird geholt … | Fetching the address … |
| `ctlLeaveText` | Zur Anmeldung bei {object} geht es auf diese Adresse: | To sign in to {object}, go to this address: |
| `ctlExpired` | Die Anmeldung ist abgelaufen. Starten Sie sie neu. | The sign-in has expired. Start it again. |
| `ctlConnected` | Verbunden. | Connected. |
| `ctlConnecting` | Die Verbindung wird aufgebaut. | The connection is being set up. |
| `ctlDisconnected` | Getrennt. | Disconnected. |
| `ctlLoggedOut` | Abgemeldet. | Signed out. |
| `ctlLogoutFirst` | Zuerst abmelden | Sign out first |
| `plgNotOffered` | Nicht für dieses System angeboten: {reason} | Not offered for this system: {reason} |
| `plgCap.files.read` | Ordner und Dateien der Hardware anzeigen und herunterladen | Show and download folders and files of the hardware |
| `plgCap.files.write` | Dateien hochladen, ändern und löschen | Upload, change and delete files |
| `plgCap.files.shares` | Netzwerk-Freigaben verbinden und trennen | Connect and disconnect network shares |

**Installation and removal of a plugin's software (ADR 0016 T2, T9).** Beside a plugin's section the core shows one button: "installieren …" while nothing is there, "entfernen …" for what Oarfish installed, and only where the grant names it. The installation starts with a plan (administration mode); its result is the content of the core's install dialog, which names the source, the packages, the sizes and what the software does on the device. The removal dialog names what stays. While an operation runs, the section shows the step and a progress bar and asks every two seconds, only while the page is open; a reloaded page follows the same operation. Refusals and failed ends show one sentence (`hostErr.*`). The plugin cannot word, open or start any of it.

| Key | German | English |
|---|---|---|
| `caHeading` | Eigenes Zertifikat | Own certificate |
| `caOffHint` | Damit warnt der Browser nicht mehr. | Stops the warning of the browser. |
| `caOnHint` | Richten Sie das Zertifikat einmal auf jedem Computer und Handy ein. Danach warnt der Browser dort nicht mehr. | Set up the certificate once on each computer and phone. The browser there then stops warning. |
| `caSwitchOn` | Einschalten | Switch on |
| `caSwitchOff` | Ausschalten | Switch off |
| `caOffWarning` | Danach warnt der Browser wieder. Löschen Sie das Zertifikat auch auf Ihren Computern und Handys. | The browser will warn again. Also delete the certificate on your computers and phones. |
| `caDownload` | Zertifikat herunterladen | Download certificate |
| `caValidFor` | Gilt für: | Valid for: |
| `caSystemLabel` | System | System |
| `caCopy` | Befehl kopieren | Copy command |
| `caByHand` | Oder von Hand | Or by hand |
| `caMac1` | Öffnen Sie das Programm „Terminal“, fügen Sie den Befehl ein und drücken Sie die Eingabetaste. | Open the program “Terminal”, paste the command and press Return. |
| `caMac2` | Bestätigen Sie mit Ihrem Mac-Passwort. | Confirm with your Mac password. |
| `caRestartMac` | Beenden Sie den Browser mit ⌘Q und öffnen Sie ihn neu. | Quit the browser with ⌘Q and open it again. |
| `caMacHand1` | Laden Sie das Zertifikat herunter und öffnen Sie die Datei mit einem Doppelklick. | Download the certificate and open the file with a double click. |
| `caMacHand2` | Wählen Sie den Schlüsselbund „Anmeldung“, nicht „iCloud“. | Choose the keychain “login”, not “iCloud”. |
| `caMacHand3` | Öffnen Sie in der Schlüsselbundverwaltung „Oarfish CA …“, klappen Sie „Vertrauen“ auf und wählen Sie „Immer vertrauen“. | In Keychain Access open “Oarfish CA …”, expand “Trust” and choose “Always Trust”. |
| `caMacHand4` | Schließen Sie das Fenster und geben Sie Ihr Mac-Passwort ein. | Close the window and enter your Mac password. |
| `caIosScan` | Scannen Sie den Code mit der iPhone-Kamera und tippen Sie in Safari auf „Zulassen“. | Scan the code with the iPhone camera and tap “Allow” in Safari. |
| `caIosAirdrop` | Falls das nicht klappt: Laden Sie am Mac das Zertifikat herunter und senden Sie die Datei per AirDrop ans iPhone. | If that does not work: download the certificate on the Mac and send the file to the iPhone with AirDrop. |
| `caIos1` | Öffnen Sie die Einstellungen, tippen Sie oben auf „Profil geladen“ und dann auf „Installieren“. Falls der Eintrag fehlt: Allgemein → VPN & Geräteverwaltung. | Open Settings, tap “Profile Downloaded” at the top and then “Install”. If the entry is missing: General → VPN & Device Management. |
| `caIos2` | Öffnen Sie Allgemein → Info → ganz unten „Zertifikatsvertrauenseinstellungen“. | Open General → About → at the bottom “Certificate Trust Settings”. |
| `caIos3` | Schalten Sie den Schalter bei „Oarfish CA …“ ein. | Turn on the switch next to “Oarfish CA …”. |
| `caWin1` | Öffnen Sie „PowerShell“, fügen Sie den Befehl ein und drücken Sie die Eingabetaste. | Open “PowerShell”, paste the command and press Enter. |
| `caWin2` | Bestätigen Sie die Rückfrage von Windows mit „Ja“. | Confirm the question of Windows with “Yes”. |
| `caWin3` | Schließen Sie den Browser und öffnen Sie ihn neu. | Close the browser and open it again. |
| `caWinHand` | Öffnen Sie die Datei, wählen Sie „Zertifikat installieren“ und als Speicher „Vertrauenswürdige Stammzertifizierungsstellen“. | Open the file, choose “Install Certificate” and as store “Trusted Root Certification Authorities”. |
| `caLinux1` | Für Debian und Ubuntu. Fügen Sie den Befehl im Terminal ein: | For Debian and Ubuntu. Paste the command into a terminal: |
| `caLinux2` | Chrome und Chromium brauchen zusätzlich diesen Befehl (Paket libnss3-tools): | Chrome and Chromium also need this command (package libnss3-tools): |
| `caLinuxFirefox` | Firefox: Einstellungen → Zertifikate anzeigen → Zertifizierungsstellen → Importieren. | Firefox: Settings → View Certificates → Authorities → Import. |
| `caAndroid1` | Laden Sie das Zertifikat auf dem Handy herunter. | Download the certificate on the phone. |
| `caAndroid2` | Suchen Sie in den Einstellungen nach „CA-Zertifikat“ und installieren Sie die Datei. | Search the settings for “CA certificate” and install the file. |
| `caAndroidNote` | Die Menünamen unterscheiden sich je nach Handy. | The menu names differ from phone to phone. |
| `caQrLabel` | QR-Code zum Zertifikat | QR code for the certificate |
| `caFingerprint` | Fingerabdruck (SHA-256) | Fingerprint (SHA-256) |

## Text rules

For the state and label texts (`deUi`, German and English). `i18n.test.ts` checks the mechanical ones.

1. Plain language, short sentences (at most 20 words), everyday words.
2. No exclamation marks, no emojis, no filler ("bitte", "leider", "einfach"), no marketing tone.
3. Name the state and what happens next: "Die Verbindung ist unterbrochen. Die Werte sind veraltet. Oarfish verbindet sich automatisch neu."
4. One term for one thing: **Arbeitsspeicher** (not RAM), **Speicherplatz** (not Festplatte or Datenträger), **Netzwerk**, **Hinweis** (not Warnung or Alarm), **Werte**, **Gerät**. The alert level `relevant` reads "Wichtig".
5. A missing value is "Unbekannt" (we cannot tell) or "Nicht verfügbar" (the device does not provide it), never blank.
6. Use the typographic ellipsis "…" for work in progress, not three dots.
7. Numbers follow the German format (decimal comma, thousands point); units are binary.
8. Old values never claim that all is fine and never promise a measurement. A statement about the present ("Keine Hinweise. Alles in Ordnung.", "wird ermittelt …") is shown only while the stream is live; otherwise the text says what was true at the last reading, or "Nicht verfügbar".
9. A text is never in a component. A new text is added to `deUi` and `enUi` together.

## Accessibility

Target: WCAG 2.2 AA (ORB-NFR-011). What is tested and what is not is in [Verification status](#verification-status).

- **Contrast.** Text 4.5:1, UI components and graphics 3:1, in both themes. `tokens.test.ts` computes the ratio of every pair in `styles/contrast-pairs.ts` (66 pairs, including small labels, badges, the disabled look, the focus ring, meter fills on their track, and every semantic role) and fails below the minimum. It also checks the dimmed stale values at their real opacity, including the tinted alert items on a card (body text 7.6 to 9.5, title and icon 4.55 to 5.3 at 0.85, both themes). The table is below.
- **Colour is never the only signal.** Alert level: icon shape, group heading, colour. Link state: badge text. Stale: the word Veraltet. Current page: `aria-current`, tint and bar. Meter: the value is written next to it.
- **Focus.** One visible ring (`--focus-ring-*`) with 3:1 against every background. No sticky element covers a focused element.
- **Target size.** Buttons, navigation entries, `summary` and links are at least 24 by 24 CSS pixels (`--target-min`); on a phone (below 40rem) at least 44 by 44 CSS pixels (`--target-touch`, see [Layout rules](#layout-rules-and-breakpoints)).
- **Landmarks and headings.** `header` (banner, with the navigation), `nav` with a name, `main`. One `h1` per page; `h2` for cards, `h3` for alert groups, `h4` for alert titles; no level is skipped. A skip link is the first focusable element.
- **Native elements.** Only `a`, `button`, `summary` and, on the access pages, the Update page and the Activity page, labelled `input` elements are interactive (on the Activity page a search field and radio inputs in a `fieldset`, and the password field of the restart and shutdown dialog). The modal dialogs are all the native `dialog` of the component `Dialog`: restart and shutdown, the administration mode and the dialogs of plugins. No `tabindex` above 0, no `role="button"`. Forms submit with Enter. One exception takes the focus without being interactive: the release-notes box of the Update page scrolls, so it has `tabindex="0"` and is a region named by its heading, to be scrolled with the keyboard (WCAG 2.1.1).
- **Live region.** On Dashboard only the alert list has `aria-live`, exactly as before. The connection indicator, the notices and the metric values are not announced. The Gerät page keeps its loading and error roles. The forms of Einrichten, Anmelden and Konto each have one message area (`FormMessage`): errors as `role="alert"`, the expired and signed-out notes and the success note as `role="status"`. The Update page has one polite status for the current step and the restart, the status "Wird geprüft …", and message areas for its two password forms, "Jetzt prüfen" and "Verwerfen". The Activity page has one polite status for the running action and its result, and a message area for a failed refresh; the restart and shutdown dialog has one alert for its error, and the status view after an accepted request one polite status.
- **Forms.** Every field has a visible label and, where it helps, a help text tied with `aria-describedby`. An error names the rule, marks the field with `aria-invalid` and a thicker border, and moves the focus to the field. Password fields are cleared after every submit. On a page change the focus goes to the first field. On the Update page the focus moves into the password field when the confirmation opens, back to "Aktualisieren" when it closes, and to the progress card when an update has started. On the Activity page it moves into the action panel when it opens and back to the row's "Aktionen" when it closes (also after an action was sent); to the title of the restart and shutdown dialog when it opens, to its password field after an error, back to the button that opened it when it closes, and to the `h1` of the status view after an accepted request.
- **Images and icons.** Icons are `aria-hidden`. A sparkline is an image with a text alternative that includes the latest value. A meter has an accessible name and its value.
- **Motion.** Nothing animates when a value updates (no transition on a bar, no animation at all). Hover and open effects use `--duration-*`, which `prefers-reduced-motion` sets to zero.
- **Colour schemes and forced colours.** `color-scheme` follows the system or the [theme choice](#theme-choice-vr1a); `forced-colors: active` rules for focus, borders, meters, the indicator dot and the current entry.
- **Reflow and text spacing.** See [Layout rules](#layout-rules-and-breakpoints).

Contrast of every pair (ratios computed from the token values; all are at or above their minimum):

| Foreground on background | Min | Light | Dark | Use |
|---|---|---|---|---|
| `text` on `page` | 4.5 | 12.12 | 16.18 | body text |
| `text-secondary` on `page` | 4.5 | 6.28 | 9.21 | labels, small print, placeholders, version line |
| `text-disabled` on `page` | 4.5 | 4.90 | 6.55 | disabled button text |
| `accent` on `page` | 4.5 | 6.13 | 9.55 | links |
| `text` on `surface` | 4.5 | 13.03 | 14.23 | body text |
| `text-secondary` on `surface` | 4.5 | 6.75 | 8.10 | labels, small print, placeholders, version line |
| `text-disabled` on `surface` | 4.5 | 5.27 | 5.76 | disabled button text |
| `accent` on `surface` | 4.5 | 6.60 | 8.40 | links |
| `text` on `surface-muted` | 4.5 | 11.46 | 16.18 | body text |
| `text-secondary` on `surface-muted` | 4.5 | 5.94 | 9.21 | labels, small print, placeholders, version line |
| `text-disabled` on `surface-muted` | 4.5 | 4.63 | 6.55 | disabled button text |
| `accent` on `surface-muted` | 4.5 | 5.80 | 9.55 | links |
| `accent-fg` on `accent` | 4.5 | 6.60 | 9.61 | skip link |
| `accent-subtle-fg` on `accent-subtle-bg` | 4.5 | 8.67 | 9.96 | current navigation entry, chosen language |
| `success-fg` on `success-bg` | 4.5 | 6.08 | 7.50 | success badge, notice, alert |
| `success-fg` on `surface` | 4.5 | 6.51 | 8.41 | success text on a card |
| `text` on `success-bg` | 4.5 | 12.18 | 12.69 | success alert body text |
| `text-secondary` on `success-bg` | 4.5 | 6.31 | 7.22 | success notice secondary line |
| `information-fg` on `information-bg` | 4.5 | 6.38 | 7.28 | information badge, notice, alert |
| `information-fg` on `surface` | 4.5 | 6.87 | 8.11 | information text on a card |
| `text` on `information-bg` | 4.5 | 12.10 | 12.79 | information alert body text |
| `text-secondary` on `information-bg` | 4.5 | 6.27 | 7.28 | information notice secondary line |
| `warning-fg` on `warning-bg` | 4.5 | 6.49 | 7.33 | warning badge, notice, alert |
| `warning-fg` on `surface` | 4.5 | 6.99 | 7.98 | warning text on a card |
| `text` on `warning-bg` | 4.5 | 12.10 | 13.08 | warning alert body text |
| `text-secondary` on `warning-bg` | 4.5 | 6.27 | 7.44 | warning notice secondary line |
| `critical-fg` on `critical-bg` | 4.5 | 6.80 | 7.23 | critical badge, notice, alert |
| `critical-fg` on `surface` | 4.5 | 7.34 | 7.69 | critical text on a card |
| `text` on `critical-bg` | 4.5 | 12.07 | 13.38 | critical alert body text |
| `text-secondary` on `critical-bg` | 4.5 | 6.25 | 7.62 | critical notice secondary line |
| `neutral-fg` on `neutral-bg` | 4.5 | 5.94 | 8.01 | neutral badge, notice, alert |
| `neutral-fg` on `surface` | 4.5 | 6.75 | 10.90 | neutral text on a card |
| `text` on `neutral-bg` | 4.5 | 11.46 | 10.45 | neutral alert body text |
| `text-secondary` on `neutral-bg` | 4.5 | 5.94 | 5.95 | neutral notice secondary line |
| `border-strong` on `page` | 3 | 4.50 | 6.14 | outline of inputs |
| `border-strong` on `surface` | 3 | 4.83 | 5.40 | outline of inputs |
| `border-strong` on `surface-muted` | 3 | 4.25 | 6.14 | outline of inputs |
| `accent` on `surface` | 3 | 6.60 | 8.40 | sparkline, normal meter fill |
| `accent` on `surface-muted` | 3 | 5.80 | 9.55 | normal meter fill on its track |
| `warning-border` on `surface-muted` | 3 | 4.35 | 6.02 | warning meter fill on its track |
| `critical-border` on `surface-muted` | 3 | 4.25 | 5.73 | critical meter fill on its track |
| `focus-ring` on `page` | 3 | 3.88 | 12.75 | focus ring |
| `focus-ring` on `surface` | 3 | 4.17 | 11.22 | focus ring |
| `focus-ring` on `surface-muted` | 3 | 3.67 | 12.75 | focus ring |
| `focus-ring` on `accent-subtle-bg` | 3 | 3.91 | 8.56 | focus ring |
| `accent` on `accent-subtle-bg` | 3 | 6.18 | 6.41 | current entry bar |
| `logo-ink` on `surface` | 3 | 13.03 | 12.75 | logo mark in the sidebar header |
| `success-border` on `surface` | 3 | 5.26 | 5.69 | success border and dot |
| `success-border` on `success-bg` | 3 | 4.92 | 5.07 | success border against its own fill |
| `information-border` on `surface` | 3 | 5.28 | 5.41 | information border and dot |
| `information-border` on `information-bg` | 3 | 4.90 | 4.86 | information border against its own fill |
| `warning-border` on `surface` | 3 | 4.95 | 5.29 | warning border and dot |
| `warning-border` on `warning-bg` | 3 | 4.60 | 4.86 | warning border against its own fill |
| `critical-border` on `surface` | 3 | 4.83 | 5.04 | critical border and dot |
| `critical-border` on `critical-bg` | 3 | 4.47 | 4.74 | critical border against its own fill |
| `neutral-border` on `surface` | 3 | 4.83 | 5.40 | neutral border and dot |
| `neutral-border` on `neutral-bg` | 3 | 4.25 | 3.97 | neutral border against its own fill |
| `page` on `logo-ink` | 4.5 | 12.12 | 14.50 | initial in the user menu |
| `accent-fg` on `accent-hover` | 4.5 | 9.26 | 7.87 | hovered primary button |
| `text` on `surface-soft` | 4.5 | 12.46 | 12.59 | text in a quiet box |
| `text-secondary` on `surface-soft` | 4.5 | 6.45 | 7.16 | label in a quiet box |
| `text-disabled` on `surface-soft` | 4.5 | 5.03 | 5.09 | disabled text on a quiet fill |
| `accent` on `surface-soft` | 4.5 | 6.30 | 7.43 | link in a quiet box |
| `critical-fg` on `surface-soft` | 4.5 | 7.02 | 6.80 | hovered danger button, error in a quiet box |
| `focus-ring` on `surface-soft` | 3 | 3.99 | 9.92 | focus ring |
| `border-strong` on `surface-soft` | 3 | 4.62 | 4.78 | outline on a quiet fill |


## Data-driven rendering

D-C43: the UI renders what the API sends.

- No interface, port, hardware address or board name is in the UI code. `Dashboard.data.test.ts` scans every production `.svelte`, `.ts` and `.css` file outside the locale files.
- Icons and labels follow the API field `kind` (`wifi`, `ethernet`, `other`). A kind this version does not know gets the neutral generic icon and the label "Sonstige".
- A value the translations do not know (a link state, a sensor source) gets the neutral wording. The existing rule stays for texts chosen by a key (support explanation, limitation): an unknown key is shown as the key itself, so a gap is visible.
- Lists render up to the API caps: 8 interfaces, 8 mounts, 8 other mounts (page Speicher), 16 sensors. Long names are cut with the full text in `title`.
- The mapping from API vocabulary to a look (support tier to tone, link state to tone) is keyed by the API's own enumerations in `lib/ui.ts`, never by a device.

## Add a page

1. Create `frontend/src/pages/<Name>.svelte`. Start with `<PageHeader title={t.…} />` and put the content in `Card`s inside a `<div class="card-grid">`.
2. Add its title to `deUi` and `enUi` (for example `navSystem`, `systemTitle`).
3. Add one entry to `routes` in `frontend/src/routes.ts`: `id`, `path` (`#/system`), `labelKey`, `icon`, `component`. The menu has no groups (D-C135). That adds the navigation entry, the route and the tab title. Nothing else changes.
4. Add a test next to the page. The navigation test (`routes.test.ts`) already checks that every entry has unique id and path, a text in both languages and a known icon.
5. List the page in `docs/UI.md` (this file) and, if it is part of a gate, in that gate's document.

Do not add an entry for a function that does not exist yet (specification 7.1, "Keine Fake-Funktion").

## About page

`#/about` (`pages/About.svelte`) is outside the menu and is reached from the version line. It shows the version, a button "Was ist neu" that opens a dialog with the release notes of the running version (one text node, never markup, ADR 0010 U9; the build embeds them as `/release-notes.txt` from `release/notes/<version>.md`, see [`RELEASING.md`](RELEASING.md); a build without a notes file of its own shows "Keine Release Notes."), links to the repository (source, documentation, issues, licence, each in a new tab) and the third-party projects of `THIRD_PARTY_NOTICES.txt`, closed at first. It calls `/healthz` and, on the first opening of the dialog, `/release-notes.txt`. Tested in jsdom (`pages/About.test.ts`); not checked in a real browser or on a device.

## Add a card

1. Use `<Card id="<short-id>" title={t.…} icon="…" {stale}>`. The id gives the heading `<short-id>-heading`.
2. Fill it with the components: `KeyValueList` for facts, `Meter` and `Sparkline` for measurements, `EmptyState compact` when there is nothing to show, `details` with `technicalDetails` for anything an expert needs and a normal user does not (ORB-GEN-003).
3. Show a missing value as a placeholder, never blank. Truncate long names with `class="truncate"` and a `title`. Put numbers in `class="num"`.
4. Add every text to `deUi` and `enUi`. Add a state test for the empty case and the unknown case.
5. If a new colour pair appears, add it to `styles/contrast-pairs.ts`.
6. If the card needs a new token, add it to `tokens.css` in both themes and to this file.

## Reference screenshots

The screenshots of earlier steps (synthetic data only) are no longer in the repository. They are in the Git history: [`docs/design/` as it was](https://github.com/swingstate/oarfish/tree/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/design). Current pictures of the interface are in [`README.md`](../README.md).

## Size and performance

Initial frontend, `gzip -9` per file (the budget in ORB-NFR-006 is 750,000 bytes):

| | Before the UI foundation | After the UI foundation | After Gate G5.1 | After the known-gaps task | After task U1 | After step G6.8 | After step G7.4 | After step G7.5 | Before UF1, N1, ST1 | After UF1, N1, ST1 |
|---|---|---|---|---|---|---|---|---|---|---|
| `index.html` | 263 | 265 | 266 | 263 | 261 | 267 | 264 | 265 | 263 | 267 |
| CSS | 1,806 | 4,522 | 5,003 | 5,013 | 5,144 | 5,405 | 5,702 | 5,917 | 5,928 | 6,056 |
| JavaScript | 27,122 | 36,258 | 43,195 | 43,283 | 44,632 | 56,273 | 66,045 | 70,941 | 72,806 | 77,155 |
| **Total** | **29,191** | **41,045** | **48,464** | **48,559** | **50,037** | **61,945** | **72,011** | **77,123** | **78,997** | **83,478** |

The G5.1 column is the output of `scripts/check-budgets.sh` (`gzip -9 -n` per file) on a developer Mac; `main` before the change, rebuilt the same way, gave 41,108 (the alert tuning changed the script slightly after the 41,045 above). The access pages add 7,356 bytes. No dependency was added. The known-gaps task adds 95 bytes (measured the same way). Task U1 (with the colour baseline and the mark) adds 1,478 bytes (language choice, the English texts in the bundle, the grouped navigation, the footer); measured with `gzip -9 -n` per file on a developer Mac, no dependency added. Step G6.8 adds 11,907 bytes (the Update page, its client and 139 texts in each language); `main` before it was rebuilt and measured the same way (50,037). G6.10 step c adds 1,950 bytes (the second confirmation, the result and installer texts, 22 new texts in each language): 63,895 against 61,945 for `origin/main` before it, both built and measured the same way on a developer Mac. Step G7.4 adds 8,072 bytes (the Activity page, its client and 89 texts in each language): 72,011 against 63,939 for `origin/main` before it (commit `116e219`), both built and measured the same way (`gzip -9 -n` per file) on a developer Mac; no dependency was added. Step G7.5 adds 5,112 bytes (the power card, its dialog, the status view, their client and 39 texts in each language): 77,123 against 72,011 for the same tree before the frontend change (base `37f8d31` plus the backend commit of the step), both built and measured the same way; no dependency was added. The development scenario modes are not in the build: `vite.config.ts` fails the build if their marker string or the name of an installer appears in any output file.


The step UF1 with N1 and ST1 adds 4,481 bytes: 83,478 against 78,997 for `origin/main` before it (`8dc909d`), both built and measured the same way (`gzip -9 -n` per file) on a developer Mac; per part: the start modes of the Activity page 318, the page Netzwerk 1,933, the page Speicher 2,230. No dependency and no icon was added.
Step G8.3 adds 7,934 bytes to the initial frontend: 104,769 against 96,835 for `origin/main` before it (`55c7ca5`), both from `scripts/check-budgets.sh` on the bundle of `make release-bundle` on a developer Mac (JavaScript 98,082 against 90,219, CSS 6,422 against 6,355). The initial part is the plugin overview, the navigation entry, the extension points and the texts of both languages. The renderer and the page "Erweiterungen" are a chunk loaded only when a plugin part or that page is shown, and is not counted above: 9,229 bytes of JavaScript and 1,231 bytes of CSS (`gzip -9 -n`; raw 30,350 and 5,145). No dependency was added. The `cmd/oarfish` binary for `linux/arm64` grew from 9,371,808 to 9,896,096 bytes (plugin host, plugin mode with `probe`, routes); the broker (3,670,176) and the worker (2,818,208) kept their size; the bundle grew from 9,025,736 to 9,202,064 bytes.

Step VR1b takes 661 bytes off the initial frontend: 119,967 against 120,628 for `main` before it (`gzip -9 -n` per file on a developer Mac; JavaScript 110,491 against 111,904, CSS 9,203 against 8,453). The plugin chunk is not counted: 14,528 against 14,433. No dependency was added.

The page Dateien (F2) is part of the initial frontend, which is 126,265 bytes with it (`scripts/check-budgets.sh` on the bundle of `make release-bundle`, on Linux; JavaScript 115,798, CSS 9,857). No dependency was added.

Updating a sample changes text and attributes in place: no element is added or removed and the cards stay the same nodes (`Dashboard.update.test.ts`). The sparkline path is derived from its values and changes only when a sample arrives. No CSS animation exists.

## Verification status

The word Verified is reserved for the support status of a board and operating system (specification 3.6); the lines below say "checked" for tests and browser runs and "observed" for a device. Nothing here is Verified.

**Checked for the phone layout and the installable web app (PWA), not Verified, class C only:** in jsdom, the rules pinned in `mobile.test.ts` and the theme-color sync in `lib/theme.test.ts`; in headless Chrome on one Mac against the development server with the scenario modes, every page and two dialogs at 375, 390 and 430 CSS pixels in light and dark and at 1280 CSS pixels; the images are in [Reference screenshots](#reference-screenshots). **Not checked:** a real iPhone or any real phone, Safari, the install prompt and standalone mode on a device, offline behaviour (there is no service worker), a screen reader, forced colours.

**Checked for VR1a (2026-12-14), not Verified, classes C and B:** in jsdom, the token pairs in both themes, the theme choice, the shell and header, the focus after a page change, `Dialog` and `ConfirmDialog`, every state of the Dashboard. In headless Chromium on one Mac, by a script that is not in the repository, against the development server with synthetic values: Dashboard, Einstellungen, Anmelden, Einrichten, both dialogs and the power status in Hell, Dunkel and Automatisch (system light and dark) at 375, 800 and 1280 CSS pixels, Dashboard and Einstellungen in both languages; no sideways scroll, one `main` and one `h1`, the Tab order with a visible focus ring, the dialogs' focus and Escape, the Dashboard states, the eight new pairs as the browser computes them, forced-colours emulation and reduced motion; on the built binary, the background before the main script runs. The only console messages were 503 answers of the service list on a Mac without a broker. Restart was not sent: the request was answered by the script. At 1470 × 800 CSS pixels, with three alerts and synthetic values, the Dashboard needs no scrolling. **Not checked:** Firefox, Safari, a real phone, a screen reader, the dialogs of plugins, the Raspberry Pi, the build on a device.

**Checked for VR1b (2026-12-22), not Verified, class C only:** in jsdom, every state of the pages named in [Visual refresh](#visual-refresh-vr1), the new components `FoldCard`, `Switch` and `StepList`, both languages. In headless Chromium on one Mac, by a script that is not in the repository, against a mock service with synthetic values: 29 views of all signed-in pages in German at 1470 × 800 (light and dark), 1280 × 720 (light) and 390 × 844 (light and dark), six of them in English at 1470 × 800, the dialogs of installation, sign-in and leaving, and the inline confirmations. At 1470 × 800 and 1280 × 720 no page scrolled as a whole and none was wider than the window; at 1470 × 800 the page Einstellungen scrolls 17 pixels while the confirmation of the tailnet access is open. **Not checked:** a device, a real service, broker or plugin, Safari, Firefox, a real phone, a screen reader, forced colours, a keyboard walk-through with real key events, 200 percent text size.

**Checked for SET1, not Verified, class C only:** see [Settings page](#settings-page-step-set1).

**Checked for G8.3, not Verified:** in jsdom, every state of [Plugins](#plugins-renderer-extension-points-and-the-page-erweiterungen-g83) (30 tests), both languages of the plugin texts. On the Raspberry Pi OS card with `v0.1.0-alpha.22` (2026-12-14, class D, one browser on another computer over HTTPS): every extension point of `probe`, the install dialog, the states active, failed and retry, the emergency switch, deactivate, remove with and without the data (ADR 0015 [A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented)). The card showed that the parts of a failed plugin disappeared and that parts showed an error while the switch was set; both are corrected, with the platform names and the doubled plugin name, in the results pull request and not yet seen on a device. Not checked: the Ubuntu card, a screen reader, forced colours, Safari, Firefox.

**Checked by tests (jsdom):** token completeness and both-theme contrast of 57 pairs plus the dimmed stale values; every state above; data-driven rendering with synthetic names and an unknown kind; the navigation list; landmarks, headings, the skip link, native elements, the single live region; the text rules; in-place updates; no external request and no web font in the sources; and this file's drift guard. For the Update page (G6.8): every state of [Update page](#update-page-step-g68), the check rules, the 60-second lock, the polling and its end, the restart and its 3-minute limit, the session loss, the apply errors, the password kept out of storage and the page, release notes as text, and that no frontend source names the notice route.

**Checked for task U1 (2026-11-06, again after the colour baseline U0 and the mark), in headless Chrome on one Mac, by a script that is not in the repository, against a mock server with synthetic data:** English browser first visit (English texts, `html lang="en"`, version line from `/healthz`); a real click on "Deutsch" switched the texts, `html lang` and the stored value (`de`, one key) without a reload, and the choice held after a reload; Dashboard and Gerät in light and dark at 1280 and 390 CSS pixels (screenshots `design/shell-*`); at 390 px the top bar has two rows (112 px high, before three, 135 px); the Tab order skip link, brand, Dashboard, Gerät, user menu, Deutsch, English, then the page, with a visible 2 px focus ring on each stop. **Not checked for U1:** the Raspberry Pi, Safari, Firefox, a screen reader, forced colours, a private window in a real browser (the unavailable store is tested in jsdom only).

**Checked for step G6.8 (2026-11-07), in headless Chrome on one Mac against the development scenario mode, by a script that is not in the repository:** every scenario at 320, 390, 768, 1280 and 1920 CSS pixels in light and dark, and each again at 320 with the confirmation open where it exists (275 page loads): no horizontal scroll and no element of the page outside the window; the 30 `update-*` screenshots; a keyboard walk-through with real key events in the scenario `available`: the Tab order skip link, brand, Dashboard, Gerät, Update, user menu, Deutsch, English, "Jetzt prüfen", the release-notes box, "Aktualisieren", each with a visible 2 px focus ring; Enter on "Aktualisieren" puts the focus into the password field; Escape closes the panel and returns the focus to "Aktualisieren"; Tab reaches the submit button and "Abbrechen", and Enter on "Abbrechen" returns the focus; Enter with an empty field says "Dieses Feld ist leer." and keeps the focus in the field; a wrong password says "Das aktuelle Passwort ist falsch.", empties the field and keeps the focus; an accepted one moves the focus to the progress card, whose live region says "Aktueller Schritt: Release-Daten laden". **Not checked for G6.8:** a device, a real update service, the real restart, Safari, Firefox, a screen reader, forced colours, text spacing and 200 percent text size.

**Checked for G6.10 step c (2026-11-11), not Verified:** in jsdom, every state of the step (the tests named in [Update page](#update-page-step-g68)), both languages of the second confirmation, and the bound of F4 on both sides as the page sees it. In headless Chrome on one Mac against the development scenario mode, by a script that is not in the repository (device metrics emulated through the DevTools protocol): the twelve new scenarios at 320, 390, 768, 1280 and 1920 CSS pixels in light and dark (120 page loads), with no horizontal scroll and no element of the page outside the window, and the 16 screenshots above. **Not checked for step c:** a keyboard walk-through in a real browser, a device, a real update service or helper, the real hand-over, Safari, Firefox, a screen reader, forced colours, text spacing and 200 percent text size.

**Checked for step G7.4 (2026-11-25), not Verified, class C only:** in jsdom, every state of the [Activity page](#activity-page-step-g74) and every scenario of its scenario mode, the filter and "Mehr anzeigen", the panel's focus rules and Escape, the polling and its end with fake timers, every result sentence, both languages, and that names and descriptions stay text. **Not checked for G7.4:** any real browser (not even headless Chrome: no layout check at 320 to 1920 CSS pixels and no screenshots were made in this step), a keyboard walk-through with real key events, Safari, Firefox, a screen reader, forced colours, text spacing and 200 percent text size, a real service, `systemctl` under the service's sandbox, the real broker, and the device.

**Checked for step G7.5 (2026-11-25), not Verified, class C only:** in jsdom, every state of [Restart and shutdown](#restart-and-shutdown-step-g75) and every power scenario of the scenario mode, the dialog's focus rules and Escape with a stand-in for `showModal`, the password cleared on close, error and success and kept out of storage, the address and the page, the waiting list, every refusal sentence, the status view's polling with fake timers (5 s, the 5-minute switch, the end of the polling), that only `/healthz` is requested while the status view shows, and both languages. **Not checked for G7.5:** any real browser (no headless Chrome, no layout check, no screenshots), the browser's own focus trap and inert background of the modal dialog, a keyboard walk-through with real key events, Safari, Firefox, a screen reader, forced colours, text spacing and 200 percent text size, the real service, the real broker, Ubuntu, the device, and a real restart or shutdown (G7.6).

**Checked for TR1b-1 (2026-11-29), not Verified, class C only:** in jsdom, the header state and its counter, the password dialog (focus, Escape, "Abbrechen", every refusal sentence, no password kept), the rule that an action opens the dialog once and goes on, that the dialogs of restart, shutdown, the services and the update carry no password, and both languages. **Not checked for TR1b-1:** any real browser, the browser's own focus trap with two stacked modal dialogs (the dialog of the mode over the dialog of restart or shutdown), a keyboard walk-through, Safari, Firefox, a screen reader, forced colours, text spacing, the real service, the real broker and the device.

**Checked for NAV1 (2026-12-21), not Verified, class C only:** in jsdom, the flat menu in its order and in both languages, the current entry, Hardware at `#/hardware`, the area Update of Einstellungen at `#/settings/update` (one `h1`, the area links, the follow of the address), the update notice link, the link "Öffnen" on Erweiterungen, a plugin page with Erweiterungen as the current entry and the link back, and the failed plugin's page. In a browser on one Mac (the built-in browser pane of the development tool, against the development server with synthetic values and a throwaway config outside the repository): Einstellungen (both areas), Erweiterungen and a plugin page at 360, 1280 and 1470 CSS pixels, light and dark for the pages named; one `nav`, one `h1`, no sideways scroll; at 1470 × 800 the area Update needs no scrolling (at 1280 × 720 with the update notice shown it scrolls 14 pixels). **Not checked:** the pages Dashboard, Hardware, Speicher, Netzwerk and Aktivität in the new menu (their content did not change), a keyboard walk-through with real key events, a screen reader, forced colours, Safari, Firefox, a device.

**Checked for the step UF1 with N1 and ST1 (2026-11-27), not Verified, class C only:** in jsdom, the start-mode states of the [Activity page](#activity-page-step-g74), every state of the [Network page](#network-page-task-n1) and the [Storage page](#storage-page-task-st1), their scenarios, both languages, the navigation with the group Workload. **Observed on the device with `v0.1.0-alpha.16` (2026-11-28, class D, one browser, not Verified):** the owner and a reviewer viewed Aktivität (start modes known, the network units restart only), Netzwerk (signal, prefixes, routes, servers) and Speicher (file systems, boot medium, marks) through an SSH tunnel; the values agreed with the device ([ADR 0008](adr/0008-dashboard-metrics.md#amendment-n1-and-st1-as-implemented), device result). Found there: the page Speicher lists mounts of the sandbox of the service as "Weitere Einhängepunkte" (a defect), and the page Netzwerk hides EUI-64 addresses without a note; both are fixed by the step SF1 (class C in jsdom and by backend tests until its device check). **Not checked:** the layout at 320 to 1920 CSS pixels, a keyboard walk-through with real key events, a screen reader, forced colours, Safari and Firefox, and the load times of the page Aktivität. **Observed with `v0.1.0-alpha.17` (2026-11-28, class D, one browser):** after the restart of the update the update page reloaded itself and showed the sign-in page, because a restart ends all sessions; after the sign-in it showed the new version, with no reload by hand ([`UPDATE.md`](UPDATE.md)), and the pages Speicher and Netzwerk showed the fixes of SF1 ([ADR 0008](adr/0008-dashboard-metrics.md#amendment-sf1-as-implemented), device result).

**Checked in headless Chrome on one Mac, by a script that is not in the repository:** the layout checks and the screenshots described above (and, for the known-gaps task, a mock server with synthetic data: the alerts card and the tab shown again with a stream that is still opening, and the shell at 360, 1280, 1920 and 2560 px in both themes); that the page loads and is styled under the server's `Content-Security-Policy` (`default-src 'self'`, no inline style attribute exists); and the Tab order (skip link, brand, navigation, links, `summary` elements) with a visible 2 px focus ring on each stop, in both themes.

**Observed on one device, once:** user-run on 2026-10-28 on a Raspberry Pi Zero 2 W Rev 1.0 (revision code 902120), Raspberry Pi OS (Debian 13 trixie, arm64), kernel `6.18.50+rpt-rpi-v8`, release `v0.1.0-alpha.5`, commit `c86d15929ce0431b43a19dffe1c447844cac5451`, in-place upgrade from `v0.1.0-alpha.4`. Method and details: [`INSTALL.md`](INSTALL.md#ui-foundation-v010-alpha5). As reported by the owner:

- **Layout in three browsers.** Dashboard and Gerät were viewed in Safari (light and dark theme), Chrome and Firefox through an SSH tunnel. The layout looked as intended, nothing was cut off and no value list broke into single characters. The connection indicator read "Live".
- **Alert tuning (D-C44, swap from 25 percent).** On the idle device the alert list was empty: 1.5 MiB of 415 MiB parked in swap raised no alert, and there was no alert for the Compatible tier. The support status was shown as a badge in the header.
- **Neutral interface state.** The tunnel interface with operstate `unknown` was shown in neutral grey, not red.
- **Keyboard-only use** worked in Chrome or Firefox (the owner did not name which): skip link, tab order, opening and closing the technical details, navigation to Gerät and the "Erneut laden" button. The focus indicator was visible.

**Gate G5.1 access pages:** checked by the jsdom tests above only. They have not been opened in a real browser yet; the cookie behaviour in Safari, Chrome and Firefox against `http://127.0.0.1` through an SSH tunnel is part of the hardware check ([`AUTH.md`](AUTH.md#measurements-and-checks-on-the-device)).

**Not verified:**

- **The access pages (setup, login, account, user menu) in any real browser, and their layout at the five widths.**
- **The dark theme in Chrome and Firefox.** Not reported; only Safari's dark theme was looked at on the device.
- **A screen reader.** Only structure is tested (roles, names, native elements).
- **Keyboard use in Safari.**
- **The known-gaps changes** (alerts card marked stale, old values marked after a hidden tab is shown, neutral icon, content next to the sidebar, "MiB" in the profile text) were checked in jsdom tests and in headless Chrome on one Mac only. They have not been checked in Safari, Firefox or on the device yet.
- **The lost-connection display** of the new UI on the device.
- **The Activity page (G7.4)** in any real browser, against a real service and broker, on the device, with a screen reader, in forced colours, and its layout at 320 CSS pixels (it is a list of rows for that, but no browser has shown it).
- **Restart and shutdown (G7.5)** in any real browser, the native modal dialog's focus trap, a real restart or shutdown and the status view against a device that really goes down and comes back, through a real SSH tunnel.
- **The Update page (G6.8 and G6.10 step c)** against a real service, helper and device, the restart it causes and the session loss after it, the second confirmation with a real staged component set, the hand-over of the helper and the 60-second bound against real timings, in any browser other than headless Chrome, and with a screen reader.
- **Idle CPU and `VmRSS` of `v0.1.0-alpha.5`.** Not re-measured.
- **Four simultaneous clients.**
- **Ubuntu Server, other boards and other Raspberry Pi models.**
- **Long-running behaviour.**
- **CPU usage percent and network counters** against a second tool.
- **Forced colours.** The rules exist; they were not looked at in Windows high contrast.
- **Contrast on a screen.** It was computed, not measured.
- **Rendering at other zoom factors** than the ones listed.

## Known gaps

Known and not scheduled. None of these is planned for a gate yet.

- With `make dev`, sign-in and setup are refused (403): the Vite proxy rewrites the `Host` header, so it no longer matches the `Origin`. The scenario modes work without a sign-in. Seen in VR1a, not changed there.
- The five UI gaps of the G5 review (alerts card not marked stale, no marking after a hidden tab is shown, green check next to the stale no-alerts text, the gap between sidebar and content on wide windows, "512 MB" in the profile text) are closed by the known-gaps task; see [Where stale values could read as a current claim](#access-states-gate-g51) and [Layout rules](#layout-rules-and-breakpoints).
- The owner accepted the look of VR1a to move on and is not yet satisfied with it: it does not yet match the design closely enough. The interface is to be refined later; no gate is set for it. Besides the points left out by decision (no subtitle with host facts, no WLAN indicator, no separate sign-out button, no temperature bar).
- On a very wide window (2560 px) the free space is a wide empty area right of the content. That is the price of keeping the content next to the sidebar; it was not judged a defect.
- The `cpu_load` alert can appear and disappear around its threshold. That is alert logic in the backend, not part of the UI, and is left for a separate proposal.
