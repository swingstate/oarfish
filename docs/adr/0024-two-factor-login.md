# ADR 0024: Two-factor login: an optional one-time code (TOTP) on top of the password

- Status: **Accepted** (2026-12-24; the owner decided the scope ([D-C148](../DECISIONS.md)) and merged this document). Built in AUTH2, the clock hint of T11 later; not run on a card, nothing Verified.
- Step: **AUTH2**, planned for `v0.1.0-alpha.34`.
- Rests on [ADR 0009](0009-local-access-control-and-audit.md) (account, sessions, rate limit, audit) and [ADR 0012](0012-lan-access-https.md) (access from the local network).

Every number without a label is a proposal.

## Context

One local administrator account protected by a password (ORB-AUTH-001 to -003). Since TR1 and G9.4 the GUI can be reached from the local network and a tailnet. The owner wants a second factor in the MVP, without an external service or a cloud account.

## Decisions

**T1. Method.** TOTP (RFC 6238): 6 digits, 30 seconds, HMAC-SHA-1 (the value every authenticator app accepts), a window of one step before and after, a secret of 160 random bits. Implemented with the Go standard library; no new backend dependency.

**T2. Opt-in.** Off by default. Not part of the first-start setup. Switched on and off on the account page.

**T3. Enrolment.** The current password, then the page shows a QR code (`otpauth` URI) and the secret as text, then one valid code switches the factor on. An enrolment that is not confirmed within 10 minutes is dropped and stored nowhere. The QR code is drawn in the browser by a small reviewed library that is bundled at build time; the build uses `qrcode-generator` (MIT, no dependencies). The secret is never shown again. Switching on ends every other session.

**T4. Sign-in in two steps.** `POST /api/v1/session` with a correct password answers `mfa_required` and sets a short-lived cookie (5 minutes, one account, one use) that is not a session and opens no other route. `POST /api/v1/session/mfa` with a code or a recovery code creates the session. Wrong codes go through the login rate limiter of ADR 0009. A time step that was accepted once is not accepted again. The probe of the update helper (`{}`, ADR 0012 N9) does not change.

**T5. Recovery codes.** 10 codes of at least 80 random bits, shown once when the factor is switched on, each usable once. Stored only as SHA-256: the codes are random, so a slow password hash adds nothing and would cost seconds on the Pi Zero. A new set can be made with the password and a code; it replaces the old one.

**T6. Storage.** A new file `auth/mfa.json` (0600, owner `oarfish`, written atomically) with the secret, the hashes of the recovery codes and the last accepted time step. The secret has to be readable by the service, so the protection is the file mode, the same trust boundary as the account file. A file that is present but cannot be read or does not validate is never treated as "off": sign-in is refused and the service names the file and the recovery. A setup of a new account removes an old file.

**T7. Lost phone.** First a recovery code. Without one, on the hardware as root: stop the service, remove `auth/mfa.json`, start the service; the account and the password stay. Same pattern as the lost password; no new command-line tool. Who has that access has root already.

**T8. Switching off** needs the current password and a code or a recovery code.

**T9. What does not change.** The administration mode asks for the password only (ADR 0014 S3); the broker, its catalogue and the component set are not touched. The factor protects the sign-in, not a session that exists. A check of the factor by the broker itself (for example before adding an SSH key for a user with `sudo`, discussed in another open proposal) would be its own later step: the secret and the record of used time steps would then move to the root side. AUTH2 keeps both behind one small interface so that this stays possible.

**T10. Audit.** `mfa_enabled`, `mfa_disabled`, `mfa_recovery_codes_replaced`, `mfa_recovery_code_used`, and `mfa_failed` (aggregated like the failed logins). No code and no secret in any entry, log line or error.

**T11. Clock.** A code depends on the time. The Pi Zero 2 W has no battery-backed clock and needs the network time after a start (**Assumption:** the time the system keeps over a restart is close but not always within the window). When a code is wrong and the service can tell that the clock is not synchronised, the sign-in says so. How the unprivileged, sandboxed service reads this is open: the unit sets `ProtectClock=yes`, and Ubuntu 26.04 and Raspberry Pi OS may use different time services. AUTH2 measures it on both cards before building the message. Without a network, the recovery codes and T7 remain.

**T11 as built** (2026-12-27): the service does not read the state of the time service, which `ProtectClock=yes` and the two distributions make unreliable. The page compares the `Date` header of the answer to a wrong code with the clock of the browser and names the difference from 45 seconds on. It needs no unit change and no root operation, and it shows the fault that matters, a clock that is off, also when the hardware believes it is synchronised. Cost: a browser with a wrong clock shows the hint too.

**T12. Trusted browser** (added 2026-12-27 on the owner's decision, D-C165). After a code the person may trust the browser for 30 days, not preselected. A cookie holds a random 256-bit token; `auth/mfa-trusted.json` holds its SHA-256, the browser's name, the day and a hash of the secret and the password hash, so that a new password or a new factor voids it. The password is always asked. The account page lists and removes trusted browsers. Cost: whoever has that browser and the password needs no code for up to 30 days.

## Routes (proposal)

| Route | Session | What it does |
|---|---|---|
| `GET /api/v1/account/mfa` | yes | On or off, number of unused recovery codes. |
| `POST /api/v1/account/mfa/setup` | yes, CSRF | `{password}`: secret and `otpauth` URI for the enrolment. |
| `POST /api/v1/account/mfa/enable` | yes, CSRF | `{code}`: switches on, returns the recovery codes. |
| `POST /api/v1/account/mfa/recovery` | yes, CSRF | `{password, code}`: a new set of recovery codes. |
| `POST /api/v1/account/mfa/disable` | yes, CSRF | `{password, code}`: switches off. |
| `POST /api/v1/session/mfa` | pending cookie | `{code}`: second step of the sign-in. |

## Consequences

- Easier: a stolen or guessed password alone no longer opens the GUI.
- Harder: one more way to lock oneself out (answered by T5 and T7), and a dependency on the clock.
- **After a rollback or a downgrade** to a release without AUTH2, the old service ignores `auth/mfa.json` and asks for the password only, until AUTH2 runs again. The release notes say so.

## Not part of this step

A trust that is extended by use. Passkeys (WebAuthn), codes by SMS or e-mail, a forced second factor, a second factor per action.

## Acceptance

- Tests with the RFC 6238 vectors, the time window, one-time use of a time step and of a recovery code, the rate limit, the file rules of T6, and that no secret or code reaches the audit or the log.
- On both cards: enrol with a phone, sign out and in, use a recovery code, the recovery of T7, and the sign-in shortly after a restart.
