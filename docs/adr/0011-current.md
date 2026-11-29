# ADR 0011, current version: the privilege broker as built on `main`

This file says what the privilege broker is and does today. It has no history. The history, the reasons and the device evidence are in [`0011-privilege-broker.md`](0011-privilege-broker.md) (amendments A1 to A9); read a section of it only when a prompt names it.

**ADR 0014 (accepted) changes the broker in TR1b** (a privileged system service with a signed catalogue of typed operations, short-lived workers and an administration mode at the root side). This file is updated with TR1b; until then it describes the broker that `main` builds.

Checked against the code of `main` at the merge of PR #79 (TR1a). Nothing is Verified; the reference device is Compatible. "B2, A4 and so on" in brackets is the rule the statement comes from.

## 1. Purpose and boundaries

- The broker is a root process that runs six typed operations: start, stop and restart of one systemd service, reboot, power-off, and `status`. No argument is a path, a program, a verb, an option or a property. It is not a shell and has no generic command (`main.go`).
- The only program it starts is `/usr/bin/systemctl`, by absolute path, without a shell, with the environment `PATH=/usr/sbin:/usr/bin:/sbin:/bin` and `LC_ALL=C` only, no standard input, standard error discarded, working directory `/`, a deadline, at most 256 KiB of output kept, and exactly one of the shapes of section 4 (`systemctl.go`; `allowedShape` is the last check before a process starts; `runProgram` is the only place that starts one).
- It writes no file. It reads the system user database once at start and, for a power operation, the update helper's lock and the member `phase` of its `state.json` (section 5). It imports no package of this module and no third-party module (`TestImports`). It shares no request-handling code with the update helper (ADR 0010 U2).
- It trusts the caller's uid, not the person. Authentication of the person is in the service (section 8).

## 2. Files and units

| Path | What |
|---|---|
| `/usr/libexec/oarfish-broker` | the binary; the one subcommand is `serve`, no flag |
| `oarfish-broker.socket` | `/run/oarfish-broker/broker.sock`, `SocketUser=root`, `SocketGroup=oarfish`, `SocketMode=0660`, `DirectoryMode=0755`, `Accept=no`, `Backlog=8`, `RemoveOnStop=yes`, `WantedBy=sockets.target` |
| `oarfish-broker.service` | `Type=exec`, `Restart=no`, `RuntimeMaxSec=300`, root, `UMask=0077`, empty capability set, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, `PrivateNetwork`, `RestrictAddressFamilies=AF_UNIX`, `IPAddressDeny=any`, `SystemCallFilter=@system-service`, `MemoryDenyWriteExecute`, `MemoryMax=32M` (not enforced where the memory controller is absent; the program sets a 16 MB soft limit), `TasksMax=16`, `After=oarfish-update-recover.service`; no `[Install]` section, it is started by its socket only |

The broker and its two units are part of the update helper's component set (ADR 0010 section 5). A change of them is a component update with the second confirmation. There is no recover unit. The broker keeps its rate window, busy flag and power flag in memory only.

## 3. The protocol

Protocol 1 only (`protocol.go`): `protocol_min` = `protocol_max` = 1, `build_id` `broker-1` (a constant, never the release version or the commit). One request per connection: one JSON line, at most 1,024 bytes including the newline, sent within 5 s; strict decoder, exactly the members of the operation, each once, exact letter case, no `null`, no data after the object. `v` is the literal `1`. `correlation_id` is 16 lowercase hexadecimal digits in every request. Any decode failure is `bad_request`; the request is never echoed.

| Operation | Members besides `v`, `op`, `correlation_id` |
|---|---|
| `status` | none |
| `service.start`, `service.stop`, `service.restart` | `unit` |
| `system.reboot`, `system.poweroff` | none |

Answers: `{"v":1,"code":"…"}` plus `state` (a word of the closed set of `ActiveState` values, only after a service operation and where the read worked) and `retry_after_s` (only with `rate_limited`). `status` answers `protocol_min`, `protocol_max`, `build_id`, `power_requested` (a power operation was accepted in this broker's life) and `busy`. Nothing of the request, no path, no operating-system text and no `systemctl` output is ever in an answer.

Peer check: `SO_PEERCRED` uid must equal that of the user `oarfish`, looked up once at start. Another uid (root included), an unreadable uid, or a missing user `oarfish` closes the connection without an answer and nothing runs. At most 4 connections are served at once; more wait in the backlog. The write deadline is 5 s.

Journal line, one per request, to standard error: `op=<op> unit=<name|-> cid=<id> result=<code>`. The unit is printed only if it passes rule 1.

The broker exits 30 s after its last connection, when no operation runs, the rate window is empty and no power operation was accepted; after `accepted` it runs until the shutdown ends it or `RuntimeMaxSec=` does.

## 4. The allowed operations and their argument rules

### 4.1 Service operations

Order of checks (`broker.go`): policy (the constant `corePolicy`, the hook for the capability check of G8; only the core uid passes), rate window, busy, the unit rules below, the state precondition, then the call.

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
10. Deny list, matched against `Id` and every entry of `Names` (a quoted entry is unquoted first, A8): `unit_denied`. Exact: `oarfish.service`, `oarfish-update-helper.service`, `oarfish-update-recover.service`, `oarfish-broker.service`, `dbus.service`, `dbus-broker.service`, `polkit.service`, `emergency.service`, `rescue.service`, `debug-shell.service`, `console-getty.service`. Families: `user@`, `user-runtime-dir@`, `getty@`, `serial-getty@`, `autovt@`, `container-getty@`, `sshd@`, `sshd-unix-local@`. Prefix: `systemd-`.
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

`system.reboot` and `system.poweroff`: policy, busy, the update check of section 5, then `already_requested` if a power operation was accepted before in this broker's life, then the call. `accepted` means systemd queued the job (`systemctl` returned 0). `job_failed` and `timeout` as above. Power operations use no rate slot. The shared lock is held until `systemctl` has returned.

## 5. The update check of a power operation

`update.go`: open `/var/lib/oarfish-update` read-only without following a link, take `LOCK_SH|LOCK_NB`, read `transaction.phase` of `state.json` (a regular file, at most 64 KiB, schema 1, not a link). The helper holds `LOCK_EX` for a whole transaction, so no transaction starts while the broker holds the shared lock. Allowed phases: `idle`, `staged`, `committed`, `rolled_back`, `rollback_failed`. Every other phase (the five `c_` phases included, and unknown ones) is `update_running`. The directory missing means no helper is installed: allowed. A missing `state.json` in the locked directory is `idle`. Any other failure to open, lock or read, or a lock held by the helper, is `update_running` (fail closed).

## 6. The read path of the service list

The service reads units itself, not through the broker (R1; the recorded exception to AGENT_RULES 4.7). `internal/services`: `/usr/bin/systemctl` with exactly two shapes, `list-units --type=service --all --no-legend --no-pager --plain` (deadline 5 s) and `list-unit-files --type=service --no-legend --no-pager` (deadline 45 s), the same environment, at most 256 KiB of output, only when `/run/systemd/system` exists.

- The unit list is cached device-wide for 5 s.
- The unit-file states (start modes) have their own store and single flight (A9): read only when a list request finds them missing, older than 30 minutes or invalidated, never sooner than 60 s after the previous read ended (also after a failure); a list request waits for them at most 4 s and otherwise answers from the last states or with `start_modes` `pending` or `unavailable` (`known` when they are there).
- Errors of the read path: `services_unavailable`, `services_read_failed`.
- A row is a name, a cleaned description, `LoadState`, `ActiveState`, `SubState`, the start mode, `denied`, `restart_only`, a kind of rule 11 (`network`, `ssh`, `remote_access`, `container`, `time`) and the offered actions: none for a denied row, restart only for a restart-only row, otherwise start when not active, stop when active, activating or reloading, and restart always. The lists in `internal/services/classify.go` are copies of `unit.go` of the broker; `TestListsMatchTheBroker` fails when a copy drifts. The broker decides again; the page's lists are never the boundary.

## 7. The service side of the operations

- `internal/brokerclient` speaks protocol 1 exactly, one request per connection, strict answer decoding against the closed code set of the kind of operation; any other word becomes `internal`; an unreachable broker is the client's own `unavailable`. A mutating request is never sent twice. Waits: 110 s for a service operation, 20 s for a power operation (it stays under the server's 30 s write timeout).
- Routes (`internal/server/services.go`, `power.go`): `GET /api/v1/services`, `GET` and `POST /api/v1/services/action`, `GET` and `POST /api/v1/power`. Every route needs a session; state-changing routes need the three CSRF layers of ADR 0009.
- `POST /api/v1/services/action`: body at most 1 KiB, members `unit` and `action`; rule 1 and the closed action set are `400 invalid_request` and not audited; then the socket must exist (`503 unavailable`) and no action may run (`409 busy`); else `202` and the job runs on its own context, so closing the page cannot cancel or un-audit it. One action at a time. No password: the click is the confirmation. The last action is kept in memory only.
- `POST /api/v1/power`: body members `action` and `current_password`; order: body, closed action set (`400 invalid_request`), the password through the shared limiter (`wrong_password`, `rate_limited`), the socket (`503 unavailable`), the update (`409 update_running`), a running service action (`409 busy`), then the broker inside the request. A wrong or limited password never reaches the broker. `GET /api/v1/power` lists what a reboot would interrupt, from a closed set of kinds: `update_staged`, `update_running`, `service_action_running`, `other_sessions`, `other_views`.
- Audit (ADR 0009 A7): `service_start`, `service_stop`, `service_restart`, `system_reboot`, `system_poweroff`, one entry per request that passed the route's checks, with the broker code as the result. An `accepted` power entry is flushed and `fsync`ed before the answer. The audit file is the record; the broker's journal is not.

## 8. Error codes

Closed set of the broker (`protocol.go`, `TestCodesMatchTheADR`), 22 codes:

- Success: `success` (service operation, `status`), `accepted` (power operation queued).
- Request and policy: `bad_request`, `busy`, `rate_limited`.
- Unit rules: `unit_invalid`, `unit_unknown`, `unit_not_canonical`, `unit_denied`, `unit_masked`, `unit_transient`, `unit_oneshot`, `unit_template`, `refused_by_unit`, `operation_not_offered`, `already_in_state`.
- Result: `job_failed`, `timeout`, `state_unexpected`.
- Power: `update_running`, `already_requested`.
- `internal`: also what a refusal by the policy for a non-core caller would answer (not reachable through the socket today), a failed `show` and an unreadable shape.

The client's own `unavailable` is not a broker code. A power-only code in a service answer, or any unknown word, becomes `internal` in the client.

## 9. Limits and open points

- One mutating operation at a time; 10 service operations per 60 s; one accepted power operation per broker life; no reboot or shutdown while the helper holds its lock or a transaction is unfinished.
- The broker has no capability check for plugins: `corePolicy` is a constant and the hook is an interface only (B7, G8).
- `MemoryMax=` is not enforced on the reference image; the soft limit and `TasksMax=` are what hold.
- The unit has no writable path of its own, but the spike SPK1 found `/run` writable in the broker's sandbox (ADR 0014 A2; proposal `ReadOnlyPaths=/run`, not applied).
- A reboot or shutdown can be followed by a wrong clock until it is set (no battery-backed clock); audit times may be off.
- Device evidence: A7, A8.8 and A9.6 of the long ADR. Not rechecked on Ubuntu (UF1).
- ADR 0014 changes all of this in TR1b; this file is updated with it.

## 10. Where each rule comes from

B1 process model; B2 allowlist and shapes (A3.2, A3.3, A4.3); B3 unit rules (A3.4, A8 quoting, A9 `netplan-wpa-`); B4 authentication and the limits (D-C89 items 6 and 7); B5 audit (ADR 0009 A7); B6 reboot and shutdown (ADR 0010 A19.2, D-C89 item 8); B7 the capability hook; B8 hardening (A3.5); R1 the read path (A5, A9); the service side (A5, A6); the Wi-Fi unit and the unit-file states (A9). Decisions: D-C87 to D-C89, D-C100, D-C104.
