# ADR 0029: Files: shares of its own (SMB) in the home network

- Status: **Proposed** (2026-12-27). The scope, the release and the separate password are decided (D-C172); the mechanism is a proposal until the spike SH0 has run on both boards. Nothing is built and nothing is Verified.
- Changes [ADR 0020](0020-files-network-shares.md) (no server of shares) for the time after the MVP. Rests on [ADR 0014](0014-privileged-system-service.md), [ADR 0015](0015-plugin-system.md), [ADR 0017](0017-files.md) (roots, blocked places, folders of apps) and [ADR 0021](0021-hardware-user.md).

## Context

Files connects shares of other computers. The owner also wants to offer folders of this hardware, first with the Oarfish administrator only, later with users of the system. A file server is the first service besides Oarfish itself and the apps that Oarfish opens in the home network.

## Decisions proposed

### H1. SMB only, with Samba of the distribution

SMB works on macOS, Windows and phones without extra software. NFS has no sign-in with a password and stays out. Samba is installed on a click from the package source of the system, like the other tools of Files, and gets its updates with the system.

### H2. An instance of its own

- Oarfish runs its own unit with its own configuration, password file and state folders. It never reads or writes `/etc/samba` or the password file there.
- The configuration of the package allows guests and shares printers. It is never used. When Oarfish installs the package, the services of the package are kept from starting.
- When another file server is active or holds port 445, Oarfish makes no share and says why. It does not take that server over.
- The unit runs only while there is a share. It has a limited capability set and limited paths; the spike finds the smallest set.

### H3. One access

- The name a person types is the name of the Oarfish account, mapped to a system user of its own without shell, home or password. Samba needs such a user.
- The password is set in the page, is not the Oarfish password (the broker refuses it when it matches its verifier) and has the same length rules. It passes to the worker in the way of ADR 0020 A1, never as a program argument.
- Files a client writes belong to the owner of the shared folder (`force user`), as in Files. A folder of root is refused.
- The list of shares holds a list of accesses with rights, with exactly one entry in stage 1, so that stage 2 needs no new format.
- No guest access. The second factor does not apply: SMB does not know it, and the page says so.

### H4. Which folders

A folder below the roots of Files. Refused: a root itself, a home directory itself, a folder owned by root, blocked places (ADR 0017 F-2), a mounted share of another computer, and app folders except content folders (ADR 0017 A5). Reason for the home directory: whoever writes `.ssh` of a user with `sudo` has root (ADR 0021 section 5).

Hidden entries and links are not served. The root side checks a folder when the share is made and before every start of the server, because it can change in between.

### H5. Network

Port 445 on private addresses of physical interfaces only; no NetBIOS. Three layers: the addresses the server binds, its own allow list, and the address filter of the unit. The tailnet is refused: its switch opens the whole hardware (ADR 0012 A6), so the server has to refuse it itself. SMB 3.1.1 only, signing required, encryption required if the spike shows a usable speed on the Raspberry Pi Zero 2 W; otherwise the owner decides.

### H6. Typed operations

Worker class `fileserver`, capability of the Files plugin `files.serve`, proof: the grant of the administration mode. Names are proposals.

| Operation | Arguments | Risk |
|---|---|---|
| `serve.status` | none | L |
| `serve.add` | name, root, relative path, `read` or `write` | H |
| `serve.change` | id, `read` or `write` | H |
| `serve.remove` | id | M |
| `serve.password_set` | the new password | H |

No request names a user, a file, a program or a line of configuration; the text of the configuration is compiled in and takes checked values only. Switching the Files plugin off stops the server and keeps the list. Backup saves the list, not the password.

### H7. The page

The tab "Freigaben" has two groups, "Von dieser Hardware" and "Von anderen Rechnern". "Freigabe erstellen" opens a small dialog: folder, name, "Nur lesen" (preset) or "Lesen und schreiben". The card shows the address for macOS and Windows to copy.

## Threats

| # | Threat | Control | What stays |
|---|---|---|---|
| H-T1 | A fault in Samba, which runs partly as root | Only while a share exists, home network only, limited unit, updates of the system | An unknown fault |
| H-T2 | The password file is read from the card; its hashes are fast to try | A password of its own, file for root only | The share password can be found, the Oarfish password not |
| H-T3 | Guessing passwords in the home network | Length rule, no guest | Samba has no limit of its own (**Assumption**); the build needs one |
| H-T4 | Malware on a computer encrypts or deletes the files | Read only is the preset, a plain warning for writing | The trash of Files does not catch it |
| H-T5 | A share is used to change keys or settings of apps | H4, checked at the root side | None known |
| H-T6 | A value of a request becomes configuration | Compiled-in text, checked characters, fuzz targets | None known |

## Tried so far (class C, 2026-12-27)

Samba 4.19.5 on Ubuntu 24.04 in a container on x86, with a configuration of its own; not on a board.

- Passed: sign-in with a mapped name whose system user has no shell; a new file belongs to the owner of the folder; hidden entry and link not reachable; wrong password, guest, another system user and SMB 2 refused, with signing and encryption required.
- Samba refused an access without a system user of that name.
- Idle memory about 15 MB (proportional), 58 MB of packages without the recommended ones. Both are to be measured on the boards.

## Spike SH0 (both boards)

1. Package, size, services that start by themselves, and how to prevent that.
2. The smallest unit: capabilities, paths, address filter.
3. Memory with one and with three connections; speed with and without encryption.
4. A foreign Samba on the same hardware stays untouched.
5. Clients: macOS, Windows, one phone. Whether the hardware shall announce itself in the network.
6. A limit for wrong passwords.
7. A drive that is missing at the start of the system.

## Stage 2, not decided here

A page for the ordinary users of the system: make, lock and unlock, a share password for each, rights per share. To decide first: whether Oarfish sets system passwords and whether it deletes users, which D-C149 excludes today, and what happens to their folders.

## Not in stage 1

NFS, WebDAV, SFTP, guests, time machine targets, quotas, access over the tailnet or the internet, taking over an existing Samba.
