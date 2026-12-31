# Access control and audit (Gate G5.1)

Gate G5.1 adds one local administrator account, server-side sessions, CSRF, origin and Host protection, a rate-limited login, a first-start setup with a one-time token, and an own audit file. The design is [ADR 0009](adr/0009-local-access-control-and-audit.md) (decisions E1 to E9, confirmed as D-C45 to D-C48); the requirements are specification 6.11 (ORB-AUTH-001 to -003, ORB-SEC-004 to -007, ORB-SEC-010), ORB-ONB-001 to -003, 8.1, 8.2, 8.7, 8.8, 10.5, ORB-STO-007, ORB-NFR-009 and AT-023. Where this document and the ADR or the specification differ, they win.

**Status: implemented and tested** with Go and jsdom tests and in CI (including an arm64 container under qemu). **Measured on one device**: the owner ran the checks of [Measurements and checks on the device](#measurements-and-checks-on-the-device) on the reference device (one Raspberry Pi Zero 2 W Rev 1.0, Debian 13 (trixie) arm64, kernel `6.18.50+rpt-rpi-v8`) with `v0.1.0-alpha.6`, and the results are recorded there. Every device number in this document is labelled as measured on the reference device; a number without that label is still an estimate. The reference device stays at the support status Compatible. What is **not** covered is listed under [Verification status](#verification-status), and four open observations are under [Open observations from the device run](#open-observations-from-the-device-run). This document records evidence; Gate G5.1 passed on 2026-11-02, on the owner's decision after reviewing it.

The service always listens on loopback (D-C48); with LAN access on (the setting `lan`, [ADR 0012](adr/0012-lan-access-https.md), D-C105, D-C106) it also serves HTTPS on the private addresses of the device. The setting is changed with a commit-confirmed change (ADR 0012 N8, row `/api/v1/settings` below); the SSH tunnel stays the way in with LAN off. Implemented by TR1c, untagged; no release carries it before TR1d.

## Contents

1. [What changes for a device](#what-changes-for-a-device)
2. [First start and setup](#first-start-and-setup)
3. [Lost password](#lost-password)
   - [Second factor](#second-factor)
4. [Routes](#routes)
5. [Error codes](#error-codes)
6. [Sessions and cookie](#sessions-and-cookie)
7. [CSRF, origin and Host](#csrf-origin-and-host)
8. [Rate limit](#rate-limit)
9. [Password and user name rules](#password-and-user-name-rules)
10. [Files and modes](#files-and-modes)
11. [Audit file](#audit-file)
12. [Password hash and the dependency](#password-hash-and-the-dependency)
13. [Measurements and checks on the device](#measurements-and-checks-on-the-device)
14. [Observations on the reference device (TR1d-4)](#observations-on-the-reference-device-tr1d-4)
15. [Verification status](#verification-status)
16. [Requirement to test](#requirement-to-test)
17. [Amendments to ADR 0009 and open points](#amendments-to-adr-0009-and-open-points)
    - [Open observations from the device run](#open-observations-from-the-device-run)

## What changes for a device

- **An updated device starts in setup mode.** A device updated from `v0.1.0-alpha.5` or earlier has no account. The GUI shows the setup page; the dashboard and the device page show data only after setup and login (D-C46). The release notes of the G5.1 release say so ([`RELEASING.md`](RELEASING.md)).
- **Every `/api/v1` route needs a session**, except `GET /api/v1/session`, `POST /api/v1/session` (login), `POST /api/v1/setup` and the public `/healthz` and `/readyz`. `/healthz` says `{"status":"ok","version":"<installed version>","pid":<process ID>}` and nothing else; the version is public data (specification 10.3, D-C57) and the process ID of the answering service is not device data in the sense of E9 (ADR 0010 A11.2, D-C68): the update helper compares it with the systemd `MainPID`, so that another process on the loopback port cannot pass its health check. `/readyz` says `{"status":"ok"}` when the access store and the audit log were opened, the detection result names a profile and the embedded frontend has its `index.html`, and otherwise answers `503` with `{"status":"not_ready"}`. Neither route needs a session, and both are subject to the Host check. The frontend files stay public, so the login page loads.
- **A restart signs everybody out.** Sessions live in memory only (E2).
- **The service needs its state directory.** systemd passes it as `STATE_DIRECTORY` (`StateDirectory=oarfish`, `/var/lib/oarfish`). Without it, or when it is not writable, the process refuses to start with a message; for development `-state-dir DIR` sets it (`make dev` uses `.dev-state/`). The unit now sets `StateDirectoryMode=0700`.

## First start and setup

While no account exists, the service creates a 128-bit random setup token, writes it as 32 lower-case hex digits to `/var/lib/oarfish/setup-token` (mode 0600, owner `oarfish`) and keeps it in memory. A valid token file is kept across restarts until the setup is done (ADR 0009 A9); a new installer run on a device without an account removes it and restarts the service, so a new token is made (ADR 0012 N4). It is never logged; the journal only says where the file is. Every route except the session status, the setup, `/healthz` and the frontend answers `401` with the code `setup_required`.

On the device (or through SSH) read the token:

```bash
sudo cat /var/lib/oarfish/setup-token
```

Then open the GUI (through the SSH tunnel of [`INSTALL.md`](INSTALL.md#first-start-and-opening-the-gui)), paste the token, choose a user name and a password. After the setup the token file is deleted and the browser is signed in. The installer's final message names the same command while no account exists. After the account is created, the same browser shows the remaining steps of the first start once, read-only: reachability, device name and platform, optional plugins ([`UI.md`](UI.md#access-states-gate-g51)).

The token is compared in constant time, accepts surrounding white space and upper-case hex (it is copied by hand), and is replaced at every restart while no account exists. A stale token file is removed at start when an account exists. Losing the file is harmless: restart the service and a new one is written.

## Lost password

There is no reset by e-mail and no command-line tool. On the device, as root:

```bash
sudo systemctl stop oarfish
```

```bash
sudo rm /var/lib/oarfish/auth/account.json
```

```bash
sudo systemctl start oarfish
```

The service is in setup mode again and writes a new setup token. The audit file is not touched. A present account file that cannot be read or does not validate (broken JSON, unknown fields, an invalid hash, a directory instead of a file) is never treated as "no account": the service refuses to start and its message names the file and this recovery. Uninstalling without `--purge` keeps `/var/lib/oarfish` and therefore the account and the audit; `sudo sh install.sh --uninstall --purge` removes them together with the rest of `/var/lib/oarfish` ([`INSTALL.md`](INSTALL.md#uninstall)).

**The administration mode has its own copy of the password.** The broker keeps a root-only verifier of it ([ADR 0014 S3](adr/0014-privileged-system-service.md)). When the account is removed as above, the verifier has to go too, or the new password does not open the mode. On the device, as root, with the service stopped:

```bash
sudo rm -f /var/lib/oarfish-broker/verifier
```

```bash
sudo rm -f /run/oarfish-broker/grants/*
```

The first opening of the mode with the new password then makes a new verifier (the service checks the password against its account first). The same two commands help when the verifier no longer matches the account: opening the mode with the password that signs in, or changing the password, answers `verifier_mismatch`. A password change changes the verifier first and the account after it, and changes the verifier back when the account cannot be stored (ADR 0014 TP6, A5), so this is left only by an interruption between the two or a failed way back. `sudo sh install.sh --uninstall --purge` removes `/var/lib/oarfish-broker` with the rest.

## Second factor

AUTH2 ([ADR 0024](adr/0024-two-factor-login.md), ORB-AUTH-004 and -005, D-C148). Off by default. **Built and tested** with Go and jsdom tests and in a browser on a development machine; not run on a card, and no code was scanned with a phone yet.

On the page Konto, "Einrichten" asks for the password, shows a QR code, a link that opens the authenticator app and the key as text, and switches the factor on with one valid code (TOTP, SHA-1, 6 digits, 30 seconds; works with Apple Passwords and other apps). Then 10 recovery codes are shown once. From then on a sign-in asks for the password and then for a code.

**Trusted browser** (ADR 0024 T12, ORB-AUTH-007). At the code step "Diesem Browser 30 Tage vertrauen" (never preselected) sets the cookie `oarfish_trust` (HttpOnly, SameSite=Strict, `__Host-` and Secure over HTTPS). That browser then signs in with the password alone for 30 days, counted from that day. The page Konto lists the trusted browsers and removes them. A new password, switching the factor off and a new set-up end every trust. The service keeps only the SHA-256 of each token in `auth/mfa-trusted.json` (0600, at most 10; the oldest goes). A release without this step ignores the file and asks for the code.

**Lost phone.** Use a recovery code. Without one, on the hardware as root, stop the service, remove the file of the factor and start the service; account and password stay:

```bash
sudo systemctl stop oarfish
```

```bash
sudo rm /var/lib/oarfish/auth/mfa.json
```

```bash
sudo systemctl start oarfish
```

A file `mfa.json` that is present but cannot be read or does not validate is never treated as "off": sign-in answers `account_unavailable`, and the service log names the file and these commands.

**Clock.** A code depends on the time. The Pi Zero 2 W has no battery-backed clock, so shortly after a start without network time a code can be refused. The sign-in says to check the time; it does not yet detect an unsynchronised clock (open, ADR 0024 T11).

**After a rollback or downgrade** to a release without AUTH2, the old service ignores the file and asks for the password only.

| Route | Session | What it does |
|---|---|---|
| `POST /api/v1/session` | no | With the factor on, a correct password answers state `mfa_required` and sets the cookie `oarfish_mfa` (5 minutes, not a session). |
| `POST /api/v1/session/mfa` | the cookie `oarfish_mfa` | `{code, trust}`: a current code or a recovery code; starts the session; `trust:true` trusts the browser. `401 wrong_code` (after 5 the first step is needed again), `401 mfa_expired`, `429 rate_limited`. Counted in the lanes of the sign-in; a right password alone does not reset them. |
| `GET /api/v1/account/mfa` | yes | `{enabled, recovery_codes_left, trusted_browsers}`. |
| `POST /api/v1/account/mfa/trusted` | yes, with CSRF | `{id}` or `{all:true}`: ends the trust. |
| `POST /api/v1/account/mfa/setup` | yes, with CSRF | `{password}`: `{secret, otpauth_uri}`; stored nowhere until confirmed, dropped after 10 minutes. |
| `POST /api/v1/account/mfa/enable` | yes, with CSRF | `{code}`: switches on, returns the recovery codes, ends every other session. |
| `POST /api/v1/account/mfa/disable`, `.../recovery` | yes, with CSRF | `{password, code}`: switches off, or replaces the recovery codes. `403 wrong_code` and `403 wrong_password` count for the session (the 10th in a row ends it). |

Audit: `mfa_enabled`, `mfa_disabled`, `mfa_recovery_codes_replaced`, `mfa_recovery_code_used`, `mfa_failed` (aggregated), `mfa_browser_trusted`, `mfa_browser_untrusted`. No code and no secret.

## Routes

All bodies are JSON. Every response carries `X-Correlation-ID` (64 random bits as 16 hex digits, made by the server; a value from the client is ignored) and the security headers of [`ARCHITECTURE.md`](ARCHITECTURE.md#http-surface). API answers carry `Cache-Control: no-store`. The examples are synthetic.

| Route | Session | What it does |
|---|---|---|
| `GET /api/v1/session` | no | The session state. Does **not** count as activity. Allowed in setup mode. |
| `POST /api/v1/setup` | no | `{setup_token, username, password}`: creates the account, deletes the token file, starts a session, answers like a login. Only in setup mode, otherwise `409 setup_not_available`. |
| `POST /api/v1/session` | no | Login `{username, password}`. Sets the session cookie, answers with the session state. An existing session of the same browser is ended first. An empty JSON object `{}` is the probe of the update helper (ADR 0012 N9): `400 invalid_request` with no hash, limiter slot, device cookie or audit entry. |
| `DELETE /api/v1/session` | yes, with CSRF | Logout: ends the session and its event streams, clears the cookie. |
| `POST /api/v1/account/password` | yes, with CSRF | `{current_password, new_password}`. Ends every other session. |
| `GET /api/v1/account` | yes | User name, display name, start folder, creation time, the live sessions (ID, browser and system, `local`, `lan` or `tailnet`, times) and the last 8 actions from the audit log. No address and no token. |
| `POST /api/v1/account/profile` | yes, with CSRF | `{display_name?, start_folder?, admin_minutes?}`. `admin_minutes` is 5, 10, 15, 30, 60 or 720 (until sign-out; ADR 0014 A15) and needs the open administration mode. Stored in `auth/profile.json`, apart from the account file so that an older version still starts after a rollback. |
| `POST /api/v1/account/sessions` | yes, with CSRF | `{id}` or `{others: true}`. Signs other browsers out; the own session ends by logout. |
| `GET /api/v1/account/user` | yes | The linked user of the hardware (ADR 0021): `reason` (empty, `broker_unavailable` or `needs_component_set`), `name`, `made`. |
| `POST /api/v1/account/user` | yes, with CSRF | `{action: users, link, create or unlink, name}`. Needs the administration mode. |
| `POST /api/v1/account/keys` | yes, with CSRF | `{action: list, add or remove, key, password, fingerprint, revision}`. Needs the administration mode; the broker asks for the password when the user can become root. Answers with the keys as they are now. |
| `GET /api/v1/device`, `GET /api/v1/metrics`, `GET /api/v1/events` | yes | As before ([`DETECTION.md`](DETECTION.md), [`DASHBOARD.md`](DASHBOARD.md)). GET only, no body. The event stream ends with its session. |
| `GET /healthz` | no | `{"status":"ok","version":"...","pid":n}`, no device data. The installer's health check (it only looks for `"status":"ok"`) and the update helper's. |
| `GET /readyz` | no (loopback only) | `{"status":"ok","account_file":bool,"argon2":bool}`, or `503 {"status":"not_ready"}`. The two members are read by the helper's LAN criteria (ADR 0012 N9). See above. |
| `POST /api/v1/admin`, `DELETE /api/v1/admin` | yes, with CSRF | The administration mode (ADR 0014 S3): `{password}` opens it for the time chosen in the profile (15 minutes by default), not extended by use; the broker checks the password (the limiter of the root side: from the 5th wrong one 1 s, doubling to 1 minute); the service also counts the wrong ones per session (lane L4: the 10th in a row ends the session). `DELETE` ends it. The session status carries `admin: {open, remaining_seconds}`. Audit: `admin_opened`, `admin_closed`, `admin_failed` (aggregated), target `admin`. Services, restart, shutdown and the update need it. |
| `GET /api/v1/settings`, `POST /api/v1/settings`, `POST /api/v1/settings/confirm`, `DELETE /api/v1/settings/notice` | yes, with CSRF for the changing ones | The LAN setting (ADR 0012 N8, A5). `GET` shows `lan`, the pending change with its seconds left, the notice of a change that was taken back, and `from_lan`. `POST` takes `{"op":"set_lan","lan":"on"\|"off"}` or `{"op":"new_certificate"}`, and since ONB2 `{"op":"set_hostname","hostname":"<name>"}` (ADR 0012 A7), `confirm` takes `{}`; both need the administration mode. Without a confirmation within 3 minutes the previous value comes back, and at every start a pending change is rolled back before a listener opens. LAN off is refused (409 `path_required`) in a session that came over a LAN listener. A device name is refused with 422 `hostname_invalid`, 409 `update_running`, `hostname_unavailable`, `already_in_state` or `busy`, 429 `rate_limited`, 500 `hostname_failed`; the change ends no session. Audit: `setting_changed`, `setting_confirmed`, `setting_rolled_back`, target `settings` or the setting (`settings/hostname` for the name, never the name itself). |
| `GET /api/v1/host` | yes | The host inventory (ADR 0015 P10 H1, G8.2; [`DETECTION.md`](DETECTION.md#host-inventory-g82)). GET only, no body, read on demand. |
| `GET /api/v1/files`, `GET /api/v1/files/roots`, `POST /api/v1/files/list`, `POST /api/v1/files/view`, `POST /api/v1/files/download`, `GET /api/v1/files/download/<ticket>` | yes; the POST routes with CSRF | Reading files in the fixed folders (ADR 0017, F2). See [Files routes](#files-routes-adr-0017-f2). |
| `GET /api/v1/plugins`, `GET /api/v1/plugins/detail`, `GET /api/v1/plugins/view`, `POST /api/v1/plugins/manage`, `POST /api/v1/plugins/action`; for a plugin's software `GET /api/v1/plugins/object`, `POST /api/v1/plugins/use`, `POST /api/v1/plugins/package`, `GET /api/v1/plugins/operation`, `GET` and `POST /api/v1/plugins/control`; for the card "Fernzugriff" `GET /api/v1/plugins/connectivity` | yes; the POST routes with CSRF | The plugin system (ADR 0015 P6, P7, G8.3; [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md)). See [Plugin routes](#plugin-routes-g83). Without the plugin host every route answers `503 plugins_unavailable`. |
| `GET` and `POST /api/v1/plugins/publish` | yes; the POST with CSRF and the administration mode | Publishing apps (ADR 0030 V7, V8; PUB2, D-C189): the state and the operations of the plugin `publish`, see [Plugin routes](#plugin-routes-g83). |
| `GET /api/v1/about` | yes | Version, commit, build date, architecture, board profile and release key ids (specification 13.1). Since SET1 the settings routes also carry the addresses, the fingerprints and the update notice switch, whose change needs no administration mode: [`UI.md`](UI.md#settings-page-step-set1), D-C119. |
| `GET /api/v1/update`, `GET /api/v1/update/notice`, `POST /api/v1/update/check`, `POST /api/v1/update/apply`, `POST /api/v1/update/discard` | yes; the POST routes with CSRF | The update (ADR 0010 U9, A11; [`ARCHITECTURE.md`](ARCHITECTURE.md), "The update service"). `apply` takes `{version}` and, for the second confirmation of a component update, `components_confirmed`; it needs the administration mode of the session (`403 admin_required`), not a password (since TR1b-1). Audit: `update_started` and `update_finished` with the target `update/<version>` (A6). The notice does not extend the session. |

Only the four account endpoints, the administration route and the three update `POST` routes accept `POST` or `DELETE`; everything else under `/api/v1` is GET only (`405 method_not_allowed` with an `Allow` header). The request bodies of setup, login and password change are limited to 1 KiB (`413 request_too_large`), must be one JSON object with exactly the listed fields (`400 invalid_request`), and are never logged.

Session state (`GET /api/v1/session`, and the answer of setup, login and password change):

```json
{"schema_version":1,"state":"setup_required"}
{"schema_version":1,"state":"login_required"}
{"schema_version":1,"state":"authenticated","username":"admin","csrf_token":"<43 characters>",
 "expires_at":"2026-10-29T00:00:00Z","idle_expires_at":"2026-10-28T13:00:00Z","idle_timeout_seconds":3600}
```

`username`, `csrf_token` and the expiry hints are present only when authenticated. `expires_at` is the absolute end (12 h after login), `idle_expires_at` the end if nothing else happens (1 h after the last ordinary request). Logout answers `{"schema_version":1,"state":"login_required"}`.

Login request and answer, as the browser sends it:

```http
POST /api/v1/session HTTP/1.1
Host: 127.0.0.1:8484
Origin: http://127.0.0.1:8484
Sec-Fetch-Site: same-origin
Content-Type: application/json

{"username":"admin","password":"<password>"}
```

```http
HTTP/1.1 200 OK
Set-Cookie: oarfish_session=<43 characters>; Path=/; HttpOnly; SameSite=Strict
X-Correlation-ID: 3f9c2a7d10b4e865
Cache-Control: no-store
Content-Type: application/json

{"schema_version":1,"state":"authenticated","username":"admin","csrf_token":"<43 characters>", ...}
```

A typed error (specification 8.7, now with the correlation ID; `retry_after_seconds` only on `rate_limited`):

```json
{"error":{"code":"rate_limited","message":"Too many attempts.","recovery":"Wait and try again.",
          "correlation_id":"3f9c2a7d10b4e865","retry_after_seconds":8}}
```

The event stream sends one more event when its session ends (logout, expiry, eviction, a password change in another session) and then closes:

```text
event: session
data: {"schema_version":1,"state":"ended"}
```

## Error codes

| Status | Code | When |
|---|---|---|
| 401 | `setup_required` | No account exists; every route except session status, setup, `/healthz` and the frontend. |
| 401 | `unauthenticated` | No session cookie, an unknown, expired or ended session. A stale cookie is cleared. |
| 401 | `invalid_credentials` | Login: wrong user name **or** wrong password (one code, one message, one amount of work). |
| 403 | `invalid_setup_token` | Setup with a wrong token. |
| 403 | `wrong_password` | Password change with a wrong current password. Not 401, so the UI does not sign out. |
| 409 | `verifier_mismatch` | Opening the administration mode or changing the password with the account's password when the broker's verifier holds another one. Recovery (["Lost password"](#lost-password), the part about the administration mode's own copy): as root, with the service stopped, remove the verifier and the grants; the next opening makes a new verifier. |
| 429 | `open_rate_limited` | Opening the administration mode or changing the password when the broker's window of hash computations is full ([ADR 0011](adr/0011-current.md), section 3a). No `Retry-After`, because the broker gives no wait; try again in a minute. Audit result `open_rate_limited`. |
| 429, 502, 503 | `rate_limited`, `internal`, `unavailable` | A password change that the broker did not take; the account is unchanged. |
| 400 | `username_invalid`, `password_too_short`, `password_too_long`, `password_too_common`, `password_invalid` | A rule is broken ([rules](#password-and-user-name-rules)). In setup only after the token was right. |
| 400 | `invalid_request` | Not one JSON object with exactly the known fields. |
| 413 | `request_too_large` | Body above 1 KiB. |
| 409 | `setup_not_available` | Setup although an account exists. |
| 429 | `rate_limited` | A lane refused the attempt before any hash ([rate limit](#rate-limit)); `Retry-After` and `retry_after_seconds`. |
| 403 | `host_rejected` | The Host header is not one of the device's own names (any path). The answer names the address of the listener only (on loopback `http://127.0.0.1:8484`, never a LAN address); a page load gets a small fixed page in German or English instead of JSON. Recorded with the fixed target of the route, `-` for another path. |
| 403 | `origin_rejected` | A state-changing request without `Sec-Fetch-Site: same-origin` or without a matching `Origin`. |
| 415 | `unsupported_media_type` | A state-changing request that is not `Content-Type: application/json`. |
| 403 | `csrf_failed` | A state-changing request with a session but without the right `X-Oarfish-CSRF`. |
| 405 | `method_not_allowed` | A method the route does not take. |
| 400 | `request_body_not_allowed` | A body on a GET route. |
| 404 | `not_found` | Unknown `/api/` path. |
| 503 | `account_unavailable` | The account file could not be written, or the hash failed. |
| 503 | `auth_unavailable` | A build without access control (tests only). |

The order of the checks for a request: Host, route, method, then for state-changing methods Origin / `Sec-Fetch-Site` and Content-Type, then setup mode, then the session, then the CSRF token, then the body.

## Sessions and cookie

- **In memory only** (E2, spec 8.8). The 256-bit token is random (`crypto/rand`); the store keys sessions by its SHA-256 and never holds the token itself. A memory dump does not give a usable cookie.
- **Lifetimes.** Idle timeout 1 hour, absolute lifetime 12 hours, at most 8 sessions; the ninth login evicts the oldest. Only ordinary requests count as activity; the event stream and the session status request do not.
- **Expiry** is checked at every access. A sweeper timer, armed for the earliest deadline and only while at least one session exists, ends expired sessions on time, so their event streams close without waiting for a request. With no session there is no timer (idle CPU budget, ORB-NFR-003).
- **Ending a session** (logout, expiry, eviction, a password change in another session) cancels its context: its event streams send the `session` event and close at once. The sampler stops when the last stream ends.
- **Cookie.** Name `oarfish_session`, `HttpOnly`, `SameSite=Strict`, `Path=/`, no `Domain`, no `Max-Age` or `Expires` (a browser session cookie; the server enforces the lifetimes). On a TLS connection (`r.TLS != nil`, only in tests today) the name is `__Host-oarfish_session` and the cookie is `Secure`. `Secure` is never derived from `X-Forwarded-Proto` or any other header. Safari's handling of `Secure` cookies on `http://127.0.0.1` is the reason for this rule and stays a design-review assumption: it was not tried with a `Secure` cookie. What was seen in Safari, Chrome and Firefox over `http://127.0.0.1` is the cookie without `Secure`, with the attributes above ([results](#results-on-the-reference-device-v010-alpha6)).
- **The UI** keeps the CSRF token in a module variable of `frontend/src/lib/session.ts`, never in `localStorage`, `sessionStorage`, a readable cookie, the address or a log. Any 401 `unauthenticated`, the stream's `session` event, or a refused stream whose session is gone takes the UI back to the login page with "Die Sitzung ist beendet."; it does not reconnect in a loop ([`UI.md`](UI.md#access-states-gate-g51)).

## CSRF, origin and Host

Every request: the host part of `Host` (port ignored, so `ssh -L 9000:127.0.0.1:8484` works) must be `localhost`, a literal loopback address (`127.0.0.1`, `[::1]`, the rest of `127.0.0.0/8`) or a name from the allow-list (`server.WithAllowedHosts`, empty in G5.1, for D-D10; D-C50). Otherwise `403 host_rejected`. This stops DNS rebinding. Note that the listen guard still refuses `localhost` as a *listen* address (D-C29); the Host check is about what the browser sends.

Every state-changing method (anything but `GET`, `HEAD`, `OPTIONS`) passes three layers (E3):

1. **Origin.** If `Sec-Fetch-Site` is sent, it must be `same-origin`. Otherwise `Origin` must be sent, equal the scheme of the listener (`http` on loopback, `https` on a LAN listener) plus the `Host` header, port included (ADR 0009 A8). If both are sent, both must pass. Neither header: refused. `403 origin_rejected`.
2. **Content type** `application/json` (parameters such as `charset` are allowed), so a cross-site HTML form cannot make a valid request. `415 unsupported_media_type`.
3. **CSRF token** for requests with a session (logout, password change): `X-Oarfish-CSRF` must equal the session's token, compared in constant time. `403 csrf_failed`. Login and setup have no session yet; they get the Host, Origin and Content-Type checks and the `SameSite=Strict` cookie.

The CSRF token is created with the session and returned by login, setup and `GET /api/v1/session`. Cross-origin pages cannot read those answers (same-origin policy, and DNS rebinding is stopped by the Host check).

## Rate limit

Lanes instead of one queue (ADR 0012 N6, TR1c-2; they replace the one global limiter of E6). A failure in one lane never delays another. Every check happens **before** any hash, and a refused attempt changes nothing, so it is refused even with the right password. State is in memory; a restart clears it.

| Lane | Who | Rule |
|---|---|---|
| L1 known browser | a sign-in with a valid device cookie | per cookie: from the 5th consecutive failure 1 s, doubling to 15 min; 5 attempts per minute; 20 consecutive failures send the cookie to L2 |
| L2 unknown source | a sign-in from the LAN without one | per source (IPv4 address, IPv6 /64): same backoff. All of L2 together: 10 attempts per minute, 60 failures per hour; at most 256 sources remembered, the oldest dropped |
| L3 loopback | a sign-in on the loopback listener without a device cookie | one source of its own: same backoff, 10 attempts per minute; not counted in L2 |
| L4 signed-in | password of the administration mode, password change, every other confirmation | per session: from the 5th consecutive failure 1 s, doubling to 1 min; the **10th consecutive failure ends the session** (`401 unauthenticated`, cookie cleared) |
| L5 setup | the setup token | per source 10 per minute, no backoff; the token is compared before any hash |

- **Source.** On a LAN listener the remote address of the connection (never a header such as `X-Forwarded-For`); a request on the loopback listener is L3 (or L1 with a valid cookie).
- **One hash at a time**, in the order L4, L1, L3, L2 (setup last), so an owner waits for at most one foreign hash.
- **Device cookie.** `__Host-oarfish_device` on LAN, `oarfish_device` on loopback: a random 128-bit id, a dot and the HMAC-SHA-256 of the id (hex) under the key in `auth/device-key` (0600, written once; a missing or malformed file gets a new key). `Max-Age` 180 days, renewed at every successful sign-in and after the setup; `HttpOnly`, `SameSite=Strict`, `Path=/`, `Secure` on LAN. It proves only "this browser signed in here before" and grants nothing but the lane. A password change replaces the key and so voids every device cookie. A forged or truncated cookie is no cookie (constant-time compare).
- **What the person sees.** `429 rate_limited` with the wait in seconds; the text never says which lane.
- A successful sign-in resets the consecutive count of its lane. There is no hard lockout: the longest wait is 15 minutes (L1 to L3), one hour in L2 when its hourly cap is reached, 1 minute in L4.

A wrong user name and a wrong password give the same answer after the same work: for an unknown user the hash is computed against a fixed dummy hash with the current parameters.

## Password and user name rules

- **User name:** 1 to 32 characters from `a-z`, `0-9`, `.`, `_`, `-`.
- **Password:** 12 to 128 Unicode code points, no composition rules, valid UTF-8 without NUL, and not on a short list of common passwords (compared without case). The UI checks length and the repetition before sending; the server checks everything again.
- **The list** (`backend/internal/auth/common_passwords.txt`, 400 entries) was written for this project: keyboard rows, digit runs, "password"/"passwort"/"kennwort" and default device and distribution words (`raspberry`, `ubuntu`, `admin`, `changeme`, ...) with common suffixes, every entry lower case and 12 to 128 characters long. It is Apache-2.0 like the rest of the repository; no third-party list ships. A filtered public list (SecLists, MIT) was considered and not used, because its longer entries include strings that look like personal names and handles.
- **Body limit 1 KiB.** A password of 128 four-byte characters (512 bytes) still fits a login or setup body; a password change from one such password to another does not (two passwords above 1 KiB) and gets `413`.

## Files and modes

Everything the service writes is below its state directory (D-C47), because `ProtectSystem=strict` makes `/etc` read-only for it. `/etc/oarfish/secrets/` stays for operator-provided, read-only secrets.

| Path | Mode | Content |
|---|---|---|
| `/var/lib/oarfish/` | 0700 (`StateDirectoryMode=0700`; the installer creates it as 0750 and systemd sets the unit's mode when the service starts; seen as 0700 on the reference device after the update from `v0.1.0-alpha.5`, D-D11 is closed) | state directory, owner `oarfish` |
| `/var/lib/oarfish/auth/` | 0700 | created at every start if missing |
| `/var/lib/oarfish/auth/account.json` | 0600 | `{"schema_version":1,"username":...,"password_hash":"$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>","created_at":...}`; written atomically (temporary file in the same directory, `fsync`, rename, `fsync` of the directory) |
| `/var/lib/oarfish/auth/mfa.json` | 0600 | Only while the second factor is on: the TOTP secret (readable, it has to be), SHA-256 of the unused recovery codes, the last accepted time step (ADR 0024 T6). Removed when the factor is switched off and when a new account is set up. |
| `/var/lib/oarfish/auth/device-key` | 0600 | 64 hex digits, the HMAC key of the device cookie; written atomically, replaced by a password change |
| `/var/lib/oarfish/setup-token` | 0600 | only while no account exists |
| `/var/lib/oarfish/audit/` | 0700 | |
| `/var/lib/oarfish/audit/audit.jsonl` and `.1` to `.3` | 0600 | the audit file and its rotations |

At start every one of these that exists is checked (ORB-SEC-005): a directory or file of the service user that is more open is set to 0700 / 0600; one that belongs to another user, a symbolic link, or a file where a directory belongs (or the other way round) stops the start with a message naming the path. The writability check of the state directory uses `access(2)` and writes nothing.

## Audit file

`/var/lib/oarfish/audit/audit.jsonl`, one JSON object per line, fixed fields only (ORB-SEC-006, E7):

```json
{"time":"2026-10-28T12:00:00Z","user":"admin","plugin":"","action":"login_succeeded","target":"session","result":"success","correlation_id":"3f9c2a7d10b4e865","count":1}
{"time":"2026-10-28T12:03:10Z","user":"-","plugin":"","action":"login_failed","target":"session","result":"invalid_credentials","correlation_id":"8e1d04b9c2a5f377","count":6}
```

| Field | Values |
|---|---|
| `time` | UTC, RFC 3339, seconds; for an aggregated entry the time of its first event |
| `user` | the account name, or `-`. A failed login or a rejected request is always `-`, never the name that was typed (people type their password into the user name field). |
| `plugin` | empty in the core |
| `action` | `setup_completed`, `login_succeeded`, `login_failed`, `logout`, `password_changed`, `password_change_failed`, `profile_changed`, `session_ended`, `request_rejected` (and the later actions of ADR 0009 A6, A7, A11, A13) |
| `target` | `setup`, `session`, `account/password`, `account`, `device`, `metrics`, `events`, `update`, `services`, `power`, `settings`, `about`, `-` (and the patterns of ADR 0009 A6, A7) |
| `result` | `success`, `invalid_credentials`, `invalid_setup_token`, `rate_limited`, `wrong_password`, `policy_rejected`, `error`, `host_rejected`, `origin_rejected`, `csrf_failed` |
| `correlation_id` | the server's ID of the request (of the first request for an aggregated entry) |
| `count` | 1, or the number of events in an aggregated entry |

Every field is checked against its closed set or pattern before it is written; there is no free-form text and no map, so request data cannot reach the file. An event outside the sets is dropped and counted.

- **What is recorded.** Setup, every successful login, every logout, every password change and failed change. Failed logins and failed setup-token attempts (`login_failed`, also when rate limited) and rejected requests (`request_rejected`: Host, Origin or CSRF failures on API routes) are **aggregated**: the first event of a kind opens a one-minute window, and the window is written as one entry with its count. A kind is the combination of action, target and result, all from the closed sets, so at most a few entries per minute exist however many attempts there are. A policy error on the setup form is not recorded (it is a typo, not an attempt).
- **Writing.** Entries are buffered in memory (at most 64 KiB) and written 30 s after the first unwritten entry, before a rotation and when the service stops (`SIGTERM`, `SIGINT`: the audit log is closed after the HTTP server). There is no `fsync` per entry: on a power failure up to 30 s of ordinary entries and up to about 90 s of an aggregated entry (60 s window plus 30 s flush) can be lost (accepted in E7 and D-C52). The flush timer and the aggregation timer exist only while there is something to write.
- **Second ring.** `login_failed` and `request_rejected` (what a client without a session can cause) go to `audit/rejected.jsonl`, 2 files of 256 KiB, so a flood never rotates an administrative action out of `audit.jsonl`. The window of a kind is one minute and grows to 15 minutes after five windows in a row; a quiet window starts it again. No source address and no host name is stored (E7). A refused Host is recorded for every route with its fixed target, `-` for another path.
- **Rotation.** Before a line would make the file larger than 1 MiB, `audit.jsonl` becomes `.1`, `.1` becomes `.2`, `.2` becomes `.3` and the old `.3` is gone: at most 4 files, 4 MiB (ORB-STO-007, 10.5).
- **Failure.** A failed write does not stop the service and does not block a request; it is counted and the journal gets the plain message `audit: writing the audit file failed (N failed writes since start)`, without any entry data.
- **Write load.** Estimate of the ADR (not a measurement): about 200 to 250 bytes per entry; a few logins a day write well below 10 KB per day. Measured on the reference device with the AT-022 method below, over 24 h 41 min without a restart: `audit.jsonl` grew by 344 bytes (two entries). The service's `write_bytes` rose by 8192, two 4 KiB pages, matching two audit flushes ([results](#results-on-the-reference-device-v010-alpha6)). `write_bytes` is therefore no longer 0 at idle as it was before G5.1: every audit flush counts one 4 KiB page, and without events it stays flat (observation 4 in [Open observations](#open-observations-from-the-device-run)).
- **No UI** reads the audit in G5.1. Read it on the device with `sudo cat /var/lib/oarfish/audit/audit.jsonl`.

Request logs: the service writes no per-request log at all. Its journal lines are the start, the setup-mode note with the token file path, audit write failures and shutdown; none contains a body, a cookie, a query string or a secret.

## Password hash and the dependency

- **Argon2id** from `golang.org/x/crypto/argon2` (E1), PHC string `$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>` with a 16-byte random salt and a 32-byte key. The parameters are constants in `backend/internal/auth/password.go`. A stored hash with other parameters verifies and is re-hashed with the current ones at the next login (atomic write).
- **Parser bounds.** The PHC parser accepts exactly the canonical form, version 19, `m <= 64 MiB`, `1 <= t <= 10`, `1 <= p <= 4`, salt 8 to 64 bytes, key 16 to 64 bytes, at most 256 characters; a tampered account file cannot make a login allocate more. It is fuzzed (`FuzzParsePHC`, `make fuzz`, 5 s in CI). The fuzzer found that Go's base64 decoder skips `\r` and `\n` even in strict mode; the parser now accepts only the base64 alphabet, and the input is kept as a seed.
- **One hash at a time** (a gate of size 1 that serves the lanes in their order, `gate.go`); waiting requests are bounded by the lanes. After each hash `runtime/debug.FreeOSMemory()` returns the 19 MiB block to the operating system. Effect measured on a developer Mac (Apple M5, not the target): heap kept by the idle process after the last hash 0.05 MiB with it, 19.26 MiB without; about 33 ms per verification there. The Mac's resident size does not show the release (macOS keeps released pages counted until it needs them: the dev binary went from 13 MB idle to 35 MB after the first hash and stayed there). On Linux Go releases with `MADV_DONTNEED`, so the resident size should fall back; `TestHashMemoryIsReturnedToTheOS` checks that on the Linux CI runner (no race detector) and logs the numbers. First CI run (GitHub-hosted ubuntu-24.04, linux/amd64, not the target): `VmRSS` 5,372 kB before, 6,396 kB after four hashes with the production parameters, `VmHWM` 25,620 kB. This matters for the 35 MB idle budget (ORB-NFR-001). Measured on the reference device (Go benchmark, 10 iterations, production parameters): 442.9 ms per verification with `FreeOSMemory` and 418.4 ms without it. That is below the target of about 500 ms and above the ADR estimate of 100 to 400 ms. Without `FreeOSMemory` the process kept 20.34 MiB after the hash (`VmRSS` 46168 kB); with it, 0 MiB (`VmRSS` 5792 kB afterwards). So the parameters stay, and `FreeOSMemory` is needed for the idle budget. Details in [Results on the reference device](#results-on-the-reference-device-v010-alpha6).
- **The dependency (D-C49).** `golang.org/x/crypto v0.58.0` (released tag) is the first Go module; `golang.org/x/sys v0.49.0` comes with it. Only the package `argon2` is imported. It uses `golang.org/x/crypto/blake2b` (BLAKE2b is part of the Argon2 definition) and, on amd64 only, `golang.org/x/sys/cpu`; the linux/arm64 release binary contains `argon2` and `blake2b` and not `x/sys/cpu`. `TestArchitectureOnlyArgon2FromXCrypto` fails on any other third-party import and walks argon2's own imports in the module cache; CI also lists the non-standard packages of the linux/arm64 build and runs `go mod verify`. No vendoring: `go.sum` pins the module hashes, the release build already uses `GOFLAGS=-mod=readonly`, and the reproducibility check builds twice with the module cache. The licence (BSD 3-Clause, identical for both modules) is in `THIRD_PARTY_NOTICES.txt`, copied from the module's `LICENSE`.

## Measurements and checks on the device

The steps below were run by the owner on the reference device and can be repeated on any other device. Run them on the Raspberry Pi with the G5.1 release installed, one command at a time. `USER` and `DEVICE` are your login and the device's name or address, as in [`INSTALL.md`](INSTALL.md). Do not paste the output of commands that show tokens; the commands below are written so that they do not print them, except the one that reads the setup token for the setup itself. Record device, revision, OS, kernel, release, commit and method with every number (spec 12.4).

### Results on the reference device (v0.1.0-alpha.6)

The owner ran the steps below on 2026-10-31 to 2026-11-02 and reported the results. **The reference device** is one Raspberry Pi Zero 2 W Rev 1.0 with Debian 13 (trixie) arm64, kernel `6.18.50+rpt-rpi-v8`, service version `0.1.0-alpha.6` (release commit in [`INSTALL.md`](INSTALL.md#access-control-and-audit-v010-alpha6)). Its support status is Compatible. These are single readings of one device, one image and one moment each; they are not a budget test and not a statement about other boards, other images or other versions. No host or user names, addresses, serial numbers or MAC addresses are recorded.

**Upgrade and setup mode (step 1).** In-place upgrade from `v0.1.0-alpha.5` with the release's own `install.sh`: the service starts in setup mode, the session state is `setup_required`, `/api/v1/device` answers `401`, `/healthz` answers `ok`.

**File modes (step 2, D-D11).** `/var/lib/oarfish`, `auth/` and `audit/` are 0700; `account.json`, `audit.jsonl` and `setup-token` are 0600; the owner is the service user. The state directory is 0700 after the update, so the installer needs no change (D-D11 is closed).

**Setup and lost password (steps 4 and 10).** Setup with the token works, and the token file is removed after the setup. Lost-password recovery as documented works: stop, remove `account.json`, start gives `setup_required`; a new token is written with mode 0600; the audit file is kept; setup again works.

**Memory (steps 3 and 5).** `VmRSS` and `VmHWM` of the service process, from `/proc/<pid>/status`:

| Moment | `VmRSS` | `VmHWM` |
|---|---|---|
| Idle, after a fresh start | 8784 kB | |
| After the first login | | 29852 kB |
| Home open | 13324 kB | |
| Device page, 1 minute later | 13580 kB | |
| Tab closed, 1 minute later | 12184 kB | |
| Some minutes later | 11180 kB | |
| Later still | 8984 kB | |
| After a restart and several logins, about 25 minutes after the last login | 10976 kB | 31784 kB |
| After 24 h 41 min without a restart | 10960 kB | 30004 kB |

`VmHWM` is the peak and includes the hash. After a login `VmRSS` stays above the fresh idle value for a while and falls back within minutes (observation 3 below).

**Argon2id cost (step 5).** Parameters m = 19 MiB, t = 2, p = 1. Go benchmark on the device, 10 iterations, `make bench-arm64` binary:

| Benchmark | Time per operation | `VmHWM` | `VmRSS` afterwards | Retained |
|---|---|---|---|---|
| `BenchmarkLoginVerify` (with `FreeOSMemory` after the hash) | 442.9 ms | 25020 kB | 5792 kB | 0 MiB |
| `BenchmarkLoginVerifyWithoutFreeOSMemory` | 418.4 ms | 46168 kB | 46168 kB | 20.34 MiB |

The first line also allocated 19.9 MB per operation. So the hash is below the target of about 500 ms and above the ADR estimate of 100 to 400 ms. The parameters stay (ADR 0009, amendment A5). `FreeOSMemory` is needed for the 35 MB idle budget: without it the process keeps the 19 MiB block.

**Idle CPU (step 11).** 15 ticks of 30000 in 300 s (0.05 percent of one core), no tab open, one session still existing.

**Cookie (step 7).** `oarfish_session` over `http://127.0.0.1` in Safari, Chrome and Firefox: `HttpOnly` set, `Secure` not set, `SameSite=Strict`, `Path=/`, expiry "Session". Identical in all three.

**Behaviour (step 6).**

- Logout shows the login page, also after Back and after a reload.
- A wrong password gives the generic message "Benutzername oder Passwort ist falsch."
- After 10 consecutive failures the answer is "Zu viele Versuche. Warten Sie 31 Sekunden und versuchen Sie es dann erneut." (the backoff after the tenth failure is 32 s). 13 refused attempts appear as one `rate_limited` entry with `count` 13. Login works after the wait.
- A password change with a wrong current password is refused. With the right one it ends all other sessions and keeps the own session. The new password survives a restart.
- A restart ends all sessions.
- Shutdown takes under one second, and the audit buffer is written at shutdown: a password change followed by a restart 2 s later left the entry in the file.

**Secrets (step 8).** The test-password prefix, a fragment of a session token and hex strings of 32 or more characters were searched in the journal and in the audit file:

| Search | Journal | Audit file |
|---|---|---|
| Test-password prefix | 0 hits | 0 hits |
| Session token fragment | 0 hits | 0 hits |
| Hex strings of 32 or more characters | 7 hits, all 40 characters long, all the commit ID in the start line | no hit reported |

Failed logins record the user as `-`.

**Write load over 24 hours (step 9, AT-022).** Baseline 24 h 41 min before the reading, service not restarted:

| Reading | `write_bytes` of the service | `audit.jsonl` |
|---|---|---|
| Baseline | 12288 | 3247 bytes |
| 24 h 41 min later | 20480 | 3591 bytes |
| Difference | +8192 (two 4 KiB pages, matching two audit flushes) | +344 bytes (two entries) |

The ADR estimate was below 10 KB per day.

### 1. Upgrade from `v0.1.0-alpha.5` and setup mode

Upgrade with the stamped installer of the G5.1 release as for earlier releases ([`INSTALL.md`](INSTALL.md#install)). The final message must name `sudo cat /var/lib/oarfish/setup-token`. Then:

```bash
systemctl status oarfish --no-pager
```

```bash
curl -s http://127.0.0.1:8484/api/v1/session
```

Expected: `{"schema_version":1,"state":"setup_required"}`.

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8484/api/v1/device
```

Expected: `401`.

```bash
curl -s http://127.0.0.1:8484/healthz
```

Expected: `{"status":"ok"}`.

### 2. File modes

```bash
sudo stat -c '%a %U:%G %n' /var/lib/oarfish /var/lib/oarfish/auth /var/lib/oarfish/audit /var/lib/oarfish/setup-token
```

Expected: `700 oarfish:oarfish` for the three directories and `600 oarfish:oarfish` for `setup-token`. After the setup (step 4):

```bash
sudo stat -c '%a %U:%G %n' /var/lib/oarfish/auth/account.json /var/lib/oarfish/audit/audit.jsonl
```

Expected: `600 oarfish:oarfish` for both (`audit.jsonl` appears at most 30 s after the first audited event). And the token file is gone:

```bash
sudo ls -la /var/lib/oarfish
```

### 3. Idle memory before a login

```bash
grep -E 'VmRSS|VmHWM' /proc/$(systemctl show -p MainPID --value oarfish)/status
```

### 4. Setup in the browser

Open the SSH tunnel on your computer:

```bash
ssh -L 8484:127.0.0.1:8484 USER@DEVICE
```

On the device, read the token (this output is the secret; do not share it):

```bash
sudo cat /var/lib/oarfish/setup-token
```

Open <http://127.0.0.1:8484> on your computer, enter the token, a user name and a password (use a test password you can share in the report, for example a sentinel string such as `Sentinel-Pw-` followed by a few random letters). Expected: the Home page with live values; the user menu shows the user name.

### 5. Memory after a login and the hash cost

```bash
grep -E 'VmRSS|VmHWM' /proc/$(systemctl show -p MainPID --value oarfish)/status
```

Wait about a minute with no browser tab open on Home (close it or switch to the Hardware page), then once more:

```bash
grep -E 'VmRSS|VmHWM' /proc/$(systemctl show -p MainPID --value oarfish)/status
```

`VmHWM` shows the peak including the hash. `VmRSS` stays a few MB above the idle value of step 3 for a while and falls back in steps within minutes (observation 3 below); the hash memory itself is returned at once.

Benchmark (one login-equivalent verification with the production parameters). On your computer, in the repository at the release tag:

```bash
make bench-arm64
```

```bash
scp build/bench/oarfish-auth-bench.test USER@DEVICE:/tmp/oarfish-auth-bench.test
```

On the device:

```bash
/tmp/oarfish-auth-bench.test -test.run '^$' -test.bench '^BenchmarkLoginVerify$' -test.benchtime 10x
```

```bash
/tmp/oarfish-auth-bench.test -test.run '^$' -test.bench '^BenchmarkLoginVerifyWithoutFreeOSMemory$' -test.benchtime 10x
```

```bash
rm /tmp/oarfish-auth-bench.test
```

Report `ns/op` (target below about 500,000,000 ns), `VmHWM-kB`, `VmRSS-kB` and `retained-MiB` of both lines. The binary is not part of any release and is built only on your computer.

### 6. Login, logout, wrong password, rate limit, restart

In the browser through the tunnel:

1. **Logout** with the user menu, "Abmelden". Expected: the login page with "Sie sind abgemeldet."
2. **Wrong password** once. Expected: "Benutzername oder Passwort ist falsch." The same sentence for a wrong user name.
3. **Rate limit**: five wrong passwords in a row, then the right one at once. Expected: from the sixth attempt "Zu viele Versuche. Warten Sie eine Sekunde …" (the wait doubles with every further failure), also for the right password; after the wait the right password works.
4. **Login**, then **password change** on Konto: a wrong current password gives "Das aktuelle Passwort ist falsch."; a correct change gives "Das Passwort ist geändert. Alle anderen Sitzungen sind beendet." A second browser signed in before is sent to the login page.
5. **Session ends at restart**: with Home open, on the device:

```bash
sudo systemctl restart oarfish
```

Expected: the page goes to the login page with "Die Sitzung ist beendet. Melden Sie sich erneut an." and does not reconnect in a loop.

### 7. Cookie behaviour in three browsers

Repeat the login in **Safari, Chrome and Firefox** against `http://127.0.0.1:8484` through the tunnel. Each must stay signed in across page loads (Home, Gerät, Konto). In the developer tools, the cookie `oarfish_session` must show HttpOnly, SameSite Strict, Path `/`, no Secure, and "Session" as expiry. Report per browser whether login worked and the attributes shown. This checks the design-review assumption about `Secure` cookies on `http://127.0.0.1` (E3).

### 8. No secret in the audit file or the journal

With the test password of step 4 (replace `SENTINEL` by it):

```bash
sudo grep -c 'SENTINEL' /var/lib/oarfish/audit/audit.jsonl
```

```bash
sudo journalctl -u oarfish --no-pager | grep -c 'SENTINEL'
```

Expected: `0` for both (grep prints 0 and exits with status 1). Also check that no token is in the journal (a 32 or more character hex string):

```bash
sudo journalctl -u oarfish --no-pager | grep -cE '[0-9a-f]{32}'
```

Expected: `0` hits for the first two. The third search finds the commit ID of the release, which the service prints in its start line (40 characters); every other hit would need a look. To see what was audited:

```bash
sudo cat /var/lib/oarfish/audit/audit.jsonl
```

Expected: `setup_completed`, `login_succeeded`, `logout`, `login_failed` with `"user":"-"` and a `count`, `password_change_failed`, `password_changed`. No line contains a password or token.

### 9. Write load over 24 hours (AT-022, E7)

Right after a restart (so the counter starts at 0), and again after 24 hours of normal use (a few logins):

```bash
sudo grep write_bytes /proc/$(systemctl show -p MainPID --value oarfish)/io
```

```bash
sudo ls -l /var/lib/oarfish/audit
```

Report both readings and the time between them. The estimate is below 10 KB per day. `write_bytes` is not 0 at idle any more: each audit flush counts one 4 KiB page, and without events it stays flat.

### 10. Lost-password recovery

Follow [Lost password](#lost-password). Expected: after the start the GUI shows the setup page again, a new token is in `/var/lib/oarfish/setup-token`, and `audit.jsonl` is still there.

### 11. Idle CPU (unchanged budget)

With no browser tab open and nobody signed in for at least an hour (no session, so no sweeper timer), the method of [`DASHBOARD.md`](DASHBOARD.md#checking-a-device-acceptance-by-hand) (five minutes of CPU ticks) should still show almost 0 ticks.

## Observations on the reference device (TR1d-4)

**Observed on one device, not Verified**, class D (the production release `v0.1.0-alpha.18` with its published `install.sh`), 2026-12-04, Raspberry Pi Zero 2 W, Raspberry Pi OS (Debian 13, arm64, kernel 6.18.50+rpt-rpi-v8, systemd 257), one image. The support status stays Compatible. The installer and LAN results are in [`INSTALL.md`](INSTALL.md#results-on-the-reference-device-tr1d-4).

- **Lanes.** From one computer without a device cookie: five wrong passwords answered 401, then 429 with 1 s; after three more admitted failures 429 with 8 s. During that block the right password with the device cookie signed in (200, 638 ms) and without it got 429. The caps of all of L2 together were not reached with one source.
- **Hash order.** A sign-in with a device cookie took 470 ms alone and 720 ms while wrong passwords were being hashed: it waited less than one hash. Of ten simultaneous requests only four got through the four handshake places; the other six were closed before TLS.
- **Second audit ring.** Four failures appeared as one `login_failed` entry with `count` 4 after the window; `rejected.jsonl` grew from 682 to 857 bytes. A larger flood was not measured.
- **Administration mode.** The first opening enrolled the verifier (`root` 0600). The broker's peak memory was 24.7 MB (4.6 MB freshly started); one opening at the broker took 456 ms. The grant file (`root` 0600) outlived the broker's exit and was gone after closing. The update helper accepted a live grant (`activate` then answered `not_found`, nothing being staged) and refused a closed, unknown or missing one with `admin_required`.
- **Workers.** `worker.probe` started its unit through `systemd-run` from the broker's sandbox and succeeded through `components/active`; request file `root` 0600, result file `root:oarfish` 0640. A worker outliving the broker was not observed (the probe ends too fast).
- **Sandbox.** `ReadOnlyPaths=/run` is set for the service, the broker and the helper, and each worked; in the service's mount namespace `/run` was read-only and `/run/oarfish` writable. `systemd-analyze security`: service 1.7, broker 0.9, helper 1.7, recover 1.7.
- **Password change with the broker stopped (M3).** 503 `unavailable`; account file and verifier unchanged; the old password then signed in and opened the administration mode.
- **Open:** whether a browser stops sending the device cookie after a certificate change; the cookie in Chrome and Firefox.
- **Failure found, fixed in TR1-FIX3, not yet observed on the device:** the audit entry of a rollback at start was dropped ([details](INSTALL.md#results-on-the-reference-device-tr1d-4)).

## Verification status

**Verified by tests (no network, no root, no hardware):** everything in the table below. Backend: Go tests with `-race`, a fake clock for every timer (sessions, limiter, audit), synthetic credentials, temporary state directories, `httptest` servers (also TLS). Process level: the real binary started by the test with a temporary `STATE_DIRECTORY`, set up over HTTP, stopped with `SIGTERM`. Frontend: jsdom with a fake `fetch` and `EventSource`. CI also runs the release binary under qemu-user (smoke test: setup mode, 401 without a session, the token not in the log) and the installer in arm64 Debian 12 and Ubuntu 24.04 containers (modes of `setup-token`, `auth/` and `audit/`, 401 without an account, the installer's hint).

**Measured on the reference device with `v0.1.0-alpha.6`** (one Raspberry Pi Zero 2 W Rev 1.0, owner-run, single readings; results and numbers in [Results on the reference device](#results-on-the-reference-device-v010-alpha6)): the in-place update from `v0.1.0-alpha.5` into setup mode, the file modes under the real systemd (D-D11), setup with the token, lost-password recovery, login, logout, wrong password, the rate limit, password change, restart and shutdown behaviour, the cookie attributes in Safari, Chrome and Firefox over `http://127.0.0.1`, the Argon2id cost, memory before and after logins and after 24 h 41 min, idle CPU, the search for secrets in the journal and the audit file, and the audit write load over 24 h 41 min. This was the evidence for the owner's review; the owner decided on 2026-11-02 that Gate G5.1 passes. The measurements do not change the support status: the reference device stays Compatible.

**Not verified:**

- **Screen reader and keyboard use** of the new pages (Einrichten, Anmelden, Konto).
- **Ubuntu** (Server LTS, or any other OS image), **other boards** and **other Raspberry Pi models**.
- **The UI changes of the later UI task** (the known-gaps task) in a real browser or on the device.
- **Four simultaneous clients.**
- **Behaviour over many days.** The longest reading is 24 h 41 min. The audit file on the device was about 3.6 KB at the last reading, so the rotation at 1 MiB was never reached on a real card.
- **The OWASP parameter recommendation** (m = 19 MiB, t = 2, p = 1) was not re-read; it is a design-review assumption of E1. The device run shows the cost of these parameters, not that they match the recommendation.
- **Safari with a `Secure` cookie on `http://127.0.0.1`**, the reason for the cookie rule, was not tried (only the cookie without `Secure` was seen).
- **TLS** exists only in tests (D-D10).
- **The cause of one missing audit entry** (observation 1 under [Open observations](#open-observations-from-the-device-run)).

## Requirement to test

`TestAuthTraceabilityTableIsComplete` parses this table: every requirement in scope must be listed, and every named Go test or frontend test must exist.

| Requirement | Tests |
|---|---|
| ORB-ONB-002 first start creates a local administrator; no normal access without it | `TestSetupModeBlocksEverythingElse`, `TestSetupNeedsTheToken`, `TestSetupTokenLifecycle`, `TestMainSetupThenSIGTERMFlushesTheAudit`, `Auth.test.ts "names the command for the token and has accessible fields"`, `Auth.test.ts "shows the server answer for a wrong token, then sets up and opens the app"`, `Auth.test.ts "shows nothing of the dashboard before the session state is known"` |
| ORB-AUTH-001 login, logout and password change | `TestLoginLogoutAndPasswordChange`, `TestChangePassword`, `TestHashRoundTrip`, `TestLoginUpgradesAnOldHash`, `Auth.test.ts "has a user menu with the account page and Abmelden, and logs out"`, `Auth.test.ts "changes the password on the account page"`, `Auth.test.ts "signs in, keeps the token out of browser storage"` |
| ORB-AUTH-002 server-side invalidatable sessions, secure cookies, sensible lifetime | `TestSessionIdleTimeout`, `TestSessionAbsoluteTimeout`, `TestSessionSweeperEndsExpiredSessionsAndOnlyRunsWhileSessionsExist`, `TestSessionEvictionAtNine`, `TestSessionTokenIsNotStoredRaw`, `TestDeleteAndDeleteOthersCloseSessions`, `TestRestartEndsAllSessions`, `TestSessionCookieAttributesPlainHTTP`, `TestSessionCookieAttributesTLS`, `TestSessionStatusAndIdleExtension`, `TestEveryAPIRouteNeedsASession`, `TestEventStreamEndsWithItsSession`, `TestEventStreamDoesNotExtendTheSession`, `Auth.test.ts "returns to the login page with"`, `Auth.test.ts "returns to the login page when the server ends the stream with the session event"`, `stream.test.ts "stops for good and reports it when the server ends the stream with the session event"` |
| ORB-AUTH-003 rate-limited login | `TestBackoffTable`, `TestL2PerSource`, `TestL2GlobalCaps`, `TestL1KnownBrowser`, `TestL3Loopback`, `TestLanesDoNotDelayEachOther`, `TestL4SessionEndsAtTheTenthFailure`, `TestL5SetupPerSource`, `TestHashWaitingOrder`, `TestLoginRateLimitRefusesEvenTheRightPassword`, `TestSetupTokenAttemptsAreRateLimited`, `TestLoginRateLimitOverHTTP`, `Auth.test.ts "shows the wait time when rate limited"` |
| ORB-SEC-004 CSRF and origin protection | `TestStateChangingRequestsMatrix`, `TestHostHeaderGuard`, `TestAuthRequestBodies`, `session.test.ts "sends JSON and the CSRF header with every state-changing request"` |
| ORB-SEC-005 restrictive file modes | `TestAccountFileModesAndContent`, `TestStartTightensTooOpenModes`, `TestForeignOwnerIsRefused`, `TestModesAreTightenedAndCreatedRestrictive`, `TestSymlinksAreRefused`, `TestOpenTightensExistingFiles`, `TestCorruptAccountFileRefusesToStart`, `TestMissingOrReadOnlyStateDirectoryRefusesToStart`, `TestMainRefusesToStartWithoutAStateDirectory`, `TestMainRefusesACorruptAccountFile` |
| ORB-SEC-006 administrative actions audited with time, user, plugin, action, target, result, correlation ID | `TestEntryHasTheFixedFields`, `TestAccountEventsAreAudited`, `TestFailedLoginsAndRejectionsAreAggregated`, `TestCorrelationIDAndNoStore`, `TestAuditDurabilityManyWritersAcrossRotation`, `TestAuditDurabilityCloseRunsConcurrently`, `TestAuditDurabilityEventRightBeforeClose`, `TestAuditDurabilityEventWhileFlushIsWriting`, `TestAuditDurabilityCloseWhileFlushIsWriting`, `TestAuditDurabilityRestartLikeSequence` |
| ORB-SEC-007 no secrets in audit and logs | `TestRedactionOfSecrets`, `TestInvalidEventsAreDropped`, `TestFailedWriteIsCountedAndReportedWithoutData`, `TestMainSetupThenSIGTERMFlushesTheAudit`, `TestCorruptAccountFileRefusesToStart` |
| AT-023 secrets not in UI, browser storage, journal or logs | `TestRedactionOfSecrets`, `TestMainSetupThenSIGTERMFlushesTheAudit`, `Auth.test.ts "signs in, keeps the token out of browser storage and the address"`, `session.test.ts "reads the session state and keeps the CSRF token in memory only"` |
| ORB-NFR-009 minimal microSD write load | `TestFlushTiming`, `TestRotationAndCap`, `TestCloseWritesEverything`, `TestSessionSweeperEndsExpiredSessionsAndOnlyRunsWhileSessionsExist`, `TestRestartEndsAllSessions`, `TestCheckWritableDir`, `TestAuditDurabilityManyWritersAcrossRotation`, `TestAuditDurabilityCloseRunsConcurrently`, `TestAuditDurabilityEventRightBeforeClose`, `TestAuditDurabilityEventWhileFlushIsWriting`, `TestAuditDurabilityCloseWhileFlushIsWriting`, `TestAuditDurabilityRestartLikeSequence` |
| ORB-STO-007 own logs rotated and bounded | `TestRotationAndCap`, `TestFailedLoginsAndRejectionsAreAggregated` |
| ORB-NFR-013 atomic writes | `TestWriteAtomic`, `TestAccountFileModesAndContent` |
| ORB-SEC-010, ORB-ONB-003, D-C48 loopback only | `TestValidateListen`, `TestValidateListenMessageNamesTheOpenDesign`, `TestMainRefusesANonLoopbackListenAddress` |
| E1 Argon2id parameters, parser bounds, one hash at a time, memory returned | `TestProductionParametersAreTheADRValues`, `TestParsePHCRejectsMalformedAndOutOfBoundsHashes`, `FuzzParsePHC`, `TestVerifyReportsAnOldParameterSet`, `TestHasherRunsOneHashAtATime`, `TestHasherReturnsMemoryAfterEveryHash`, `TestHashMemoryIsReturnedToTheOS`, `TestArchitectureOnlyArgon2FromXCrypto` |
| E4 password and user name rules | `TestUsernamePolicy`, `TestPasswordPolicy`, `TestCommonPasswordListIsSmallAndWellFormed`, `Auth.test.ts "checks the rules before sending and names the broken one"`, `session.test.ts "counts password length in code points, as the server does"` |
| E6 same answer and work for a wrong user name and a wrong password | `TestLoginFailuresLookTheSame`, `TestDummyHashHasTheCurrentCost`, `Auth.test.ts "gives the same sentence for a wrong user name and a wrong password"` |
| Layering: auth and audit below the server, no program | `TestArchitectureAuthAndAuditAreBelowTheServer`, `TestArchitectureNoProductCodeRunsAProgram`, `TestArchitectureTestHelpersAreOnlyImportedByTests` |

## Amendments to ADR 0009 and open points

The project owner confirmed four deviations of the implementation from ADR 0009. They are recorded as decisions D-C49 to D-C52 in `docs/DECISIONS.md` and as amendments A1 to A4 in the ADR, whose original decisions stay as written. Amendment A5 records the confirmation of the hash parameters on the reference device. The former open point D-D11 is closed; four observations from the device run are open (below).

- **Third-party code in the binary (D-C49, ADR 0009 A1).** E1 said that only `argon2` and `x/sys/cpu` are used. The rule is now `golang.org/x/crypto/argon2` and what argon2 itself needs: `golang.org/x/crypto/blake2b` and, on amd64 only, `golang.org/x/sys/cpu`. The check allows exactly that closure.
- **Host check (D-C50, ADR 0009 A2).** E3 names `127.0.0.1`, `[::1]` and `localhost`. The check accepts `localhost`, every literal loopback address (`127.0.0.0/8` and `[::1]`) and the allow-list, which is empty in G5.1. This matches the listen guard (D-C29), and a literal loopback address cannot be rebound.
- **The password change goes through the limiter (D-C51, ADR 0009 A3; lane L4 since TR1c-2).** The current-password check of a password change costs a hash, so it is counted like every other password check of a signed-in session, per session (ADR 0012 N6).
- **Aggregation key (D-C52, ADR 0009 A4).** The one-minute aggregation is kept per kind (action, target, result), so a minute with both wrong passwords and rate-limited attempts gives two entries. The accepted loss on a power failure is up to 30 s for ordinary entries and up to about 90 s for an aggregated one.
- **The state directory mode (D-D11, closed).** The installer still creates `/var/lib/oarfish` as 0750; `StateDirectoryMode=0700` in the unit decides the mode at every service start under a real systemd. On the reference device the directory was 0700 after the update from `v0.1.0-alpha.5` (step 2), so the installer needs no change.
- **Hash parameters (ADR 0009, A5).** The parameters m = 19 MiB, t = 2, p = 1 were run on the reference device: 442.9 ms per verification (418.4 ms without `FreeOSMemory`). That is below the target of about 500 ms and above the ADR estimate of 100 to 400 ms, so the parameters stay.

### Open observations from the device run

Four observations from the run on the reference device are open. None is a decision.

1. **One audit entry is unexplained.** On one evening a second successful password change is missing from `audit.jsonl` although the new password was accepted afterwards. No audit warning is in the journal. The file at that time had exactly the 11 lines written by the 30 s flush. A later repeat of the same scenario (a password change, a restart 2 s later) wrote the entry. The case was not reproduced and the cause is unknown. The first attempt to find a cause is the audit durability test (`backend/internal/audit/durability_test.go`, listed under ORB-SEC-006 and ORB-NFR-009): it records many events from several goroutines while timer flushes fire, a flush is writing, the files rotate and `Close` runs, and checks that every recorded event is in the files exactly once. It covers the audit package, not the server's calls into it, and a passing test does not explain the missing entry.
2. **The audit file is not strictly in time order.** Aggregated entries are written when their one-minute window closes, and carry the time of their first event. A `login_failed` entry with an earlier time can therefore follow a later `login_succeeded` (seen twice on the reference device). This follows from D-C52. Read the audit by the `time` field, not by line position.
3. **Resident memory falls back within minutes after a login.** After a login `VmRSS` stays 2 to 3 MB above the fresh idle value of 8784 kB for a while and falls back in steps over minutes (13324 kB with Home open, 12184 kB one minute after closing the tab, 11180 kB some minutes later, 8984 kB later still). It does not return to the idle value at once, and it was 10976 kB about 25 minutes after the last login of a series of logins and 10960 kB after 24 h 41 min.
4. **`write_bytes` of the service is no longer 0 at idle.** Since G5.1 every audit flush counts one 4 KiB page in `write_bytes`; without events it stays flat. Measured: +8192 (two pages) for two flushes in 24 h 41 min. An upper bound **by calculation only, not measured**: at most one flush per 30 s while events keep coming, that is at most 2880 flushes and 11.25 MiB of `write_bytes` per day under a continuous stream of events.

## Files routes (ADR 0017, F2)

All need the session; reading does not need the administration mode (D-C136). The POST routes check Host, Origin, `Content-Type` and the CSRF header like every state-changing request. A path is only ever in a request body of at most 4 KiB. No name and no path is in the audit: its target is `files/<root>`, or `files` for an unknown root.

| Route | Body | Answer | Audit action |
|---|---|---|---|
| `GET /api/v1/files` | none | `available`: whether the root side knows the operations | none |
| `GET /api/v1/files/roots` | none | `roots` | `files_listed`, only when refused |
| `POST /api/v1/files/list` | `{root, path, after, hidden}` | `entries`, `total`, `left_out`, `more` | `files_listed`, aggregated |
| `POST /api/v1/files/view` | `{root, path}` | the text, `text/plain` | `files_viewed`, aggregated |
| `POST /api/v1/files/download` | `{root, path}` | `ticket` (128 bit, 30 s, this session, once) | only when refused |
| `GET /api/v1/files/download/<ticket>` | none | the file, `application/octet-stream`, as an attachment, `nosniff`, `no-store` | `files_downloaded` at the end, with its result |

A transfer ends with the session, with the service, or when the browser takes no data for 10 s. Refusals are `files_*` codes, `busy` (409), `rate_limited` (429), `ticket_invalid` (404) and `unavailable` (503).

## Plugin routes (G8.3)

Every route needs a session; the POST routes need the CSRF header, the same origin and `application/json`, as every other changing route. Every answer is `Cache-Control: no-store` and has `schema_version: 1`. A query takes only the members named below, each once and at most 256 bytes; a body takes only the members named below (manage at most 1 KiB, action at most 20 KiB). Nothing a plugin wrote reaches an error answer.

| Route | What it does |
|---|---|
| `GET /api/v1/plugins[?fresh=1]` | The plugins that fit this device (specification 7.2): `system` (`ok`, `disabled`, `unreachable`, `unknown`), `any_available`, and per plugin `id`, `version`, `name_key`, `summary_key`, `state`, `reason`, `failures`, the `contributions` of an active plugin (without providers) and its locale `texts`. Without `fresh=1` the answer comes from memory; with it the host reads the broker's status and registry, at most every 10 s. The page "Erweiterungen" asks with `fresh=1`, the navigation and the other pages without. |
| `GET /api/v1/plugins/detail?id=` | What the install dialog shows (specification 7.3): publisher, sandbox, `state_max_bytes`, the capabilities with their reason keys and whether granted, packages, host software, host touches, effects, and the `host_facts` the plugin's capabilities and software refs may see, each with its preflight id (ADR 0015 P10 H4 rule 3). `host_read` is `unavailable` when the inventory could not be read: unknown is not absent. `diagnostic` is the answer of the provider contract `diagnostic.probe` of an active plugin that provides it, shown on this entry only (D-C124 item 3), otherwise `null`. `diagnostic_provided` says whether the manifest provides it, so that a `null` of an active plugin reads "Antwortet nicht" (contract C-6). |
| `POST /api/v1/plugins/manage` | `{id, op}`, `op` one of `install`, `approve`, `activate`, `deactivate`, `remove` (removes the plugin and deletes its data), `remove_keep` (removes it and keeps the data), `retry`. Every operation but `retry` goes to the broker and needs the administration mode (`403 admin_required`); `retry` only clears the core's own failure count. Audit, target `plugin/<id>`: `plugin_installed`, `plugin_approved`, `plugin_activated`, `plugin_deactivated`, `plugin_removed`, and for `remove` also `plugin_data_deleted`; the result is the broker's code, or `admin_required`. |
| `GET /api/v1/plugins/view?id=&point=&view=` | One view of an active plugin, with `page`, `object`, `ref`, `cursor` where the point takes them: `read_at`, `stale`, and the checked `elements` (contract C-4). An object action's view is asked with `point=object.action` and `object`, `ref`. |
| `POST /api/v1/plugins/action` | `{id, point, name, object, ref, args}`: only an action the plugin offered in the view the page shows, with its fixed arguments and the form's fields. When the plugin can reach a changing core call, the administration mode is needed and its grant goes with the action; otherwise none is sent. Answer as a view. |
| `GET /api/v1/plugins/connectivity` | The card "Fernzugriff" of the page Netzwerk (contract 11.1, D-C132): per active or failed plugin that provides `network.connectivity`, in plugin id order, `id`, `read` (`ok` or `unavailable`), and with `ok` its `state`, `object_state`, up to 4 `addresses`, `interface`, `network` and `stale`. The list comes from memory; each active provider is asked `state`, which the host keeps for its minimum age. No query member. No audit entry. |

Error codes: `plugin_unknown` (404), `plugins_unavailable` (503), `plugin_inactive` (409), `contribution_unknown` (404), `invalid_request` (400), `plugins_busy` (503, `Retry-After: 5`: two plugins are at work), `rate_limited` (429), `plugin_error` (502: the plugin refused), `plugin_failed` (502: the plugin did not answer as it must; three in 10 minutes set it to failed until "Erneut versuchen"). A failed plugin is audited once per window as `plugin_failed` (aggregated, ADR 0009 A11).

### A plugin's software (G9.1, G9.2)

For a plugin that names software of the device ([ADR 0016](adr/0016-tailscale-plugin.md); the first one is `tailscale`). The routes are the core's: the plugin's process is not asked and learns nothing of them. Every changing one needs the administration mode (`403 admin_required`), and the privilege broker decides again.

| Route | What it does | Audit |
|---|---|---|
| `GET /api/v1/plugins/object?id=` | What the device holds of the software: state, version, preflight id, the package operations offered and the id of a running one | none |
| `POST /api/v1/plugins/use` | `{id, preflight, adopt}`: the confirmation of an installation that Oarfish did not set up; with `adopt` true its takeover | `host_use_confirmed`, target `host/package/<ref>` |
| `GET /api/v1/plugins/containers?id=` | The engines that are there (Podman that Oarfish set up, a Docker that was there before) and their containers, read through the broker (needs `container.read`) | none |
| `POST /api/v1/plugins/containers` | `{id, engine, step, container, preflight}`, `step` one of `start`, `stop`, `restart`, `use` (Docker only, with `preflight`); administration mode, `container.control`. The steps `details` and `logs` (with `lines`, 100 or 500) read one container; administration mode, `container.read` | `container_started`, `container_stopped`, `container_restarted`, `container_failed`; `use`: `host_use_confirmed`; `container_inspected`, `container_log_read` |
| `POST /api/v1/plugins/package` | `{id, action, plan, preflight}`, `action` one of `plan`, `install`, `remove`, `purge`, `memory` (only the plugin Containers: memory limits on after the next restart; complete removal, also of an installation Oarfish did not make). Answers a code and the id of the operation | `tailscale_installed`, `tailscale_removed`, `tailscale_failed`; for the plugin Containers `engine_installed`, `engine_removed`, `engine_failed` (no `purge`) |
| `GET /api/v1/plugins/operation?id=&operation=` | The phase and the result of that operation; `404 operation_not_found` | none; the service records the end itself |
| `GET /api/v1/plugins/control?id=` | The state for the buttons of sign-in and connection, with the login address while a sign-in is open. Does **not** count as activity | `tailscale_connected`, once, when a sign-in or a connect has led to it |
| `GET /api/v1/plugins/publish?id=publish` | The state of publishing (ADR 0030 V7, PUB2): setup, base, user, second factor (on, off, pending), the two components with `running` and `pinned`, the published apps with their class, the followed operation and, once, the provisioning URI of a setup or a switch on. Needs the active plugin `publish` with the granted capability `publish.manage`; reads with the session | none |
| `POST /api/v1/plugins/publish` | `{id, action, …}`, `action` one of `setup`, `add`, `change`, `remove`, `off`, `on`, `unlock`, `update`, `second`, `secondconfirm`. Administration mode and `publish.manage`; the operations that take longer than one request (`setup`, `on`, `unlock`, `update`, `second`, `secondconfirm`) answer `accepted` with the id of the operation and are followed by the service, the others answer inside the request. A refusal answers `409` with the broker's code; a failed change keeps the old state (V11), except the fail-closed rows. No name, password or code is in a record | `publish_setup`, `publish_app_added`, `publish_app_changed`, `publish_app_removed`, `publish_off`, `publish_on`, `publish_unlocked`, `publish_updated`, `publish_second_set`, and `publish_failed` for every refusal and failed end, target `plugin/publish` |
| `POST /api/v1/plugins/control` | `{id, action}`, `action` one of `login_start`, `up`, `down`, `logout` | `tailscale_login_started`, `tailscale_disconnected`, `tailscale_logged_out`, `tailscale_failed` |

A refusal of the root side answers `409` with its code. No audit entry holds the login address, the network's name or an address. The actions are in [ADR 0009](adr/0009-local-access-control-and-audit.md) A13.

