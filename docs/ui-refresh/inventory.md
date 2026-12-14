# VR0 inventory: the repository today

State of commit `6ac7d4b`. Paths are under `frontend/src`. Routes are under `/api/v1` and are registered in `backend/internal/server/api.go`. Answer fields are listed in [`api-fields.md`](api-fields.md).

## Shell and access

| Part | Cards and controls | Components | Routes |
|---|---|---|---|
| Shell | Skip link; brand; administration-mode bar; grouped navigation; user menu; version line. Below 60 rem a wrapping top bar | `components/AppShell`, `BrandMark`, `AdminBar`, `AdminDialog`, `UserMenu`, `VersionLine`, `UpdateNotice`; `routes.ts` | `session`, `admin`, `update/notice`, `/healthz`, `plugins` |
| Navigation order | Dashboard, Gerät, Speicher, Netzwerk, Aktivität, Update, Einstellungen, Erweiterungen (only when a plugin is available). Konto is reached from the user menu. Plugin pages follow in the group "System" | `routes.ts`, `App.svelte` | `plugins` |
| Anmelden | User name, password, submit | `pages/Login`, `components/AuthShell`, `FormField`, `FormMessage`, `PageHeader` | `session` |
| Einrichten | Setup token, user name, password twice, submit; reachability section | `pages/Setup`, same components, `Icon` | `setup`, `session`, `/healthz` |
| Konto | Card "Passwort": three fields, submit | `pages/Account`, `Card`, `FormField`, `FormMessage`, `PageHeader` | `account/password` |
| Power status | Full-page state after restart or shutdown | `pages/PowerStatus`, `AuthShell` | `/healthz` |

## Pages

| Page | Cards and controls | Components | Routes |
|---|---|---|---|
| Dashboard | Summary strip; alerts; CPU, memory, temperature (meter or value, sparkline, facts, technical details); storage; network with routing; plugin cards; retry button; connection indicator | `pages/Dashboard`, `SummaryStrip`, `Card`, `AlertList`, `AlertItem`, `Meter`, `Sparkline`, `KeyValueList`, `Badge`, `EmptyState`, `Notice`, `ConnectionIndicator`, `plugin/PluginParts` | `metrics`, `events` |
| Gerät | Support status with limitations; hardware; operating system; sensors; capabilities with details; host inventory; plugin sections; reload button | `pages/Device`, `HostCard`, `Card`, `Badge`, `Notice`, `KeyValueList`, `plugin/PluginParts` | `device`, `host`, `plugins/view` |
| Speicher | Boot medium; file systems (meter, marks, facts, plugin object actions); further mounts; plugin sections | `pages/Storage`, `Card`, `Meter`, `Notice`, `KeyValueList`, `plugin/PluginObjectActions`, `plugin/PluginParts` | `metrics`, `events`, `device` |
| Netzwerk | Interfaces (state badge, facts, plugin object actions); routing and DNS; plugin sections | `pages/Network`, `Card`, `Badge`, `KeyValueList`, `plugin/PluginObjectActions`, `plugin/PluginParts` | `metrics`, `events` |
| Aktivität | Restart and shutdown card with a modal dialog that lists what waits; service list: refresh, search, state radios, inline panel "Aktionen", "Mehr anzeigen", plugin object actions | `pages/Activity`, `pages/ActivityPower`, `Card`, `Badge`, `FormMessage`, `Notice` | `services`, `services/action`, `power` |
| Update | Notices; installed version with "Jetzt prüfen"; progress steps; failure; second confirmation for component changes; last result; available release with inline confirmation and password | `pages/Update`, `Card`, `Badge`, `KeyValueList`, `Notice`, `FormMessage` | `update`, `update/check`, `update/apply`, `update/discard`, `admin` |
| Einstellungen | Rollback notice; LAN access (addresses, fingerprints, certificate with inline confirmation, on or off); language; update notice checkbox; about; plugin sections | `pages/Settings`, `LanguageSwitch`, `Card`, `Badge`, `KeyValueList`, `plugin/PluginParts` | `settings`, `settings/confirm`, `settings/notice`, `about`, `admin` |
| Erweiterungen | One card per plugin (state, facts, buttons); dialog to install or approve; dialog to remove with "delete data" | `components/plugin/lazy/PluginsPage`, `Dialog`, `Card`, `Badge`, `KeyValueList` | `plugins`, `plugins/detail`, `plugins/manage` |
| Plugin page | Page header and the plugin's elements | `components/plugin/lazy/PluginPage`, `Part`, `Elements`, `Form`, `Framed`, `ObjectView` | `plugins/view`, `plugins/action` |

Shared facts: tokens are in `styles/tokens.css`, the checked colour pairs in `styles/contrast-pairs.ts`. There is one layout breakpoint (60 rem). No page has tabs. The browser keeps the language (`oarfish.lang` in `localStorage`) and, per tab, one mark of an automatic reload (`sessionStorage`). No route reads the audit log ([`AUTH.md`](../AUTH.md)).
