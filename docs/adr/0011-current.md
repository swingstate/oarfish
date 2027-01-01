# ADR 0011, current version: the privilege broker as built on `main`

This file says what the privilege broker is and does today. It has no history. The history, the reasons and the device evidence are in [`0011-privilege-broker.md`](0011-privilege-broker.md) (amendments A1 to A9); read a section of it only when a prompt names it.

**ADR 0014 (accepted) changes the broker in TR1b**: TR1b-1 added the administration mode at the root side, the power rule and the operations record; TR1b-2 (this file describes both) adds the catalogue, short-lived workers and `oarfish-worker` (section 4.4). Merged untagged; no release before TR1d (D-C109, D-C110, D-C112).

Checked against the code of the branch of TR1b-2. Nothing is Verified; the reference device is Compatible. "B2, A4 and so on" in brackets is the rule the statement comes from; "S3, S8, S10" are sections of ADR 0014.

## 1. Purpose and boundaries

- The broker is a root process that runs twenty-five typed operations: start, stop and restart of one systemd service, reboot, power-off, `status`, the five of the administration mode (section 3a), and the fourteen of the catalogue (section 4.4): `worker.probe`, `host.probe`, `host.ledger` and the eleven plugin operations (G8.2, ADR 0015 A4). `install/catalogue.json` lists every operation added since, up to the four of Files (ADR 0017, F2). No argument is an absolute path, a program, a verb, an option or a property. It is not a shell and has no generic command (`main.go`).
- It starts two programs, by absolute path, without a shell: `/usr/bin/systemctl` and, for a worker or a plugin, `/usr/bin/systemd-run` (section 4.4). Both run with the environment `PATH=/usr/sbin:/usr/bin:/sbin:/bin` and `LC_ALL=C` only, no standard input, standard error discarded, working directory `/`, a deadline, at most 256 KiB of output kept, and exactly one of the fixed shapes (section 4 for `systemctl`, section 4.4 for `systemd-run`; `allowedShape` and `allowedWorkerShape` are the last check before a process starts; `runProgram` in `systemctl.go` is the only place that starts one).
- It writes files in seven places only: the link with the user of the hardware `account.json` (`accounts.go`, ADR 0021), the grants, the limiter and the verifier (`admin.go`), the operations record (`record.go`), the request files and folders of the workers (`worker.go`), the plugin registry `plugins/<id>.json` (`registry.go`) the ledger `managed.json` (`ledger.go`) and, for Files, the open download `transfer.json` and the empty folder `empty` that is the root of the files workers (`files.go`, F2), all root-only. It reads the emergency switch `/etc/oarfish/no-plugins` (existence only) and `/etc/os-release` for the platform check of a plugin (G8.2). It reads the system user database once at start and, for a power operation, the update helper's lock and the member `phase` of its `state.json` (section 5). It imports no package of this module and one third-party package, `golang.org/x/crypto/argon2` with `blake2b` and `x/sys/cpu` (D-C108; `TestImports`). It shares no request-handling code with the update helper (ADR 0010 U2).
- It trusts the caller's uid, not the person. Authentication of the person is in the service (section 8).

## 2. Files and units

| Path | What |
|---|---|
| `/usr/libexec/oarfish-broker` | the binary; the one subcommand is `serve`, no flag |
| `oarfish-broker.socket` | `/run/oarfish-broker/broker.sock`, `SocketUser=root`, `SocketGroup=oarfish`, `SocketMode=0660`, `DirectoryMode=0755`, `Accept=no`, `Backlog=8`, `RemoveOnStop=yes`, `WantedBy=sockets.target` |
| `oarfish-broker.service` | `Type=exec`, `Restart=no`, `RuntimeMaxSec=300`, root, `UMask=0077`, `ReadOnlyPaths=/run`, `RuntimeDirectory=oarfish-broker/grants` with mode 0700 and `RuntimeDirectoryPreserve=yes`, `StateDirectory=oarfish-broker` with mode 0700, empty capability set, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, `PrivateNetwork`, `RestrictAddressFamilies=AF_UNIX`, `IPAddressDeny=any`, `SystemCallFilter=@system-service`, `MemoryDenyWriteExecute`, `MemoryMax=64M` (not enforced where the memory controller is absent; the program sets a 40 MiB soft limit, 24 MiB more than before, for the one Argon2id hash at a time), `TasksMax=16`, `After=oarfish-update-recover.service`; no `[Install]` section, it is started by its socket only |

The broker and its two units are part of the update helper's component set (ADR 0010 section 5). A change of them is a component update with the second confirmation, and the helper accepts the unit text of TR1b-1 and the one before it (two-step rule, `unitrules.go`). There is no recover unit. The broker keeps its rate window, busy flag and power flag in memory only; the grants, the limiter and the window of the hash computations (`openwindow`, section 3a) are files, because it exits when idle. `/run` is read-only for it except the grants directory (P-SPK1-1, P-SPK1-2; not checked on the device). The installer makes `/var/lib/oarfish-broker` (root, 0700) as well.

## 3. The protocol

Protocol 1 only (`protocol.go`): `protocol_min` = `protocol_max` = 1, `build_id` `broker-5` (a constant; `broker-5` since ONB2, never the release version or the commit; the request shapes changed with TR1b-1 without a new protocol, because service and broker travel in one release). One request per connection: one JSON line, at most 4,096 bytes including the newline (since F2; a path of 1,024 bytes and a name of 255 fit, each byte escaped), sent within 5 s; strict decoder, exactly the members of the operation, each once, exact letter case, no `null`, no data after the object. `v` is the literal `1`. `correlation_id` is 16 lowercase hexadecimal digits in every request. Any decode failure is `bad_request`; the request is never echoed. A well-formed request whose `op` has the form of a name (`a.b`, lower case, at most 32 characters) but is not in the catalogue is `operation_unknown` (journaled without the name).

| Operation | Members besides `v`, `op`, `correlation_id` |
|---|---|
| `status` | none |
| `service.start`, `service.stop`, `service.restart` | `unit`, `grant` |
| `system.reboot`, `system.poweroff` | `grant` |
| `admin.enroll`, `admin.open` | `password` |
| `admin.change` | `password` (the old one), `new_password` |
| `admin.close` | `grant` |
| `admin.close_all` | none |
| `worker.probe` | none (no grant: a session is the proof) |

`grant` is 64 lowercase hexadecimal digits; a password is 1 to 512 bytes. Answers: `{"v":1,"code":"…"}` plus `state` (a word of the closed set of `ActiveState` values, only after a service operation and where the read worked), `retry_after_s` (only with `rate_limited`) and, after a successful `admin.open` only, `grant` and `expires_in_s`. After a successful `worker.probe` only: `class`, `catalogue_version` and `worker_version`. `status` answers `protocol_min`, `protocol_max`, `build_id`, `power_requested` (a power operation was accepted in this broker's life), `busy`, and since TR1b-2 `catalogue_version` and `operations` (the names; the service shows a function only when its operation is named). Nothing of the request, no path, no operating-system text and no `systemctl` output is ever in an answer.

Peer check: `SO_PEERCRED` uid must equal that of the user `oarfish`, looked up once at start. Another uid (root included), an unreadable uid, or a missing user `oarfish` closes the connection without an answer and nothing runs. At most 4 connections are served at once; more wait in the backlog. The write deadline is 5 s.

Journal line, one per request, to standard error: `op=<op> unit=<name|-> cid=<id> result=<code>`. The unit is printed only if it passes rule 1. No password and no grant is ever in it.

The broker exits 30 s after its last connection, when no operation runs, the rate window of service operations, the probe window and the open window (both section 3a) and the windows of the four operations of Files are empty and no power operation was accepted; after `accepted` it runs until the shutdown ends it or `RuntimeMaxSec=` does.

## 3a. The administration mode (ADR 0014 S3, S8, S10)

- **Verifier.** `/var/lib/oarfish-broker/verifier`: root, 0600, one Argon2id PHC string, `m=19456,t=2,p=1` (about 19 MiB), salt 16 bytes, key 32 bytes. A string with other parameters is not used. One hash at a time; the memory goes back to the system after each (`debug.FreeOSMemory`). `admin.enroll` writes it only when none exists (`already_enrolled` otherwise); `admin.change` needs the old password, deletes **all** grants and writes the new verifier; `admin.open` and `admin.change` without a verifier are `not_enrolled`. The first enrolment trusts the service of that moment (stated in S3); the service checks the password against its own account first.
- **Grants.** `admin.open` with the right password makes 256 random bits and stores only the SHA-256 and the deadline (`CLOCK_BOOTTIME`, now + 15 minutes or the lifetime asked for with `minutes`, ADR 0014 A15, in whole seconds, not extended by use) as one file per grant in `/run/oarfish-broker/grants/<hash>`, written atomically (temporary file and rename), at most 8 live ones (`too_many_grants`; expired ones are removed first). `admin.close` removes one, `admin.close_all` all. The files are what survives the broker's exit; a reboot empties them.
- **Check.** Every service and power operation carries its `grant`; the broker checks the file right after the policy and before the rate slot, the busy flag and any `systemctl` call (`admin_required` for none, an unknown or an expired grant). The update helper checks the same file before `activate` with its own code.
- **Limiter.** The 5th consecutive wrong password waits 1 s, then 2 s, doubling to 1 minute; during the wait no password is tried (`rate_limited` with `retry_after_s`). State in `limiter` in the grants directory. A right password resets it.
- **Open window.** At most 6 Argon2id computations in 60 s (`CLOCK_BOOTTIME`, sliding) for `admin.open` and `admin.change` together, whatever the outcome; a successful change counts two. `admin.change` needs 4 free places before its first hash, 2 for itself and 2 reserved, not counted, for the service's change-back (ADR 0014 TP6, A5), which a one-time marker in memory, left by a successful change for 60 s and naming no password, lets run with 2 free places. Over the limit the answer is `open_rate_limited` (no `retry_after_s`), before any hash. The marker is used once, with 2 or 3 free places (D-C117). State in `openwindow` in the grants directory; apart from the limiter. The broker does not exit while the window holds a slot.
- **Power rule (S8).** `system.reboot` and `system.poweroff` in the first 180 s after boot are `too_early` (after the grant check, before the busy flag).
- **Operations record (S10).** Service, power and admin requests that passed the decoder, `worker.probe` and unknown operations are recorded in `/var/lib/oarfish-broker/operations.jsonl` (root, 0600): `time`, `op`, `target` (`service/<unit>`, `system`, `admin`, `worker/<class>`, `plugin/<id>` or `files/<root>`), `result`, `cid`, `grant` (the first 8 hexadecimal digits of the grant's hash, or `-`), `plugin` (the plugin id, or `-`; since G8.2). The plugin operations are recorded with the target `plugin/<id>`, `host.probe` as a worker (`worker/hostread`). At 256 KiB the file becomes `operations.jsonl.1` (two files at most). Listings and views are in the summaries only; a download has a line `started` and an end line, written with the next request for files (F2). Never in it: passwords, grants, program output, host names, addresses, file names, paths. A failed write is journaled and does not stop the operation. The page does not show it yet.
- **One line each, with its own `fsync`:** every operation that was accepted or ran (`success`, `accepted`, `job_failed`, `timeout`, `state_unexpected`, any result after `systemctl` was asked to do the job), `wrong_password` (the limiter bounds it), the unit refusals and `already_in_state` (they come after a rate slot), and for `worker.probe` the `started` line and every result after a probe slot.
- **Summaries:** the other refused requests, `admin.close` and `admin.close_all` (whatever the result) and unknown operations are counted per kind (`op`, `target`, `result`) and written as one line per kind with `count`, `cid` and `grant` `-`, the time of the window's start and a `target` without a unit name (`service`, `system`, `admin`, `worker/<class>`; `op` and `target` `-` for an unknown operation). At most 8 kinds and one line `other`, with one `fsync`, written at the first request after a window of a minute, when the broker exits and after an accepted power operation. The counts of an unfinished window are lost if the broker is killed.
- **Probe rate.** `worker.probe` needs no grant; at most 4 in 60 s (a window of its own), otherwise `rate_limited` with `retry_after_s`. The broker does not exit while the window holds a slot.

## 4. The allowed operations and their argument rules

### 4.1 Service operations

Order of checks (`broker.go`): policy (only the core uid passes; since G8.2 a request may carry the member `plugin`, and then the checks of ADR 0015 P4 run first, see section 4.4), the grant (section 3a), rate window, busy, the unit rules below, the state precondition, then the call.

- **Rate:** at most 10 mutating service operations per 60 s device-wide. A slot is used as soon as the request passes the check, whatever the result. Otherwise `rate_limited` with `retry_after_s` (at least 1).
- **Busy:** one operation at a time (`busy`).

Unit rules, in this order; the first that fails answers:

1. Syntax: ASCII, 1 to 255 bytes, `^[A-Za-z0-9][A-Za-z0-9:_.-]*(@[A-Za-z0-9:_.\\-]*)?\.service$`, no `..`, a backslash only as `\x` plus two lowercase hex digits. Only `.service`. `unit_invalid`; `systemctl` is not started.
2. A template without an instance (`name@.service`): `unit_template`.
3. Known to systemd, by the broker's own `show` read: `LoadState` must be `loaded` or `masked`, else `unit_unknown`. A failed or oversize `show`, or a wrong shape: `internal`.
4. The name must equal `Id`: `unit_not_canonical`.
5. A template instance: start only if it is `active` or `failed`; restart not if it is `inactive` (`unit_template`). The broker never brings an instance into existence.
6. `LoadState=masked`: every operation except stop is `unit_masked`.
7. `Transient=yes`: `unit_transient`, every operation.
8. `Type=oneshot`: `unit_oneshot`, every operation.
9. `RefuseManualStop=yes` for stop and restart, `RefuseManualStart=yes` for start and restart: `refused_by_unit`.
10. Deny list, matched against `Id` and every entry of `Names` (a quoted entry is unquoted first, A8): `unit_denied`. Exact: `oarfish.service`, `oarfish-update-helper.service`, `oarfish-update-recover.service`, `oarfish-broker.service`, `dbus.service`, `dbus-broker.service`, `polkit.service`, `emergency.service`, `rescue.service`, `debug-shell.service`, `console-getty.service`. Families: `user@`, `user-runtime-dir@`, `getty@`, `serial-getty@`, `autovt@`, `container-getty@`, `sshd@`, `sshd-unix-local@`. Prefixes: `systemd-`, `oarfish-plugin-`, `oarfish-op-` (G8.2: plugin and worker units are never offered).
11. Restart only (`service.stop` is `operation_not_offered`; restart is allowed). Exact: `NetworkManager.service`, `networking.service`, `dhcpcd.service`, `wpa_supplicant.service`, `avahi-daemon.service`, `rpi-usb-gadget-ics.service`, `ssh.service`, `sshd.service`, `tailscaled.service`. Families: `wpa_supplicant@`, `wpa_supplicant-nl80211@`, `wpa_supplicant-wired@`, `ppp@`. Prefix: `netplan-wpa-`.
12. State precondition: start of an `active` unit and stop of an `inactive` unit are `already_in_state`. Restart has none.

The page also warns for the kinds `container` and `time` and for `ModemManager.service` (kind `network`); the broker enforces nothing for them.

### 4.2 The call and its verification

Shapes (`systemctl.go`), the unit name always after `--`:

- `systemctl show --no-pager --property=<13 properties> -- <unit>`; the properties are `Id`, `Names`, `LoadState`, `ActiveState`, `SubState`, `Result`, `Type`, `Transient`, `RefuseManualStart`, `RefuseManualStop`, `UnitFileState`, `ExecMainStartTimestampMonotonic`, `MainPID`. The output is parsed by key, each of the 13 exactly once, values printable ASCII, at most 64 names; deadline 5 s.
- `systemctl start|stop|restart --no-ask-password --job-mode=fail -- <unit>`; deadline 100 s.
- `systemctl reboot|poweroff --no-ask-password`; deadline 100 s.

After start and restart the broker waits 1 s and reads the unit again. Good is: start `active`; restart `active` and a different start timestamp or `MainPID`; stop `inactive` or `failed`. Otherwise `state_unexpected` with the observed state. A non-zero exit is `job_failed`; a deadline is `timeout` (the job may continue inside systemd); both carry `state` when it could be read.

### 4.3 Power operations

`system.reboot` and `system.poweroff`: policy, the grant, the 180 s rule (`too_early`), busy, the update check of section 5, then `already_requested` if a power operation was accepted before in this broker's life, then the call. `accepted` means systemd queued the job (`systemctl` returned 0). `job_failed` and `timeout` as above. Power operations use no rate slot. The shared lock is held until `systemctl` has returned.

### 4.4 The catalogue and the workers (ADR 0014 S1, S2; A4)

- **Catalogue.** Operations are code (`catalogue.go`): name, version, class, risk, proof. `install/catalogue.json` is its readable form, a file of the component set; `TestCatalogueFileEqualsCode` keeps them equal. Catalogue version 7 since F2, with `files.roots`, `files.list`, `files.view` (class `files`) and `files.read` (class `files-transfer`), all L and session ([ADR 0017](0017-files.md)); version 3 since G9.1 (version 2 since G8.2): `worker.probe` (version 1, class `hostread`, risk L, proof session only), a diagnostic that returns the catalogue version, the worker program's version and its class; `host.probe` (`hostread`, L, session), the diagnostic of the host preflight; `host.ledger` (class `broker`, L, session); and the plugin operations of class `broker`, which run in the broker: `plugin.list` (L, session), `plugin.install`, `plugin.grant` (H, admin), `plugin.revoke`, `plugin.activate`, `plugin.deactivate`, `plugin.remove`, `plugin.purge` (M, admin), `plugin.run` (M, core), `plugin.stop`, `plugin.stop_all` (L, core). G9.1 adds the class `tailscale` with `tailscale.status` (L, session) and `tailscale.use` (M, admin), both only with the member `plugin` ([ADR 0016](0016-tailscale-plugin.md) T2). G9.4 adds `tailscale.shields_down` (H, admin) and `tailscale.shields_up` (L, core) for a daemon Oarfish manages ([ADR 0012](0012-lan-access-https.md) A6 T-7): the shield goes down only with the person's grant and up without one, because bringing it up is always safe and the core sends the operation where no person and no grant exist (at its start, after a change that was not confirmed, after a plugin change). The exception from the grant chain is deliberate, reviewed as a CWE-862 finding, and pinned by `TestShieldsUpIsTheCoresOwn`. Their rules, the registry, the ledger, the emergency switch and the argument lists of `plugin.run` and `plugin.purge` are in [ADR 0015 A4](0015-plugin-system.md#amendment-a4-g82-as-implemented). No real operation of a worker class yet (OSU1).
- **Plugin member (B7 as amended by G8.2).** A request made for a plugin carries `plugin`, an id of the compiled-in table; the caller must still be the core's uid. Checks in the order of ADR 0015 P4: the emergency switch (`plugins_disabled`), the table (`plugin_unknown`), installed and active (`plugin_inactive`), granted and inside the ceiling (`capability_not_granted`), the platform (`platform_not_allowed`), the host preflight, then the proof. The operations record has the member `plugin` on every line (`-` for the core).
- **Start.** After the policy: a slot for the class in the broker's memory (`busy`), the folders checked, the state of `oarfish-op-<class>.service` read (`busy` while it runs), the request file written, then `/usr/bin/systemd-run` with the fixed list of the class (the lists are in ADR 0014 A4; nothing in them comes from a request; `ReadOnlyPaths=/run`, `UMask=0027`, `--collect`, `ExecPaths=` for the program file only). The worker is its own unit and survives the broker's exit.
- **Files** below `/var/lib/oarfish-broker/`: `requests/<cid>.json` (root 0600, folder root 0700, made by the broker) and `results/<cid>.json` (written by the worker, folder `root:oarfish` 2750, made by the installer and checked at every start). One JSON object of at most 4 KiB (the result of `tailscale.status`: 8 KiB), named by the correlation id, used once. The newest 32 entries of each folder, none older than 24 hours.
- **Result.** The broker polls the result file (and the unit's state) for at most 10 s for the probe. A strict result gives `success` (or `job_failed` for the worker's own `failed`); no file after the unit ended is `ended_without_result`; an oversize, linked or malformed one is `result_invalid`; no end within the wait is `timeout`. The unit's `Result=` is never read.
- **Record.** One line at the start (`result` `started`, `target` `worker/<class>`), one at the end with the code; a refused start is one line with its code. `tailscale.status` is a read that a page repeats: it has no line of its own, and its refusals are counted in the summary.
- **Worker program.** `oarfish-worker <class>`, standard library only, one program for all classes: an unknown class exits with 64, no usable request with 65, an operation the class does not carry with 67, a result that cannot be written with 66; no other file is written.
- **Journal view ([ADR 0027](0027-journal-view.md), catalogue 32).** `journal.read` takes `since`, `priority`, `unit` and `before` from closed forms, needs no grant and starts the worker of the class `journal`; the search text and the masked entries pass between service and worker on a socket, never through the broker.

## 5. The update check of a power operation

`update.go`: open `/var/lib/oarfish-update` read-only without following a link, take `LOCK_SH|LOCK_NB`, read `transaction.phase` of `state.json` (a regular file, at most 64 KiB, schema 1, not a link). The helper holds `LOCK_EX` for a whole transaction, so no transaction starts while the broker holds the shared lock. Allowed phases: `idle`, `staged`, `committed`, `rolled_back`, `rollback_failed`. Every other phase (the five `c_` phases included, and unknown ones) is `update_running`. The directory missing means no helper is installed: allowed. A missing `state.json` in the locked directory is `idle`. Any other failure to open, lock or read, or a lock held by the helper, is `update_running` (fail closed).

## 6. The read path of the service list

The service reads units itself, not through the broker (R1; the recorded exception to AGENT_RULES 4.7). `internal/services`: `/usr/bin/systemctl` with exactly two shapes, `list-units --type=service --all --no-legend --no-pager --plain` (deadline 5 s) and `list-unit-files --type=service --no-legend --no-pager` (deadline 45 s), the same environment, at most 256 KiB of output, only when `/run/systemd/system` exists.

- **Third shape, plugin units only (G8.3, D-C124 item 1a).** `systemctl show --no-pager --property=MainPID -- oarfish-plugin-<id>.service` (an id of the form of ADR 0015 P3), for the peer check of the plugin host; nothing else uses it. See [ADR 0015 A5](0015-plugin-system.md#amendment-a5-g83-as-implemented).

- The unit list is cached device-wide for 5 s.
- The unit-file states (start modes) have their own store and single flight (A9): read only when a list request finds them missing, older than 30 minutes or invalidated, never sooner than 60 s after the previous read ended (also after a failure); a list request waits for them at most 4 s and otherwise answers from the last states or with `start_modes` `pending` or `unavailable` (`known` when they are there).
- Errors of the read path: `services_unavailable`, `services_read_failed`.
- A row is a name, a cleaned description, `LoadState`, `ActiveState`, `SubState`, the start mode, `denied`, `restart_only`, a kind of rule 11 (`network`, `ssh`, `remote_access`, `container`, `time`) and the offered actions: none for a denied row, restart only for a restart-only row, otherwise start when not active, stop when active, activating or reloading, and restart always. The lists in `internal/services/classify.go` are copies of `unit.go` of the broker; `TestListsMatchTheBroker` fails when a copy drifts. The broker decides again; the page's lists are never the boundary.

## 7. The service side of the operations

- `internal/brokerclient` speaks protocol 1 exactly, one request per connection, strict answer decoding against the closed code set of the kind of operation; any other word becomes `internal`; an unreachable broker is the client's own `unavailable`. A mutating request is never sent twice. Waits: 110 s for a service operation, 20 s for a power operation (it stays under the server's 30 s write timeout).
- Routes (`internal/server/services.go`, `power.go`): `GET /api/v1/services`, `GET` and `POST /api/v1/services/action`, `GET` and `POST /api/v1/power`. Every route needs a session; state-changing routes need the three CSRF layers of ADR 0009.
- `POST /api/v1/services/action`: body at most 1 KiB, members `unit` and `action`; rule 1 and the closed action set are `400 invalid_request` and not audited; then the administration mode of the session (`403 admin_required`, audited); then the socket must exist (`503 unavailable`) and no action may run (`409 busy`); else `202` and the job runs on its own context, so closing the page cannot cancel or un-audit it. One action at a time. No password in the request: the click is the confirmation and the mode is the proof (ADR 0014 S3, which amends D-C87 item 7). The last action is kept in memory only.
- `POST /api/v1/power`: body member `action` only; order: body, closed action set (`400 invalid_request`), the mode (`403 admin_required`), the socket (`503 unavailable`), the update (`409 update_running`), a running service action (`409 busy`), then the broker inside the request, which refuses in the first 180 s after boot (`409 too_early`). `GET /api/v1/power` lists what a reboot would interrupt, from a closed set of kinds: `update_staged`, `update_running`, `service_action_running`, `other_sessions`, `other_views`.
- `POST /api/v1/admin` (body: `password`) opens the mode, `DELETE /api/v1/admin` ends it; the session status carries `admin: {open, remaining_seconds}`. `internal/admin` keeps the grant in the session's memory only (never in the browser, never logged) and sends `admin.close` when the session ends (sign-out, expiry, eviction, the end of the other sessions by a password change) and `admin.close_all` at start. A new account enrols the verifier (`admin.enroll`), a password change replaces it (`admin.change`), the first opening on a device with an account and no verifier enrols it after the service's own check. A broker that cannot be reached is `unavailable`. Without the mode in the build every route that changes something answers `503 admin_unavailable`.
- Audit (ADR 0009 A7, ADR 0014 S10): `service_start`, `service_stop`, `service_restart`, `system_reboot`, `system_poweroff`, one entry per request that passed the route's checks, with the broker code as the result; `admin_opened`, `admin_closed`, `admin_failed` (aggregated), target `admin`. An `accepted` power entry is flushed and `fsync`ed before the answer. The audit file is the record; the broker's journal is not.

## 8. Error codes

Closed set of the broker (`protocol.go`, `TestCodesMatchTheDocument`), 90 codes:

- Success: `success`, `accepted`
- Request and policy: `bad_request`, `busy`, `rate_limited`
- Unit rules: `unit_invalid`, `unit_unknown`, `unit_not_canonical`, `unit_denied`, `unit_masked`, `unit_transient`, `unit_oneshot`, `unit_template`, `refused_by_unit`, `operation_not_offered`, `already_in_state`
- Result: `job_failed`, `timeout`, `state_unexpected`
- Power: `update_running`, `already_requested`, `too_early`
- Administration mode: `admin_required`, `wrong_password`, `too_many_grants`, `already_enrolled`, `not_enrolled`, `open_rate_limited`
- Catalogue and workers: `operation_unknown`, `ended_without_result`, `result_invalid`
- Plugins (ADR 0015 P4, G8.2): `plugins_disabled`, `plugin_unknown`, `plugin_inactive`, `capability_not_granted`, `platform_not_allowed`
- Host preflight (ADR 0015 P10 H4, G8.2): `host_foreign_present`, `host_use_not_confirmed`, `host_not_managed`, `host_port_in_use`, `host_provider_conflict`, `host_network_manager_conflict`, `host_firewall_conflict`, `host_changed`, `host_unknown`
- Tailscale (ADR 0016 T2, G9.1): `tailscale_not_installed`, `tailscale_daemon_unreachable`, `tailscale_output_invalid`, `tailscale_cli_failed`
- Sign-in and control of Tailscale (ADR 0016 T2, G9.2): `tailscale_state`, `tailscale_login_url_invalid`
- Package operations (ADR 0016 T2, G9.2): `os_busy`, `package_source_unknown`, `source_unreachable`, `package_key_mismatch`, `not_enough_space`, `plan_changed`, `package_install_failed`, `partial`, `operation_not_found`
- Files (ADR 0017 F-5, F2): `files_root_unknown`, `files_root_missing`, `files_path_invalid`, `files_blocked`, `files_not_found`, `files_not_a_directory`, `files_not_a_file`, `files_not_text`, `files_too_large`, `files_directory_too_large`, `files_read_failed`, `files_client_gone`
- The device name ([ADR 0014 A9](0014-privileged-system-service.md#amendment-a9-the-device-name-as-a-typed-operation-onb2), ONB2): `hostname_invalid`, `hostname_pending`, `hostname_unsupported`, `hostname_failed`.
- Storage (ADR 0018 ST-4, ST2): `drive_unknown`, `drive_changed`, `drive_system`, `drive_busy`, `drive_not_empty`, `drive_too_small`, `name_invalid`, `name_taken`, `filesystem_unsupported`, `volume_in_use`, `array_unsupported`, `array_too_small`, `storage_failed`
- Network shares (ADR 0020): `share_host_not_allowed`, `share_unreachable`, `share_mount_failed`, `share_tool_missing`, `share_unknown`, `share_failed`
- The history of the monitoring plugin on a drive (ADR 0031 M13): `place_unusable`, `place_taken`
- The user of the hardware (ADR 0021): `account_name_invalid`, `account_name_taken`, `account_user_unknown`, `account_linked`, `account_not_linked`, `account_create_failed`, `account_home_unsafe`, `account_key_invalid`, `account_key_weak`, `account_keys_changed`, `account_keys_full`, `account_key_unknown`, `account_ssh_unsupported`, `account_failed`, `password_required`
- SSH access (ADR 0028 W7): `ssh_not_installed`, `ssh_config_invalid`, `ssh_config_overridden`, `ssh_no_key`, `ssh_failed`
- Network settings (ADR 0028 W3): `network_unsupported`, `network_interface_unknown`, `network_address_unusable`, `network_dns_overridden`, `network_failed`, `network_change_pending`, `network_change_expired`, `network_config_foreign`, `network_dns_needed`, `network_no_wifi`, `network_no_cable`, `network_wifi_exists`, `network_wifi_full`, `network_wifi_unknown`, `network_wifi_active`
- The app list (ADR 0023): `app_list_missing`, `app_list_invalid`, `app_list_signature`, `app_list_old`, `app_list_conflict`
- Other: `internal`

`internal` is also what a refusal by the policy for a non-core caller would answer (not reachable through the socket today), a failed `show`, an unreadable shape, an unusable verifier and a boot clock that cannot be read. `rate_limited` is the rate window of service operations and the password limiter. The client's own `unavailable` is not a broker code. A code of another kind of operation, or any unknown word, becomes `internal` in the client.

## 9. Limits and open points

- One mutating operation at a time; 10 service operations per 60 s; one accepted power operation per broker life; no reboot or shutdown while the helper holds its lock or a transaction is unfinished; none in the first 180 s after boot.
- The mode does not protect against a service that has captured the password: it can open a grant itself at any time (S3, S8; the remedy after a takeover is a new installation). Lost password: delete the verifier and the grants as root ([`AUTH.md`](../AUTH.md#lost-password)).
- The capability check for plugins exists at the broker (G8.2), but no core code asks for a plugin yet: the plugin host is G8.3.
- `MemoryMax=` is not enforced on the reference image; the soft limit and `TasksMax=` are what hold.
- The unit makes `/run` read-only (`ReadOnlyPaths=/run`, P-SPK1-1) and names its two writable paths. Not checked on the device (TR1d).
- A reboot or shutdown can be followed by a wrong clock until it is set (no battery-backed clock); audit times may be off.
- Device evidence: A7, A8.8 and A9.6 of the long ADR. Not rechecked on Ubuntu (UF1).
- TR1b-2 is class C: tests, no device run. The service has no function that uses the catalogue, so it reads neither new member of the status answer; its client treats the three new codes as internal. `/var/lib/oarfish-broker/` is 0700, so the service cannot read a result file (ADR 0014 A4).

## 10. Where each rule comes from

B1 process model; B2 allowlist and shapes (A3.2, A3.3, A4.3); B3 unit rules (A3.4, A8 quoting, A9 `netplan-wpa-`); B4 authentication and the limits (D-C89 items 6 and 7); S3, S8, S10 the administration mode, the 180 s rule and the record (D-C108, D-C110); S1, S2 the workers and the catalogue (D-C112, ADR 0014 A4); B5 audit (ADR 0009 A7); B6 reboot and shutdown (ADR 0010 A19.2, D-C89 item 8); B7 the capability hook; B8 hardening (A3.5); R1 the read path (A5, A9); the service side (A5, A6); the Wi-Fi unit and the unit-file states (A9). Decisions: D-C87 to D-C89, D-C100, D-C104.
