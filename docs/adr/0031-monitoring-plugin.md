# ADR 0031: Monitoring on a schedule (plugin "Überwachung")

- Status: **Proposed** (2026-12-31). A design only: nothing is built, nothing is Verified, and no requirement of the specification is changed by this ADR alone; the specification changes ride in the same pull request as new requirement ids ORB-MON-001 to ORB-MON-016 and the decision entries D-C190 to D-C192. The owner asked for the plugin on 2026-12-31; the target release is `v0.1.0`, which therefore comes later (D-C190). Amended the same day after the owner's review: the refused-version record at the root side, the broker refusal while the plugin is off, the automatic update as its own job, the overdue-job rule (M1), and the owner's answers to the open questions (section "Owner answers"). Stage M1 (plugin, scheduler and checks without new root operations) is implemented in its pull request (2027-01-01, decision D-C197): tested in jsdom and with an injected clock, viewed as screenshots from headless Chrome, not run on a device; M2 and M3 are not started. Corrected in the same pull request after the owner's review (2027-01-01): the live reading wins over stored findings (M4), a restart keeps the findings (M1, M3), a drive warning is stored (M4), an installed version drops its finding (M4), the write policy spares the microSD card (M3), and the scheduler starts after boot (M1).
- Builds on [ADR 0008](0008-dashboard-metrics.md) (metrics and alerts), [ADR 0010](0010-current.md) A11.1 (release check), [ADR 0014](0014-privileged-system-service.md) S2, S3, S6 (catalogue, administration mode, OS updates), [ADR 0015](0015-plugin-system.md) and [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) (plugins), [ADR 0018](0018-storage-management.md) ST-6a (drive health), [ADR 0019](0019-containers-plugin.md) A21 to A27 (container details, what a person stopped), [ADR 0023](0023-app-list-and-own-containers.md) A, B, D (app list, app update, own containers). Related: ORB-DASH-006, ORB-UPD-001, ORB-UPD-002, ORB-CNT-013, ORB-NFR-001 to -003, ORB-STO-006, ORB-PLG-011, ORB-PLG-012.

## Read this first: findings and risks

1. **Today Oarfish looks only when somebody has a page open** (fact, repository, checked 2026-12-31 at `2f5b18e`): metrics and dashboard alerts are computed only while a browser watches (ADR 0008, decision 4); drive health is read when the page Speicher is opened and the dashboard alert reuses that last reading (ADR 0008, amendment ST2); the Oarfish release check runs on opening the UI, at most once in 24 h, without a timer (ADR 0010 A11.1, D-C68); the app list is fetched on a button and on opening the page Apps, at most once a day (ADR 0023 A3); there is no scheduler — the only tickers in the service follow running operations or watch the network. A device that nobody opens a page on is invisible to Oarfish between visits.
2. **A scheduler is new behaviour of the core, not of a plugin.** Contract 8.6 forbids a plugin background work and timers; the design keeps that rule for plugin processes and elements and gives the **core** one scheduler with a closed, compiled-in job table that runs only while the first-party plugin `monitor` is active (D-C191). No plugin ships a timer or code that runs by itself.
3. **Automatic updates change a decided rule.** ADR 0023 B and D-C147 say an app is updated by a button, never automatically. The owner decided on 2026-12-31 (D-C192): automatic updates take only versions of the owner's signed app list, never a maker's newer tag, per app, off by default, switched on in the administration mode; own containers get the hint "neue Version" only; the system, Oarfish itself and engines are never updated automatically.
4. **A taken-over service must not gain update power.** Every new root operation is typed, rate limited, recorded and tested with hostile input; `containers.auto_update` is refused unless a root-owned consent is stored for that app, the app comes from the signed list and the list has another version. The service cannot name an image. No generic privileged executor, no shell, no path, image or command chosen by the caller (ADR 0014 S2, AGENT_RULES 5.1).
5. **The microSD card pays for every write.** The state file is written atomically; a change of a setting, a state, a value that is a finding or a finding is written at once, and a run of a job whose interval is shorter than an hour that changed only times or good measured values is written at most once an hour (corrected 2027-01-01 with the M1 review: times change on every run, and the first wording would have rewritten the file every 5 minutes). No metric history is kept (ORB-DASH-006 amendment, D-C191); the budgets of ORB-NFR-001 to -003 bind on the Raspberry Pi Zero 2 W.
6. **A sleeping disk is never woken** (ADR 0018 ST-6a stays): the scheduled health reading uses the same operation as the page, which reads SATA/USB without waking a sleeping disk.
7. **Never claim a state from old or missing data** (contract 8.11, UI.md text rule 8): a check the hardware does not have is shown as "nicht vorhanden", never as "in Ordnung"; a failed check is its own quiet hint after three failures, never "all fine".

## Context

The owner wants Oarfish to watch the device between visits: on a schedule, keep the last result and show what needs attention, let the person update an app from its dialog and switch automatic updates on per app (owner request, 2026-12-31). The plugin is a first-party plugin of the release, id `monitor`, German name "Überwachung", off by default like `files` (D-C158, D-C190). The core runs without it; while it is off, nothing described here runs. "All checks", not only apps: Oarfish, the operating system, apps, drives, temperature, fan, power.

The work is planned in four stages, each with its own branch and pull request from the current `origin/main`: M0 this design; M1 plugin, scheduler and checks without new root operations; M2 operating system and app state (new root operations); M3 update in the app dialog and automatic updates.

## Decisions proposed

### M1. One scheduler in the core, a closed job table

- **One goroutine, one job at a time**, in the service. The job table is fixed in code; a person chooses only on/off per job and an interval from a closed list. No cron syntax, no commands, no job a plugin or a request can add.
- **The scheduler runs only while `monitor` is active.** Switching the plugin off stops the scheduler and removes its alerts; a restart of the core keeps the findings — only switching the plugin off or removing it clears them (corrected 2027-01-01 with the M1 review). A step back to a release without the plugin must start cleanly (the state file is simply unused; an unreadable or unknown-schema file means defaults, see M3).
- **Start after boot (corrected 2027-01-01 with the M1 review).** At the start of the core the root service may not be reachable yet; while the plugin registry was never read, the plugin counts as off and the sync retries until the registry was read once, so that the scheduler starts when the root service comes up. Once the registry was read, plugin changes reach the scheduler through the manage hook.
- **No job in the first 10 minutes after start.** After that delay an overdue job runs **once**: overdue jobs run one after the other, with jitter, never more than one run per job — so that hardware that is often off does not starve a weekly or monthly job, and no catch-up burst happens. Runs are spread with jitter so that jobs do not line up on the same minute. The time window of the automatic update (M7) still applies.
- **Nothing is timed by the wall clock before the clock is set** (no RTC on the reference device, ADR 0010 A8/D-C64 item 6): until the clock is known, wall-clock jobs wait; monotone intervals (boot-time clock) may run.
- **A busy or locked system postpones the job; it is not an error**: an update of Oarfish, apt holding the package lock, a running operation. The job tries again at its next slot.

### M2. Jobs and defaults

| Job | Default | Choices | Source |
|---|---|---|---|
| Temperature, fan, power, disk space, RAID state | every 5 min | 5, 15, 60 min | read only the files needed, not the full metrics sampler (ADR 0008 decision 1 sources) |
| Drive health | every 6 h | 6 h, 24 h | `storage.health` (ADR 0018 ST-6a; a sleeping disk is not woken) |
| New Oarfish release | daily | daily, weekly | updater check of ADR 0010 A11.1, on the chosen channel (D-C175) |
| New app list | every 7 days | 1, 3, 7, 14, 30 days | download and `apps.list_accept` (ADR 0023 A3) |
| OS package state (M2) | daily | daily, weekly | new `os.check`, see M6 |
| App state (M2) | every 5 min | 5, 15, 60 min | extended `containers.list`, see M6 |
| Automatic app updates (M3) | night window 03:00–05:00 local | the window is fixed; on/off per app | the accepted app list (`apps.list_accept` state) and the stored per-app consent; needs the containers plugin, see M7 |

- **Only what the hardware has.** No fan, no SMART (microSD), no voltage monitor: the check is shown as "nicht vorhanden", never as "in Ordnung". No power check is claimed where the kernel reports nothing.
- M1 builds the first four rows without new root operations; the OS and app state rows arrive with M2, the automatic update row with M3.

### M3. The state file

- `/var/lib/oarfish/monitor.json` (the service's own state directory, D-C47/D-C169): settings, last run, last result, next run per job. **Schema versioned, size bounded, written atomically** (SD card, ORB-NFR-009 direction of D-C73). **Written at once when a setting, a state, a value that is a finding or a finding changes; a run of a job whose interval is shorter than an hour that changed only times or good measured values is written at most once an hour; jobs with intervals of hours or days keep writing their run times at once** (corrected 2027-01-01 with the M1 review: last run, next run and reading times change on every run, and the first wording would have rewritten the file every 5 minutes — about 288 writes a day). A restart of the core keeps the findings in the file; only switching the plugin off or removing it clears them (corrected 2027-01-01 with the M1 review).
- **An unreadable file means: plugin settings at default, automatic updates not run.** A file of an unknown schema version is treated the same way; a step back to a release without the plugin leaves the file unused and starts cleanly.
- **No secret, token or log content** in the file, in alerts, in audit or in test data.

### M4. Findings and alerts

- Findings appear in the **dashboard alerts**, also when no page was open before, **with the time of the reading**. The thresholds of `backend/internal/metrics/alerts.go` are reused (ADR 0008 decision 8); they are not configurable here.
- **The live reading wins (corrected 2027-01-01 with the M1 review; the first wording let a stored finding replace the live alert of the same id, which the owner rejected).** A stored finding of a rule the live sampler measures itself — temperature, undervoltage, disk space, RAID and the other snapshot rules — never replaces or adds to the live list. The stored findings that reach the dashboard are only those the sampler cannot know: a newer Oarfish release, the drive health, the quiet hint of a job that failed three times.
- **A drive warning is stored as a finding of the health job with its reading time**, so that it survives a restart (the cache of the dashboard alert does not); the cache reading of the same drive is not alerted a second time — shown once (corrected 2027-01-01 with the M1 review).
- **A stored release finding whose version is not newer than the running one is dropped**, and the page row is not shown as a finding: the version was installed meanwhile (corrected 2027-01-01 with the M1 review). A version that does not parse (a dev build) cannot be compared; the finding stays.
- A finding goes when the next reading is good. **A failed check is its own quiet hint after three failures**, never "all fine".
- Health checks at a low rate are part of switching the plugin on (amendment of ORB-DASH-006, D-C191). **No metric history** is kept by this plugin.

### M5. The page

- Under **Erweiterungen**, no menu entry of its own (contract table C-1, `page`; D-C135): one compact row per check with state, last run, interval and a button "Jetzt prüfen". Settings in a dialog (on/off per job, interval from the closed list).
- **Decided by the owner (2026-12-31):** the page is a **compiled core page listed in contract table C-8**, like `files` (D-C158), because the state lives in the service and no plugin process is needed for it. The C-8 row is added in the pull request that builds the page (M1), with its machine-readable form and its own decision entry. If M1 finds that the element set of contract table C-4 can express the page without a new protocol request, that is brought back to the owner instead of building the exception.
- Text rules: German and English with identical keys, German in the Sie form; "Hardware" instead of "Gerät", "Hostname" instead of "Hardwarename"; short texts; never "Aktuell" or "in Ordnung" from old or missing data.

### M6. Operating system and app state (new root operations, stage M2)

- **`os.check`** (proof session): refresh the package lists and make the plan, install nothing. **Rate limit on the root side: at most once in 12 h for the scheduler's path.** `os.apply` keeps proof admin and its own simulation (ADR 0014 S6). Job default daily; the package lock and unattended-upgrades on Ubuntu are respected (`os_busy`, never a removed lock). "Neustart nötig" is reported when the state already knows it. Amends ADR 0014 S6: lists may be refreshed on schedule; **installing stays a click**; the system's own automatic updates are still only shown, never changed. **The broker refuses `os.check` unless `monitor` is active and holds the capability**, checked before anything is started, the emergency switch included: plugin off means off at the root side too.
- **App state:** the answer of `containers.list` (proof session) gains health, restart count and "should be running" (ADR 0019 A27: what a person stopped is not a fault). Nothing from environment, command, labels or logs (ADR 0019 A21 allow-list stays). Job default every 5 min; an alert for an app that should run and does not, is unhealthy, or restarts again and again. **No automatic restart by Oarfish.** If `containers.list` every 5 minutes proves too expensive on the Zero 2 W, a longer default is proposed to the owner with the measurement.
- **Own containers:** a read operation that resolves the stored tag to a digest and only reports "neue Version" (ADR 0023 D3 update path). An image pinned by digest: no check.
- **As built (M2, root side):** `os.check` needs the plugin active with `system.read`, no grant, and is refused within 12 hours of the last look of anybody (a person's `os.refresh` or `os.apply` included). `containers.own_check` exists only for this plugin, so it too is refused while the plugin is off; it needs the containers plugin as well, runs at most twice a minute and answers per own container `current`, `newer`, `pinned` or `unknown`. `containers.list` carries health, restarts, "should run" and "a part is down"; these are read whether the plugin is on or off. Catalogue 38.
- **As built (M2, jobs):** the job of the system starts `os.check` and reads the plan at a later wake (state `running` meanwhile); security updates make the finding relevant, others and a waiting restart are informational. The job of the apps reads every 5 minutes; three restarts between two readings count as a loop. The own-container hint runs with the job of the app list. With root programs of an earlier release, or without an engine, the checks say `absent`; `unknown` for an image is not "current". A stored drive warning that a later reading of the page Speicher overtook is no longer shown. A new value of a standing finding does not write the state file at once.
- **Catalogue version up by one change set**, `install/catalogue.json` with it (ADR 0014 S2). Capabilities: the new operations belong to the plugins that own them; **the broker refuses only the operations that exist for the plugin — `os.check`, `containers.auto_set` and `containers.auto_update` — unless `monitor` is active and holds the capability, and for the app operations the containers plugin is active too, checked before anything is started, the emergency switch included** (ADR 0015 A10 pattern). Existing operations keep their own rules: `storage.health`, `apps.list_accept` and `containers.list` are not refused because `monitor` is off, so the pages Apps and Speicher keep working while the plugin is off. Plugin off means off at the root side too, for the operations of the plugin. Corrected on 2027-01-01 with the M1 stage: the first wording read "every operation of these jobs", which would have gated the existing operations on `monitor` as well.

### M7. Update in the app dialog and automatic updates (stage M3)

- **Dialog** (`AppDetails.svelte`), a short block "Updates": version here, version available or "Aktuell (geprüft am …)", button "Aktualisieren" (same confirmation and progress as the list today, ADR 0023 B), "Jetzt prüfen", switch "Automatisch aktualisieren" with one line saying what it does. The interval is the app list job of M2, one for all apps; the dialog names it and links to it. The dialog must not get much longer on a MacBook screen: **regroup (two columns or tabs) rather than append**.
- **`containers.auto_set`** (proof admin): stores per app the consent, root-owned. Removing an app removes it. Audit entry for switching consent on or off.
- **`containers.auto_update`** (proof session): **refused** unless that consent is stored for that app, the app comes from the signed list, and the list has another version. **The broker refuses it unless `monitor` is active and holds the capability and the containers plugin is active too**, checked before anything is started, the emergency switch included. It runs the existing update with its way back (ADR 0023 B). The service cannot name an image.
- **Going back must hold — the refused version.** After "Zurück zur vorigen Version", after `update_rolled_back`, `update_failed` or a power cut during an automatic run, the installed image differs from the list, and the list would offer the same version again the next night. The root side therefore stores the **refused version (digest) per app, root-owned**, next to the app records of ADR 0023 B, and `containers.auto_update` refuses it. A newer listed version, or an update by click, clears it. This record **must not depend on `monitor.json`**.
- **Automatic updates only for apps of the signed app list, never a maker's newer tag** (owner decision 2026-12-31, D-C192). Own containers get the hint only. The system, Oarfish itself and engines are never updated automatically.
- **Time window: at night, 03:00 to 05:00 local time, one app after the other** (owner answer 2026-12-31). Outside the window it waits; without a set clock it waits too. This is its own row of the job table (M2) and uses the accepted app list state.
- **Never a loop:** a version that was rolled back (`update_rolled_back`), failed (`update_failed`) or cut off by a power failure during an automatic run is not tried again automatically — it is the refused version stored above; the alert says so and the person decides.
- **Skip, with a plain reason on the page:** app stopped by the person, not enough space or memory, LibreChat without account (`account_required`, D-C182), any refusal of the worker.
- **Audit entry for every automatic run with the actor "scheduler".**
- The dialog for switching on says: the way back covers the app's settings, not photos, music or other content folders; after the next update the older version is gone (ADR 0023 B).
- **As built (M3):** the job `auto` looks every 15 minutes and starts an update only between 03:00 and 05:00 with a set clock, each app at most once a night. Consent and the refused version are root files under `apps/auto/` and `apps/refused/`. Switching the consent off works without the plugin `monitor`; switching it on and the update itself need it. The service records each run with the actor `scheduler`. The app dialog shows the update block in a second column. Root catalogue 39.

### M8. Security constraints

- No generic privileged executor, no shell, no path, image or command chosen by the caller (ADR 0014 S2, AGENT_RULES 5.1). Every new root operation is typed, rate limited, recorded and tested with hostile input.
- A service that is taken over must not be able to switch on automatic updates or update an app without stored consent: `containers.auto_set` needs proof admin, `containers.auto_update` needs the root-owned consent, the signed list and a newer version in it.
- No secret, token or log content in `monitor.json`, alerts, audit or test data.
- No new dependency without asking (AGENT_RULES 8.1).

### M9. Resource limits and measurements

- Pi Zero 2 W is the baseline: budgets of ORB-NFR-001 to -003 (idle memory, peak memory, CPU) and no constant writing.
- Measured on **both** boards (Pi Zero 2 W with Raspberry Pi OS, Pi 5 with Ubuntu) in parallel: idle RSS and CPU with the plugin off and on, duration and memory of each job, bytes written per day, and that a sleeping disk stays asleep (where a SATA/USB disk is there; otherwise say not tested).
- No build is installed on a board without a signed component set and the owner's yes; a throwaway test program as in earlier spikes is allowed and removed afterwards. Ask before any reboot. On the Pi 5 the real RAID and its drives are not touched.

## Rules this changes

Recorded first as decision entries D-C190 to D-C192; this ADR designs them, it does not decide them.

| Rule today | New rule |
|---|---|
| Contract 8.6: a plugin does no background work and has no timer | Stays for plugin processes and elements. The **core** has one scheduler that runs a closed set of jobs only while `monitor` is active. No plugin ships a timer or code that runs by itself. |
| ADR 0023 B and D-C147: an app is updated by a button, never automatically | Optional per app, off by default, switched on in the administration mode (D-C192). |
| ORB-UPD-001, ADR 0010 A11.1: no timer for the release check | With `monitor` active the check also runs on schedule. Installing Oarfish stays a click (ORB-UPD-002 unchanged). |
| ADR 0014 S6: nothing happens by itself for OS updates | Lists may be refreshed on schedule (`os.check`). Installing stays a click. The system's own automatic updates are still only shown, never changed. |
| ADR 0018 ST-6a: nothing reads the drives by a timer | With `monitor` active, health is read on schedule; a sleeping disk is never woken. |
| ORB-DASH-006 | Health checks at a low rate are part of switching the plugin on. No metric history. |
| D-C162, D-C170: no new function before v0.1.0 | This plugin is part of v0.1.0 (owner request, D-C190); v0.1.0 therefore comes later. |

## Threats

1. **A taken-over service switches on automatic updates.** Mitigated by M7/M8: consent is root-owned and set only with proof admin; `auto_update` re-checks consent, signed-list membership and a newer listed version at the root side; the broker refuses `auto_update` while `monitor` is off or lacks the capability (emergency switch included); every run is audited with the actor "scheduler".
2. **A malicious or compromised app list brings images onto the device.** Unchanged trust model of ADR 0023 A2: the list is signed by the owner's offline `apps` key; a scheduler only fetches what the existing fetch path fetches, and `apps.list_accept` verifies as today. Automatic updates take only versions of that signed list (D-C192).
3. **A scheduler write wears the microSD.** Mitigated by M3: atomic writes only on change, bounded size, no history; measured in M9.
4. **A job wakes a sleeping disk or collides with apt.** Mitigated by M1/M2/M6: the health reading keeps the no-wake mode of ST-6a; busy systems postpone jobs; the package lock is respected, never broken.
5. **Wall-clock jobs fire wrongly before the clock is set or after a clock jump.** Mitigated by M1: no wall-clock timing before the clock is set; tests with an injected clock cover the jump.
6. **A step back to a release without the plugin.** Mitigated by M3: the file is unused then; unknown schema means defaults; no automatic update runs from an unreadable state.
7. **The scheduler installs a version that was just rolled back.** After a way back the installed image differs from the list, and the list still offers the update, so the next night would install the same version again. Mitigated by M7: the root side stores the refused digest per app and `auto_update` refuses it; a newer listed version or an update by click clears it; the record does not depend on `monitor.json`.

## Changes to the specification and other documents

Made in the same pull request as this ADR (M0), so that the documents never disagree:

- [`PFLICHTENHEFT.md`](../PFLICHTENHEFT.md): new section 6.15 "First-Party-Plugin Überwachung" with ORB-MON-001 to ORB-MON-016 and their acceptance criteria; section 4.2 gains the plugin row; ORB-DASH-006, ORB-UPD-001 and ORB-CNT-013 are amended as the table above says; change log lines 0.4.40 and 0.4.41 (0.4.41 carries the corrections of this amendment); header version and date.
- [`DECISIONS.md`](../DECISIONS.md): D-C190 (plugin part of v0.1.0, off by default), D-C191 (the core scheduler and the amended rules), D-C192 (automatic updates only from the signed list, per app opt-in); D-C191 and D-C192 carry the corrections of this amendment in place (overdue jobs, the automatic update job, the broker refusal, the refused version).
- [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md): section 8 item 6 reworded — the rule stays for plugin processes and elements and names the core scheduler of `monitor` as the one exception. No machine-checked table (C-1 to C-8) changes, so the contract keeps version 1, revision 1 and the equality test of contract section 14 stays green. The owner answered on 2026-12-31: version 1, revision 1 stays. The C-8 row for the monitor page (M5) is added in the pull request that builds the page (M1), with its machine-readable form and its own decision entry.
- [`ROADMAP.md`](../ROADMAP.md): one row for the monitor stages in "Next, in this order".
- Later stages update [`UI.md`](../UI.md), [`DASHBOARD.md`](../DASHBOARD.md) and the release notes draft for `v0.1.0` if one exists then (M1 to M3).

## Tests and acceptance criteria

- Unit tests with an injected clock: intervals, jitter, restart, clock jump, broken state file, plugin off, busy system, time window, overdue jobs (one run per job, one after the other).
- Root side: `auto_update` without consent, for an own container, for Docker, after a rollback, for a stored refused version: all refused. Consent only with a grant. `os.check` and `auto_update` with the plugin off, the capability missing or the emergency switch set: refused by the broker before anything starts. A newer listed version or an update by click clears the refused version.
- A faulty new version returns to the old one with its data and is not retried.
- Scenario mode (`?mock=monitor-...`) for every state; screenshots light and dark, desktop and phone width, attached to the report.
- `make lint`, `make test`, size budgets; CI green; `npm run build` contains no mock.

## Build plan

- **M0 (this pull request):** design only — this ADR, D-C190 to D-C192 (amended in place after the owner's review), ORB-MON-001 to -016, the ROADMAP row, the contract rewording. Stop after the pull request.
- **M1:** plugin, scheduler, checks without new root operations (M1 to M5 above), the page under Erweiterungen as a compiled core page with its contract table C-8 row, machine-readable form and decision entry.
- **M2:** `os.check`, extended `containers.list`, own-container version hint; catalogue version up by one change set (M6).
- **M3:** update block in the app dialog, `containers.auto_set`, `containers.auto_update`, time window, audit (M7).

One branch and one pull request per stage, from the current `origin/main`; small commits, staged by explicit path. Merge only after the owner wrote "merge PR #n".

## Not decided here

- Automatic installation of Oarfish, OS, kernel, firmware or engine updates (out of scope, owner request 2026-12-31).
- Automatic restarts of apps or hardware; e-mail, push or any message outside the web UI; metric history or graphs; Docker containers for automatic updates; SMART self-tests; anything of the publishing feature (ADR 0030).
- The exact set of dashboard alert texts and their keys (M1, with UI.md).
- Whether `containers.list` every 5 minutes is affordable on the Zero 2 W (measured in M2/M9; a longer default would be proposed).

## Owner answers (2026-12-31, after the M0 review)

1. **Contract stays version 1, revision 1** — the reworded section 8 item 6 is recorded as it is; no revision bump and no change to `backend/internal/plugin/contract/contract.go`.
2. **D-C189 stays free** as a buffer; the monitoring entries remain D-C190 to D-C192.
3. **The page is a compiled core page listed in contract table C-8**, like `files`, because the state lives in the service and no plugin process is needed for it (M5). The C-8 row is added in the pull request that builds the page (M1), with its machine-readable form and its own decision entry. If the element set can express the page without a new protocol request, that is brought back instead.
4. **Time window 03:00 to 05:00 local time** for automatic app updates; without a set clock it waits (M7).

## Amendment 2027-01-01: history and page layout (stage M4)

The owner accepted a second page design on 2027-01-01 (D-C198). It replaces the list of M5 and adds a bounded history, which M4 and "Not decided here" excluded. It is stage **M4** of the build plan, after M3, on its own branch and pull request; it is built for `v0.1.0`.

### M10. A bounded history, off by default

- **One switch, "Verlauf aufzeichnen", off by default**, in the settings dialog of the plugin. While it is off, no history is kept in memory or on the card, and switching it off deletes what was stored. The checks of M2 run as before.
- **No extra measurement.** The history takes only the readings the scheduled jobs make anyway (M2). Its resolution is the interval of the job.
- **24 hours in memory only**, bounded to the readings of 24 hours. A restart empties it; the chart shows the gap.
- **30 days on the card, one value per day and series:** the highest CPU temperature, the mean fan speed, the fill level of each volume, and the worst state of the day for power, RAID, drive health and apps. One file `/var/lib/oarfish/monitor-history.json`, schema-versioned, bounded to 30 days and a fixed number of series, replaced atomically, **written at most once per day** (at the change of the day) and at an orderly stop (ORB-STO-007). A power cut loses the running day. Until the clock is set no day value is formed. An unreadable or unknown file means an empty history.
- **A gap stays a gap.** No interpolation, and no state from missing data. A source the hardware does not have is "nicht vorhanden".
- **"Bald voll" only from at least 7 day values** of that volume, from the trend of those values, and only while the level rises. It is an estimate and is worded as one. Without enough data the page says nothing about the future.
- The thresholds drawn in a chart are the constants of `backend/internal/metrics/alerts.go`, delivered by the service, not repeated in the frontend.

### M11. The page in three areas

- Replaces the "one compact row per check" of M5. Route, place under Erweiterungen and contract table C-8 stay as they are.
- A head line with the number of hints and of good checks, the range "24 Stunden / 30 Tage" (only while the history is on) and "Einstellungen".
- Three areas: **Hardware** (temperature, fan, power as tiles, one large chart of the chosen series), **Speicher** (volumes, RAID, drives) and **Updates und Software** (Oarfish, operating system, apps, app updates, app list, next run). Each area names its last run and has one "Jetzt prüfen" that runs the checks of that area, with the rate limits of today. The intervals are set and shown in the settings dialog.
- On a 1440 × 900 screen all three areas are visible without scrolling. The two lower cards end flush. On a phone the areas are stacked.
- Charts are inline drawings without a new dependency. No meaning is carried by colour alone (`UI.md`).
- The history is read through one route with a session; it holds numbers and states, no names from logs, no secrets.

### M12. Memory and processor use per plugin

The owner asked on 2027-01-01 to see what each plugin costs, with its course over time, to decide whether it stays on (D-C199). The measurement exists (the usage of services and containers); nothing new runs with more rights.

- **Containers:** the sum of the app containers, openable per app. **Tailscale:** its service. **files, backup, monitor** run inside the Oarfish service and cannot be measured alone: they are shown as "Teil von Oarfish", without a number.
- Where the system gives memory only as an estimate, the value says so. A value that cannot be read is "nicht vorhanden", never zero.
- **Current values** are stage **M3b**, after M3: on the card of the plugin and in Aktivität, optionally on the storage card of the dashboard.
- **The course over time** comes with stage M4 under the same switch and bounds as M10, as a memory tile in the area Hardware.

## Kurzfassung (Deutsch)

Das neue First-Party-Plugin „Überwachung" (Kennung `monitor`) prüft künftig nach einem Zeitplan — Oarfish, Betriebssystem, Apps, Laufwerke, Temperatur, Lüfter und Strom —, merkt sich das letzte Ergebnis und zeigt, was Aufmerksamkeit braucht. Es kommt mit `v0.1.0`, ist wie Files standardmäßig ausgeschaltet, und der Core läuft ohne es. Der Core bekommt genau einen Scheduler mit einer festen Job-Liste; Plugins selbst dürfen weiterhin keine Timer mitbringen. Automatische Updates gibt es nur für Apps aus der signierten App-Liste, je App abschaltbar und standardmäßig aus, nachts zwischen 3 und 5 Uhr, mit Rückweg wie heute; eigene Container bekommen nur den Hinweis „neue Version". Installieren bleibt überall ein Klick. Nichts davon ist bisher gebaut oder auf einem Gerät geprüft.

Ergänzung vom 1. Januar 2027 (M10, M11, D-C198): Die Seite bekommt drei Bereiche (Hardware, Speicher, Updates und Software) und einen begrenzten Verlauf, der anfangs ausgeschaltet ist: 24 Stunden nur im Arbeitsspeicher und 30 Tage mit einem Wert je Tag auf der Karte.

### As built (M4)

- M10 to M12 are built as described. The history of M10 is read through `GET /api/v1/monitor/history` and switched with the member `history` of the settings route.
- The page does not name a next run per area; it names the last run and, for automatic updates, the time window.
- The memory tile shows the sum of the app containers. A course per single app is not recorded.
- Not measured or tested on hardware yet: write volume of the history file and memory of the 24 hour ring (M9).

### Amendment 2027-01-01: name and place (D-C202)

- The plugin is called **Monitoring** in both languages. Its page is the area `#/activity/monitoring` of the page Aktivität; this replaces the place under Erweiterungen of M5 and M11. Contract table C-8 keeps the row of the view `overview`, which now leads there.
- The part Speicher is grouped by drive or array, with the folders on each, the affected folders in words when a drive or array has a fault, and the SMART values per drive. It reads the routes of the page Speicher and one metrics snapshot.

### Amendment 2027-01-01: warning limits (D-C203)

The thresholds of M10 are no longer only the constants of `alerts.go`: CPU temperature and storage fill can be set in the settings dialog, within fixed bounds, stored in `monitor.json`. The live sampler and the scheduled checks use them while the plugin is active; else the constants apply.

### Amendment 2027-01-01: the place of the history (M13, D-C204)

The owner asked for the place of the history to be named and chosen, with the folder `oarfish-monitoring` as the default.

- **Default.** The folder `oarfish-monitoring` in the folder of the service on the system drive. The file of the version before is moved there.
- **Another drive.** A drive that Oarfish mounted and can write, and a folder at its top whose name a person may change. The service cannot write there (`ProtectSystem=strict`), and it does not get that right.
- **A new root operation, as narrow as it can be.** `monitor.place_set` (administration mode) names a drive and a folder, never a path. `monitor.history_store` brings no member at all. Both are refused while the plugin is off. The worker of the class `monitor` reads the one history file of the service, decodes it strictly and writes what it decoded; it writes only into a folder that root made or owns and nobody else can write, and never onto a drive that is not mounted (ADR 0014 A4, catalogue 40).
- **A copy.** The file on the system drive stays, so that a drive that is not there loses nothing. The drive gets it at the change of the day and at an orderly stop. Switching the history off removes both. A new place removes the file of the old one. A history that is on the chosen drive already is taken over when the service has none.
