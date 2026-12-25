# ADR 0021: The Oarfish account and a user of the hardware: linked, not synchronised

- Status: **Accepted** (2026-12-24, [D-C149](../DECISIONS.md), specification 0.4.25; in force when its pull request is merged). Built as step ACC1 ([Amendment A1](#amendment-a1-what-was-built-and-measured-acc1-2026-12-24)), nothing is Verified. It was a change of the baseline (D-C39, specification 4.1, 6.1 and 6.11).
- Rests on [ADR 0014](0014-privileged-system-service.md) (S2 to S4, A9, A12), [ADR 0009](0009-local-access-control-and-audit.md), [ADR 0017](0017-files.md) (F-1, A3.2) and D-C137 (the first-start assistant may change the system through a typed operation).
- Documents only. The device facts were read without changing anything; no name, address or key was recorded.

Labels: **Fact** (code or document), **Device observation** (class D, read-only, 2026-12-24), **Assumption** (checked by the spike), everything else is a proposal.

## What the owner asked for

Who installs Oarfish chooses: (1) use the Linux user that is there already, or (2) have a new one made, with a folder of its own. The page Konto then manages the SSH keys of that user.

## The proposal in ten lines

1. The Oarfish account stays what it is: the sign-in to the web page. It gets a **link** to one user of the system. Passwords are never compared, copied or set.
2. **Way 1, existing user:** Oarfish changes nothing about the user. The link names the folder and the keys.
3. **Way 2, new user:** Oarfish makes an ordinary user with a home directory, no password and no additional group, so no `sudo`.
4. "Later" is the third choice; Oarfish works fully without a link.
5. The own folder is the home directory. Files needs no change on the root side: it shows `/home` and writes with the rights of the owner of a folder (**Fact**, ADR 0017 A3.2), so new files belong to the user.
6. The link is kept at the root side, as user id and name together. If either no longer matches, the link is void.
7. SSH keys: list, add, remove, with typed operations. Oarfish takes **public** keys only.
8. **Adding a key for a user who can become root is adding root access.** The owner allows it from the start, with the password entered again and a plain warning (section 5).
9. Oarfish never deletes a user or a home directory, not when unlinking and not at uninstall.
10. One new catalogue version and one signed component set.

## 1. Device facts

| Question | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| Users with a login shell, id 1000 to 59999 | 1 | 1 |
| That user becomes root without a password | **yes** | **yes** |
| Mode of the home directory; `HOME_MODE` | 0700; 0700 | 0750; 0750 |
| Keys in `authorized_keys` | 1, Ed25519 | 2, Ed25519 |
| `sshd`: password sign-in | on | **off** |
| `sshd`: keys, `UsePAM`, `StrictModes` | on, on, on | the same |
| `AuthorizedKeysFile`, `AuthorizedKeysCommand` | default, none | the same |
| `useradd`, `usermod`, `userdel` | present | present |

What follows: the ordinary user of such a system is root in all but name; and on the Ubuntu card, removing the last key ends SSH access.

## 2. Why not one shared account

| Option | Verdict |
|---|---|
| Sign in to Oarfish with the Linux password (PAM) | Rejected. The service would need a root helper that tests system passwords; the web page would become a place to guess the password of a user with `sudo`; the Ubuntu card has no usable system password |
| Copy the password on every change | Rejected. Whoever learns the web password then has the system, and a change with `passwd` silently splits the two |
| **Link by user id and name** | **Proposed.** Nothing secret is shared, either side can be changed alone, and undoing it changes nothing |

## 3. Which users are offered

- Read from `/etc/passwd` by a worker: id 1000 to 59999, a login shell, a home directory that is a direct child of `/home`, is a real directory and belongs to that id. `root`, the service user and the engine's user never qualify. `/etc/shadow` is never read.
- The answer holds the name, whether SSH is available and which kind the user is (section 5). It needs the administration mode: user names are personal data.
- **D-C39 changes by one sentence:** the list of users is read for this choice only. Names appear in the live page, never in the audit, a log or an operations record.

## 4. Operations

New worker class `accounts`: no network, one at a time.

| Operation | Arguments | Risk | What it does |
|---|---|---|---|
| `account.users` | none | L, mode | the candidates of section 3 |
| `account.link` | name | H | checks the candidate again, stores the link |
| `account.create` | name | H | makes the user, checks it, stores the link |
| `account.unlink` | none | M | removes the link, nothing else |
| `account.keys` | none | L, mode | type, SHA-256 fingerprint and comment of each key |
| `account.key_add` | one public key; the password for a user that can become root | H | section 5 |
| `account.key_remove` | fingerprint, revision | H | removes exactly this entry |

No operation takes a path, a user id, a group, a shell or an option. The key operations act on the linked user only, never on a name from the request.

**`account.create`.** Name rule: `^[a-z][a-z0-9-]{0,30}$`, not a name or group that exists, not `oarfish*`.

1. Record the intended name at the root side, so that a repeated request continues an interrupted one.
2. `/usr/sbin/useradd --create-home --home-dir /home/<name> --shell /bin/bash --user-group --comment "Oarfish user" <name>`, a fixed list, no shell, no password option. The password stays locked.
3. Home directory to 0700.
4. **Read back:** the id is in range, the user is in no group but its own (a default in `/etc/default/useradd` could add some), the home belongs to it. Otherwise `userdel` without the home and `account_create_failed`.
5. Store the link.

`useradd` replaces files in `/etc`, so this operation needs `/etc` and `/home` writable and the capabilities to change owners. The class `packages` made a user with `CAP_CHOWN`, `CAP_DAC_OVERRIDE`, `CAP_FOWNER` and `CAP_FSETID` among others (**Fact**, ADR 0014 A12). The other operations get a vector of their own without that write access.

**Key operations.** The worker opens the home directory and `.ssh` without following links, checks the owner, then **takes the id of the user and drops every capability** before it reads or writes, as the write class of Files does. It writes a new file (0600, folder 0700) and renames it. Lines it does not understand stay byte for byte. The revision is a hash of the file: when somebody changed it meanwhile, nothing is written and the page reads again.

**Which keys are accepted.** One line; `ssh-ed25519`, `ecdsa-sha2-nistp256/384/521`, the two `sk-` types, `ssh-rsa` from 3072 bits; the binary part is parsed, not only matched. No options before the key. The comment is reduced to 64 printable characters. At most 50 entries and 64 KiB. **A private key** pasted by mistake is refused in the browser before anything is sent.

**Does SSH work at all?** `sshd -T -C user=<name>` says whether keys are allowed, whether the file is the default one and whether a user list excludes the user. When SSH is not running, the card is not shown (ORB-GEN-004). When the configuration is not the default, keys can be read but not changed.

**The last key.** When password sign-in is off, removing the last key needs a second confirmation that says that SSH access to this user ends. Oarfish itself stays reachable.

## 5. Who can become root

ADR 0014 S3 states openly: a service that is taken over sees the password at the next sign-in and can open the administration mode itself. Until now that buys the attacker narrow, typed operations. `account.key_add` for a user with `sudo` would buy **a root shell that stays**. This breaks "no unrestricted root executor" in effect, whatever the operation looks like.

- **A user is "unprivileged" only if Oarfish made it and it is still in no other group.** Everybody else counts as able to become root. Oarfish does not try to understand `sudoers`; a wrong guess would be the dangerous one.
- For an unprivileged user, `account.key_add` needs the administration mode and one clear dialog. What a takeover gains is a shell without rights; accepted, stated.

**Decision (owner, 2026-12-24): keys can be added for such a user from the start, with the password again and a warning.** The author had recommended to wait for a second factor that the broker checks (option A); the owner chose the other option (B) with the risk stated on the card.

The rule for a user that can become root:

1. `account.key_add` carries the Oarfish password in addition to the open administration mode. **The broker** checks it against its own verifier, with the limiter for wrong passwords; a check in the service would not count. The password is never stored, logged or recorded.
2. The broker, not the page, decides which rule applies. A request without the password is refused with `password_required`.
3. The dialog says in one sentence that a computer with this key gets full access to the system, and shows the fingerprint and the user before the click.
4. Every added key is an audit entry (without name, key or comment), appears in "Letzte Aktivität", and the key list marks keys that Oarfish added.
5. Removing needs the mode only: taking access away must stay easy.

**What this stops and what not.** It stops a stolen session and an administration mode left open. It does **not** stop a service that was taken over and saw the password: that attacker can add a key and keeps a root shell, also after Oarfish is updated or removed. The owner accepts this residual risk. It changes the statement of ADR 0014 S3 about what a takeover gains; the build adds a pointer there.

**Later.** When the broker can check the second factor (a separate step after AUTH2), this operation is the first that should ask for it.

## 6. The page

- **First start:** one step after the account, "Benutzer auf dieser Hardware": *Vorhandenen Benutzer verwenden* (with the list), *Neuen Benutzer anlegen* (one field), *Später*. It uses the administration mode, as the change of the device name does.
- **Konto:** a card "Benutzer auf der Hardware" with the name, "Ordner öffnen" and "Verknüpfung lösen", and a card "SSH-Schlüssel" with one line per key. A key is added by pasting it or choosing the `.pub` file, with a short help how to make one.
- **Start folder:** the choice gets the entry "Eigener Ordner", which is the preset after linking.
- Existing installations need no installer run: the choice is on the page Konto after the update.

## 7. What can go wrong

| Case | Answer |
|---|---|
| The user is deleted, and the id is given to somebody else | Id and name must both match; otherwise the link is void and the page says so |
| The user gets `sudo` later | Group membership is read at each key operation; the stricter rule applies from then on. An entry in `sudoers` by name is not seen: stated limit, the documentation says so |
| Power fails while the user is made | The record of step 1; repeating continues or cleans up |
| `.ssh` or the file is a link | Refused, nothing followed |
| The home directory is writable for the group | `sshd` would ignore the keys; refused with that reason |
| Lost Oarfish password | As today; the user and the keys are untouched |
| Rollback to an older version | The link is a file of its own at the root side; an older broker ignores it and the page hides the cards |
| Uninstall | The user, the folder and the keys stay; the installer prints that |

## 8. Spike before the build (class T, both cards, a throwaway user)

1. `useradd` inside the worker's sandbox, and the smallest capability set for it.
2. A user with a locked password signs in with a key while `UsePAM` is on (**Assumption**).
3. The change of identity still reaches a home directory with mode 0700.
4. `sshd -T -C` works in the sandbox with the host keys unreadable for others.
5. Files creates, renames and deletes in the new home directory, and the owner is right.

## 9. Acceptance

- Both ways pass on both cards from the first start to an SSH sign-in with a key that was added in the page.
- The new user cannot become root and is in no additional group.
- For a user that Oarfish did not make, the broker refuses `account.key_add` without the password or with a wrong one, also with an open administration mode; a test sends the request to the broker directly.
- A search for the test user's name and key finds nothing in audit, journal and operations record.
- Fuzz targets: the key parser, the name rule, the reader of `authorized_keys`.

## 10. Order

ACC1: spike, then link and create, the assistant step and the own folder, then the key operations; one release. F3 is merged, so nothing blocks the start; the catalogue version follows the one of F3. Not in this step: deleting users, several Oarfish accounts, making a key pair in the browser, a home directory on another drive.

## Amendment A1: what was built and measured (ACC1, 2026-12-24)

**Differences from the text above.**

| Section | Built |
|---|---|
| 4, worker class | Two classes ([ADR 0014](0014-privileged-system-service.md), Amendment A14): `accounts` runs only `account.create`, with write access to `/etc` and `/home`, `CAP_CHOWN` and `CAP_FOWNER`; `account-keys` does everything else, with `CAP_SETUID` and `CAP_SETGID` only. The broker runs one of them at a time |
| 4, operations | One more: `account.linked` tells the page the linked name with a session only; the broker answers it from its file. `account.users` carries the name of a creation that was cut short |
| 4, key operations | The worker drops the identity and every capability for the one thread that reads and writes, then checks that it did. This class runs without `NoNewPrivileges=`, as the write class of Files does; the thread sets it itself |
| 3, candidates | The home directory must be `/home/<name>`, not only a direct child of `/home` |
| 1 of section 4, record | One file `account.json` at the root side: the link, the fingerprints of keys that Oarfish added, or the name of a creation that has not ended |
| 5, rule 1 | A wrong password counts in the limiter of the administration mode |
| 6, SSH not running | The page learns it only with the administration mode, so the card stays and says that SSH is turned off |
| 7, uninstall | The installer prints that users it does not know about are kept, without a name |

**Measured on both cards** (class T, isolated units with the broker's real vectors and the built worker; a throwaway user, removed afterwards and checked). Not through the installed page.

| Check | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| `account.create`: home 0700, right owner, one group, password locked, no `sudo` | ok | ok |
| `account.create` for a name that exists | refused | refused |
| `account.users`, `account.link`; `root` is refused | ok | ok |
| `account.key_add`: `.ssh` 0700, file 0600, owner and fingerprint right | ok | ok |
| Sign-in over SSH with that key while the password is locked | ok | ok |
| The same key again; an old revision | refused | refused |
| `account.key_remove`, then sign-in | refused by `sshd` | refused by `sshd` |
| The user is put into the group `sudo`: `account.key_add` without the password | refused | refused |
| `.ssh` is a link | refused | refused |
| Lines with a key in the journal of the units | 0 | 0 |

**Through the installed page** (v0.1.0-alpha.32, Ubuntu card only, 2026-12-25; the throwaway user was removed afterwards): create and link a user, add a key, sign in over SSH with it, `sudo` refused, remove the key, sign-in refused, unlink (user and folder stay, the start folder goes back to the overview). All ok. Files opens the new home directory; a new file there was made with the right owner, but the page showed an error ([ADR 0017](0017-files.md), A3.18).

**Not measured:** the installed page on the Raspberry Pi OS card, linking a user that exists, a power cut during `account.create`.
