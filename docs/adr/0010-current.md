# ADR 0010, current version: the update helper as built on `main`

This file says what the update helper is and does today. It has no history. The history, the reasons and the device evidence are in [`0010-update-helper.md`](0010-update-helper.md) (amendments A1 to A26); read a section of it only when a prompt names it. The user-facing description is [`UPDATE.md`](../UPDATE.md), the keys are in [ADR 0013](0013-release-keys.md) (A3 for TR1a as built).

Checked against the code of the branch of TR1c-3 (on top of `main` at the merge of PR #84). Class C only (tests, no device run). Nothing is Verified; the reference device is Compatible. A statement names the file where it helps; "ADR 0010 Un / An" in brackets is the rule it comes from.

## 1. Purpose and boundaries

- The helper is the only process that changes `/opt/oarfish`: it verifies a downloaded release again with its own keys, stages it, switches `current`, restarts `oarfish.service`, checks health, rolls back, and replaces its own components (helper, broker, their units) in one transaction (U1, U15).
- It never becomes a general privileged executor. Every request is one of six typed forms; no argument names a path, a unit, a program or a URL. The only program is `/usr/bin/systemctl` with compiled-in shapes (`systemctl.go`). It imports no `net/http`, `os/exec`, third-party module, `version`, `web`, `auth`, `audit`, `clock`, `securefile` or `server` package (`TestImports`, `main.go`).
- It does not download. The unprivileged service downloads into `/var/cache/oarfish/update/<version>/` (and `update/keys/`); the helper copies, hashes and verifies its own copy and treats the cache as hostile input (U3).
- It does not authenticate the person. The password is checked at the broker (the administration mode, ADR 0014 S3) and both confirmations in the service; the helper trusts the peer uid `oarfish` and, before `activate`, the grant of the administration mode (section 3).
- The broker (ADR 0011) is separate code with its own socket. The helper never runs a broker operation (U2).
- A release that carries no `components` section cannot be applied while the helper runs: `requirements_not_met` (`stage.go`). The installer applies it.

## 2. Files and units

| Path | What |
|---|---|
| `/usr/libexec/oarfish-update-helper` | the helper binary, `serve` and `recover` are its only subcommands (`main.go`) |
| `oarfish-update-helper.socket` | `/run/oarfish-update/helper.sock`, 0660 `root:oarfish`, `Accept=no` |
| `oarfish-update-helper.service` | root, `Restart=on-failure`, `RuntimeMaxSec=900`, empty capability set, `ProtectSystem=strict`, `ReadWritePaths=/opt/oarfish`, `StateDirectory=oarfish-update` (0700), `MemoryMax=64M` (not enforced where the memory controller is absent; the program sets a 16 MB soft limit itself), `TasksMax=16`, `SuccessExitStatus=75`, `RestartForceExitStatus=75`, `OnFailure=oarfish-update-recover.service` |
| `oarfish-update-recover.service` | runs `/opt/oarfish/components/known-good/oarfish-update-helper recover` once at boot, `Before=oarfish-update-helper.socket oarfish.service`, not required by either, so a failure never keeps Oarfish from starting |
| `/opt/oarfish/releases/<version>/` | one directory per release; `.stage.<id>` and `.trash.<id>` are working names |
| `/opt/oarfish/current` | the relative link `releases/<version>`; the installed version is read from its target only |
| `/opt/oarfish/components/<version>/` | a component set; the links `active` and `known-good` name one |
| `/var/lib/oarfish-update/state.json` | the state, 0600, schema 1, at most 64 KiB, replaced by temporary file, fsync, rename, fsync of the directory |
| `/var/lib/oarfish-update/keys/` | the key store (section 7) |
| `/var/cache/oarfish/update/` | written by the service, read by the helper: no link at any level, regular files, size limits |

Lock: an exclusive `flock` on the directory `/var/lib/oarfish-update`, `LOCK_EX|LOCK_NB`, shared with the installer (`lock.go`). It is held for a whole transaction. A request that cannot take it answers `busy`. The broker takes `LOCK_SH` on the same directory for a reboot or shutdown (ADR 0011, section 6).

The helper exits 30 s after its last connection, and not while a transaction runs. A peer whose uid is not that of `oarfish` (root included) is closed without an answer (`server.go`, `SO_PEERCRED`).

## 3. The request protocol

One request per connection, one JSON line, at most 4 KiB including the newline, sent within 5 s; one answer line of at most 8 KiB (`protocol.go`). The decoder is strict: exactly the members of the op, each once, in exact letter case, no `null`, no data after the object; every failure is `bad_request` and never echoes the request.

Protocol 3, accepted range {1, 2, 3}, `helper_version` `protocol-3`. `status` is answered for every positive `v`, with the helper's own `v` and range; every answer carries the helper's own highest `v`. Every other request needs `v` in the range; `keys` needs `v` 2 and `activate` carries the grant from `v` 3. The service sends `keys` with `v` 2 to a helper whose `protocol_max` is at least 2, `activate` with `v` 3 and the grant to a helper whose `protocol_max` is at least 3 (it asks `status` once more before `activate` to learn it), and the others with `v` 1.

| Request (members besides `v`, `op`) | What it does |
|---|---|
| `status` (none) | State, installed and staged version, phase, last result, cooldown, free bytes, `roots_version`, `key_list_version`, `set_number`. `key_id` is kept and empty (the helper embeds no release key). May run the expiry cleanup of a staged release when the lock is free; otherwise it takes no lock. |
| `stage` (`version`, `correlation_id`) | Verify and stage a release (section 4). Deadline 180 s on a monotonic clock. The answer names `differs` (the closed list) and, since TR1b-2, `set_changes`: the files of the staged set that are new, gone or in another mode, each with `name`, `change` (`added`, `removed`, `mode`) and `mode` (U15 rule 6: answers only grow). |
| `activate` (`version`, `correlation_id`, `components_confirmed`; from `v` 3 also `grant`) | First the grant: 64 lowercase hexadecimal digits, read as the file `/run/oarfish-broker/grants/<SHA-256 of the grant>` that the broker wrote (a regular file of one decimal number and a newline, the deadline in whole seconds of `CLOCK_BOOTTIME`); no grant (an earlier `v`), an unknown, an unreadable or an expired one is `admin_required` and nothing changes (`grant.go`, with the helper's own code). Then start the transaction of section 4; answers `accepted` with the `transaction_id`, then continues without the caller. |
| `discard` (`version`) | Remove the staged release of exactly that version (and its staged set when no link names it), set idle, write no result. `not_found` if nothing is staged for it. Never touches the installed or the previous version. |
| `ack` (`transaction_id`) | Mark the last result as seen. `not_found` if the id is not that of the last result. |
| `keys` (none, `v` 2) | Verify the key list and root changes that the service put into `update/keys/` and store what is newer (section 7). |

Patterns: `version` is semantic version, at most 64 characters, no `..` (`status.go`); `correlation_id` and `transaction_id` are 16 lowercase hexadecimal digits. Answers only grow additively (U15 rule 6).

Service-side timeouts (`internal/updater/helper.go`): status, discard, ack, keys 10 s; activate 30 s; stage 200 s. A mutating request is not retried blindly.

The journal line of a phase change is exactly `phase=<name> to=<version> from=<version> cid=<id> result=<code>`; no path and no operating-system text (U8).

## 4. Stage, activate, health, rollback, recovery

**Stage** (`stage.go`), in this order; any failure removes the staging directory and leaves the state as it was:

1. Phase must be `idle`. An expired `staged` is cleaned first; `staging` found under the lock is a crash and is recovered; another phase is `busy`. The installed version must be readable (`current_unhealthy`).
2. The trust in effect (section 7); no key list that verifies is `key_list_invalid`.
3. Open and check the four cache files, then the free-space lower bound (64 MiB reserve stays free, `no_space`). Write `staging` before anything is created.
4. Copy each file into the private 0700 directory (32 KiB chunks, hashing the bytes written, at most the signed size plus one byte).
5. `relverify.VerifyMetadata`: signature of `checksums.txt` with the release key of the list (scope `release`), the checksums, the manifest, version rules, architecture. Then the bundle hash and size, then `CheckUpgrade`: strictly newer than installed (`already_installed`, `downgrade_refused`), `min_installed_version`, `helper_protocol`. A device on a prerelease is offered prereleases and stable releases; a device on a stable version stable releases only.
6. Inspect the bundle twice (verify only, then extract) under the tar rules of `relverify/tar.go`: at most 24 entries, contents equal to the manifest, at most 128 MiB in total, arm64 ELF programs.
7. The component set: signature of the set line with a key of scope `components` and the number not below the highest accepted one (`component_set_old`).
8. The unit lint of every linted unit (section 5), before anything is compared or any link moves.
9. Compare the component files with the installed ones; a difference selects the component transaction. Before anything moves: the delivered `roots_version` must equal the roots in effect (`key_changed`), the delivered protocol must be the helper's or one higher (`requirements_not_met`), and the known-good set must match its recorded reference hash (`components_damaged`).
10. Make it durable, move the set and the release into place, write `staged` with the record of what differs (`staged_differs`), the two key ids, the set number and the set hash.

A staged release lives 30 minutes of boot time (`CLOCK_BOOTTIME`; a smaller uptime counts as expired).

**Activate** (`txn.go`, `admit`), all refusals before anything is written:

- Phase `staged` for exactly that version (`not_found`, `busy`); not expired and compared with the installed version still installed (`stage_expired`).
- `components_confirmed` must be true when anything differs (a component file or `oarfish.service`), and false when nothing does (`confirmation_required`, `bad_request`).
- Cooldown (section 6).
- The unit lint again, and the staged files against the hashes `stage` recorded (`unit_rejected`, `checksum_mismatch`). A rejected or changed file ends the staged release.
- The release key and the component key `stage` recorded are looked up in the key list in effect now; a revoked or wrongly scoped key ends the staged release (`key_revoked`, `key_scope`, `signature_invalid`). A release staged before TR1a has no recorded key and is ended.
- With a component set: the known-good set against its reference hash.
- Pre-check: the installed version must be healthy now (2 polls within 10 s, `current_unhealthy`).
- Then record the hash of the running binary, write the intent (`switching`, or `c_switching` with a component set) and answer `accepted`.

**Release phases:** `switching` (atomic switch of `current`) → `verifying` (`daemon-reload` when `oarfish.service` differs, `restart oarfish.service`, health check) → `committed` (previous version recorded, older releases pruned: only the installed and the previous remain) → `idle`. Every phase is written and fsynced before the action it announces.

**Health check** (`health.go`): polls once a second; `ActiveState=active`, `SubState=running`, a `MainPID` other than the old one, `NRestarts` not increased, `/healthz` on the loopback listen address read from the unit's `ExecStart` answering `status ok` and the installed version; from `0.1.0-alpha.7` on also `pid` equal to `MainPID` and a 200 from `/readyz`. Three polls in a row and at least 10 s; deadline 45 s after the restart returned. `ActiveState=failed` or a higher `NRestarts` fails at once. HTTP timeout 2 s, 8 KiB. `/readyz` checks that the account, audit, detection and the embedded page are loaded, and reports `account_file` and `argon2`. **LAN criteria** (`health_lan.go`, A26): when `/healthz` lists `lan` addresses, the first one in the ranges of ADR 0012 N1 is probed on port 8484 over `crypto/tls` pinned to the certificate named there: the page and its script (JavaScript type), the session status, the empty-object POST (`400 invalid_request`, in setup mode `401 setup_required`), and the two members of `/readyz`. They decide in the check after the restart (`lan_failed` rolls back), only inform in the pre-check, and are not run for the rollback target. An address that cannot be bound as a source is `lan_untested`: loopback decides.

**Rollback**: write `rolling_back`; compare the hash of the old binary with the one recorded before the switch (a damaged target is never switched to); switch `current` back; when the helper is live: `reset-failed`, `restart`, health check of the old version. Result `rolled_back`, or `rollback_failed` with `needs_attention`. Reasons written: `switch_failed`, `restart_failed`, `start_failed`, `health_timeout`, `lan_failed`, `reload_failed`, `rollback_target_damaged`, `rollback_unhealthy`, `interrupted`, `stage_expired`, `current_unknown`, `state_rebuilt`, `unknown_phase`, `state_write_failed`. Outcomes: `success` (its reason code is `lan_untested` or `lan_broken_before` when the LAN criteria found that), `rolled_back`, `components_rolled_back`, `rollback_failed`, `aborted`.

**Component transaction** (`components.go`; U15 rule 4), in front of the release phases: `c_switching` (the old helper switches `active` to the new set) → `c_switched` (`daemon-reload`, then the old helper exits with status 75; systemd starts the new one without the recover unit) → the new helper's self-check at its first start under the lock (`active` names the new set, the helper file on disk and the running image both equal the staged helper hash, the embedded roots version equals `components_roots_version`, the protocol ranges overlap; reasons `helper_mismatch`, `key_changed`, `protocol_mismatch`) → `c_verified` (the set on disk compared with the staged set hash; `known-good` moved to the new set, `daemon-reload`) → `c_committed` (the set number stored first), then the release phases run in the new helper. A failure before `c_committed` switches `active` back to `known-good`, runs `daemon-reload`, removes the staged release and set and writes `components_rolled_back`. A failure after `c_committed` rolls the release back alone. A damaged known-good set is never switched to. A changed socket unit text takes effect at the next boot (`socket_restart_pending`, void after a reboot).

**Recovery** (`recover.go`): one rule, an update that has not reached `committed` is rolled back. `recover` runs it at boot before `oarfish.service` (only a link switch). `serve` runs it at start under the lock (the full procedure); until it is done every request except `status` answers `busy`. When `OnFailure=` started the recover unit while the service may run, the release phases are left to the next `serve` start. Temporary files, `.stage.*`, `.trash.*` and `.current.new.*` are swept.

## 5. Component set and its checks

- The set has the open form: the seven linked files (`oarfish-update-helper`, its socket, service and recover unit, `oarfish-broker`, its socket and service) and at most nine more with names `oarfish-*` or `catalogue.json`; at most 16 files, regular, modes 0644 or 0755, names at most 64 characters (`relverify/set.go`, `compare.go`). Extra files are compared and hashed and are linked nowhere; since TR1b-2 the set carries two of them, `oarfish-worker` (mode 0755) and `catalogue.json` (0644), which the broker uses ([ADR 0011 current](0011-current.md) section 4.4). With `oarfish.service` (which travels with the release) the helper compares the linked files, the further set files and `oarfish.service`, with their modes.
- The set hash covers every file and mode (ADR 0013 R1). The state keeps `known_good_set_hash` and `components_set_hash`; the reference hash of the known-good set is recorded the first time a component difference is found. Damage before that first recording is not detected.
- Unit lint (`unitlint.go`, `unitrules.go`; U15 rule 3): a text only, fail closed; at most 16 KiB; UTF-8, no NUL or control character, no continuation line, no specifier; sections only those of the unit type, no duplicate key. The five component units must equal one of at most two compiled-in accepted forms (the current and, during a change, the next: the two-step rule; today the broker's service and the helper's service have two, the text of TR1b-1 or TR1b-2 and the one before it, ADR 0014 A3, A4); `oarfish.service` is checked against baseline directives and rules for extras, and since TR1b-2 `ReadOnlyPaths=/run` is an optional extra with that one value. The broker service has no `[Install]` section. Rejection is `unit_rejected` with a closed reason that reaches the journal only. The release workflow checks the units of a release against the lint of the preceding release's helper (`check-unit-forms.sh`); a dry run reports a refused text and passes, a tag build fails unless the exceptions file names the tag (A25, D-C111).
- A change of any set file or of `oarfish.service` needs the second confirmation in the page (the administration mode and a dialog naming the components, A17, and since TR1b-2 the files the set adds, removes or changes in mode; the service checks each name against the open-form pattern before it passes it on, `internal/updater/helper.go`). The installer is still needed for `key_changed`, `unit_rejected`, `requirements_not_met` and the first install of a set.
- Release checks before signing: no older component set, and the two-step rule for unit texts ([`RELEASING.md`](../RELEASING.md)).

## 6. Cooldown, state, audit

- Cooldown on `CLOCK_BOOTTIME`: a second `activate` within 60 s of the last one, and the same version for 15 minutes after a rollback or failure, answer `cooldown`. A reboot voids both markers; since G7 the service can cause a reboot.
- `state.json` holds the transaction (phase, ids, versions, hashes, key ids, set number), the last result, the previous version, the cooldown markers and `needs_attention`. An unreadable file is reported as idle with `needs_attention`; `status` repairs nothing.
- Audit entries (`update_started`, `update_finished`, with the correlation id) are written by the service, not by the helper. The helper writes the journal line only.

## 7. Keys

The design and the formats are [ADR 0013](0013-release-keys.md) (A3). What the helper does:

- It embeds the roots (`trustkey/oarfish-roots.pub`, a copy of `release/oarfish-roots.pub`) and a floor key list (`trustkey/floor/`, list 1, D-C116). It embeds no release key.
- The key in effect for a release is the one the list in effect names with scope `release`; for the component set, one with scope `components`, and it must be the manifest's `components.key_id`.
- Store `/var/lib/oarfish-update/keys/`: `roots.<n>/`, `list.<n>/`, `set-number`, temporaries; each directory is written completely under a temporary name and renamed. Everything stored is verified again at every use against the embedded roots; a stored item that does not verify is not used. A set number file that cannot be read makes a component update refuse.
- `keys` stores a list that is newer, answers `key_list_old` for an older one and `key_list_conflict` for the same version with other bytes, `key_list_invalid` for one that does not verify, `not_found` when the cache holds no list. Root changes are followed in at most 8 steps.
- With no list that verifies, `stage` answers `key_list_invalid`. No set signature exists yet, so `main` builds no release until TR1d.

## 8. Error codes

The closed set, with fixed texts (`protocol.go`, `TestErrorCodesMatchTheADR`), 28 codes:

`bad_request`, `busy`, `not_found`, `signature_invalid`, `checksum_mismatch`, `manifest_invalid`, `downgrade_refused`, `already_installed`, `requirements_not_met`, `helper_too_old`, `installer_required`, `confirmation_required`, `key_changed`, `unit_rejected`, `components_damaged`, `stage_expired`, `no_space`, `current_unhealthy`, `cooldown`, `io_error`, `internal`, and since TR1a `key_list_invalid`, `key_list_old`, `key_list_conflict`, `key_revoked`, `key_scope`, `component_set_old`, and since TR1b-1 `admin_required`.

`relverify` maps a malformed bundle to the nearest code: `manifest_invalid` (extraction rules), `checksum_mismatch` (size or hash), `requirements_not_met` (a program that is not an arm64 ELF), `io_error` (reader or sink). The service adds its own codes that the helper never sends: `unavailable`, `not_checked`, `version_mismatch`, `version_unknown`, `too_large`, `cache_error`, `bad_response`, `dns_failure`, `tls_failure`, `timeout`, `unreachable`, `rate_limited`, `redirect_refused`, `cancelled` (`internal/updater/errors.go`).

## 9. The service side, in short

`internal/updater` and `internal/server/update.go`; routes `GET /api/v1/update`, `GET /api/v1/update/notice`, `POST /api/v1/update/check`, `POST /api/v1/update/apply`, `POST /api/v1/update/discard`. The page checks at most once per 60 minutes, "Check now" at most once per 60 s device-wide, the notice only when the result is older than 24 hours and not sooner than 60 minutes after a failed attempt. Downloads: bundle at most 40,000,000 bytes, 30 s stall timeout, 15 minutes absolute, redirects only within an allow-list. Apply needs the administration mode of the session (since TR1b-1; it replaces the fresh password of Q3 and D-C55) and hands its grant to the helper with `activate`, starts one job, and with a component difference waits at `awaiting_components_confirmation` for at most 30 minutes. The service verifies only advisorily so the page can fail early; the helper decides. Details: [`UPDATE.md`](../UPDATE.md).

## 10. Limits and known open points

- Both confirmations are checked only in the unprivileged service; the administration mode is checked at the broker and again by the helper before `activate`. A compromised GitHub account or write token could change the workflow and sign (T8); the answers are the signing approval of D-C101 item 7 and the key design of ADR 0013.
- `/readyz` itself does not check the path the person uses (D-C101 item 4). With LAN access on, the LAN criteria of the health check (A26) probe one own LAN address from the device; the path from another computer is not checked.
- Damage to the known-good set before its first recorded hash is not detected (A16, A23).
- `MemoryMax=` is not enforced on the reference image; the soft limit and `TasksMax=` are what hold.
- Key list 1 and component set 1 are published since `v0.1.0-alpha.18`. The installer upgrade to it was observed on one device (TR1d-4, class D, not Verified); a GUI update or a component transaction with its helper was not.
- ADR 0014 (accepted) makes the helper and the broker part of a privileged system service in TR1b and later; this file is updated with it. The tag of `v0.1.0-alpha.18` carried the exception line of the two-step rule, and the installer put the helper's unit with `ReadOnlyPaths=/run` on that device; `worker.probe` and the new file lists in a GUI update were not observed there. The service's `differs` list keeps only the closed names, so a release that changes only `oarfish-worker` or `catalogue.json` is confirmed with an empty `differs` and its files in `set_changes`.

## 11. Where each rule comes from

U1 process model; U2 interface and closed lists (A20.1, A23); U3 who downloads (A23); U4 verification (A15, A23); U5 layout and activation (A13, A23); U6 health, rollback, cooldown (A11, C1 correction); U7 crash safety (A9, A14, A16 E6); U8 state and audit (A23); U9 authorization in the GUI (A12, A17); U10 hardening (A4, A14); U11 bootstrap (A13, A21 P6); U12 resource budget; U15 rules 1 to 7 replacement of the helper and its units (A15 D1 to D7, A16 E1 to E6, A17 F1 to F5, A20 to A23); the second confirmation (A17); the unit lint (A15); the open set and the signed number (A23, ADR 0013 R1, R7, TR1a). Decisions: D-C53 to D-C63, D-C64 to D-C68, D-C80, D-C83, D-C84, D-C86, D-C87, D-C90 to D-C92, D-C101, D-C107, D-C109.
