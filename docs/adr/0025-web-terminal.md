# ADR 0025: Web terminal for the linked user of the hardware

- Status: **Proposed** (2026-12-25). Change request: the owner asked for a web terminal in `v0.1.0-alpha.36` and decided E1 to E3 and that the second factor is required (table at the end); the rest is a proposal. Nothing is built, nothing is Verified. **Moved behind the MVP** (D-C162, 2026-12-26): E3 and the section "Placement in alpha.36" no longer apply.
- Rests on [ADR 0014](0014-privileged-system-service.md) (broker, workers, administration mode) and [ADR 0021](0021-hardware-user.md) (the linked user, who can become root).

Every number without a label is a proposal.

## Change

| | Rule |
|---|---|
| Current | A web terminal is an optional expert plugin with its own design and decision, **after the MVP**; no administration task needs it (D-C101 item 1). A shell is never an operation of the catalogue (ADR 0014 S1); there is no generic privileged shell executor |
| Proposed | An optional web terminal in `v0.1.0-alpha.36`: an interactive shell of the **linked** user of the hardware, also one who can use `sudo`. Off by default. Never started as root |
| Unchanged | No administration task needs it (ORB-GEN-001). No command, program, path or user name comes from a request. No shell for plugins or Assist |

## Facts that shape it

- On both reference devices the existing user becomes root without a password (ADR 0021 section 1, device facts). A terminal for that user gives full root access from the browser.
- On the Ubuntu card `sshd` refuses passwords, and a user that Oarfish creates has no password (ADR 0021). A classic SSH sign-in with user and password therefore does not work everywhere without changing `sshd`.

## Decisions (proposed)

**W1. Who.** Only the linked user, checked by the broker at every start. Root and every other user are refused. The user may be able to become root (owner decision, E1). For such a user, in the sense of ADR 0021 section 5, switching on and the terminal page show a plain warning: whoever uses this terminal can get full access to the system.

**W2. How.** No SSH protocol and no change to `sshd`. The broker starts one transient unit with a compiled-in argument list: a fixed program that opens a pseudo terminal and runs `/bin/bash` as the linked user. The unit sets neither `NoNewPrivileges` nor a read-only system, so that `sudo` works as it does over SSH. It is connected to the service by a local stream. The only values that may change during a session are the typed bytes and the window size.

**W3. Sign-in.** Switching the terminal on and opening a session need the administration mode. Opening a session also needs the Oarfish password, checked **by the broker** with the limiter for wrong passwords.

The second factor ([ADR 0024](0024-two-factor-login.md), owner decision) must be on: without it the terminal cannot be switched on or opened, and switching the factor off ends a running session and switches the terminal off. The code is asked at sign-in and checked by the service, not by the broker.

**W4. Off by default.** It appears under "Erweiterungen" and is switched on there, like Files (D-C158). The code is part of the core, because the plugin process model of ADR 0015 (changing user, no rights) does not fit a shell of a real user.

**W5. Limits.** One session on the device. It ends after 15 minutes without input, after 60 minutes at the latest, on sign-out, on switching off and when the page is closed. Ending the unit ends every process started in it. `MemoryMax=512M` (as the class `packages`, so that `sudo apt` fits), `TasksMax=256`, bounded output buffers. A command that must survive the end of a session does not: closing the page during a package installation interrupts it, and the page says so.

**W6. Audit.** Entries for switched on, switched off, opened, closed and refused, with time and Oarfish account. **Never** the typed or printed content, never the Linux user name (ADR 0021).

**W7. Transport and page.** Output as Server-Sent Events, input as `POST` requests with the existing session, Host, Origin and CSRF checks; no new backend dependency. The page draws the terminal with a reviewed library (candidate `@xterm/xterm`), loaded only on this page. The output is untrusted input. No clipboard writes and no links opened by terminal output.

## Effect on security

| Risk | Answer and what remains |
|---|---|
| Stolen session or open administration mode | The password is asked again (W3) |
| Stolen or guessed password | The sign-in needs the second factor (W3) |
| Access from outside | Not planned by the owner except through a private network (Tailscale, later perhaps NetBird; NetBird is not supported by Oarfish today). No port is opened to the internet (ORB-SEC-010) |
| Service taken over, saw the password | The second factor does not help here, the service checks it itself. It can open a shell as the linked user. If that user uses `sudo` without a password, **this is root**, and it can leave something that stays after Oarfish is updated or removed. The same residual risk that ADR 0021 section 5 accepts for adding SSH keys, now also without a key and an SSH connection |
| Root from the terminal | For a user with `sudo`: intended. A `sudo` that asks for a password still asks for it |
| What Oarfish's audit sees | That a session was opened and closed, not what was done as root in it |
| Secrets in logs | No content is recorded |

This is the first operation that hands free input to a process started by the root side. The broker never runs a command as root, but for a user with `sudo` the terminal is, in effect, an unrestricted root shell behind the administration mode and the password. The sentence of ADR 0014 S1 "never in the catalogue: a shell" and the rule "no generic privileged shell executor" get exactly this one exception.

## Effect on the Raspberry Pi Zero 2 W

All values are **estimates**, to be measured on the Pi Zero and the Pi 5 side by side: nothing resident while no session is open; about 5 to 15 MB for the pseudo terminal program and `bash`, more for whatever the person runs, capped by W5 (the cap is about all the memory the Pi Zero has); about 100 KB more compressed page code. Typing delay over SSE and `POST` is the main open point.

## Placement in alpha.36

| Step | Content | Stop |
|---|---|---|
| TERM0 | Spike on both cards: pseudo terminal in a transient unit, the stream to the service, typing delay, memory, clean end of all processes | If one of these fails, the terminal moves to a later release; the kernel update does not wait |
| TERM1 | Broker operation, worker, routes, page, tests (refused users, warning, wrong password, limits, no content in audit) | |
| Release | `v0.1.0-alpha.36` next to kernel and firmware installation (D-C160, pull request #190), in **one** signed component set | |

It adds work to alpha.36, mainly the stream between broker, worker and service, which does not exist yet.

## Documents to change after acceptance

A new decision in `DECISIONS.md` (moves the terminal of D-C101 item 1 before the MVP); specification 4.1, a new section with requirements (ORB-TERM-001 to -006 for W1 to W6), an acceptance test, the exception at the rule against a generic root shell (ORB-SEC-002); ADR 0014 S1 and S3 (pointer); ADR 0009 (audit actions); `ROADMAP.md`.

## Decisions of the owner

| # | Question | Options | Recommendation or decision |
|---|---|---|---|
| E1 | Who may get a terminal? | (a) only an unprivileged user; (b) also a user who can become root, with password and warning | **Decided (2026-12-25): (b)**, by the owner. The author had recommended (a) |
| E2 | Direct shell or real SSH? | (a) direct shell (W2); (b) SSH to the local `sshd`, with a key that Oarfish manages | **Decided (2026-12-25): (a)** |
| E3 | Release | (a) alpha.36, may move if TERM0 fails; (b) a release of its own after alpha.36 | **Decided (2026-12-25): (a)** |

A second factor checked by the broker does not exist yet (ADR 0021 "Later"). When it does, opening a session asks for a code there.
