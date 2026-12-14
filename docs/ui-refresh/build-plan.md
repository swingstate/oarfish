# VR0 build plan: VR1a and VR1b

Both steps change `frontend/` and `docs/` only. No backend, unit file, installer, script or workflow changes. Both add German and English texts together. Paths are under `frontend/src` unless said otherwise.

## Budgets

Measured on commit `6ac7d4b` with `make release-bundle` and `scripts/check-budgets.sh`:

| Item | Now | Limit |
|---|---|---|
| Release bundle | 9,202,721 bytes | 35,000,000 |
| Initial frontend, gzip (ORB-NFR-006) | 104,808 bytes (362,547 raw) | 750,000 |
| Main script, gzip / main style, gzip | 98,120 / 6,422 bytes | counted in the line above |
| Lazy plugin chunk, script / style, gzip | 9,292 / 1,231 bytes | not counted |
| `install.sh` | 72,309 bytes | 80,000 |

Each step reports these sizes before and after. A growth of the initial frontend by more than 30,000 gzip bytes in one step is explained in the report. No web font and no image are added.

## VR1a: tokens, shell, theme, confirmation dialog, Dashboard, access pages

| # | Work item | Files | Tests to change or add |
|---|---|---|---|
| 1 | Tokens and pairs | `styles/tokens.css`, `base.css`, `contrast-pairs.ts` | `styles/tokens.test.ts`: new pairs, new theme selectors, equal dark blocks |
| 2 | Theme choice | `frontend/public/theme.js`, `frontend/index.html`, `lib/theme.svelte.ts`, `components/ThemeChoice.svelte`, `pages/Settings.svelte`, locales | new `lib/theme.test.ts`; `pages/Settings.test.ts`; `lib/i18n.test.ts` as needed |
| 3 | Shell and header | `components/AppShell.svelte`, `PageHeader.svelte`, `UserMenu.svelte`, `routes.ts`, `lib/icons.ts` | `shell.test.ts`, `routes.test.ts`, `App.test.ts` |
| 4 | `Dialog` moved, `ConfirmDialog`, power dialog uses it | `components/Dialog.svelte`, `ConfirmDialog.svelte`, `pages/ActivityPower.svelte`, `AdminDialog.svelte` | new `components/ConfirmDialog.test.ts`; `pages/ActivityPower.test.ts`, `components/Admin.test.ts`, `components/plugin/Renderer.test.ts` |
| 5 | Dashboard | `pages/Dashboard.svelte`, `components/Card.svelte`, `SummaryStrip.svelte` (removed) | `pages/Dashboard*.test.ts` |
| 6 | Sign-in, setup, power status | `components/AuthShell.svelte`, `pages/Login.svelte`, `Setup.svelte`, `PowerStatus.svelte` | `pages/Auth.test.ts` |
| 7 | Documents | `docs/UI.md`, `DASHBOARD.md`, `DECISIONS.md` (D-C82 gets the theme choice as content), `ROADMAP.md` | `docs.test.ts` |

Release: none of its own. The roadmap gives VR1 one release, after VR1b.

Stop conditions:

- an item needs a route, a field or a backend change;
- `/theme.js` cannot be served or runs after the first paint;
- a token pair fails its minimum;
- a test of a built rule (access, update, confirmation) would have to be weakened.

Acceptance criteria:

1. Every `VR1a` row of [`elements.md`](elements.md) is built; no later or `NEVER` row is.
2. The theme choice works as in [`design.md`](design.md), with its tests; no request is sent.
3. All pairs pass in both themes; no literal colour outside `tokens.css`.
4. Keyboard order, focus, landmarks and Escape behave as described; no sticky element covers focus.
5. The Dashboard shows everything it shows today (ORB-DASH-001).
6. `npm test`, `npm run check` and the budgets pass; sizes reported; the policy header is unchanged.

## VR1b: the other pages and plugin frames

| # | Work item | Files | Tests |
|---|---|---|---|
| 1 | `Switch`, `StepList` | `components/` | `components/components.test.ts` |
| 2 | Gerät | `pages/Device.svelte`, `HostCard.svelte` | `pages/Device.test.ts`, `components/HostCard.test.ts` |
| 3 | Speicher, Netzwerk | `pages/Storage.svelte`, `Network.svelte` | their tests |
| 4 | Aktivität | `pages/Activity.svelte`, `ActivityPower.svelte` | their tests |
| 5 | Update | `pages/Update.svelte` | `pages/Update.test.ts` |
| 6 | Einstellungen, Konto | `pages/Settings.svelte`, `Account.svelte` | `pages/Settings.test.ts`, `Auth.test.ts` |
| 7 | Erweiterungen and frames | `components/plugin/**` | `components/plugin/*.test.ts` |
| 8 | Documents | `docs/UI.md`, `ROADMAP.md`, `INSTALL.md` (device results) | `docs.test.ts` |

Device check (class D, one card with Raspberry Pi OS Lite, one with Ubuntu Server):

- GUI update to the release, then the version and the new look without a manual reload;
- every page in light, dark and automatic, on a desktop width and on a phone;
- theme kept after a reload, no flash of the other theme;
- Tab order and the dialogs by keyboard;
- LAN access with HTTPS still works; restart dialog opens and cancels;
- memory of the service compared with the value before;
- the open G8.3 points that fit the same release (`ROADMAP.md`, row G8).

Release and component set: VR1 changes only files inside the `oarfish` binary. The helper, the broker, their units, the worker and the catalogue do not change, so the component set stays number 3 and the update needs no second confirmation. If the open worker change of G8.3 is merged before this release, the release carries a new set and the second confirmation applies; the VR1b prompt decides this before the tag.

Stop conditions: those of VR1a, and a plugin frame that would need a change of the contract.

Acceptance criteria:

1. Every `VR1b` row of [`elements.md`](elements.md) is built; no later or `NEVER` row is.
2. All states of [`design.md`](design.md) are tested per page.
3. Built rules of Update, Aktivität, Einstellungen and Erweiterungen are unchanged.
4. Plugin parts follow the contract; no plugin logo, colour or form on a core page.
5. `npm test`, `npm run check` and the budgets pass; sizes reported.
6. The device check is recorded with what was not checked.
