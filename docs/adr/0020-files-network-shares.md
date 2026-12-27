# ADR 0020: Files: network shares (SMB and NFS) that the broker mounts, used in Files like a drive

- Status: **Accepted** (2026-12-24; the owner decided on 2026-12-23, [D-C144](../DECISIONS.md); specification 0.4.21). Not built, nothing Verified. It was a change of the baseline. "No Oarfish as a server" holds until `v0.2.0`; D-C172 and [ADR 0029](0029-own-shares.md) change it for the time after the MVP.
- Rests on D-C75 (item 2), D-C136 and [ADR 0017](0017-files.md) (F-1 to F-4, R1.4, A2, A3), D-C138 and [ADR 0018](0018-storage-management.md) (ST-5, the mount units), [ADR 0014](0014-privileged-system-service.md) (S1 to S4, S7, S10), [ADR 0012](0012-lan-access-https.md) and [ADR 0015](0015-plugin-system.md) (A2, channel K1).
- This step changes documents only. No code, catalogue, unit, key or component set is changed; nothing was run on a card (the cards were in use).

Labels as in ADR 0015: **Fact**, **Device observation**, **Estimate**, **Assumption**, **Proposal**. Every number without a label is a proposal.

## Read this first

1. **The owner asked for "remote shares" in Files** (chat, 2026-12-23: a fully featured manager "with menu bar, remote shares, like Cloud Commander"). Read here as: **folders of other computers in the local network** (a NAS, a Windows or Mac computer, a router with a disk) that Oarfish connects and shows beside the local roots. **Not** read as: folders of this hardware that Oarfish shares with others (a Samba or NFS server), and **not** as cloud storage. Question 2 confirms this.
2. **It is new scope.** Specification 4.3 excludes "vom Administrator freigegebene Verzeichnisse in Files"; the owner's mockup rows F2 and F4 are marked "after the MVP" in `docs/ui-refresh/elements.md` (**Fact**). The fixed roots of ORB-FIL-001 stay fixed: the share appears below `/mnt`, a root that exists already.
3. **The mechanism is the one of ST2.** A volume is mounted by the broker through a unit `mnt-<name>.mount` written from compiled-in text with checked values, below `/mnt/<name>` (ADR 0018 ST-5, **Fact** as design). A share is a second kind of volume. Files needs no new write path: the write worker of A3 acts with the rights of the owner of a folder, and on a share that owner is the account that the mount options name.
4. **Two parts need a closer look.** The password of a share is a secret that must live on the card (a mount after a restart needs it) and must never reach a log, the audit, the page or the operations record. A network mount can hang; a hanging mount must not freeze the Files worker, the listing of `/mnt` or the start of the system.

## The proposal in ten lines

1. Two kinds: **SMB** (Windows, NAS, Mac, routers) and **NFS** version 4 (Linux and NAS). Nothing else in this step: no SFTP, WebDAV, FTP, cloud storage, no browsing of the network, no Oarfish as a server.
2. A share is a **volume of the broker** (list in its state folder, as ST2): name, kind, host, share path, user. Only what Oarfish wrote can be changed or removed.
3. It is mounted at `/mnt/<name>` through a mount unit with `nofail`, `nodev`, `nosuid`, `noexec`, a time limit and `x-systemd.automount`, so that a missing server never stops the start of the system and never blocks a listing.
4. **Only private addresses.** The host is an IP address or a local name. The broker resolves it once, accepts only an address of a private range (10/8, 172.16/12, 192.168/16, fc00::/7, link-local, and 100.64/10 for a tailnet), never this hardware's own address and never loopback, and mounts **by that address**.
5. SMB only with a modern protocol (the kernel's default negotiation, never version 1, never old password hashes); the page says whether the share is encrypted.
6. NFS only version 4 with the system's own identity rule (AUTH_SYS); the page says that the server trusts the user number of this hardware, so only a trusted network is suitable.
7. **The password** goes from the page to a short-lived worker on the connected socket and is written by it to a file that only root can read (0600, in the broker's state folder), used by the mount as `credentials=`. It is not returned, not shown again, not in the audit, not in any result, not in a log line.
8. The client programs (`cifs-utils`, `nfs-common`) are installed on a click, as `mdadm` is in ST2, with the lessons of ADR 0018 A2 (limits for a package that rebuilds the boot image).
9. Files reads and, in the administration mode, writes on a share like on a drive. The mount rule of F-3 is widened by one case: the whole file system of a share in the broker's list.
10. **Part of the one Files step F3** ([ADR 0017](0017-files.md) A3.1; owner, 2026-12-23: "alles in einem"): one gate, one release together with the write functions, its own worker class and a new catalogue version inside that step.

## N-1. What the baseline says today and what changes

| Today | Source | With this ADR |
|---|---|---|
| The roots are four, fixed, compiled in | ORB-FIL-001, F-1 | **Unchanged** |
| Mounting is allowed for drives, by the broker, in the administration mode | ORB-STO-005, D-C138 | Network volumes join drives; same level and same proof |
| "Vom Administrator freigegebene Verzeichnisse in Files" are not in the MVP | 4.3 | The line is narrowed: **free choice of any folder on the hardware** stays out; network shares enter |
| Network shares "after the MVP" | `elements.md` F2, F4 | Moved into the MVP as part of F3 |
| The service and the workers have no network | ADR 0014 S7 | **Unchanged for workers.** The kernel's mount does the network traffic; the class that mounts gets no network of its own (N-4) |
| No generic privileged executor | ORB-SEC-012 | **Unchanged.** Typed operations only; the mount unit text is compiled in |

**Impact.** Product: the file manager becomes useful beyond the SD card (backups to a NAS, media from a NAS). Architecture: one new volume kind, one new class, one widened mount rule. Security: the first operation that makes the hardware connect to other computers on the owner's behalf, and the first stored password for a third party; both need the rules below. Delivery: roughly the size of ST2's mount part plus the credential handling; **Estimate:** between one third and one half of F3. Roadmap: part of the row F3.

**The owner accepted the direction on 2026-12-23** (answers below); this ADR becomes Accepted by the merge of its pull request.

## N-2. Changes to the specification when accepted (proposals)

| Place | Change |
|---|---|
| 4.1 | Files: "Netzwerkfreigaben (SMB, NFS) verbinden und wie ein Laufwerk nutzen" |
| 4.3 | Replace the Files line by: "Frei gewählte Verzeichnisse als Wurzeln in Files, Oarfish als Server von Freigaben, SFTP, WebDAV, FTP und Cloud-Speicher als Ziel" |
| 6.13 | New rows ORB-FIL-007 (a share is a volume of the broker below `/mnt`, only private addresses, only in the administration mode), ORB-FIL-008 (the password is stored only for the mount, never shown, never logged) and ORB-FIL-009 (a missing share never stops the start and never blocks the page) |
| 12.3 | New acceptance test AT-0xx for shares (N-9) |
| `DECISIONS.md` | One decision (next free number) |
| ADR 0014 | S1 (class `shares`), S2 and S4 (the operations of N-4) |
| `ROADMAP.md` | Row F3 names the network shares |
| `docs/ui-refresh/elements.md` | F2 and F4 from "after the MVP" to F3 |

## N-3. The share as a volume

- **Fields.** `name` (the rules of ST2: 1 to 32 characters of letters, digits, `-` and `_`, not taken by a drive or a share), `kind` (`smb` or `nfs`), `host`, `share` (SMB: the share name; NFS: the exported path), `user` (SMB, optional), a fixed `id`. The broker keeps the list in its state folder, as the list of ST2; a unit file whose text is not the one Oarfish wrote is not touched.
- **Mount point and unit.** `/mnt/<name>`, unit `mnt-<name>.mount` and `mnt-<name>.automount`, written from compiled-in text. Options (**Proposal**): `nofail`, `nodev`, `nosuid`, `noexec`, `_netdev`, `soft`, `x-systemd.mount-timeout=15`, `x-systemd.idle-timeout=600`, and for SMB `uid=`, `gid=`, `file_mode=0644`, `dir_mode=0755`, `credentials=<file>`, `seal` where the server supports it, `nosymfollow` where the kernel has it, and **not** `mfsymlinks`, `vers=1.0`, `sec=ntlm`. For NFS `vers=4.1` or `4.2` (the client negotiates), `proto=tcp`, `sec=sys`.
- **Owner.** For SMB the files belong to the one ordinary login account (as ST-5 does for exFAT; with none or several, the share is mounted for reading only and the page says so). For NFS the numbers come from the server; the write worker of A3 acts as the owner of the target folder, and the server decides. A server that refuses is shown as `share_write_refused`, not as an Oarfish fault.
- **After a restart.** The automount unit is enabled; the first access mounts, so the system does not wait for the network. A share that is down shows as "nicht erreichbar" and its folder in Files answers `files_root_missing`-style, not a hang (N-5).

## N-4. Operations (catalogue: the version after F3; names are proposals)

| Operation | Arguments | Risk | Proof |
|---|---|---|---|
| `shares.list` | none | L | session; reads the broker's list and the state of the units |
| `shares.add` | `name`, `kind`, `host`, `share`, `user`, the secret on the stream | M | administration mode, dialog |
| `shares.remove` | `id` | M | administration mode |
| `shares.mount`, `shares.unmount` | `id` | M | administration mode |
| `shares.tool_install` | `smb` or `nfs` | M | administration mode (pattern of `storage.tool_install`) |

- **Class `shares`** (the broker side that resolves the host, writes the credential file and the units, starts them): `CAP_SYS_ADMIN` only if the mount is done by the class and not by systemd; **Proposal:** systemd does the mount from the unit, so the class needs no capability for it and only writes root files. No network for the class itself; resolving a name needs a lookup, so the class gets only the system's resolver socket and a 3 s limit (**Assumption**, spike).
- **The address rule (TN2).** The broker resolves `host`. All answers must be in the allowed ranges (N-1 item 4), else `share_host_not_allowed`. The unit gets the address, not the name; the name is kept for display. A changed address of a name needs the owner to edit the share (no silent re-resolve to another network).
- **Errors** are mapped to fixed codes (`share_unreachable`, `share_auth_failed`, `share_not_found`, `share_protocol_unsupported`, `share_timeout`, `share_tool_missing`); the raw text of `mount` is never sent to the page (untrusted, and it can echo a user name).
- **Adding** does: check the tool, resolve and check the host, write the credential file, write and start the unit, read the mount table back, check that the folder can be listed, and only then answer `success`. On any failure it removes what it wrote (two runs, as ST-5).

## N-5. A hanging share must not hang anything else

- **Checked on the Raspberry Pi Zero 2 W (see "Spike results"):** `stat` of the automount point does not trigger the mount and a listing of `/mnt` stays fast with the share unmounted. **It does not hold for a share that is already mounted when the server goes silent:** `stat` of the mount point then waits about 52 s. Hence rule 1 of the spike results: workers do not touch a share that the broker has not found reachable.
- The write and read workers have a time limit of the unit (20 s for a listing). A process waiting in the kernel for a dead server cannot be killed before the soft limit of the mount; **the limit `soft` plus `x-systemd.mount-timeout`** bounds that time. The class of the reader answers `busy` in the meantime, as A2 does.
- The broker never reads the mount table by entering a share; it reads `/proc/self/mountinfo` only.
- The page shows the state of a share from the unit's state, not by touching the share.

## N-6. The password

- It travels once, from the page over the existing TLS and the session with the administration mode, to the service, which passes it to the class on the connected socket (K1) without writing it anywhere. It is **not** an argument of the request file (which is written to the card and read by the broker's record, ADR 0011-current 4.4). **Assumption:** how the existing operations that carry a secret do this is checked in the spike before the build; if no mechanism exists, K1 is the mechanism.
- The class writes `/var/lib/oarfish-broker/shares/<id>.cred`, mode 0600, owner root, in a folder 0700, by creating a temporary file and renaming it. The mount unit names the file. The password is never read back by any operation; to change it the owner enters it again.
- It is not in the audit (only the kind and the result), not in the operations record, not in a result file, not in the browser's state after the dialog closes, not in a log line, and the error text is mapped (N-4).
- Removing a share removes the file with `unlink` after overwriting it with zeros (**Estimate:** of little worth on flash, but cheap).
- **Stated limit:** root on the hardware can read the file. An administrator of the hardware is trusted (ADR 0014).
- A share with no password (a guest share) is allowed; the dialog says so.

## N-7. Files and the mount rule

- F-3 admits a mount below `/mnt` only if it is the whole file system of a drive and not a system partition. **Change:** also the whole file system of a volume in the broker's share list. The check compares the mount point and the source with the list and with the unit text, from the kernel's tables; it does not trust the name in the request.
- Files lists a share like a drive; the list of roots shows it as an entry with a network symbol. A share's folder is read through the read classes and written through the write class; the class has no network and the kernel does the traffic.
- **Links on a share.** The walk never follows a link (F-3). A server that returns links, device files or huge folders is handled by the existing rules (skip, count, limit).
- **A copy to or from a share** is an ordinary copy of A3.5, with the limits of A3.3; large copies over the network may exceed the 30 minutes and then stop with the work done so far (A3.5).

## N-8. Threats

| # | Threat | Control | Residual |
|---|---|---|---|
| TN1 | The password leaks (log, audit, page, backup of the card) | N-6: file 0600 root, never returned, mapped errors, no audit value | Root on the hardware; a copy of the card |
| TN2 | Oarfish is used to reach a host it should not (the internet, a service on the hardware itself) | Private ranges only; no loopback and no own address; mount by the checked address; administration mode | A device inside the private range that the owner did not mean to expose |
| TN3 | A hostile server sends links, device files, giant folders, changing content | `nosuid,nodev,noexec`, links never followed, limits of F-7 and A3.3 | A fault in the kernel's client |
| TN4 | A dead server hangs the system or Files | `nofail`, automount, `soft`, time limits, N-5 | A kernel process stays in the wait until the soft limit |
| TN5 | A person on the network reads or changes the traffic | SMB with a modern protocol and `seal` where possible; the page says if the connection is not encrypted; NFS is clear text and the page says so | Clear text NFS and SMB without seal in an untrusted network |
| TN6 | Downgrade to SMB 1 or an old password hash | Never offered, never set | None known |
| TN7 | A value in a request becomes a part of a unit text | Compiled-in text, checked values only (letters, digits, a fixed set of characters; no spaces, quotes or line ends), fuzz targets | None known |
| TN8 | Data is copied out to a share by a taken-over service | The administration mode is needed for every write; copies are audited with counts | The mode is open at that moment (TF14) |
| TN9 | The tool packages rebuild the boot image and fail with tight limits | The lesson of ADR 0018 A2: limits that the package needs; checked with the install on both cards | A broken package source |

## N-9. Acceptance criteria for the share part of F3

1. A share is added only in the administration mode, with a name, a kind and a host in a private range; a public address, the loopback address and the own address are refused with `share_host_not_allowed`.
2. After a restart with the server switched off, the system starts at normal speed, the page shows "nicht erreichbar", and the listing of `/mnt` answers within the usual time.
3. The password is nowhere readable except in the 0600 file: not in the audit, the operations record, the journal, a result, the page or its state (checked by searching all of them for a unique test password).
4. Reading, writing and a copy between the card and a share work on both cards; a server that refuses a write is shown as `share_write_refused`.
5. Removing a share removes the unit, the mount point entry in Files and the credential file; a unit that Oarfish did not write is never touched.
6. SMB with version 1 and a clear password hash is not possible to set up.
7. Both cards, the same tests, against at least one real SMB server and one NFS server in the local network (the owner names them; **Assumption:** a NAS or a computer with a share exists). Nothing is called Verified before that.

## N-10. Build plan for the share part

1. The owner's answers (below); this ADR **Accepted** by the merge of its pull request, with a decision in `DECISIONS.md` and the edits of N-2.
2. **Spike F3.2 (class T, both cards):** kernel modules and client programs present or installable (**Assumption**: `cifs` and `nfs` modules exist on both kernels; read-only check first), automount behaviour with a dead server, the mount through the unit with a credential file, resolving under the class's limits, memory on the Raspberry Pi Zero 2 W.
3. **Build:** catalogue, class, broker rules, service routes, page (menu "Netzwerk": verbinden, trennen, Status), tests with a Samba and an NFS server in containers (class C), a component set, one release.
4. **Device test on both cards,** short click list for the owner.

## Not decided here

SFTP, WebDAV, FTP and cloud storage; browsing the network for shares (mDNS or NetBIOS discovery); Oarfish as a server of shares; Kerberos for NFS or SMB; shares that need a certificate; a share's own folders as additional roots (they appear below `/mnt` only).

## Owner decisions (chat, 2026-12-23)

| Id | Decision |
|---|---|
| D-DRAFT-F4-01 | Other computers' shares are connected; Oarfish opens no shares of its own |
| D-DRAFT-F4-02 | SMB and NFS |
| D-DRAFT-F4-03 | The password is stored (root-only file, never shown again) |
| D-DRAFT-F4-04 | Still open, not blocking: which real share (NAS or computer) serves for the test on the two cards; the owner names it when the spike starts |

## Spike results, step 1 (class T, 2026-12-23)

A Samba server on the Raspberry Pi 5 (Ubuntu 26.04) with a test share, mounted from the Raspberry Pi Zero 2 W (Raspberry Pi OS, `cifs-utils` already installed) by hand and by a mount unit with an automount unit, over the home network. Test data only; the server accepts the home network only. The kernels of both cards have the `cifs` and `nfs` modules (Pi 5: files in the module folder; Pi Zero: `cifs` loaded after the first mount, `nfs` module present). Not yet tried: NFS, and a mount at boot.

| Check | Result |
|---|---|
| SMB version | 3.1.1 negotiated without any version option; files 0644 and folders 0755 as set; `nodev`, `nosuid`, `noexec` shown in the mount table |
| Transfer, Pi Zero | 50 MB written in about 10 s, read in about 1.6 s, same hash both ways |
| Unit with automount | The first access mounts in about 0.2 s. `stat` of the mount point and a listing of `/mnt` take about 12 ms and **do not start the mount** (assumption of N-5 confirmed for the unmounted state) |
| Server process stopped (port closed) | Access to the share fails in about 0.1 s; `stat` and the listing of `/mnt` stay at 12 ms; the mount unit shows `failed` |
| Server silent (packets dropped), share **not yet mounted** | The first access fails after about 5 s; nothing else is blocked |
| **Share mounted, then the server goes silent** | **The assumption of N-5 does not hold here.** `stat` of the mount point blocked for about 52 s (then `Host is down`) and a listing inside the share for about 44 s, although the mount has `soft` and `echo_interval=10`. A listing of `/mnt` with no `stat` of the entries stayed at 18 ms; reading the mount table and `df /` were not affected |

**What follows (proposals for the build):**

1. The reader and write workers never `stat`, open or list a share without the broker first saying that it is reachable. The broker decides this by a short connection attempt to the share's address and port (2 s limit), not by touching the share. An unreachable share shows as "nicht erreichbar" and its folder is not opened.
2. The listing of `/mnt` takes the type of an entry from the directory read and from the mount table, and does not `stat` a mount point that belongs to a share.
3. Shorter limits are worth measuring in the spike F3.2: `echo_interval=5`, a smaller `x-systemd.idle-timeout`, and an unmount by the broker (lazy) when the check of point 1 fails twice; with an open file the share stays, as in ADR 0018.
4. The time limit of the reader class (20 s) cannot end a process that waits in the kernel; point 1 is therefore a rule of the design, not an optimisation.

## Amendment A1: as built (F3)

Where the build differs from the text above, this amendment counts.

- **No automount.** Each share has a mount unit only, wanted by `remote-fs.target`. A server that is off at boot leaves the share "Getrennt" until "Verbinden" or the next start. With automount every look at the place would try to mount and hold up whoever looks.
- **Password.** It travels in the service's request to the broker, as the administration password does, and the broker writes the credential file. It is not in the request to the worker, and the worker never reads it. The file is removed, not overwritten: overwriting does not reach the old blocks of a flash card.
- **Reachability.** The service tries the server's port (2 seconds, a result counts for 10 seconds) before the page or Files looks into a mounted share. A silent server gives `share_unreachable`.
- **Mount rule.** With every request of Files the broker names the shares that are mounted. The worker enters a network file system only at `/mnt/<name>` of such a share, and asks a share's place for its attributes without a round trip to the server.
- **Refusals.** `share_mount_failed` stands for wrong user or password, unknown share, unsupported protocol and a timeout: the mount program's text is in the system's journal only.
- **Programs.** `cifs-utils` and `nfs-common` are installed by `storage.tool_install` with `smb` and `nfs`.
- **Options.** `_netdev,nofail,nosuid,nodev,noexec,soft`; SMB also `echo_interval=5,file_mode=0644,dir_mode=0755` and the ordinary account as owner (read-only when there is not exactly one); NFS also `timeo=50,retrans=2`. No `seal`, no idle timeout.
- **Not built.** IPv6 addresses typed as the server, a domain or workgroup field.
- **Rename on NFS.** NFS knows no flags of a rename. A file is then linked and unlinked, a folder renamed after a look.

### Test on hardware (A1)

Run on both reference cards on 2026-12-24 with the worker in a unit of its own, not through the installed system, against an SMB server and an NFSv4 server on the other card or the same one. Passed: add, list the mount folder, list the share, refusal for a share that is not named, new folder, rename, copy, move, rights, pack, delete into the trash, trash list and empty, disconnect, connect, remove, refusal of a public address. Writing needs the folder to belong to an ordinary account, as everywhere in Files. Not tested: the page and the broker on hardware, a server that stops answering while connected, a restart, a NAS or a Windows machine as server, the installation of the programs from the page.
- **After the review (2026-12-24).** The unit names the checked address (N-1 item 4), IPv4 first; an IPv6 address of one link only is not used; mount and start do not look the name up again, so a server with a new address is removed and added again. The hardware's own addresses are refused. A unit is recognised by the mark of Oarfish, its place and its share, not by its whole text; removing answers success only when no unit is left. The entry of the list is written before the worker runs and stays when the worker does not answer.

## Amendment A2: disconnected stays disconnected (D-C158)

- **Changed rule.** The mount unit of a share is wanted by `remote-fs.target` from the moment it is added, so a share that was disconnected came back at the next start. Now "Trennen" also takes the unit out of the start of the system and "Verbinden" puts it back. Without this a restart would bring back the shares of a plugin that is switched off.
- **How.** The worker runs `systemctl disable` and `systemctl enable` for the unit of the share, whose name the broker checked, with the same fixed program and rights as before. No new operation.
- **Who may.** The operations need the capability `files.shares` ([ADR 0015](0015-plugin-system.md) A10).
- **Not verified on a device.** Class C only.
