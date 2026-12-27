# ADR 0017: Files: four fixed roots in two panes, a reader that sees only those roots, a path walk on `openat2`, a stream on a passed socket, and writing in the administration mode, never as root

- Status: **Accepted** (2026-12-22, with the owner's decisions in chat: the direction of [revision R1](#revision-r1-the-owners-direction-two-panes-no-masking-writing-in-the-administration-mode) and all six recommendations of the open questions; D-C136, [amendment A1](#amendment-a1-owner-decisions)). Nothing of it is built and nothing is Verified.
- **Where R1 or A1 and a section below disagree, R1 and A1 hold.** F-8 (masking) is withdrawn; F-10 (the page) is partly replaced; the acceptance texts of F-13 were changed by A1 before they went into the specification.
- Rests on D-C39, D-C65, D-C75 (item 2), D-C87 (item 17), D-C101 (items 1, 2, 5), D-C105, D-C112, D-C120 to D-C122, D-C135; on [ADR 0009](0009-local-access-control-and-audit.md), [ADR 0011-current](0011-current.md), [ADR 0012](0012-lan-access-https.md) (N5 to N7), [ADR 0014](0014-privileged-system-service.md) (S1 to S4, S7, S10, A2, A4) and [ADR 0015](0015-plugin-system.md) (P4, P5, P8, A2, "Not decided here").
- Written against: `main` at commit `08c5caaa6c06adab59e8fa61968f3477274d22fb` (catalogue version 6, Go 1.27.5).
- The design stop F1 changes documents only: this file, one row of [`ROADMAP.md`](../ROADMAP.md) and, with the owner's decisions, the specification, [`DECISIONS.md`](../DECISIONS.md) and a pointer in ADR 0014. No code, test, unit, installer, workflow, catalogue, key or component set is changed; nothing was written or changed on a card.

Labels as in [ADR 0015](0015-plugin-system.md): **Fact** (code or an accepted document says so), **Device observation** (class D, read-only, with the card), **Estimate**, **Assumption** (not read or observed here; the step that checks it is named), **Proposal**. **Documentation** is a page of official documentation, listed in [Sources](#sources-read-on-2026-12-22). Every number without a label is a proposal.

## Read this first: findings and surprises

1. **Nobody but a privileged reader can show a home directory.** The one home directory has mode 0700 on the Raspberry Pi OS card and 0750 on the Ubuntu card (**Device observation**, both cards). A reader without privilege sees nothing in it. A root user id with an empty capability set, which is how every worker class runs today (D-C112 item 2), cannot read it either, because reading another user's files needs the capability `CAP_DAC_READ_SEARCH`. F-4 therefore gives the class exactly that one capability.
2. **That capability reads everything, so the sandbox must hide what must stay unread.** The proposal turns the block list of ORB-FIL-002 from a check into a construction: the worker's file system holds only the roots (F-4). The block list is still checked in code (F-2).
3. **`/srv`, `/media` and `/mnt` are empty on both cards, and no further drive is mounted on either** (**Device observation**). The behaviour with a real drive below `/media` or `/mnt` was not observed. The device test of F2 needs one drive on each card (F-14).
4. **The broker's result file is too small and is written to the card.** It holds 4 KiB (**Fact**, ADR 0011-current 4.4). File content never goes through it. Content travels on a connected socket that systemd hands to the worker, the channel K1 that G8.1 observed on both cards (ADR 0015 A2).
5. **A masker exists, but only for one pattern.** `MaskSecrets` in `backend/internal/plugin/contract/answer.go` (line 835) replaces the value after a word such as `password` or `token` (**Fact**). D-C87 item 17 built no masker for logs or system files. F-8 proposes the list.
6. **Specification 7.2 has no group "Workload" any more** (D-C135 made the menu a flat list). The gate prompt of this step still names the group. The specification wins: Files gets a place in the flat list (F-10).
7. **Outside the scope, reported only.** ADR 0014 S7 describes the class `hostread` with "no `ProtectHome`", and the code starts every class with `ProtectHome=yes` (`backend/cmd/oarfish-broker/worker.go`, `workerArgv`). No operation depends on it today.
8. **The memory figures of the measurement are not the worker's memory.** The measuring program forks before it starts each command, and the reported peak is that of the fork (about 10 to 12 MiB on both cards). The estimate for a reading worker stays the one of SPK1 (2.7 to 2.9 MB, ADR 0015 C5).

## Revision R1: the owner's direction: two panes, no masking, writing in the administration mode

**What the owner said (chat, 2026-12-22, after reading the first draft):** Files is a file manager with two panes side by side. Masking is dropped. Without the administration mode it only reads; in the administration mode it has all functions.

This is a change of the baseline. It is a **proposal** until a decision is recorded and the specification is edited (AGENT_RULES 2.3); R1 says what that record must change.

### R1.1 What changes in the baseline

| Today | Source | With R1 |
|---|---|---|
| Files reads only; writing, uploading, deleting and editing are not part of the MVP | Specification 4.1, 4.3, 6.13 first paragraph, ORB-FIL-001; D-C75 item 2 | Reading as the normal state; creating a folder, renaming, moving, copying, deleting and uploading in the administration mode |
| "Secrets in Dateiinhalten werden maskiert" | ORB-FIL-004, AT-029 ("Maskierung"), D-C75 item 2 | No masking of file content. A file is shown and downloaded as it is |
| The block list, "Secrets" included, is never readable or writable | ORB-FIL-002 | **Unchanged.** Key stores and secret names stay blocked for reading and for writing (R1.3) |
| "If writing ever comes, it must not run as root" | D-C75 item 2 | **Unchanged**, and it shapes R1.4 |
| Reading content as root needs the administration mode | ADR 0014 S2, level "Content" | Open: the owner's words put reading before the mode ([question 4](#open-questions-for-the-owner)) |
| Masking of logs and system files | ORB-LOG-002 | **Unchanged.** The roots hold neither logs nor system files, so the rule does not reach Files |

Not changed: fixed roots (ORB-FIL-001), canonical paths (ORB-FIL-003), typed and audited operations, streamed and size-limited transfers (ORB-FIL-004), plugin roots (ORB-FIL-005), no generic privileged executor (ORB-SEC-012).

### R1.2 What stays of the first draft

F-1 (roots), F-3 (the walk), F-4 (the reader), F-5 (the read operations), F-6 (the stream), F-7 (limits), F-9 (audit), F-11 (plugin roots) stay. Without masking a download is byte-identical, so its length is known in advance and the frame of F-6 needs no count of masked values; `files_not_text` stays for the view only.

### R1.3 Hidden entries and secrets without masking

- **Key stores and secret names stay blocked**, for reading and writing: the directories `.ssh` and `.gnupg` and the name list of F-2. The check of a file's first piece for a private-key header is dropped with the masker; the name is the rule.
- **Hidden entries** (a name that begins with a dot) are left out as before, and a switch "Versteckte anzeigen" shows them. **Recommendation: shown entries of this kind can be read but never written through Oarfish.** Start files of a shell and of a desktop session are hidden files in a home directory; whoever can write them runs code as that user at the next sign-in. [Question 6](#open-questions-for-the-owner).

### R1.4 Writing (proposal; the frame, not yet the operation table)

Serves D-C75 item 2, ORB-SEC-002, -006, -012, ORB-NFR-009.

- **Functions:** new folder, rename, move, copy, delete, upload. **Not** in this design: editing a file in the browser, changing owner or mode, creating links, archives, mounting, network shares, a root chosen by the administrator.
- **Never as root.** A second worker class, apart from the reader. It walks to the target directory with the walk of F-3, reads the numeric owner of that directory from the open descriptor, takes that user id and group id for itself and drops every capability before it creates, renames or removes anything. No account database is read (D-C39). **A directory that root owns is not writable through Oarfish** (`files_write_not_allowed`); on both cards that is true of `/srv`, `/media`, `/mnt` and `/home` themselves (**Device observation**), so writing happens inside a home directory or on a drive whose files belong to a user.
- **Where.** Only inside the four roots, never across the mount rule, never in a blocked or hidden place. Source and target are each a root id and a relative path under the rules of F-3.
- **How.** Create only with "must not exist" and without following a link; rename and move inside one file system atomically and never over an existing entry; a move to another file system is a copy and then a delete; nothing is overwritten without a second confirmation that names the entry; an upload is written under a temporary name in the target directory and renamed at the end, with a check of free space before it (**Proposal:** 1 GiB at most, and 256 MiB stay free). New files get mode 0644 and new folders 0755; a copy keeps the mode without the set-user-id and set-group-id bits. A recursive copy or delete counts the entries first, shows the number in its dialog and stops at 10,000 (**Proposal**).
- **Proof.** Level "Change" of ADR 0014 S2: the administration mode and one dialog that says what happens. Delete and overwrite name the number of entries. One write operation at a time; a long one runs like a package operation with a status that the page follows.
- **Audit.** One entry per write operation: the action (`files_created`, `files_renamed`, `files_moved`, `files_copied`, `files_deleted`, `files_restored`, `files_uploaded`), `files/<root id>`, the result, the count. Whether a name is recorded is question 5; for a delete the case for a record of what was removed is stronger than for a read.

**New threats.**

| # | Threat | Control | Residual |
|---|---|---|---|
| TF13 | Writing a file that the system or a person later runs (a start file, a script, a key list) | Hidden entries and key stores are never written; nothing is written as root or into a directory root owns; an upload is never executable | A visible script in a home directory that its owner runs later. Write access to a home directory is close to the rights of that user |
| TF14 | A service that is taken over deletes or overwrites while an administration mode is open | The root side enforces roots, names, the owner rule, the counts and one operation at a time | Everything a user owns in the roots can be removed. Oarfish makes no copy |
| TF15 | The disk filled by uploads or copies | The size limit, the free-space check, one operation at a time | A drive that other programs fill at the same moment |
| TF16 | A move or copy swapped under way (a link in place of a directory) | Every step is relative to an open descriptor and never follows a link, on both sides | None known |

### R1.5 The page with two panes

Replaces the parts "Parts" and "Not there at all" of F-10. The idea is the classic two-pane file manager; the look is Oarfish's own components (ORB-PLG-012 is not touched, it is a core page).

- **Two panes side by side**, each with its own root, path line and listing; one is the active pane. Copy and move go from the active pane to the folder of the other. Below the breakpoint of a narrow window one pane is shown with a control that switches to the other (ORB-NFR-011).
- **Keyboard:** the tab key changes the pane, the arrow keys move in the listing, the enter key opens; every function is also a visible button (WCAG 2.2 AA).
- **Without the administration mode** the page shows listing, view and download and no write control at all. **With it** the row and pane functions appear (specification 7.1: a function is shown only where it works).
- **Texts** of F-10 stay, without `filesDownloadHint` and `filesMasked`; the texts of the write functions and their dialogs are part of the write step.

### R1.6 Steps

**Recommendation: two steps, each with its own release.**

| Step | Content | Needs |
|---|---|---|
| F2 | Two panes, listing, view, download; the reader of F-4; no masking | The plan of F-14 without the masker |
| F3 | The write functions of R1.4 | A short design amendment with the operation table and its own spike on both cards (the change of user in the worker, the owner rule on a mounted drive, upload through TLS); a second new catalogue version and component set |

One step for everything is possible, but then the first release of Files waits for the riskiest part. **Estimate:** writing roughly doubles the work on Files. Files was the first candidate for the cut line (D-C75); with writing in the MVP that sentence needs the owner's word too. [Question 3](#open-questions-for-the-owner).

### R1.7 Changes to the specification that R1 needs (proposals, in addition to F-15)

| Place | Change |
|---|---|
| 4.1, 4.3 | Files: reading as the normal state and writing in the administration mode; the line "Schreibender Dateizugriff, Hochladen, Löschen, Bearbeiten" leaves 4.3 except "Bearbeiten" and the administrator's own roots |
| 6.13 | Heading and first paragraph; ORB-FIL-001 without "nur lesend"; ORB-FIL-004 without the masking clause; a new row ORB-FIL-006 for writing (typed operations, never as root, only in the roots, confirmation, audit) |
| 12.3 | AT-029 without "Maskierung"; a new acceptance test for writing |
| 16 | Item 23 names reading and writing |
| `DECISIONS.md` | One decision that amends D-C75 item 2 |
| ADR 0014 | S2 and S4 (the levels of the read and write operations), S1 (the two classes) |

## Requirements this design serves

Specification 4.1, 4.3, 6.13 (ORB-FIL-001 to -005), 7.1, 7.2, 7.4, 10.2; ORB-GEN-001 to -004, ORB-LOG-002, ORB-SEC-002, -003, -005, -006, -007, -012, ORB-NFR-002, -007, -009, -011, ORB-PLG-012; AT-023, AT-029; section 16 items 19 and 23.

## The proposal in ten lines

1. Four roots, compiled in: `home` (`/home`), `media` (`/media`), `mnt` (`/mnt`), `srv` (`/srv`). No logs, no system directory, no plugin root.
2. Hidden entries and entries whose name marks a secret are never listed and never readable; the page shows how many entries it leaves out.
3. A request names a root id and a relative path. The worker walks it one name at a time with `openat2`, never follows a link, and enters another file system only under a fixed rule.
4. The reader is a new worker class `files`: no network, everything read-only, only the roots in its file system, one capability (`CAP_DAC_READ_SEARCH`).
5. Four operations: `files.roots` (session), `files.list`, `files.view`, `files.read` (administration mode).
6. Listings and content go from the worker to the service on a connected socket, in pieces of 64 KiB. No process holds more than a piece; nothing is written to the card.
7. Limits: 1 MiB as text in the page, 1 GiB and 30 minutes per download, 200 entries per answer and 50,000 entries per directory.
8. No masking of content (R1). Key stores and secret names stay blocked; hidden entries appear with a switch.
9. The audit records the operation, the root id, the result and a count, never a name. Listings and views are aggregated per minute; every download has its own entry.
10. The page "Dateien" has two panes. Without the administration mode it reads; with it, in a second step, it creates, renames, moves, copies, deletes and uploads, never as root (R1). Each step needs a new catalogue version, a new component set that the owner signs, and one release.

## F-1. The first fixed roots

Serves ORB-FIL-001, D-C75 (owner adjustment A5), D-C39, ORB-GEN-004.

| Candidate | Use for a person without a shell | Privacy and secrets | On the cards (**Device observation**) | Verdict |
|---|---|---|---|---|
| `/home` | The person's own files; the only place with content today | A user name is the first path element. Key stores and history files are hidden entries: 8 on the Raspberry Pi OS card and 6 on the Ubuntu card, one key-store directory on each | One home directory on each; 88 entries, 2.9 MB (Raspberry Pi OS card); 11 entries, 20 KB (Ubuntu card) | **Root `home`** |
| `/media` | Removable drives that the system mounts | Whatever the drive holds | Exists, empty, on both | **Root `media`** |
| `/mnt` | Extra drives mounted by hand or by a later Oarfish function | Whatever the drive holds | Exists, empty, on both | **Root `mnt`** |
| `/srv` | Data the device serves | Site data | Exists, empty, on both | **Root `srv`** |
| `/var/log` | Fault finding | Logs hold addresses, names and tokens; half of the bytes are a binary journal on the Ubuntu card | 29 entries, 1.0 MB (Raspberry Pi OS card); 74 entries, 116 MB, 14 files above 1 MiB (Ubuntu card) | **No.** Logs belong to the journal view, which is reserve (D-C69) and needs the full masker of ORB-LOG-002 |
| None but plugin roots | Nothing until a plugin brings one | None | | **No.** Item 23 of specification 16 would show an empty page |

**Recommendation: the four roots `home`, `media`, `mnt`, `srv`.** Each table entry has an id, a path, a label key, what a person keeps there, the owner of the directory (root on both cards, **Device observation**) and a member `plugin` that is empty for the core (F-11).

| Id | Path | Label key (German, English) | Missing or empty |
|---|---|---|---|
| `home` | `/home` | `filesRootHome` ("Persönliche Ordner", "Home folders") | A missing root is not in the list; an empty root is listed and opens to the empty state |
| `media` | `/media` | `filesRootMedia` ("Wechseldatenträger", "Removable drives") | The same |
| `mnt` | `/mnt` | `filesRootMnt` ("Weitere Laufwerke", "Further drives") | The same |
| `srv` | `/srv` | `filesRootSrv` ("Bereitgestellte Daten", "Served data") | The same |

- **Where a user name may appear.** In the live page and in the live answer only, as D-C39 allows for the host name. Never in the audit, the broker's record, a journal line, the address of the page, the browser's storage, a fixture or a document.
- **With every root missing** the page shows the empty state and Oarfish works as before (ORB-GEN-004).
- A root chosen by the administrator stays behind the MVP (specification 4.3).

## F-2. The block list

Serves ORB-FIL-002, ORB-SEC-005, AT-023, AT-029.

**The list (compiled in).** The specification's entries: `/etc`, `/usr`, `/boot`, `/opt/oarfish`, `/var/lib/oarfish*`, `/proc`, `/sys`, `/dev`. **Proposal**, added: `/root`, `/run`, `/var/lib`, `/var/backups`, `/var/spool`, `/bin`, `/sbin`, `/lib` and its variants.

**"Secrets" in file-system terms (proposal).** A name is compared without regard to letter case, for every element of the path and for the final name.

| Rule | Entries |
|---|---|
| Hidden entries | Every name that begins with a dot. This covers `.ssh`, `.gnupg`, `.aws`, `.kube`, `.docker`, `.config`, `.netrc`, `.env`, history files and key rings |
| Key and credential names | `id_rsa*`, `id_dsa*`, `id_ecdsa*`, `id_ed25519*`, `authorized_keys*`, `known_hosts*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `*.kdbx`, `*.ovpn`, `wg*.conf`, `secring*`, `shadow*`, `gshadow*`, `*htpasswd*`, `credentials*`, `*.credentials`, `secret*`, `*.secret`, `*.secrets`, `*.token`, `*.kubeconfig`, `kubeconfig`, `wallet.dat`, `tailscaled.state` |
| Content of a key | A file whose first piece contains a private-key header (`-----BEGIN … PRIVATE KEY-----`, `openssh-key-v1`, `PuTTY-User-Key-File`) is refused whole (F-8) |

**Where the check runs.** At the root side, in the worker, for every operation and for every element of the path, on the path as it is walked (F-3 never follows a link, so the walked path is the resolved path). The service repeats the name rules only to answer faster.

**Three layers hold the list.**

1. **Not there.** The worker's file system contains the four roots and its own program, nothing else (F-4). A blocked system directory cannot be reached by any path, link or `..`, because it is not mounted.
2. **Refused by name.** The rules above, before any file-system call for that name.
3. **The mount rule.** A mount point below a root is entered only if its file-system type is in a compiled-in list of disk file systems (ext4, vfat, exFAT, Btrfs, XFS, F2FS, NTFS; **Proposal**), it shows a whole file system and not a sub-tree (the root field of its mount entry is `/`), and it is not the device of the system partition. A bind mount of `/etc` or of the system partition into `/mnt` is therefore not entered. Network shares are out of scope and are not entered.

**Never opened:** device nodes, sockets and FIFOs. They are listed as kind `other` without a size. A directory that the mount rule refuses is listed as `other` too.

**What the page shows for a blocked entry.** Options: (a) list it as "not readable"; (b) do not list it and say how many entries are left out. **Recommendation: (b).** The name of a secret file is information, and a count keeps the page honest. One number covers hidden entries, secret names and names that cannot be shown (F-3). Whether hidden entries can be switched on is [question 6](#open-questions-for-the-owner).

## F-3. Path resolution

Serves ORB-FIL-003, AT-029, AGENT_RULES 5.1.

**The request** names a root id of the compiled-in table and a relative path. An absolute path, a pattern, a flag or a second path does not exist in the request.

| Mechanism | Strength | Weakness | Verdict |
|---|---|---|---|
| `openat2` with resolve flags, the whole path in one call | The kernel refuses `..` escapes, links and mount crossings atomically (**Documentation**) | One call cannot apply the name rules and the mount rule per element | Not alone |
| The standard library's rooted access (`os.Root`) | No own system call code | It follows links inside the root, and it "does not prohibit traversal of filesystem boundaries", bind mounts, `/proc` special files or device files (**Documentation**) | **No** |
| A walk, one name at a time, each step one `openat2` call | Name rules, block list and mount rule run per element; every step is kernel-checked | A system call by number in the worker (standard library `syscall`, no new dependency) | **Recommended** |

**The one mechanism: a walk of one name per step, each step an `openat2` call relative to the descriptor of the step before**, with `RESOLVE_BENEATH`, `RESOLVE_NO_SYMLINKS`, `RESOLVE_NO_MAGICLINKS` and `RESOLVE_NO_XDEV`. It rests on the kernel feature `openat2` (Linux 5.6, **Documentation**). Both cards support it with these flags: kernel 6.18 on the Raspberry Pi OS card and kernel 7.0 on the Ubuntu card (Ubuntu 26.04 only) refused `../etc`, `/etc` and `bin/../../etc` with `EXDEV`, refused a link with `ELOOP`, and refused an unknown flag with `EINVAL` (**Device observation**, [device facts](#device-facts-class-d)).

- **Start.** The worker opens the root's path from its compiled-in table once, as a directory, without following a link.
- **Step.** For each element: the name rules (below and F-2), then `openat2` on that single name. `EXDEV` means a mount point: the mount rule of F-2 decides, and only then the step is repeated without `RESOLVE_NO_XDEV`.
- **Use.** Everything after the walk uses the descriptor: the entries of a directory are read from it, an entry's facts are read relative to it without following a link, and a file is read from its own descriptor. There is no second resolution of a path, so there is no gap between check and use.
- **A file** is opened without blocking and without becoming a terminal; then its descriptor must be a regular file, otherwise it is closed unread.

**Why each escape of F-12 fails.**

| Escape | Why it fails |
|---|---|
| `..` in the request | Refused by the name rules before any call; the kernel would refuse it too (`RESOLVE_BENEATH`, `EXDEV`) |
| A symbolic link, anywhere in the path | `RESOLVE_NO_SYMLINKS`: `ELOOP`. Links are never followed, also not inside the root |
| A magic link of `/proc` | `RESOLVE_NO_MAGICLINKS`, and `/proc` is not a root |
| A mount or bind mount | `RESOLVE_NO_XDEV`: `EXDEV`, then the mount rule |
| A race (a directory swapped for a link during the walk) | Each step is atomic in the kernel and relative to an open descriptor; a swap gives `ELOOP` or a different, still beneath, entry |
| A link swapped in between listing and reading | The read walks again from the root; the link is refused then |

**Links.** A symbolic link is listed with the kind `link`, without its target and without a size, and cannot be opened. Alternatives: follow links that stay inside the root (more useful, but the target must be resolved and checked against every rule, and a target text can name places outside); show the target as text (leaks paths). **Recommendation: list, never follow, never show the target.**

**Names.**

| Rule | Value |
|---|---|
| Relative path | At most 1,024 bytes and 32 elements; empty means the root itself |
| Element | 1 to 255 bytes; not `.` or `..`; no `/` or NUL; valid UTF-8; no control character (U+0000 to U+001F, U+007F to U+009F) and no direction-control character (U+202A to U+202E, U+2066 to U+2069) |
| A request that breaks a rule | `files_path_invalid`; nothing is opened |
| An entry on disk that breaks a rule | Not listed, counted in the number of entries left out; it cannot be named by a request |

On the cards the deepest path below a candidate has 4 elements and the longest name 81 bytes; no name is invalid UTF-8 or holds a control character (**Device observation**, both cards).

The service applies the same rules first. The worker's check is the one that counts.

## F-4. Who reads

Serves D-C101 item 5, ADR 0014 S1, ORB-SEC-002, ORB-SEC-012, ORB-NFR-007.

**Fact.** `oarfish.service` runs as the user `oarfish` with `ProtectHome=yes` and `ProtectSystem=strict` (`install/oarfish.service`): the home directories are empty for it. It cannot read any root's content that is not world-readable, and it cannot see `/home` at all.

| Option | What a person sees | A compromised worker reaches | A compromised service reaches | Verdict |
|---|---|---|---|---|
| (a) Class `files` with the root user id and exactly one capability, `CAP_DAC_READ_SEARCH` | Everything in the roots that the rules allow | Reading inside the four roots, hidden entries included; no network, no write except its result folder | Every allowed file in the roots while an administration mode is open (TP1 of ADR 0014 stays) | **Recommended** |
| (b) The same capability, but a dynamic user without the root user id | The same | The same reading; a second barrier against writing if a read-only mount failed | The same | Stricter, and what ADR 0014 S1 prefers ("without root where it can"). It breaks the built pattern: such a worker cannot write the result file (folder `root:oarfish`, 2750), so the broker would not learn the result. Needs its own spike |
| (c) A dynamic user without any capability | Nothing in `/home` on either card (modes 0700 and 0750, **Device observation**); only world-readable files elsewhere | Almost nothing | Almost nothing | **No**: item 23 of specification 16 would show folders that cannot be opened |

**Recommendation: (a)**, with (b) as [question 2](#open-questions-for-the-owner). It follows D-C112 item 2 (every class has the root user id) and changes one thing: the capability set is one read capability and not empty.

**The sandbox of the class (proposal; the list is compiled into the broker like the other classes).**

| Purpose | Properties |
|---|---|
| Only the roots visible | `TemporaryFileSystem=/:ro`, `BindReadOnlyPaths=` for `/home`, `/media`, `/mnt`, `/srv` (each optional), the worker program, the request folder; `BindPaths=` for the result folder only |
| One capability | `CapabilityBoundingSet=CAP_DAC_READ_SEARCH`, `NoNewPrivileges=yes`; the system call `open_by_handle_at` is removed from the filter, because with this capability it opens files by number and not by path |
| No network | `PrivateNetwork=yes`, `IPAddressDeny=any`, `RestrictAddressFamilies=AF_UNIX` (the passed socket) |
| No device, no program | `PrivateDevices=yes`, `DevicePolicy=closed`, `NoExecPaths=/` with `ExecPaths=` for the worker program only, `MemoryDenyWriteExecute=yes`, `TasksMax=16` |
| The rest as `hostread` | The `Protect…` and `Restrict…` lines, `SystemCallFilter=@system-service`, `UMask=0027`, `Nice=10`, `IOSchedulingClass=idle` |
| Time | `RuntimeMaxSec=20` for `files.roots`, `files.list` and `files.view`; 1,800 for `files.read` |
| Memory | `MemoryMax=64M`. **It does not take effect on the reference image** (**Fact**, ADR 0011 A4). The bounds that take effect there: the fixed piece size of 64 KiB, the limits of F-7, a soft limit of the program's own memory of 24 MiB, and one worker per unit name |

Two unit names carry the class, so that a long download does not stop browsing: `oarfish-op-files.service` (roots, list, view) and `oarfish-op-files-transfer.service` (one download at a time). Both use the same program and the same sandbox.

The class never writes, changes an owner or a mode, mounts, or follows a request outside the catalogue. It has no operation that takes anything but the arguments of F-5.

## F-5. The operations

Serves ORB-FIL-004, ORB-SEC-002, ORB-SEC-012, ADR 0014 S2 and S4. Names and codes are proposals.

| Operation | Arguments | Level and proof | Rate | Time | Result |
|---|---|---|---|---|---|
| `files.roots` | none | State: session | 12 in 60 s | 10 s | For each root of the table: id and whether it exists. In the result file |
| `files.list` | `root`, `path`, `after` | Content: administration mode | 60 in 60 s | 20 s | Entries on the stream (F-6) |
| `files.view` | `root`, `path` | Content: administration mode | 30 in 60 s | 20 s | Masked text on the stream, at most 1 MiB |
| `files.read` | `root`, `path` | Content: administration mode | 6 in 60 s, one at a time | 30 min | The file on the stream, at most 1 GiB |

- **Validators.** `root`: an id of the compiled-in table (`files_root_unknown`). `path`: the rules of F-3. `after`: empty or one name under the element rules. Nothing else exists; an unknown member is `bad_request` as today.
- **Proof.** ADR 0014 S2 puts reading content as root at the level "Content" with the administration mode. Confirmed: a file's content is more than a state. `files.roots` has no argument and reports a state only, so the session is enough (ORB-SEC-012, D-C108).
- **No offset.** ADR 0014 S4 guessed an offset. Masking changes the length of text, so a byte range of the original has no meaning in the answer. A view is one bounded answer; a download runs from the start to the end and cannot be resumed.
- **Listing.** An entry has `name`, `kind` (`file`, `directory`, `link`, `other`), `size` (files only) and `mtime` (UTC, seconds). Owner and mode are not returned: they are Linux detail (ORB-GEN-002), and numbers would need the account database, which is never read (D-C39). Order: by name, byte order. One answer holds at most 200 entries, the names after `after`; the answer says whether more follow, how many entries the directory has and how many are left out. The worker keeps only the 200 smallest names while it reads, so its memory does not grow with the directory. A directory with more than 50,000 entries is `files_directory_too_large`.
- **Reading.** The size is read when the file is opened. The worker reads to the end of the file or to the limit, whichever comes first. A file that grows past the limit stops at the limit. A file that changes while it is read is sent as it was read; there is no snapshot. The last frame says how many bytes were sent, how many values were masked and whether the size changed.
- **Broker.** The broker checks the catalogue, the grant and the rate, writes the request file, starts the worker and answers `accepted`. It does not wait for a download (its own lifetime is 300 s, **Fact**). **Assumption:** the end is recorded from the result file as for the package operations of ADR 0016 A2; F2 states it as built.
- **Error codes (new, proposals):** `files_root_unknown`, `files_root_missing`, `files_path_invalid`, `files_blocked`, `files_not_found`, `files_not_a_directory`, `files_not_a_file`, `files_not_text`, `files_too_large`, `files_directory_too_large`, `files_read_failed`, `files_client_gone`. `files_blocked` is answered from the name alone, before the file system is asked, so it does not say whether the entry exists.
- **Audit targets:** `files` and `files/<root id>` (F-9).

## F-6. How content reaches the browser

Serves ORB-FIL-004 ("gestreamt und begrenzt"), ORB-NFR-002, -007, -009.

| Channel | Memory | Card writes | Cost | Verdict |
|---|---|---|---|---|
| Pieces, one operation per piece | Small | The result file is on the card: file content would be written there | One worker start per piece, about 0.3 s each on the reference device (ADR 0015 C5): a file of 5 MiB in pieces of 192 KiB takes about 9 s of starts | **No** |
| A file the worker writes for the service | Small | Copies the data to the card and leaves a copy to clean up | Doubles every read | **No** (ORB-NFR-009; a copy of private data outside its place) |
| A connected socket passed to the worker | One piece per process | None | One worker start per operation | **Recommended** |

**The channel.** The service listens on a socket in its own runtime directory (owner `oarfish`, mode 0600). The worker's unit names that socket with `OpenFile=`; systemd connects and hands the worker the open descriptor. This is the channel K1, observed on both cards in G8.1 with systemd 257 and 255 (**Device observation**, ADR 0015 A2); the Ubuntu card has systemd 259 now, where it is an **Assumption** until F2. The path of the socket is fixed and compiled in; nothing of a request is in the worker's start.

- **Peer check.** The service accepts a connection only if the peer has the user id 0 and its process id is the main process of `oarfish-op-files.service` or `oarfish-op-files-transfer.service`, as G8.3 does for plugins (ADR 0015 A5). The first frame carries the correlation id, which must match a request the service is waiting for; a connection without a waiting request is closed.
- **Frames.** A header (version, correlation id, operation, code, kind `text` or `binary`, size), then data frames of at most 64 KiB, then one end frame (code, bytes sent, values masked, size changed). A listing is data frames of JSON lines. The service checks every frame's length and never trusts a size.
- **Memory.** The worker holds one piece of 64 KiB and the masker's carry of 1 KiB (F-8). The service holds one piece of 64 KiB per transfer. The socket's buffers hold the pieces in flight. Nothing buffers a whole file. **Estimate:** below 3 MB for the worker (ADR 0015 C5), below 1 MB more in the service for two transfers.
- **Piece size.** Between 32 KiB and 1 MiB the piece size made no measurable difference on either card (**Device observation**); 64 KiB is small enough for the memory budget.
- **Back pressure.** When the browser is slow the service stops reading, the socket fills and the worker waits in its write. A write to the browser that takes longer than 10 s ends the transfer (the bound of the live stream today, `DefaultStreamWriteTimeout`).
- **Disconnect.** When the browser goes away the service closes the socket; the worker's next write fails, it ends with `files_client_gone` and its unit ends. `RuntimeMaxSec=` ends a worker that hangs.
- **A failed download** is aborted, not ended cleanly, so the browser reports a failed download and does not keep a short file as complete.
- **How many at once.** One listing or view and one download, device-wide. A second request of the same kind is `busy`.
- **Broker protocol and the two-step rule.** The broker's protocol stays 1: four new operations with typed members, a new `build_id`, catalogue version +1. The broker's and the service's unit files do not change: the worker's sandbox is an argument list in the broker's code, and the service's socket lies in its existing runtime directory. So no unit text needs the two-step rule (ADR 0011-current section 2). **Assumption**, checked by F2 step 1: the service can listen there under `ReadOnlyPaths=/run`.
- **Card writes that remain.** The request file and the small result file of each operation (below 1 KiB each, the newest 32 kept, **Fact**). They hold the code and counts; the request file holds the path and is readable by root only. **Estimate:** a browsing session of 50 steps writes about 100 small files. F2 step 1 measures it with the method of AT-022.

## F-7. Limits

Serves ORB-FIL-004 ("Grenze in F1"), ORB-NFR-002, -007. Where the cards differ, the Raspberry Pi Zero 2 W decides.

| Limit | Value | Reason |
|---|---|---|
| Largest file shown as text | **1 MiB** (1,048,576 bytes). A larger text file is not shown in part; the page offers the download | Reading 1 MiB takes about 0.05 s uncached on the Raspberry Pi OS card (from 21 MiB/s, **Device observation**). The bound is the page: 1 MiB of text is what a browser on a phone still scrolls well (**Estimate**, checked in F2) |
| Largest download | **1 GiB**, and **30 minutes** | Reading is not the bound: 21 MiB/s uncached on the Raspberry Pi OS card, 77 MiB/s on the Ubuntu card (**Device observation**). The network and TLS are, and they were not measured (no product code runs in F1). 1 GiB in 30 minutes needs 0.6 MiB/s. Both numbers hold: the specification asks for a size limit, and the time limit ends a stalled transfer |
| Entries of one directory | **200** per answer; **50,000** read per directory | Reading 2,660 names took 0.012 s and reading their facts 0.17 s on the Raspberry Pi OS card (0.008 s and 0.03 s on the Ubuntu card, **Device observation**). **Estimate:** 50,000 names in about 0.25 s, 200 facts in about 0.02 s. The largest directory below a candidate has 48 entries |

The largest file below a candidate today has 1.7 MB (Raspberry Pi OS card) and 8.4 MB (Ubuntu card, a log). Whether the numbers are right for the owner is [question 4](#open-questions-for-the-owner).

## F-8. Masking

**Withdrawn by R1.** The owner dropped the masking of file content. The section stays as the record of the first draft.

Serves ORB-FIL-004, ORB-LOG-002, ORB-SEC-007, AT-023, AT-029.

- **Where.** In the worker, before a byte leaves it. A compromised service then never holds the unmasked text of a view. Alternative: in the service (the masker would be testable in one place, but the secret would cross the boundary first). **Recommendation: at the root side.**
- **Patterns.** What exists (**Fact**): one expression, a value after `password`, `passwd`, `secret`, `token`, `api_key`, `authkey`, `auth_key` or `private_key`, replaced by `********`. **Proposal**, added: a value after `Authorization:` or `Bearer`; the password in an address of the form `scheme://user:password@`; tokens with a known prefix (`ghp_`, `github_pat_`, `xoxb-`, `xoxp-`, `AKIA`, `tskey-`, `sk-`); three-part tokens that begin with `eyJ`. The list lives in one package that the worker and the plugin contract share; a test lists every pattern with a case that must be masked and one that must not.
- **On a stream.** A match is at most 1 KiB long. The masker keeps the last 1 KiB of each piece until the next piece arrives, so a value that lies across two pieces is found. A replacement changes the length, so the answer has no fixed length and no ranges.
- **Text or not.** The first piece decides: text is valid UTF-8 without a NUL byte. A view of a file that is not text is `files_not_text`.
- **A secret by name or header** is refused whole (`files_blocked`), not masked (F-2).

**How download and masking fit together.** D-C75 puts view and download into the MVP.

| Option | Use | Risk |
|---|---|---|
| (1) View masked; every download unchanged | Full | The download hands out what the view hides. Masking would be for show |
| (2) Download of text only, masked | Photos, archives and documents cannot be downloaded | Lowest |
| (3) View masked; download of text masked; a file that is not text unchanged, after the name and content check | Full for photos, archives and documents; a text file that holds a secret arrives with `********` | A secret inside a file that is not text (an archive of keys) passes. A masked text file is not byte-identical to the original; the page says so |

**Recommendation: (3).** It is the only option that keeps both the sentence "Secrets in Dateiinhalten werden maskiert" for everything that can be read as text and a download that is useful. The page states under the download control that secrets in text files are replaced. [Question 3](#open-questions-for-the-owner).

**Residual, stated plainly:** a pattern list never finds every secret. The name rules, the hidden-entry rule and the administration mode are the stronger controls.

## F-9. Audit and write load

Serves ORB-FIL-004, ORB-SEC-006, -007, ORB-NFR-009, ORB-STO-007.

**Fact.** The audit file has fixed fields with closed sets and no free text, "so request data cannot reach the file" ([`AUTH.md`](../AUTH.md#audit-file)). Entries are buffered and written 30 s after the first unwritten one; kinds that repeat are aggregated per minute with a count.

| Access | Action | Target | Entry |
|---|---|---|---|
| The list of roots | none | | A state read like the other pages; only a refusal is recorded, aggregated |
| Listing | `files_listed` | `files/<root id>` | Aggregated: one entry per root, result and minute, with the count |
| View | `files_viewed` | `files/<root id>` | Aggregated the same way |
| Download | `files_downloaded` | `files/<root id>` | One entry per download, with the result and the correlation id |
| Refused (no mode, blocked, invalid) | the action of the access | `files/<root id>` or `files` | Aggregated per result |

- **The relative path is not recorded.** Options: (a) no path; (b) the first 16 hexadecimal digits of a hash of root id and path, so that an owner who knows a path can check whether it was read; (c) the path. (c) breaks the closed-set rule and writes personal names to the card. (b) keeps names out but can be guessed by anyone who has the audit file and the files. **Recommendation: (a).** [Question 5](#open-questions-for-the-owner).
- **Every access is recorded** in the sense of ORB-FIL-004: an aggregated entry counts every access of its minute. The acceptance text of F-13 says so, so the specification needs no other sentence.
- **Write load.** While a person browses: at most one entry per root, kind and result per minute. **Estimate:** below 2.5 KB per minute of browsing, nothing while the page is idle or closed. Downloads are bounded by their rate of 6 per minute.
- **The broker's record.** The four operations are reads that a page repeats. As for `tailscale.status` (**Fact**, ADR 0011-current 4.4), a listing or view has no line of its own and is counted in the summary lines per minute with the target `files/<root id>`; a download has a start and an end line.
- **Never recorded anywhere:** a name, a path, file content, a user name.

## F-10. The page

**Partly replaced by R1.5** (two panes; write functions in the administration mode). Routes, untrusted input and states stay.

Serves specification 7.1, 7.2, 7.4, ORB-GEN-001 to -003, ORB-NFR-011, ORB-PLG-012.

- **Place.** A core page "Dateien" (`#/files`) in the flat list of specification 7.2, **proposal:** after "Speicher". The entry exists when the running broker names the operations (ORB-GEN-004, ADR 0014 S2). The address never holds a root or a path; the position is kept in memory only, and a reload returns to the list of roots.
- **Look.** The frame and components of the refresh (elements S5, F1, F3, F5): compact rows, few explanatory texts. No tab "Freigaben", no list of shares (elements F2, F4).
- **Parts.** The list of roots as rows; a listing with a path line (each element a button), rows with an icon by kind, name, size and time, and "Weitere laden" after 200 entries; a text view in a plain element with a fixed-width font, lines wrapped; one download control per file.
- **Not there at all:** no control to upload, create, rename, move, delete, edit or share, not greyed and not reserved (specification 7.1, "Keine Fake-Funktion").
- **Untrusted input.** Names and content are set as text, never as markup; a name is cut for display with its full text reachable; content is never opened in the page as a document, image or frame. A download is sent with `Content-Disposition: attachment`, the fixed type `application/octet-stream`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` and the existing content security policy.

**Routes (proposal).** All need a session, the Host and Origin checks of ADR 0012 N5, and count against the connection bounds of N7.

| Route | Checks | Answer |
|---|---|---|
| `GET /api/v1/files/roots` | session | The roots that exist |
| `POST /api/v1/files/list` | session, CSRF, administration mode | `{root, path, after}` in the body; entries, counts, whether more follow |
| `POST /api/v1/files/view` | the same | `{root, path}`; the masked text and the facts of the last frame |
| `POST /api/v1/files/download` | the same | `{root, path}`; a ticket: 128 random bits, valid 30 s, bound to the session, used once |
| `GET /api/v1/files/download/<ticket>` | session and ticket | The file as an attachment |

A path travels in a request body, never in an address, so it reaches no history and no log of a device in between. The two steps of a download let the browser save a large file itself (the page never holds it in memory) while the request that names the file keeps every CSRF check. Another site cannot start or fetch a download: it has neither the session's CSRF proof nor a ticket.

**States:** loading, empty folder, error, not readable, too large for the view, not text, administration mode needed (the existing dialog, `withAdmin`), root missing, busy.

**Texts (Sie-form, text rules of [`UI.md`](../UI.md#text-rules); proposals).**

| Key | German | English |
|---|---|---|
| `navFiles`, `filesTitle` | Dateien | Files |
| `filesReadOnly` | Nur lesen. Oarfish ändert hier nichts. | Read-only. Oarfish changes nothing here. |
| `filesNoRoots` | Auf diesem Gerät gibt es keinen der festen Ordner. | None of the fixed folders exists on this device. |
| `filesEmpty` | Dieser Ordner ist leer. | This folder is empty. |
| `filesLeftOut` | {n} Einträge werden nicht angezeigt (versteckt oder gesperrt). | {n} entries are not shown (hidden or blocked). |
| `filesMore` | Weitere laden | Load more |
| `filesAdminNeeded` | Zum Öffnen brauchen Sie den Administrationsmodus. | Opening needs the administration mode. |
| `filesView` | Ansehen | View |
| `filesDownload` | Herunterladen | Download |
| `filesDownloadHint` | Geheimnisse in Textdateien werden beim Herunterladen ersetzt. | Secrets in text files are replaced in the download. |
| `filesMasked` | {n} Stellen wurden ersetzt. | {n} values were replaced. |
| `filesErr.files_too_large` | Die Datei ist zu groß für die Ansicht. Sie können sie herunterladen. | The file is too large to view. You can download it. |
| `filesErr.files_too_large_download` | Die Datei ist größer als 1 GiB und kann nicht heruntergeladen werden. | The file is larger than 1 GiB and cannot be downloaded. |
| `filesErr.files_not_text` | Diese Datei ist kein Text. Sie können sie herunterladen. | This file is not text. You can download it. |
| `filesErr.files_blocked` | Dieser Eintrag ist gesperrt. | This entry is blocked. |
| `filesErr.files_not_found` | Diesen Eintrag gibt es nicht mehr. | This entry no longer exists. |
| `filesErr.files_root_missing` | Diesen Ordner gibt es auf dem Gerät nicht. | This folder does not exist on the device. |
| `filesErr.files_directory_too_large` | Der Ordner hat zu viele Einträge. | The folder has too many entries. |
| `filesErr.busy` | Es läuft bereits eine Übertragung. Versuchen Sie es gleich erneut. | A transfer is already running. Try again in a moment. |
| `filesErr.files_read_failed` | Die Datei konnte nicht gelesen werden. | The file could not be read. |
| `filesKind.link` | Verknüpfung (wird nicht geöffnet) | Link (not opened) |
| `filesKind.other` | Kein Ordner und keine Datei | Not a folder or a file |

## F-11. Plugin roots

Serves ORB-FIL-005 (SOLL), ADR 0015 P4 and P8, [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) 2.6 and 11.2.

- **No plugin root in the first release of Files.** No plugin needs one yet.
- **The mechanism is fixed here.** Every root entry has the member `plugin`: empty for the core, or the id of a plugin of the compiled-in plugin table. A root with a plugin id is listed by `files.roots`, and accepted by the other operations, only while the broker's registry says that plugin is installed and active; otherwise it is `files_root_unknown`. The root side decides this, not the page.
- **Reserved, unchanged:** the provider contract `files.source` and `object.action` on `file` stay definitions. The step that fills them is the design stop of the first plugin that brings files (a candidate is the design stop before G10). Plugins never get `files.*` (ADR 0015 P4).
- **What F2 builds so that ORB-FIL-005 can be tested without a real plugin root:** the filter as a function of the root table and the registry, and class C tests that run it with a test table in which one root belongs to the diagnostic plugin `probe`: not listed and refused while `probe` is inactive, listed while it is active. The released table has no such root. On a device ORB-FIL-005 stays untested until a real plugin root exists; F2 says so.

## F-12. Threats

New threats only, in the form of ADR 0015 and ADR 0016.

| # | Threat | Control | Residual |
|---|---|---|---|
| TF1 | Path escape by `..`, a link, a mount or a race | The walk of F-3, kernel-checked per step; only the roots are in the worker's file system (F-4) | A kernel fault in `openat2` |
| TF2 | A link swapped in between listing and reading | The read walks again; links are never followed | None known |
| TF3 | A hostile file name (control characters, markup, direction marks, very long) | The name rules of F-3; names set as text; bounded length | A name that misleads by its plain letters |
| TF4 | Hostile file content shown in the page | Text only, never markup, never a document; 1 MiB; the content security policy | A text that persuades the reader |
| TF5 | A secret that the patterns miss | Hidden entries and secret names are blocked; private keys refused whole; administration mode | A secret in an ordinary text file with an unknown form, and any secret in a file that is not text |
| TF6 | A huge directory or an endless file (device, FIFO, sparse file) | Only regular files are read; no device in the sandbox; 50,000 entries; 1 GiB; 30 minutes | A sparse file costs time up to the limits |
| TF7 | A service that is taken over asks for every file while an administration mode is open | The root side enforces roots, block list, rates and limits whatever the service says; one download at a time | Everything the rules allow in the four roots can be read, slowly (TP1 of ADR 0014) |
| TF8 | Many parallel transfers on 512 MiB | One listing or view and one download device-wide; fixed pieces; no buffer of a whole file | The `MemoryMax=` line is text on the reference image |
| TF9 | A download fetched by another site or without a session | The request is a `POST` with the CSRF checks; the ticket is random, bound to the session, valid 30 s and used once; attachment, fixed type, no sniffing | A person who is tricked into downloading a file themselves |
| TF10 | Personal names in the audit | No path and no name in the audit or the broker's record (F-9) | The request file holds the path, root-only, until it is rotated out (the newest 32) |
| TF11 | A compromised worker | No network, read-only, only the roots, no program, no device; its only way out is the socket to the service | It can read hidden entries in the roots and send them to the service, which can show them to a signed-in person |
| TF12 | The read capability opens files by number | `open_by_handle_at` removed from the system call filter | **Assumption** until F2 step 1 shows the call refused on both cards |

## F-13. Acceptance criteria

**Replacement texts for specification 6.13** (proposal; German, in place of "Wird im Entwurfsstopp F1 festgelegt."):

| ID | New text of the acceptance cell |
|---|---|
| ORB-FIL-001 | Die Liste der Wurzeln ist einkompiliert (`home`, `media`, `mnt`, `srv`; ADR 0017 F-1). Eine Anfrage nennt eine Wurzel-Kennung und einen relativen Pfad; eine unbekannte Kennung und ein absoluter Pfad werden abgelehnt. Die Oberfläche hat kein Bedienelement zum Ändern. Eine fehlende Wurzel erscheint nicht. |
| ORB-FIL-002 | Tests weisen nach: Die Sperrliste und die Namensregeln für Secrets (ADR 0017 F-2) gelten auf der Root-Seite für jede Operation und jedes Pfadelement; ein gesperrter Eintrag wird weder gelistet noch gelesen, auch nicht über einen Mount oder Bind-Mount; Gerätedateien, Sockets und FIFOs werden nie geöffnet. |
| ORB-FIL-003 | Tests weisen nach: `..`, absolute Pfade, Symlinks, Mount-Übergänge außerhalb der Mount-Regel und ein Austausch während des Zugriffs führen nie aus der Wurzel; Symlinks werden gelistet, aber nie verfolgt; Namen mit Steuerzeichen oder ungültigem UTF-8 werden abgelehnt (ADR 0017 F-3). |
| ORB-FIL-004 | Listen, Ansehen und Herunterladen sind Operationen des Katalogs mit Administrationsmodus. Jeder Zugriff steht im Audit mit Operation, Wurzel, Ergebnis und Korrelations-ID, ohne Pfad und ohne Namen; Listen- und Ansichtszugriffe dürfen je Wurzel und Minute zu einem Eintrag mit Anzahl zusammengefasst werden, jeder Download hat einen eigenen Eintrag. Text wird auf der Root-Seite maskiert, in der Ansicht und im Download. Grenzen: 1 MiB für die Ansicht, 1 GiB und 30 Minuten je Download, 200 Einträge je Antwort; kein Prozess hält mehr als einen Teil von 64 KiB. |
| ORB-FIL-005 | Eine Wurzel mit Plugin-Kennung wird nur gelistet und nur bedient, solange das Plugin aktiv ist; ein Test mit einer Testtabelle weist beide Fälle nach. Das erste Release enthält keine Plugin-Wurzel. |

**AT-029** keeps its text ("Kein Verlassen der Wurzel, Sperrliste, Symlinks, Maskierung"). Its test list:

| Class | Cases |
|---|---|
| C, escape | `..` alone, in the middle and encoded; an absolute path; an empty element; a link to a file outside, to a directory outside, to a file inside; a link in the middle of the path; a directory swapped for a link during the walk; a bind mount of a blocked directory below a root (in a test namespace where the runner allows it, otherwise class D) |
| C, block list | Every entry of the list; a hidden name at each level; every secret name pattern in upper and lower case; a file with a private-key header; a device node, a socket and a FIFO are listed as `other` and never opened |
| C, names | 256 bytes; 33 elements; invalid UTF-8; each control and direction character; a name of markup is returned as text |
| C, masking | Every pattern, masked and not masked; a value across a piece boundary; a file that is not text; a view at exactly 1 MiB and one byte more; the download of a text file is masked |
| C, limits and audit | Entry 201; directory entry 50,001; the rates; `busy`; no path in the audit, the record or a journal line (a test greps for the fixture's names) |
| C, plugin root | The two cases of F-11 |
| D, both cards side by side | The four roots as they are; a listing, a view and a download of a throwaway file that the test creates in a home directory beforehand and removes afterwards (owner step); the hidden entries are counted and not shown; a link and a FIFO made for the test; a drive below `/media` or `/mnt`; memory of the service and the worker during a download of 1 GiB; a browser that disconnects; the audit and the write load of a session of 50 steps |

## F-14. Build plan for F2

Every step tests on both cards side by side: the Raspberry Pi Zero 2 W with Raspberry Pi OS and the Raspberry Pi 5 with Ubuntu 26.04 (Ubuntu 26.04 only). A result from one card is incomplete.

| Step | Scope | Acceptance | Evidence | Stop |
|---|---|---|---|---|
| F2.1 Spike | Throwaway units on both cards: the sandbox of F-4 (only the roots visible, the capability, `open_by_handle_at` refused, the mount entry readable), `openat2` under the system call filter, the passed socket with systemd 259, throughput and memory of a stream through TLS, masker cost, card writes per operation | Each assumption of [the list](#assumptions-and-where-each-is-checked) answered by an observation | D | Report; the owner decides on any assumption that fails |
| F2.2 Root side | The class `files`, the four operations, walk, block list, mount rule, masker, limits; catalogue version +1 | The class C lists of F-13 pass; the catalogue test passes | C | Report |
| F2.3 Service and page | Socket, peer check, routes, ticket, audit; the page "Dateien" in both languages | Route, audit and page tests; no control that writes | C | Report |
| F2.4 Set, release, devices | The component set, the release, the class D list of F-13 | The update with the second confirmation passes on both cards; the class D list is recorded | D | Owner signs; owner confirms the tag |

**What a new worker class and new operations mean (Fact).** The broker and the worker are files of the component set. A new class and new operations are a new catalogue version (`install/catalogue.json`), so the set changes. The owner signs the new set offline ([`RELEASING.md`](../RELEASING.md), "Sign a component set (owner only)"), the update asks for the second confirmation, and one release carries it. The numbers are the next free ones when F2.4 runs.

Nothing is Verified before VER1. Files read-only is the first candidate for the cut line if the schedule needs one (D-C75).

## F-15. Changes to other documents (proposals; nothing is edited in this step)

| Document | Change | When | Step |
|---|---|---|---|
| Specification 6.13 | The first paragraph names the roots; the acceptance cells of F-13 | when accepted | F1, after the owner's answers |
| Specification 7.2 | The entry "Dateien" in the list | when built | F2.3 |
| Specification 12.3 | AT-029 unchanged; a pointer to this ADR | when accepted | F1 |
| Specification, version history | One line | when accepted | F1 |
| ADR 0014 | S4: the row `files.list`, `files.read` becomes the four operations; S1: the class with one capability; S7: the finding 7 above | when accepted (pointer), when built (as built) | F1, F2.2 |
| ADR 0015, `PLUGIN_CONTRACT.md` | 11.2 and 2.6 stay reserved, with a pointer to F-11 | when accepted | F1 |
| `ARCHITECTURE.md` | The class and the stream in the picture of the privileged service | when built | F2.2 |
| `AUTH.md` | Routes, audit actions and targets | when built | F2.3 |
| `UI.md` | The page, its texts and states | when built | F2.3 |
| `DEVELOPMENT.md` | The development mode's stand-in for the worker | when built | F2.3 |
| `ROADMAP.md` | The row F1, F2 | each step | F1, F2 |

## Not decided here

- A journal or log view (reserve, D-C69) and any root below `/var`.
- Writing, uploading, renaming, deleting, editing, searching content, network shares, roots released by the administrator (specification 4.3).
- The content of `files.source` and `object.action` on `file` (F-11).
- Following links inside a root, a switch for hidden entries beyond [question 6](#open-questions-for-the-owner), resuming a download.

## Open questions for the owner

As proposed; decided in [amendment A1](#amendment-a1-owner-decisions).

| # | Question | Options | Recommendation | Consequence |
|---|---|---|---|---|
| D-DRAFT-F1-01 | Which roots does the first release have? | (a) `home`, `media`, `mnt`, `srv`; (b) without `home`; (c) (a) and `/var/log` | **(a)** | (b) shows nothing on both cards today. (c) needs a log masker first |
| D-DRAFT-F1-02 | Who reads? | (a) root user id with one read capability, only the roots visible; (b) the same capability without the root user id; (c) no privilege | **(a)** | (b) is stricter but needs its own spike and a change of the worker pattern. (c) cannot open a home directory on either card |
| D-DRAFT-F1-03 | One step or two? | (a) F2 reads (two panes, view, download), F3 writes, each with a release; (b) everything in one step | **(a)** | With (a) Files is usable sooner and the risky part gets its own spike. With (b) one signing and one release less, and a later first release |
| D-DRAFT-F1-04 | What needs the administration mode? | (a) nothing for listing, viewing and downloading, the mode for every write function; (b) the sign-in for listing, the mode for content and for writing | **(a)**, as the owner said | (a) amends ADR 0014 S2: a session that is left open can read every allowed file. (b) asks for the password once per 15 minutes before a file opens |
| D-DRAFT-F1-05 | Do file names go into the audit? | (a) no, root and count only; (b) names for write functions only; (c) names always | **(a)** | The audit says that something in a root was read or removed, not what. (b) and (c) write personal names to the card and need a change of the audit's closed fields |
| D-DRAFT-F1-06 | Hidden entries | (a) a switch shows them, read-only; key stores stay blocked; (b) the same, and writable; (c) never shown | **(a)** | With (b) a taken-over service can plant a start file and run code as that user |

The limits of F-7, with 1 GiB for an upload, are taken as proposed unless the owner says otherwise; they can be changed until the build.

### Kurzfassung für den Eigentümer (Deutsch)

Files wird ein Dateimanager mit zwei Fenstern nebeneinander. Geschwärzt wird nichts mehr. Ohne Administrationsmodus kann man nur lesen, mit ihm auch ändern. Das ändert das Pflichtenheft, deshalb brauche ich sechs Antworten.

1. **Welche Ordner?** Empfehlung: vier feste Ordner. Das sind die persönlichen Ordner (`/home`), Wechseldatenträger (`/media`), weitere Laufwerke (`/mnt`) und bereitgestellte Daten (`/srv`).
2. **Wer liest?** Der Oarfish-Dienst selbst darf diese Ordner nicht sehen. Empfehlung: ein kurzlebiger Helfer mit genau einem Recht, nämlich lesen.
3. **Ein Schritt oder zwei?** Empfehlung: zwei. Zuerst kommt der Dateimanager zum Lesen und Herunterladen, danach das Ändern (neuer Ordner, umbenennen, verschieben, kopieren, löschen, hochladen). Das Ändern ist der heikle Teil und bekommt einen eigenen Versuch auf beiden Geräten.
4. **Wofür braucht man den Administrationsmodus?** Empfehlung, wie von Ihnen gesagt: Lesen geht mit der Anmeldung, jedes Ändern braucht den Administrationsmodus.
5. **Dateinamen im Protokoll der Aktionen (Audit)?** Empfehlung: nein, nur Ordner und Anzahl.
6. **Versteckte Dateien** (Name beginnt mit einem Punkt). Empfehlung: mit einem Schalter anzeigen, aber nie ändern. Schlüssel-Ordner wie `.ssh` bleiben ganz gesperrt.

Zwei Dinge gelten fest: Geändert wird nie als Root, sondern mit den Rechten des Besitzers des Ordners. Ordner, die Root gehören, kann Oarfish deshalb nicht ändern.

Nichts davon ist gebaut. Auf beiden Karten wurde nur gelesen und gemessen.

## Device facts (class D)

Read-only, on 2026-12-22, with one script that was run the same way on both cards from the development computer; it reads and prints numbers and operating-system paths only. Nothing was installed, written or changed, and no product code ran. No file name, user name or path below a home directory was printed or recorded.

**3a. System and candidates**

| Fact | Raspberry Pi OS card (Raspberry Pi Zero 2 W) | Ubuntu card (Raspberry Pi 5) |
|---|---|---|
| Operating system | Debian GNU/Linux 13 (trixie), Raspberry Pi OS | Ubuntu 26.04.1 LTS (resolute) |
| Kernel | 6.18.50, 64-bit | 7.0.0, 64-bit |
| systemd | 257 | 259 |
| Memory, swap | 425 MB, 425 MB | 4,074 MB, none |
| Security modules | capability | lockdown, capability, landlock, yama, apparmor, ima, evm |
| `protected_symlinks`, `_hardlinks`, `_fifos`, `_regular` | 1, 1, 1, 2 | 1, 1, 1, 2 |
| `openat2`, beneath: a plain name | opened | opened |
| `openat2`, beneath: `../etc`, `/etc`, `bin/../../etc` | refused, `EXDEV`, all three | refused, `EXDEV`, all three |
| `openat2`, no links: a link | refused, `ELOOP` | refused, `ELOOP` |
| `openat2`, no mount crossing and no magic links: a plain name | opened | opened |
| `openat2`, unknown flag | refused, `EINVAL` | refused, `EINVAL` |
| `/home` | exists, root, 0755, ext4; 1 directory, mode 0700; 16 entries at level 2 | exists, root, 0755, ext4; 1 directory, mode 0750; 7 entries at level 2 |
| `/home`, whole tree | 88 entries, 78 files, 10 directories, no link or special file, depth 4, longest name 33 bytes, largest directory 48 entries, largest file 1.7 MB, 2.9 MB in all | 11 entries, 7 files, 4 directories, no link or special file, depth 3, longest name 20 bytes, largest directory 7 entries, largest file 15 KB, 20 KB in all |
| `/home`, hidden entries at level 2; key-store directories | 8; 1 | 6; 1 |
| `/srv`, `/media`, `/mnt` | each exists, root, 0755, ext4, empty | each exists, root, 0755, ext4, empty |
| `/var/log` | 29 entries, 22 files, 1 link, depth 2, largest file 0.3 MB, 1.0 MB in all | 74 entries, 63 files, 1 link, depth 3, longest name 81 bytes, largest file 8.4 MB, 14 files above 1 MiB, 116 MB in all |
| Names that are not UTF-8 or hold a control character, all candidates | 0 | 0 |
| Mounts of real file systems | `/` (ext4, on the SD card), the boot partition (vfat) | `/` (ext4, on the SD card), the boot partition (vfat) |
| Further mounts (what the page Speicher would list as further) | none | none |

**3b. Measurement**

The large file is the largest regular file below `/usr/lib` and `/boot` that every user may read: a system library or module of 31.9 MB on the Raspberry Pi OS card, a kernel or firmware image of 75.0 MB on the Ubuntu card. The files differ, so the rows compare rates, not times. The first read is uncached as far as the card's state allowed (no cache was dropped, because that would change the card).

| Measurement | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| First read to `/dev/null`, pieces of 64 KiB | 1.449 s, 21 MiB/s; CPU 0.08 s | 0.928 s, 77 MiB/s; CPU 0.08 s |
| Read again, 64 KiB | 0.039 s | 0.014 s |
| Read again, 32 KiB | 0.037 s | 0.014 s |
| Read again, 256 KiB | 0.035 s | 0.016 s |
| Read again, 1 MiB | 0.040 s | 0.030 s |
| Largest system directory (package information) | 2,660 entries | 2,916 entries |
| Its names only | 0.012 s | 0.008 s |
| Its names with size, time, numeric owner and mode | 0.173 s; CPU 0.16 s | 0.033 s; CPU 0.03 s |
| A directory of about 1,000 entries (programs), names; with facts | 0.014 s; 0.103 s | 0.005 s; 0.051 s |
| Peak memory reported | 10.4 to 10.7 MiB | 11.8 to 12.1 MiB |

The memory row is the peak of the measuring program's fork, not of the reading command (finding 8). It is no evidence for the worker's memory.

**Not observed:** a drive below `/media` or `/mnt`; a stream through TLS; the sandbox of F-4; Ubuntu 24.04 (not available: every Ubuntu statement is Ubuntu 26.04 only).

## Sources read on 2026-12-22

- "openat2(2) — Linux manual page", Linux man-pages 6.20 (2026-07-02): the resolve flags, `EXDEV`, `ELOOP`, "Linux 5.6".
- Go source `os/root.go`, release branch 1.27: the type comment of `Root` (links followed inside the root; file-system boundaries, bind mounts, `/proc` special files and device files not prohibited).
- "systemd.exec", systemd 257.13: `TemporaryFileSystem=` with `BindReadOnlyPaths=`, `DynamicUser=`, `AmbientCapabilities=`, `ProtectHome=`. The sections on `SystemCallFilter=` sets and `OpenFile=` were not read in this step.

## Assumptions and where each is checked

| # | Assumption | Checked by |
|---|---|---|
| A1 | `TemporaryFileSystem=/:ro` with the binds of F-4 starts from the broker's sandbox as a transient unit, and the worker can read its mount entries | F2.1, both cards |
| A2 | `CapabilityBoundingSet=CAP_DAC_READ_SEARCH` with the root user id reads a home directory of mode 0700 and 0750 through a read-only bind | F2.1, both cards |
| A3 | `open_by_handle_at` can be removed from the filter and is then refused; `openat2` passes `SystemCallFilter=@system-service` | F2.1, both cards |
| A4 | `OpenFile=` works with systemd 259 as it did with 257 and 255, together with `PrivateNetwork=yes` | F2.1, the Ubuntu card |
| A5 | The service can listen on a socket in its runtime directory under `ReadOnlyPaths=/run`, without a change of its unit | F2.1 |
| A6 | The broker can record the end of a long worker as it does for package operations | F2.2 |
| A7 | 1 MiB of text is comfortable in a browser on a phone; a download through TLS reaches at least 0.6 MiB/s on the reference device | F2.1 and F2.4 |
| A8 | The mount rule's list of file-system types fits the drives people attach | F2.4, with one drive on each card |
| A9 | The card writes of a browsing session stay small against the budget of ORB-NFR-009 | F2.1, method of AT-022 |
| A10 | The worker's memory stays below 3 MB and the service's addition below 1 MB | F2.1 and F2.4 |

## Amendment A1: owner decisions

**A1 (2026-12-22).** The owner gave the direction of revision R1 in words and then chose "Zwei Schritte, Rest wie empfohlen" on a decision card. Recorded as [D-C136](../DECISIONS.md).

| Question | Decided |
|---|---|
| D-DRAFT-F1-01 | (a): the roots `home`, `media`, `mnt`, `srv` |
| D-DRAFT-F1-02 | (a): the root user id with one read capability, only the roots visible |
| D-DRAFT-F1-03 | (a): two steps. F2 reads, F3 writes, each with a release |
| D-DRAFT-F1-04 | (a): the session for listing, viewing and downloading; the administration mode for every write function |
| D-DRAFT-F1-05 | (a): no name and no path in the audit |
| D-DRAFT-F1-06 | (a): a switch shows hidden entries read-only; key stores stay blocked |
| Limits | As in F-7, and 1 GiB for an upload |

**What follows for the text above.**

- **F-5:** `files.list`, `files.view` and `files.read` need the session, not the administration mode. The rates and limits stay; they and the one-transfer rule are now the bound on a session that is left open. This amends ADR 0014 S2 for these three operations ([ADR 0014 A8](0014-privileged-system-service.md#amendment-a8-pointer-of-f1)) and adds a sentence to ORB-SEC-012.
- **F-2, F-8:** no masker and no check of a file's content. The name rules and the two key-store directories are the block for secrets.
- **F-13:** the acceptance texts in specification 0.4.17 are those of F-13 without masking, with reading on the session, and with the new row ORB-FIL-006 for writing. AT-029 loses "Maskierung"; its masking cases leave the test list, and the write cases are listed by the amendment before F3.
- **F-14:** F2 is the plan without the masker and with the page of R1.5. F3 starts with an amendment of this ADR (the operation table of R1.4) and a spike on both cards.
- **Threat TF7 changes:** a service that is taken over no longer needs an open administration mode to read what the rules allow in the roots; it needs it to write. The owner accepted this with question 4.

**Not changed by the owner's answer:** the cut-line sentence of D-C75; the block list of ORB-FIL-002; "never as root" for writing.

**Left open, named in D-C136:** [`PLUGIN_CONTRACT.md`](../PLUGIN_CONTRACT.md) 11.2 still says that the core masks secrets in what a provider returns. The contract is corrected with F2.

## Amendment A2: F2 as implemented

**A2 (2026-12-22).** Step 1 (listing, view, download; two panes) is built: catalogue version 7, `worker-7`, `broker-4`. It needs a new component set. Where it differs from the text above, A2 holds.

- **The sandbox of F-4 is built another way.** `TemporaryFileSystem=/:ro` for the root did not take effect in the spike on both cards: the worker saw the whole system. The unit now has `RootDirectory=/var/lib/oarfish-broker/empty`, an empty folder that the broker makes (root, 0700), and binds the roots, the worker program and what it needs into it. As a second barrier the worker ends with `files_read_failed` when it can see `/etc/passwd`. `ProtectHome=` is not set, because it would hide the root `home`. `RestrictSUIDSGID=` is not set for these two classes: its filter is expected to refuse `openat2`; this was not tried. The exact command lines are in [ADR 0014](0014-privileged-system-service.md).
- **Two classes instead of one.** `files` carries roots, listing and view, `files-transfer` the download, with the same rights. One worker of a class runs at a time, so a person can go on browsing during a download. A request for a busy class is tried again for up to about 4 s before the page says "busy".
- **Rates (F-5)** are counted only for a request that finds its class free.
- **`files.list` has the member `hidden`** (question 6). `.ssh`, `.gnupg` and the secret names of F-2 stay blocked with it.
- **The end of a stream.** The worker ends its side and waits up to 5 s for the service to close, so that the service can still compare its process id with the unit's `MainPID`.
- **The end of a download in the operations record** is written with the next request for files, because the broker does not live as long as a download. The service's own audit has the entry at once.
- **Routes (F-10).** `GET /api/v1/files` says whether the page exists and starts no worker. A download whose file changes or shrinks ends the connection, so that the browser reports it as failed.

**What is checked, and where.** Unit tests with a stand-in for the broker and the worker. The real service, broker and worker with the real units, in containers with systemd 255 (Ubuntu 24.04) and 259 (Ubuntu 26.04) on amd64: roots, listing, hidden entries, blocked and unknown places, a link, paging, view, a download of 200 MiB compared by hash, a download that was broken off, and browsing beside it. On both cards one spike of the reader before the change of the sandbox (class T).

**The final reader on both cards (class T, 2026-12-22).** The worker's code with test locations below `/run`, started with the unit properties of the class, by a test program in place of the service and the broker; systemd 257 (Raspberry Pi OS, Raspberry Pi Zero 2 W) and 259 (Ubuntu 26.04, Raspberry Pi 5). On both: the four roots, a listing of `/home`, hidden entries, a view, a refused link, key store and `..`, a download of 32 MiB equal by hash, a download broken off, the peer as the main process of the unit. From start to end of a small request: about 320 ms on the Raspberry Pi Zero 2 W and 60 ms on the Raspberry Pi 5. The worker's peak resident memory was 5.8 to 6.3 MB, above the 3 MB of assumption A10. Different from the product: the locations, `/srv` as a bound test folder, `/home` named as the system partition for the mount rule, and on Raspberry Pi OS `ExecPaths=` with `+`, because `/run` is mounted `noexec` there.

**The released version on both cards (class D, 2026-12-22, `v0.1.0-alpha.28`).** On one Raspberry Pi Zero 2 W (Raspberry Pi OS) and one Raspberry Pi 5 (Ubuntu 26.04), over HTTPS in the local network, with a test drive below `/mnt` (an ext4 image of 512 MB on a loop device, not a physical drive). The owner went through the page in a browser and reported every step as passed: opening the drive, viewing a text file, showing hidden entries, a link that cannot be opened, a folder with 250 files in pages, a download of 100 MiB. Read from outside: both downloads equal the originals by SHA-256; without a session `GET /api/v1/files` answers 401; every reader unit in the journal ended without a failure, and the service did not restart; the resident memory of the service was about 20 MB before and after.

**Not checked.** A physical extra drive on either card; idle CPU and write load on the cards. Nothing is Verified.

**Known limits.** A boot partition that is mounted somewhere below a root other than its usual place is not recognised as a system partition. With the switch for hidden entries, names such as `.netrc`, `.env` and `.git-credentials` are readable; they are not on the list of F-2.

## Amendment A3: design of step F3 (writing, selection, menu bar); proposal

**A3 (2026-12-23).** Status: **Accepted** (2026-12-24, with the owner's decisions of A3.13 and [D-C144](../DECISIONS.md); the build follows this amendment). This is the amendment that A1 and ORB-FIL-006 require before F3. It changes documents only; no code, catalogue, unit or component set is touched, and nothing was run on a card. It builds on R1.4, which it makes concrete, and on A2. Where A3 and R1.4 differ, A3 holds once accepted. The owner's wish for a "fully featured" manager (chat, 2026-12-23) is answered by the staging in A3.1; network shares are a baseline change of their own and have [ADR 0020](0020-files-network-shares.md).

Labels as above. Every number without a label is a proposal.

### A3.1 Scope: one step with everything (owner, 2026-12-23)

The owner chose "alles in einem": **one step F3, one gate, one release**, with every function below. The build may be cut into several pull requests inside that one gate, but nothing is released before all of it works on both cards.

| Part | Content | Where |
|---|---|---|
| Core | New folder, rename, move, copy, delete with a trash, upload; selecting several entries; drag and drop between the panes; menu bar, function-key bar, context menu; filter by name; "Eigenschaften" | A3.2 to A3.10 |
| Network shares | SMB and NFS shares that the broker mounts, used in Files | [ADR 0020](0020-files-network-shares.md) (a baseline change) |
| More functions | Edit a text file in the page, create a link, pack and unpack archives, change the mode of an own entry, trash and restore | A3.14 (baseline change: 4.3 lists editing and mode changes as not in the MVP) |

Owner change of an entry (`chown`) is not planned: it needs root, and writing is never root (D-C75 item 2).

### A3.2 The write class and one identity per operation

- **Class `files-write`**, a new worker class beside `files` and `files-transfer`. It starts with `CAP_SETUID`, `CAP_SETGID` and `CAP_DAC_READ_SEARCH` (to open the walk), no network, the roots bound **read-write** in its own file system (the two read classes keep them read-only), the same `RootDirectory=` sandbox as A2. One worker of this class runs at a time.
- **Identity.** The worker walks to the target directory with the walk of F-3 and reads the owner's user id and group id from the open descriptor. It then sets group list to empty, its group id and then its user id to those numbers, drops every capability and sets the bounding set empty, **before** it creates, renames, copies or removes anything. No account database is read (D-C39). The worker therefore has exactly the rights that the owner has on that directory, nothing more. A directory owned by root, or whose owner id is 0, is refused with `files_write_not_allowed` (R1.4).
- **One identity per operation.** Rename and move need the source's directory and the target's directory to have the same owner id, else `files_owner_differs`; a copy runs as the owner of the target directory and needs read rights of that user on the source; a delete runs as the owner of the directory that holds the entry. A move between two owners is "copy, then delete" as two operations, each with its own dialog.
- **Group rights.** Only the directory's group id is set, no further groups. A person who can write through a second group but not as owner gets `files_write_not_allowed`. This is a stated limit, not a hole.
- **Assumptions to check in the spike (class T, both cards):** A3-1 `RootDirectory=` together with the change of user works (the process must still reach its binds after the change); A3-2 `RestrictSUIDSGID=` stays unset for this class, as in A2, and `renameat2`, `openat2`, `mkdirat`, `unlinkat`, `fchmodat` pass the system call filter; A3-3 the process after the change cannot regain capabilities (read `CapEff`, `CapBnd` and `NoNewPrivs` from its own status file and fail the operation otherwise); A3-4 the owner rule on a mounted drive formatted by ST2 (top folder owned by the one ordinary account, ADR 0018 ST-5) and on a foreign exFAT or FAT stick (everything has the mount's owner).

### A3.3 The operations (catalogue: the next version; names are proposals)

All need the administration mode, the Host and Origin checks and CSRF as today. The arguments `root` and `path` are the validators of F-3; `names` is a list of 1 to 100 names, each under the rules of A3.4, all in the directory `path`.

| Operation | Arguments | Risk | Effect |
|---|---|---|---|
| `files.count` | `root`, `path`, `names` | L | Counts entries, bytes and links below the selection; changes nothing. Feeds every dialog. At most 10,000 entries are counted; above that the answer is `files_too_many` |
| `files.mkdir` | `root`, `path`, `name` | M | `mkdirat` mode 0755, never over an existing name |
| `files.rename` | `root`, `path`, `name`, `new_name`, `replace` | M | `renameat2` with `RENAME_NOREPLACE`, or without it only when `replace` is true for a file over a file |
| `files.move` | source `root`, `path`, `names`; target `root`, `path`; `replace` | M | One file system: `renameat2`. Another file system: copy, check, then delete as a single operation with one count |
| `files.copy` | as `files.move` | M | Copy as in A3.5 |
| `files.delete` | `root`, `path`, `names`, `expect`, `trash_percent`, `permanent` | **H** | Moves the selection into the trash (A3.5), or removes it for good when `permanent` is true or the trash cannot take it. `expect` is the count the dialog showed; the worker stops before the first change if the real count is higher |
| `files.upload` | `root`, `path`, `name`, `size`, `replace` | M | One file from the stream of A3.6 |
| `files.status` | none | L, session | State of the running write operation: step, done, total. The page polls it like a package operation (ADR 0016 A2) |
| `files.cancel` | none | M | Ends the running operation at the next entry. What is already done stays done |

**Why `H` for delete.** ADR 0014 S2 puts the removal of data at the level with a dialog that names what happens; the dialog names the number of entries and the bytes. Overwrite is not a separate operation but the argument `replace`, which is only set after the second question of A3.7.

**Limits.** 10,000 entries and 8 GiB per operation, 30 minutes, one operation at a time (`files_busy`), 1 GiB per upload (A1), at least 256 MiB stay free on the target file system for an upload or a copy (check before, and again every 64 MiB).

### A3.4 Names and places

- A new name is 1 to 255 bytes, valid UTF-8, with no `/`, no NUL, no control character, not `.` or `..`, no leading or trailing space. It does **not** begin with a dot (`files_name_hidden`): nothing hidden is ever created through Oarfish, because start files of a shell or a session are hidden files (R1.3, TF13). It does not match the secret names of F-2 (`files_blocked`): a file cannot be created, renamed to or uploaded as `id_rsa` or `secret.key`.
- The **source** of a rename, move, copy or delete is a visible entry that is not blocked. Hidden entries can be read through the switch but are never a source or a target of a write (ORB-FIL-006).
- Never an entry that is a mount point (`files_is_mount`), never a root itself, never a place outside the roots, never across a mount in a recursion (the device number is compared at each step; the entry is counted as skipped and the operation goes on without it).
- Links are entries. Rename, move and delete act on the link, never on its target, and no step follows one (`O_NOFOLLOW`, `RESOLVE_NO_SYMLINKS`). **Copy skips links and special files** and says how many in the answer. Hard links are copied as separate files. Extended attributes and ACLs are not copied.

### A3.5 How a copy and a delete work

- **Copy** reads with `O_NOFOLLOW`, writes a file under the temporary name `.oarfish-<random>` in the target directory (mode 0600 while it is written), `fsync`, sets the mode to the source's without set-user-id, set-group-id and sticky bits (new files otherwise 0644, folders 0755), sets the time of last change, then renames with `RENAME_NOREPLACE` (or over an existing file when `replace` is set). A copy that fails or is cancelled removes its temporary file; a copy of many files may leave the finished ones, and the answer says so. Chunks of 64 KiB, no process holds more than a chunk, and the memory of the worker stays near that of A2 (**Estimate:** 6 to 8 MB; checked in the spike).
- **Delete** opens the directory with `O_DIRECTORY`, lists it, and removes entry by entry with `unlinkat`, first the files and then the empty folders, relative to the open descriptor; nothing is resolved by name twice. A folder that other programs fill during the operation ends with `files_changed`, and the answer says what is left.
- **Trash (owner, 2026-12-23: a share of the space, set by the owner).** A delete moves the entries into a hidden folder `.oarfish-trash` (mode 0700, owner the identity of the operation) on the **same file system**, with `renameat2`, so it costs no copy and no space. For a drive or a share the folder is at the top of the mount; for the root `home` it is in the home directory of the owner. Each moved entry gets a number as its name and a small record (original root id, original path, time, size) beside it. If the entry is on another file system than any allowed trash folder, or the trash cannot hold it, the dialog says "Dieser Eintrag passt nicht in den Papierkorb und wird endgültig gelöscht" and needs the second confirmation (`permanent`).
- **The size is a percentage.** The setting "Papierkorb: höchstens {p} % des Speichers" (default **5**, allowed 0 to 20; 0 switches the trash off) is kept in the service's settings and sent with each delete as `trash_percent`; the worker checks the range. **The base is the size of the file system**, not its free space (a free-space base would shrink the trash exactly when it is needed). Before each move the worker removes the oldest trash entries until the new entries fit under the limit; it also keeps at least 256 MiB free by emptying the oldest entries first. An entry larger than the limit goes straight to the permanent path above. **Open point for the owner's later wording:** "verfügbarer Platz" was read as "size of the storage"; question 3 asks again in one line.
- **Restore and empty.** `files.trash_list`, `files.restore` (back to the recorded path; if that is gone or taken, to the root of the trash's volume under a free name, and the answer says where) and `files.trash_empty`. The trash folder itself is never listed in a normal listing (hidden name) and is only reachable through these operations, so the rules for hidden entries stay as they are. Trash entries are never executed, viewed or downloaded; restore first.

### A3.6 Upload

- Two steps like a download. `POST /api/v1/files/upload` with `{root, path, name, size, replace}` (all checks, the administration mode, the free-space check) answers a ticket: 128 random bits, valid 30 s, bound to the session, used once. `PUT /api/v1/files/upload/<ticket>` carries the body as a stream with an exact `Content-Length` that equals `size`.
- The service passes the body in chunks of 64 KiB to the write worker on the connected socket (channel K1, ADR 0015 A2) and holds no file itself. The worker writes to a temporary name, `fsync`, checks the number of bytes, then renames. A broken connection or a wrong length removes the temporary file. A temporary file older than one day with the prefix of A3.5 is removed by the next write operation in that directory.
- The type that the browser reports is never used; the executable bit is never set (R1.4, TF13).
- The page uploads several files one after the other; a drop of a whole folder from the desktop is not accepted in F3 (files only; `webkitGetAsEntry` differs between browsers).
- **Assumption (spike):** a 1 GiB upload through the TLS of the service does not exceed the memory budget of the Raspberry Pi Zero 2 W and finishes without a timeout of the connection bounds of ADR 0012 N7; the figure for the time is measured on both cards, not estimated.

### A3.7 The page

Replaces what R1.5 leaves open. The look is that of the owner's mockup V3.1 (not in the repository, D-C125 item 2) and the tokens of the refresh; the structure, not new colours.

**The frame** (after the example of a classic two-pane manager, shown only in the administration mode as far as it writes):

1. **Menu bar** on top of the two panes: *Datei*, *Bearbeiten*, *Ansicht*, *Gehe zu*, *Netzwerk*. On a narrow window it becomes one button "Menü".
2. **Path line and tools** of each pane as in R1.5.
3. **Function-key bar** below: `F2 Umbenennen`, `F3 Ansehen`, `F5 Kopieren`, `F6 Verschieben`, `F7 Neuer Ordner`, `F8 Löschen`, `F9 Menü`. Every key is also a button; a key whose function does not exist in the current state is not shown (specification 7.1).
4. **Context menu** on a row (right click, long press, or the key for the menu) with the same functions.

| Menu | Entries (without the administration mode only the first group of each is shown) |
|---|---|
| Datei | Ansehen, Herunterladen, Eigenschaften · Neuer Ordner, Neue Datei, Hochladen, Umbenennen, Bearbeiten, Löschen, Einpacken, Auspacken, Verknüpfung, Rechte |
| Bearbeiten | Alles auswählen, Auswahl umkehren · Kopieren, Verschieben (to the other pane) |
| Ansicht | Versteckte Einträge, Sortierung, Spalten, ein oder zwei Fenster, Aktualisieren |
| Gehe zu | Eine Ebene höher, Wurzeln, Anderes Fenster, Papierkorb |
| Netzwerk | Freigabe verbinden, trennen |

Without the administration mode the page offers one more entry, "Ändern freischalten", which opens the existing dialog (`withAdmin`). It is a working function, not a reserved one.

**Selection.** A row has a check box; Shift and Ctrl (Cmd) extend; the space key toggles; Insert and `*` as in the classic manager are not planned. Functions act on the selection, or on the row under the cursor when nothing is selected.

**Drag and drop.** Drag a selection to the other pane: copy; with Shift: move. The same dialog as with the keys follows (nothing happens on the drop alone). A drop of files from the desktop onto a pane is an upload.

**Dialogs, kept simple (owner rule).** One question, the numbers, two buttons.

- Copy and move: "{n} Einträge, {size}, von {from} nach {to}." Buttons "Kopieren" or "Verschieben" and "Abbrechen".
- Delete: "{n} Einträge ({size}) kommen in den Papierkorb." Buttons "In den Papierkorb" and "Abbrechen". When they do not fit or the trash is off: "{n} Einträge ({size}) werden endgültig gelöscht. Sie können das nicht rückgängig machen." Buttons "Endgültig löschen" and "Abbrechen"; the button is not the default one.
- **Menu rule (owner):** simple and clear: few entries, plain verbs, the same words as the buttons; no sub-menus deeper than one level.
- Name taken: "Es gibt schon einen Eintrag namens {name}." Buttons "Ersetzen", "Überspringen", "Abbrechen"; for a batch "für alle" as a check box. **Replace** needs this question; a folder is never replaced.
- A running operation shows one progress line with "Abbrechen"; the page stays usable for reading.
- **Words.** The interface says "Hardware", never "Gerät" (owner rule 2026-12-22). The texts of the dialogs are written with the page (key prefix `filesWrite`) and go through the text rules of [`UI.md`](../UI.md#text-rules).

**Search** is a filter by name in the open folder (client side over the entries already loaded, with a note when more follow). A search below a folder is not part of F3: it would be a long walk of a worker that only reads.

**Properties** shows name, kind, size, time, for a folder the count and size from `files.count`; owner and mode stay out (ORB-GEN-002, D-C39).

### A3.8 Audit

One entry per write operation: `files_created`, `files_renamed`, `files_moved`, `files_copied`, `files_deleted`, `files_restored`, `files_uploaded`, `files_cancelled`, target `files/<root id>`, result, count, bytes. No name and no path (A1, question 5). The broker's record is written at once for every write operation, not summarised per minute like reads (F-9): each is a change.

### A3.9 Threats (additions to R1.4)

| # | Threat | Control | Residual |
|---|---|---|---|
| TF17 | The worker keeps root rights after the change of user | The order in A3.2, the check of `CapEff` and `NoNewPrivs` after the change, a unit test on the order, and the spike A3-3 | A fault in the kernel |
| TF18 | A directory is swapped for a link during a copy or delete | Every step is relative to an open descriptor with `O_NOFOLLOW` | None known |
| TF19 | Oarfish used to fill a drive or exhaust the card | Limits and the free-space rule of A3.3, one operation at a time | Another program fills the drive at the same moment |
| TF20 | A name from a hostile source (a name with control characters, an enormous tree) | Name rules (A3.4), count limit, the dialog shows the count | None known |
| TF21 | Overwriting a file that something runs | `replace` only after the question; hidden entries and secret names are never a target; no executable bit | A visible script that its owner runs later (TF13) |
| TF22 | A mistaken delete | The count and bytes in the dialog; the button is not the default; the trash (A3.5) holds what fits under the percentage | A large entry, a drive with no trash, a permanent delete, and an emptied trash are gone |

### A3.10 Acceptance criteria for F3 (to be added to AT-029 and ORB-FIL-006 when accepted)

1. Without the administration mode every write operation is refused and the page shows no write control except "Ändern freischalten".
2. A directory owned by root, a hidden entry, a blocked name, a mount point and a place outside the roots are never changed (the trash folder is the one hidden place that the trash operations alone reach); a name that begins with a dot or matches a secret name cannot be created.
3. After the change of user the process has no capability and cannot get one (checked from its status file in a test).
4. Nothing is replaced without the second question; a folder is never replaced; delete and copy name the number of entries; the operation stops before the first change when the real count is higher than the confirmed one.
5. A link is never followed in any step; a swap during an operation never leaves the root.
6. An upload of 100 MiB and one of 1 GiB arrive with the same SHA-256; a broken upload leaves no file; an upload above the limit or without the free space is refused before data moves.
7. A delete moves into the trash while the entries fit under the set percentage and removes the oldest entries to make room; a restore returns an entry to its place or says where it went; 0 percent switches the trash off; an archive with a path that leaves the folder, a link, a device file or a bomb is not unpacked; a stale save of a text file is refused.
8. Everything above is shown on the Raspberry Pi Zero 2 W (Raspberry Pi OS, systemd 257) and on the Raspberry Pi 5 (Ubuntu 26.04, systemd 259), measured in the same way on both, with a mounted drive below `/mnt`. Nothing is called Verified before that (AGENT_RULES).

### A3.11 Build plan for F3

1. Owner's answers (given 2026-12-23, A3.13); this amendment becomes **Accepted** by the merge of its pull request, with the owner's decisions recorded in `DECISIONS.md` (next free number) and ORB-FIL-006 and AT-029 edited as A3.10 says.
2. **Spike F3.1 (class T, both cards, test locations only):** A3-1 to A3-4, the upload through TLS and its memory, one copy and one delete of 10,000 small files, timing on both cards.
3. **Build:** catalogue and class, worker, broker rules, service routes, page, tests (units, fuzz targets for names and paths, the containers with systemd 255 and 259), a component set that the owner signs, one release.
4. **Device test on both cards,** with a short click list for the owner, as for F2.

### A3.12 Changes to other documents when A3 is accepted (proposals)

| Place | Change |
|---|---|
| Specification 4.3 | The Files line becomes: "Ändern des Besitzers, frei gewählte Verzeichnisse als Wurzeln und Bearbeiten ganzer Dateien über 1 MiB" |
| Specification 6.13 | Extend ORB-FIL-006 and its acceptance text by A3.10; a sentence for the menu bar and the function-key bar |
| Specification 12.3 | AT-029 gets the write cases |
| `ROADMAP.md` | Row F3 names the one step of A3.1 |
| `DECISIONS.md` | One decision for the owner's answers |
| ADR 0014 | S1 (the class `files-write`), S2 and S4 (the operations of A3.3) |
| `docs/ui-refresh/elements.md` | Rows F3 and F4: the write elements move from "after the MVP" to F3 |

### A3.13 Owner decisions (chat, 2026-12-23)

| Id | Decision |
|---|---|
| D-DRAFT-F3-01 | **One step with everything:** core, network shares (ADR 0020), editor, links, archives, mode change, trash |
| D-DRAFT-F3-02 | Menu bar with a simple, clear menu and the function-key bar |
| D-DRAFT-F3-03 | A trash that the owner can set as a percentage of the storage (for example at most 5 %) |
| (ADR 0020) | Other computers' shares are connected; Oarfish shares nothing; the password is stored |

Still open, one line: the base of the percentage (size of the storage, as read here, or its free space).

### A3.14 More functions (part of the one step)

All in the administration mode, never as root, with the identity rule of A3.2, the names of A3.4 and the audit of A3.8.

- **Edit a text file.** Operation `files.save` (risk M). The page opens a file through `files.view` (limit 1 MiB, valid UTF-8, no NUL byte) in a plain text field, **no editor library**. `files.save` sends the whole text with the size and time of change that `view` returned; the worker refuses with `files_changed` if the file differs now. It writes a temporary name in the same folder, keeps the mode, `fsync`, and renames over the file; the previous version goes to the trash first (A3.5). Line endings stay as they were. Hidden, blocked and secret-named files are never editable. A file that is not text is not offered. "Neue Datei" creates an empty file (mode 0644) and opens it.
- **Create a link.** `files.symlink` (risk M): a name under A3.4 and a target text of 1 to 4096 bytes without NUL. A target that names the block list of F-2 or a secret name is refused. Oarfish never follows the link (F-3); it only sets it.
- **Pack and unpack.** `files.pack` and `files.unpack` (risk M), with the standard library only (`archive/zip`, `archive/tar`, `compress/gzip`); formats `zip`, `tar` and `tar.gz`. **Pack:** the selection into a new archive named by the owner, never over an existing name, links and special files skipped and counted, same count and size limits as a copy. **Unpack:** always into a **new folder** named after the archive (never merged into an existing one). Every entry name is checked by the rules of A3.4 as a relative path: absolute paths, `..`, hidden names, secret names and names that are too long are skipped and counted; links, device files and hard links inside an archive are skipped; mode bits become 0644 and 0755 without the special bits. Limits: 10,000 entries, 8 GiB unpacked, a ratio of at most 100 to 1 between unpacked and packed size (an archive that exceeds it stops with `files_archive_bomb`), and the free-space rule. On the Raspberry Pi Zero 2 W the CPU time is measured in the spike; the operation runs in the one write slot and can be cancelled.
- **Change the mode of an own entry.** `files.chmod` (risk M): permission bits for owner, group and others (read, write, execute) only; set-user-id, set-group-id and sticky bit are never settable. The identity is the owner of the entry's directory and must also own the entry (`files_owner_differs` otherwise). Optionally "auch in Unterordnern" with a count in the dialog. A dialog names what a changed execute bit allows. Hidden, blocked and secret entries are never changed. Oarfish never runs a file (TF13 holds).
- **Trash operations** `files.trash_list`, `files.restore`, `files.trash_empty` (A3.5); the percentage is a setting on the "Einstellungen" page, next to the other file settings.

**Threats added.**

| # | Threat | Control | Residual |
|---|---|---|---|
| TF23 | An archive writes outside its folder, or is a bomb | Name rules per entry, limits and ratio, a new folder only, links skipped | A small file that the owner later runs |
| TF24 | The editor overwrites a newer version | Size and time must match (`files_changed`), previous version into the trash | Two people editing within the same second |
| TF25 | A link or an execute bit prepares an attack on another user of the hardware | Block-list and secret targets refused, no special bits, administration mode, audit | A visible script in a home directory that its owner runs |
| TF26 | The trash is a hiding place or fills the drive | Hidden, 0700, a percentage limit and a 256 MiB reserve, emptied oldest first, reachable only through its operations | The trash holds data that the owner thought was gone, until it is emptied |

### A3.15 Spike results, step 1 (class T, both cards, 2026-12-23)

Run with a throwaway program (not in the repository) in a transient unit with the properties of the class, on the Raspberry Pi Zero 2 W (Raspberry Pi OS, systemd 257, kernel 6.18) and the Raspberry Pi 5 (Ubuntu 26.04, systemd 259, kernel 7.0), with test folders only. Same result on both.

| Assumption | Result |
|---|---|
| A3-1 `RootDirectory=` with the change of user | Works **if the worker opens the target directory as root before the change and then works only relative to that descriptor** (`mkdirat`, `openat`, `unlinkat`). A path lookup after the change fails: the empty root folder has mode 0700 and root as owner, so a normal user cannot pass `/`. Another reason to keep the descriptor walk of F-3 |
| A3-2 system call filter | `setgroups`, `setgid`, `setuid`, `prctl`, `mkdirat`, `openat` with `O_NOFOLLOW`, `unlinkat` pass `@system-service`. `renameat2` and `fchmodat` are **not yet tried** |
| A3-3 no way back | After the change: user and group id of the owner, empty group list, `CapEff` and `CapPrm` zero, `NoNewPrivs` 1, and `setuid(0)` fails. `CapBnd` keeps the three bits that the unit granted: emptying the bounding set needs `CAP_SETPCAP`, which the class does not have. With `NoNewPrivs` and a user that is not root, nothing can use the remaining bits; recorded as a residual, not a hole |
| Owner rule | A directory owned by root is refused before any change; a new file in the user's directory belongs to that user and group |

**Finding that changes the unit.** With `NoNewPrivileges=yes` set explicitly **and** a `SystemCallFilter=` in the same unit, systemd 257 and 259 started the process **without `CAP_SETUID`** in its effective set, so `setuid` failed (`CapEff` 0x44 instead of 0xc4). Without the explicit `NoNewPrivileges=` line the capability stays, and the filter alone is fine. **The class `files-write` therefore does not set `NoNewPrivileges=` in the unit; the worker sets `PR_SET_NO_NEW_PRIVS` itself right after the change of user** (checked: `NoNewPrivs: 1` afterwards). The unit test of the order in TF17 includes this.

**Still open for the spike F3.1:** `renameat2`, `fchmodat` and the filter; the owner rule on a drive formatted by ST2 and on an exFAT stick (A3-4); upload through TLS and memory; 10,000 small files in a copy and a delete with timing; the real worker with the `files-write` unit.

### A3.16 As built, and test on hardware (class T, both cards, 2026-12-24)

Where the build differs from the text above or fills a gap in it:

- **Rights.** The dialog shows what shall apply, not the current bits (listings carry no mode). With "auch in Unterordnern" a file below keeps its right to run only where the new bits also have it; none is added. Hidden, blocked and secret entries are skipped and counted.
- **Editor.** `files.save` is an operation of its own beside `files.upload`. The previous version goes to the trash as a second name before the new one takes its place, so the name is never missing; with the trash off or full the file is saved without it. A file with mixed line endings is not edited. A new file is an upload of nothing.
- **Links.** The target is at most 1024 bytes, so that the request stays below 4 KiB.
- **Archives.** Pack leaves out hidden and secret entries, links and special files. The ratio of 100 to 1 allows 16 MiB more, so that a small archive of compressible files opens.
- **Trash list.** At most 200 entries are shown, the newest first.

Tested with the worker in a transient unit with the properties of the class, not through an installed Oarfish: every operation including link, rights, save, pack and unpack of 200 MiB (zip and tar.gz, content equal) and an upload of 300 MiB. Pack and unpack of 200 MiB took about 21 s each on the Raspberry Pi Zero 2 W and 5 to 6 s on the Raspberry Pi 5. **Not tested:** the broker, the service and the page on hardware; upload through TLS and a browser; an upload of 1 GiB.

### A3.17 After the first review (2026-12-24)

- **A folder with a mount below it is not renamed,** as it is not moved or deleted.
- **The limits of A3.3 hold during a copy,** not only in the count before it. Left out entries count towards the limit of entries.
- **Where the trash is.** The highest folder above the entries, below the root, on the same mount and of the same owner: the home directory, the top of a drive, or a user's own folder on either. A restore goes only below that folder. This changes "top of the mount" of A3.5 for a drive under `/media/<user>/`, whose first folder belongs to root.
- **The delete dialog says** that old entries of the trash may be removed to make room (A3.5).
- **A folder goes with everything in it,** hidden entries and secret names too: A3.4 rules the chosen entry. Pack and unpack leave them out.
- **Leftovers.** A temporary name of a change that was killed is removed by the next copy, upload, pack or unpack in that folder. One change runs at a time, and a temporary name never holds the only copy of anything.
- **The count runs as the owner** of the folder where that is not root.
- **Record.** The broker writes that an operation was started; how it ended is recorded by the service. If the service stops in the middle, the end is missing.
- **Accepted as it is:** `files.count` belongs to the class of the changes and takes its one place for the time of the count.

### A3.18 A write reported an error through the installed page (2026-12-25)

Seen on the Ubuntu card with v0.1.0-alpha.32: "Neue Datei" answered an error, and the empty file was there. The service reads the MainPID of a worker's unit to check the peer of its stream (F-6), and the list of the units it may read did not have `oarfish-op-files-write.service`. So the service closed the stream of every operation of the write class. The tests before used the worker without the installed service. The unit is in the list now, and a test compares the list with the units that Files starts. Only the service changes. The write operations through the installed page are still to be tested on both cards with the release that carries this.

## Amendment A4: Files is a plugin, and the page follows the owner's design (D-C158)

**Status:** accepted with D-C158 when the pull request is merged. Where it differs from the text above, this amendment counts.

### A4.1 Off by default

- **F-10 changes.** The page exists while the plugin `files` is active ([ADR 0015](0015-plugin-system.md) A10). It is off after an installation and after an update, also where Files was used before.
- **Two locks.** The root side refuses each operation of files and shares with the code of the plugin check (`plugin_inactive`, `capability_not_granted`, `plugins_disabled`) and starts no worker. The service refuses its routes with `plugin_inactive` before it asks the root side; only `GET /api/v1/files` answers, with `available: false`. The lock of the root side is the one that counts.
- **After an update** the shares that were connected stay connected until Files is switched on and off once, or until each is disconnected: disconnecting needs the administration mode, which no update has.

### A4.2 Switching off

In this order, with the proof of the person who switches it off: a running transfer or change is ended as with "Anhalten"; each share is disconnected (a share in use is tried once more after a second); the plugin is switched off. A share that stays connected does not keep the plugin on; the page names it, or says that the state is not known. The list of the shares, their passwords, the trash and its size stay, also when the plugin is removed with its data: they are not data of the plugin.

### A4.3 The page

As described in [`UI.md`](../UI.md), "Files page". It replaces the menu bar and the visible row of function keys of A3.7; the keys stay. Search and filter work on what is loaded and read nothing from the hardware.

Left out of the owner's design, with the reason:

| Design | Here | Reason |
|---|---|---|
| Used space, people and access on the card of a share | State of the connection | They belong to a file server of its own |
| Number of elements per folder in the list | "Ordner"; counted on request in the details | One reading per folder |
| Number at the trash | None | The trash is readable only in the administration mode |
| Several files in one download | One file | One download runs at a time (F-5) |
| Two panes below each other in a narrow window | One pane and a choice | Less scrolling |
| WebDAV, cloud storage, synchronisation | Not there | Not part of the request |

### A4.4 Changes after the first use (owner request of 2026-12-26)

- The panes have only a narrow gap between them; the button that swapped them is gone. A click into a pane makes it the active one.
- The details are closed at first. "Freigabe verbinden" looks like the other buttons.
- `/srv` is called "Apps und Dienste" (before: "Bereitgestellte Daten"): the apps keep their data there while their storage is the system drive.
- **F-2 changes in what the page shows for a left out entry:** no count. "Versteckte anzeigen" stands below a list that leaves something out, and after it nothing is said about entries that stay blocked. The block list itself is unchanged.

### A4.5 Evidence

Class C: every operation against a plugin that is not installed, not active or without the capability, and against the emergency switch, with no worker started; the routes; switching off during a transfer and with a share in use; the page in jsdom and in headless Chromium at 1440, 1280 and 390 pixels, light and dark. Component catalogue 25. **Not verified on a device:** real shares, a restart after "Trennen", and the write operations through the installed page.

## Amendment A5: what a container uses stays where it is (owner request of 2026-12-26)

**Status:** accepted when the pull request is merged. No operation is new, so the catalogue stays; broker and worker change, so it needs a new component set.

The folders of the apps belong to the user of the engine and Files works with the rights of the owner of a folder. In the administration mode it could therefore delete, rename or move the data of an installed app.

- **Rule.** `files.delete`, `files.rename` and `files.move` are refused with `files_in_use` for an entry that a container of Podman uses, for every folder above it, and for what is in it. The whole selection is refused, no worker starts. A stopped container counts as well.
- **The person's own content stays theirs.** In a folder the app list calls `content` (music, films, audiobooks) and in a folder a person chose for an own container, the entries can still be deleted, renamed and moved; only the folder itself is held. The app's own folder with its password file and the copy before an update is held with all it contains.
- **Where it is decided.** In the broker, from `apps/folders.json` in its state folder. The worker of the containers writes that file from the mounts the engine reports: after each deploy, update and removal, and with a list when the containers are others than those recorded. A list with the same containers asks the engine nothing more.
- **When it is not known.** During a change, after a power cut in one, and with a file that cannot be read, everything below `oarfish-apps` counts as used. Without the file, as after the update that brings this, a change first has the containers listed once. Without a managed Podman nothing is held.
- **The page** gets `used` with the entries of a listing, from the broker and never from the worker of Files. It offers none of the three functions for them and names the apps that use the entry; above three it says "mehreren Apps", and "einer App" when it is not known which. The keys give the same sentence. The refusal of the broker is the one that counts.
- **The way to delete the data of an app** is the page Apps ([ADR 0019](0019-containers-plugin.md) A20). The folder of an app that was removed without its data can be deleted in Files.

Not covered: containers of Docker, whose class writes no file; more than 64 containers; and the functions that change content without taking the folder away (editing, uploading, unpacking and rights), which stay possible in the administration mode.

**Evidence.** Class C: the three operations against used, open, removed and similarly named folders, with no worker started; a missing, broken and marked record; the record through a list and a removal; the page in jsdom and headless Chromium. **Not verified on a device.**
