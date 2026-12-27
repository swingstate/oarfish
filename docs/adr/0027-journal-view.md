# ADR 0027: The journal view: a reading worker class, masking at the root side

- Status: **Accepted** (owner decision by decision card on 2026-12-27, D-C166; E1 = (a))
- Date: 2026-12-27
- Serves: ORB-LOG-001, ORB-LOG-002, ORB-SEC-002, ORB-SEC-007, ORB-SEC-012
- Changes: ADR 0011 (journal reading leaves the list of things the broker never does), ADR 0014 S2 (one operation, one class)

## Context

The page Aktivität gets the tab "Protokoll". The service runs as the user `oarfish` and cannot read the journal. Log lines are untrusted text and can hold secrets.

## Decision

1. **Not through the service's unit.** `SupplementaryGroups=systemd-journal` for `oarfish.service` would let the process that faces the network read the whole journal unmasked, and it changes a unit, which needs an installer run. Rejected.
2. **One operation, `journal.read`,** in a new worker class `journal`: root user id with an empty capability set (as D-C112), no network, everything read-only, the only program it starts is `/usr/bin/journalctl`, `RuntimeMaxSec=20`. It changes nothing.
3. **Arguments are closed sets:** `since` (`15m`, `1h`, `boot`), `level` (`all`, `notice`, `warning`, `error`), `unit` (empty, `kernel`, or a valid unit name), `before` (a journal cursor of a checked form, for "Mehr anzeigen"). The vector of `journalctl` is compiled in; no free option or path exists. It reads the current boot, newest first; the worker stops at the first entry older than the time range, and after 20,000 entries of a search it answers with where to go on.
4. **The text search** is not an argument of `journalctl` and is in no request file: it goes to the worker on the socket and is applied to the masked text.
5. **The answer** goes on a passed socket (as for Files), never into a file: at most 200 entries, each message cut at 2 KiB, control characters removed; time, level, unit, PID, message.
6. **Masking happens in the worker,** before a line leaves it: values after names such as `password`, `token`, `secret`, `key`, `authorization`; bearer tokens; credentials inside an address; private key blocks; sign-in links; known token prefixes; long random strings. A masked value is shown as `••••••`, and the entry says so. Tests cover every pattern (ORB-LOG-002). **Masking is a best effort:** a secret in a form it does not know stays visible. The page says so in one line.
7. **Audit:** `journal_read`, aggregated, without the search text. It is not listed under "Änderungen".
8. **Proof:** the signed-in session, as reading in Files (E1 (a)). ORB-SEC-012 gets a second exception.
9. **No following ("Mitlesen") in the first version.** Each read starts a unit, which itself writes journal lines. The tab has "Aktualisieren".
10. **Delivery:** broker, worker and catalogue change, so a new signed component set. No unit change, no installer run.

## E1: what reading the journal needs

Decided: (a) the sign-in only, as reading in Files (D-C136). Rejected: (b) the administration mode. It would be safer if a session is taken over, and it would ask for the password when the tab is opened.

## Consequences

A compromised service can ask for masked journal lines, within the rate of the operation (30 in 60 s), and nothing else. The journal is volatile on Raspberry Pi OS Lite: "Seit dem Start" is all there is.

## Open before the release

A check on both cards that the class reads the volatile and the persistent journal with an empty capability set, and the memory and time of one read on the Raspberry Pi Zero 2 W.
