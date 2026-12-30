# ADR 0018: Storage management: drives, formatting, mounting and RAID 1 as typed operations that can never open the system drive

- Status: **Accepted** (2026-12-22, design stop ST2.0; D-C138, [amendment A1](#amendment-a1-owner-decisions), accepted by the merge of its pull request). Nothing of it is built, nothing is Verified.
- The owner's scope, given in chat on 2026-12-22: a page to manage the two NVMe drives of the Raspberry Pi 5, with formatting, and RAID 1 from two drives on. Both belong to the first step, not to a later one. The function is universal: it works with whatever drives a device has, and nothing in it is made for these two drives, this board or one system.
- Rests on [ADR 0008](0008-dashboard-metrics.md) (page Speicher, task ST1), [ADR 0014](0014-privileged-system-service.md) (S1 to S4, S7, S10, A4, A9) and [ADR 0017](0017-files.md) (F-1 to F-3: the root `mnt`). Written against `main` at `4a999bb` (catalogue version 8).
- This step changes documents only: this file, [`ROADMAP.md`](../ROADMAP.md) and, with the owner's decision, the specification, [`DECISIONS.md`](../DECISIONS.md) and a pointer in ADR 0014. No drive was written, mounted or changed.

Labels as in ADR 0017: **Fact** (code or an accepted document), **Device observation** (class D, read-only), **Documentation** (listed in [Sources](#sources-read-on-2026-12-22)), **Assumption** (checked by the spike of ST-9). Everything without a label is a proposal.

## Read this first

1. **The specification excluded this until D-C138.** Section 4.3 listed mounting, formatting and partitioning as not in the MVP, and ORB-STO-005 said that the MVP offers them not at all or read-only. The owner changed this baseline (A1).
2. **Section 5.3 conflicts with formatting.** It allows a storage change only with a way back. Formatting has none. The proposal is one named exception with stronger protection (ST-10), not a quiet reading of the rule.
3. **Both NVMe drives are empty** (**Device observation**): no partition table, no file system, and zeros in all four samples of 16 MiB of each. A step with mounting alone would have nothing to mount, so formatting has to be in the first step.
4. **The two drives cannot be told apart by model or size.** They are the same product with the same capacity. The page shows the kernel name, and the root side checks the identity of the drive again before it writes.
5. **RAID 1 works on the Ubuntu card with what is installed.** On Raspberry Pi OS the program `mdadm` is missing; the page offers to install it when a mirror is possible (ST-6).

## The proposal in ten lines

1. The page Speicher shows every drive of the device, with its state and details, in the layout of the owner's mockup V3.1 (ST-8).
2. "Einhängen" mounts a file system that is already on a drive, for example on a USB stick.
3. "Formatieren" erases a drive, puts one file system on it and mounts it. ext4 is the default; exFAT, Btrfs and XFS are offered where the device can handle them.
4. "Neues Array" joins 2 to 8 drives to a RAID 1. The operation carries the level, so that further levels can follow without a new shape.
5. What was mounted is mounted again after a restart, at `/mnt/<name>`.
6. A broken array raises an alert, and a new drive can be added to it on the page.
7. The system drive is shown and never offered. The worker that writes gets only the chosen drives as devices, so it cannot open the system drive even if a check were wrong.
8. A drive that holds anything needs the confirmation in the dialog, checked at the root side.
9. No path, program or option comes from a request; only ids, one short name, and a file system and a level from fixed lists.
10. One build step, one component set, one release, after a spike.

## ST-1. What exists

- **Fact:** the page Speicher is read-only. The service reads `/proc/self/mountinfo` and sysfs, and knows only drives with a mounted file system. An empty drive does not appear at all.
- **Fact:** ADR 0014 S4 plans `storage.mounts` (read-only). It is not built, and `storage.drives` below replaces it.
- **Fact:** Files (F2) enters a mount below `/mnt` when it is a whole file system of a drive and not on a system partition. A drive mounted here appears there without further code.
- **Fact:** Files will write with the rights of the owner of the target folder and never in a folder of root (ORB-FIL-006). A new file system belongs to root, so its top folder has to get another owner, otherwise step F3 could not write to it.

## ST-2. Which drives, and in which state

**Universal rule (owner, 2026-12-22).** Oarfish finds the drives of the device at run time and offers what each one allows. No model, size, count, slot, board or distribution is assumed or compiled in.

- A **drive** is every whole disk the kernel reports: NVMe, SATA, USB (sticks, disks, card readers), eMMC, a second SD card, and virtual disks (`nvme*n*`, `sd*`, `mmcblk*`, `vd*`). Loop, RAM and compressed-memory devices, optical drives and the boot areas of an eMMC are not drives. The kind is read from sysfs; an unknown kind is shown as "Laufwerk".
- **No further drive** is a normal case: the page shows the system drive only. **One** drive can be mounted or formatted, **two or more** also mirrored. Up to 16 are listed; if there are more, the page says how many are missing.
- Drives of different kind and size can be mirrored together; the dialog says which size results, and that a USB drive slows the mirror down.
- What a system lacks (a program, a kernel module) switches off only the function that needs it, with the reason on the page (specification: capabilities are detected, not derived from the name of the system).

| State | Meaning | Actions |
|---|---|---|
| `system` | The drive carries something the running system uses (ST-3) | details |
| `empty` | No signature of a partition table, file system, RAID or encryption | format, array |
| `available` | Holds a file system that can be mounted, not mounted | mount, format, array |
| `mounted` | Mounted by Oarfish | unmount |
| `array` | Member of an array | actions of the array |
| `other` | Holds something that cannot be mounted here (encryption, a member of an unknown array, an unknown file system) | format, array |
| `busy` | Mounted by the system or an administrator, or held by another device | details, with the reason |
| `failed` | Not readable, read-only or without a size | details, with the reason |

- **Partitions:** a drive with several file systems shows one line for each, and each is mounted on its own. Formatting always means the whole drive.
- **Details** ("Details" in the menu of a drive): model, kind, size, connection speed, temperature, partitions with file system, label and size, mount point. The temperature is read from the kernel's sensor files, which exist for both NVMe drives of the Ubuntu card (**Device observation**); a drive without a sensor shows none.
- **Never read or shown:** serial number, WWN, NVMe identifiers (as in ADR 0008).
- **Health (SMART):** ST-6a. The fourth tile of the page shows it.

## ST-3. The system drive

The worker decides for every request anew, from the kernel's tables and not from the request. A drive is `system` when a mount point of `/`, `/boot`, `/boot/firmware`, `/efi`, `/usr`, `/var`, `/home`, `/etc`, `/opt`, `/root` or `/srv`, a swap area, or a folder of Oarfish is on it. The way goes down through partitions, mirrors, mapped devices and loop files to every physical drive.

- **When the drive of `/` cannot be found, no drive is offered at all.**
- **Second barrier:** the unit that writes has `DevicePolicy=closed` and one `DeviceAllow=` line for each chosen drive. The kernel refuses to open any other block device, whatever the program does. The control-group feature for it is enabled in both kernels (**Device observation**).
- **This changes one sentence of ADR 0014 S1** ("No part of it comes from a request"). The argument list stays compiled in except for these lines. The broker builds them from kernel names that it found itself and that match a fixed pattern; no text of the request reaches the list.

## ST-4. The operations

| Operation | Class | Arguments | Risk | Proof |
|---|---|---|---|---|
| `storage.drives` | `storage-read` | none | L | session |
| `storage.mount` | `storage` | volume id, name | M | administration mode |
| `storage.unmount` | `storage` | volume id | M | administration mode |
| `storage.format` | `storage` | one drive id, name, file system, `erase` | **H** | administration mode, dialog |
| `storage.array_create` | `storage` | level, 2 to 8 drive ids, name, file system, `erase` | **H** | administration mode, dialog |
| `storage.array_add` | `storage` | array id, one drive id, `erase` | **H** | administration mode, dialog |
| `storage.array_remove` | `storage` | array id | **H** | administration mode, dialog |
| `storage.health` | `storage-health` | none | L | session |
| `storage.tool_install` | `storage-tools` (A2) | `raid` or `smart` | M | administration mode |

- **Ids:** a hash over the kernel name, the kernel's disk sequence number, the size and the state with its signatures. It is valid only as long as nothing changes. The worker computes it again; a difference is `drive_changed` and nothing is written. After opening the drive, the worker asks the kernel for the sequence number of the open device and compares once more.
- **`erase`** must be true for a drive that is not `empty`; otherwise the answer is `drive_not_empty`. The page can therefore never erase data because it showed an old state.
- **Name:** 1 to 11 characters `a` to `z` and `0` to `9`, starting with a letter. It is the label and the folder below `/mnt`. For a drive that has a label, the page proposes the label in this form. A name that exists is `name_taken`.
- **File system:** `ext4`, `exfat`, `btrfs`, `xfs`. **Level:** `raid1`; any other value is `bad_request` until its step is built.
- **Refusals:** `drive_unknown`, `drive_changed`, `drive_system`, `drive_busy`, `drive_not_empty`, `drive_too_small`, `name_invalid`, `name_taken`, `filesystem_unsupported`, `volume_in_use`, `array_unsupported`, `array_too_small`, `storage_failed`, and the general codes.
- **Long operations** run on without the browser and report a phase, like the package operations (`op.status`).
- **Limits:** one worker of the class at a time; not during an Oarfish update, a package operation or a reboot (the shared lock of ADR 0011 B6); 10 erasing operations per hour.
- **Plugins and Assist never get these operations.**

## ST-5. Mounting and formatting

**Mounting an existing file system.** ext4, exFAT, FAT, NTFS, Btrfs and XFS, as far as the kernel of the device has them; both cards have all six (**Device observation**). A mount unit `mnt-<name>.mount` is written from a compiled-in text with checked values (the UUID and the type), enabled and started. Options: `nofail,nodev,nosuid,noatime`. For exFAT, FAT and NTFS, which know no owners, the files belong to the ordinary account of the device. A file system that the kernel mounts read-only because of errors is shown as such.

**The file systems for formatting**

| Shown as | Default for | Offered when |
|---|---|---|
| "ext4 (empfohlen)" | every built-in drive and every array | always |
| "exFAT · für Windows und Mac" | removable drives (USB stick, card) | always, not for arrays |
| "Btrfs · mit Prüfsummen" | — | `mkfs.btrfs` is there (Ubuntu card yes, Raspberry Pi OS card no) |
| "XFS · für große Dateien" | — | `mkfs.xfs` is there (Ubuntu card yes, Raspberry Pi OS card no) |

FAT32 is not offered (4 GiB per file), NTFS neither (made for Windows; exFAT covers the exchange).

**What formatting does**

1. Check id, state, system rule, name and file system. Open the drive exclusively; the kernel refuses a drive in use.
2. With `erase`: remove old signatures (`wipefs`).
3. Write a GPT with one partition over the whole drive (`sfdisk`, a fixed script). It is the common form: Windows and macOS would call a drive without it "not initialised".
4. Make the file system with a fixed argument list per type and the label; the top folder belongs to the ordinary account of the device.
5. Mount as above and read everything again: right place, right UUID, right owner. Only then is the answer `success`.

- **Two runs of the worker.** The new partition does not exist when the first run starts, so the device rule of ST-3 cannot name it. The broker therefore starts a second run for steps 4 and 5, with exactly the partition it finds on the chosen drive.
- **Owner of the top folder:** the one ordinary login account. Both cards have exactly one (**Device observation**). With none or several, the folder stays with root and the page says that Files can only read there.
- **Why a mount unit and not `/etc/fstab`:** each volume is one file of its own, and a mistake in it cannot damage the lines of the system. With `nofail` the mount is not ordered before `local-fs.target` and is only wanted by it, so the start continues without the drive (**Documentation**). The time limit for a missing drive cannot be set in a mount unit (**Documentation**), so the spike measures the start with a missing drive.
- **Unmounting** also ends the mounting after a restart. With open files the answer is `volume_in_use`; nothing is forced.
- **Old data** is gone for normal use after formatting, but not destroyed safely. Oarfish does not claim that.
- **Interrupted in the middle:** the drive shows as `empty` or `other` and can be formatted again. The system is not affected.

## ST-6. RAID 1

**The Linux software mirror (`mdadm`) with the chosen file system on top, ext4 by default.** The steps are those of ST-5 with one partition per member and the array created in between: metadata 1.2, internal bitmap, a fixed name prefix. The size is that of the smallest drive.

| Option | For | Against | Verdict |
|---|---|---|---|
| `mdadm` and ext4 | Installed on the Ubuntu card; keeps working with one drive; its state can be read from sysfs without a program | Does not notice silently wrong data | **Recommended** |
| Btrfs mirror | Checksums find and repair wrong data | With one drive missing it does not mount without a special option, so the volume would be gone after a restart; the tool is missing on Raspberry Pi OS | No |
| LVM or ZFS | Flexible | Much more to manage; ZFS is not in the kernel | No |

- **On every supported system.** When at least two drives could be mirrored and only `mdadm` is missing, the page offers "RAID-Unterstützung installieren". That is the typed operation `storage.tool_install` with the tool `raid`: exactly this one package, from the sources the system already has, without recommended packages (a mail server, for example), after a plan as in ADR 0016. Without the kernel module the button does not exist, and the page says in one line why.
- **The first alignment** copies one whole drive to the other in the background. The volume can be used at once; the page shows the progress. It is not skipped, because the manual advises against it (**Documentation**).
- **State without a program:** the service reads `array_state`, `degraded`, `sync_action` and `sync_completed` below `/sys/block/md*/md/`. These four file names join its allow-list.
- **A drive fails:** alert `raid_degraded` (critical) on the Dashboard and on Speicher: "Array daten: ein Laufwerk fehlt." Next step: "Laufwerk ersetzen".
- **Replacing:** `storage.array_add` takes failed or missing members out and adds the new drive, which must be at least as large as the array. It is refused while the mirror is complete.
- **Restart with one drive:** the mirror has to start with the remaining drive and mount by itself. The system's own rules do that after a short wait (seen on both cards, A2).
- **Dissolving:** unmount, remove the unit, stop the mirror, erase the marks on all members. All data is lost, and the dialog says so.
- **The dialog says once:** "Ersetzt kein Backup."
- **Later levels:** RAID 0, 5 and 10, as in the mockup, each with its own rules for size, failure and warning. The operation, the ids and the page are made for it; the level is chosen on the page as soon as there is more than one.
- **Not offered:** turning a volume with data into a mirror, spare drives.

## ST-6a. Health of the drives (SMART)

**NVMe: Oarfish reads it itself, no program needed.** Every NVMe drive answers one standard request with a fixed block of 512 bytes (Get Log Page, page 2). The worker sends exactly this one reading request and decodes the block; it is little code without a dependency. Tried read-only on both drives of the Ubuntu card: a complete answer in under 1 ms, as root only (**Device observation**).

**SATA and USB: the system's program `smartctl`** (package `smartmontools`). There the values differ by maker, and USB adapters need special ways that this program knows in long lists; writing that again would be much work and less reliable. When such a drive is there and the program is missing, the page offers "SMART-Unterstützung installieren": the typed operation `storage.tool_install` with the fixed tool `smart`, exactly this package, without recommended packages; both cards have it in their sources (**Device observation**). The worker runs it with a fixed argument list and reads its JSON output, bounded.

| Shown | NVMe | SATA, USB |
|---|---|---|
| In the row | "SMART 95 %" (100 minus the used life the drive reports) | "SMART in Ordnung" or "SMART Warnung"; a percent only when the drive reports its used life |
| In the details | temperature, spare, written data, hours, starts, unsafe power-offs, media errors | the same, as far as reported |
| Warning | a warning bit of the drive, spare below its threshold, used life from 90 %, media errors | the drive's own verdict, pending or unreadable sectors |

- **No value is made up** (ORB-STO-006): SD cards and drives that do not answer show nothing; a percent never comes from an estimate.
- **Operation `storage.health`:** no arguments, risk L, session; class `storage-health` with `CAP_SYS_ADMIN` and `CAP_SYS_RAWIO` (**Assumption** for the second, checked by the spike), the drives as devices, no network, no write access except its result. The reply never contains a serial number; the worker drops that field of `smartctl`.
- **When:** when the page Speicher opens, at most every 10 minutes, and on reload. A sleeping disk is not woken (`smartctl` has a mode for it). No timer: a warning on the Dashboard comes from the last reading and says when it was.
- **Not in this step:** starting self-tests.

## ST-7. The worker classes

| Class | Rights |
|---|---|
| `storage-read` | As `hostread`, plus read-only access to block devices (`DeviceAllow=block-* r`), because only a look at the drive itself shows whether it is empty. No capability. Runs `blkid` in its probing mode |
| `storage` | `CAP_SYS_ADMIN`, the chosen drives (ST-3) and mirror devices, write access to `/etc/systemd/system`; no network; runs `wipefs`, `sfdisk`, the four `mkfs` programs, `mdadm` and `systemctl` by fixed absolute paths, with fixed argument lists and an empty environment |

**Said plainly:** `CAP_SYS_ADMIN` and write access to the unit folder are close to full root rights. Creating a mirror and reading a changed drive again need the capability (**Assumption**, the spike tries without it for formatting alone). What limits this class is its closed list of operations, the device rule and its short life, not its sandbox. The alternative, asking the installed `udisks2` over the system bus, moves the same rights into a service that also accepts free options, and it is inactive on Raspberry Pi OS (**Device observation**).

**Only what Oarfish made is changed.** The broker keeps a list of its volumes (name, UUID, kind) in its state folder. Unmounting, mounting and removing work only for entries of that list whose unit file still has the text Oarfish wrote. Mounts of the system or of an administrator are shown, never touched. Removing Oarfish leaves drives, data and mount units as they are.

## ST-8. The page

The template is the page Speicher of the owner's mockup V3.1 (not in the repository, D-C125 item 2): its layout, cards, rows and menus, built from the existing tokens and components.

| Part | Content |
|---|---|
| Tabs | "Übersicht" and "Arrays" |
| Four tiles | Kapazität, Belegt, Arrays, SMART ("Alle gesund" or the number of warnings) |
| Card "Aktive Laufwerke" | Each array with level, state, file system, mount point and bar, its members below; then single mounted drives |
| Card "Verfügbar" | Drives that are empty or not mounted, each with **one** button ("Formatieren" or "Einhängen") and the menu "…"; "Neues Array" when at least two drives can be used |
| Card "System & Boot" | The system drive with a lock; beside it "Nicht verfügbar" with the failed drives, only when there are any |
| Row of a drive | Icon, kernel name, state as one word; below it one line "NVMe · 119 GiB · 53 °C · SMART 95 %"; at the right bar and percent when mounted |
| Menu "…" | Details, Einhängen or Aushängen, "Formatieren …" |
| Tab "Arrays" | Per array: used, free, size, members, progress of the alignment; menu "Laufwerk ersetzen …", "Array auflösen …" |

- **Few words.** A row has no sentences. A dialog has a title, one line that names the drive, its fields, at most one warning of one sentence, and two buttons. Explanations are in the documentation.
- **"Formatieren":** Name (proposal `daten`), Dateisystem, the warning "Alle Daten auf dem Laufwerk werden gelöscht." When the drive holds something, its content stands in the line under the title, and the button is enabled only after the tick "Daten löschen".
- **"Einhängen":** Name only.
- **"Neues Array":** one dialog instead of the three steps of the mockup while there is one level: drives, name, file system, the resulting size, the same warning.
- **Not taken from the mockup:** "Dateisystem prüfen", creating single partitions, a free mount point. They are not hinted at. The data check of an array ("Scrub") is taken since A3.
- **After success** the row shows the mount point as a link to Files.
- **Weitere Einhängepunkte** (memory, network) of today's page move below, closed.
- **Reading** happens when the page opens, after an action and on reload; used space and temperature come with the live data. An idle device starts no worker.
- Texts say "Hardware" and "Laufwerk", never "Gerät". Phone width, dark theme and keyboard use as on the other pages.
- **Audit:** operation, kind, count of drives, file system or level, result, correlation id. No name, model or UUID.

## ST-9. Build plan (step ST2)

1. **Spike on the Ubuntu card, with image files as drives, never with the real ones** (class T), after the owner's yes: rights really needed for formatting and for the mirror; the device rule refuses another drive; the unit with `nofail`; a mirror that starts with one member; whether a new mount is visible in the running service and in Files; formatting through `/dev` when names change; the two runs of ST-5; every file system of ST-5 made and mounted, and an exFAT stick read on Windows or macOS. On the Raspberry Pi OS card the same, with the installation of `mdadm` and its removal afterwards, after the owner's yes; memory is measured there. Table tests with synthetic sysfs trees cover the kinds no card has: USB, SATA, eMMC, a second SD card, virtual disks, none, one, and more than 16.
2. **Root side:** broker, worker, catalogue version 9, both classes, fuzz targets for the request and for the parsers of tool output.
3. **Service and page:** routes, alert, card, dialogs, both languages.
4. **Component set, signature, release,** then the check on the real drives. Formatting them needs the owner's word at that moment.

**The restart test with a missing drive is a stop point:** if the device does not come back within its normal time with a drive removed, the step does not ship.

### Acceptance criteria (proposal)

| Id | Criterion |
|---|---|
| ORB-STO-005 (new text) | Formatting and creating a mirror happen only in the administration mode, after a dialog that names the drive and its content; tests show that a drive with content is refused without `erase` |
| ORB-STO-008 (new) | The system drive is never offered and never writable: tests for `/` on SD card, USB, NVMe, on a mirror and on a mapped device, for an unknown `/`, and for a direct request with its id |
| ORB-STO-009 (new) | A volume is mounted again after a restart; a missing or broken drive never stops the start of the device or of Oarfish |
| ORB-STO-010 (new) | A mirror with a failed member keeps its data reachable, raises the alert, and is complete again after a new drive was added |
| ORB-STO-011 (new) | The function works with the drives that are there: tests with no, one, two, mixed and more than 16 drives of every kind of ST-2; no model, size, board or system name in the code decides what is offered |
| ORB-STO-012 (new) | An existing file system (ext4, exFAT, FAT, NTFS, Btrfs, XFS) is mounted without changing its content; the dialog for formatting offers only file systems the device can make, with a default that fits the kind of drive |
| ORB-STO-006 (new text) | NVMe health is read without an additional program; for SATA and USB the program can be installed from the page; a drive without reliable values shows none; hostile answers of a drive or of the program are refused by tests |
| All | A drive that changed between the display and the click is refused; no serial number reaches a page, a log, a record or a test file |

## Threats

| # | Threat | Control | Residual |
|---|---|---|---|
| TS1 | The wrong drive is formatted | Kernel name, model, size and content in the dialog; id and sequence number checked at the root side; device rule | A person who confirms the wrong one of two filled drives |
| TS2 | The system drive is formatted | ST-3: rule from the kernel's tables, nothing offered when unknown, device rule as second barrier | A fault in both |
| TS3 | A service that is taken over erases data drives | Administration mode, limits, record at the root side | With the captured password it can erase every drive that is not the system drive (TP1 of ADR 0014) |
| TS4 | A prepared USB drive attacks the parser of its content | Probing only in a worker without network and capabilities; foreign file systems are mounted only by a click, with `nosuid` and `nodev` | A fault in `blkid` or in a file system driver of the kernel |
| TS5 | A label or model text with control characters | Bounded, cleaned, shown as text | None known |
| TS6 | Programs with special rights or device files on the volume | `nosuid`, `nodev` | Programs without special rights can run |
| TS7 | A volume keeps the device from starting | `nofail`, ORB-STO-009 | Measured only on the two cards |

## ST-10. Changes to the specification (made with D-C138, except ADR 0008, which changes with the code)

- **4.1:** add "Laufwerke verwalten: Anzeigen, Ein- und Aushängen, Formatieren und RAID 1 für Laufwerke, die nicht das System tragen, im Administrationsmodus." **4.3:** "Frei gewählte Partitionen, Ändern des Systemlaufwerks und andere RAID-Arten als RAID 1."
- **5.3:** add "Ausnahme: Das Formatieren eines Laufwerks, das nicht das System trägt, hat keinen Rückfallweg. Es ist nur mit eigener Bestätigung zulässig, die Laufwerk und Inhalt nennt (ADR 0018)."
- **6.5:** ORB-STO-005 and -006 with the new text, ORB-STO-008 to -012.
- **ADR 0014:** S1 (the device lines), S4 (`storage.mounts` replaced), a pointer amendment. **ADR 0008:** the four sysfs names and the alert.
- **`DECISIONS.md`:** D-C138.

## Not in this step

RAID 0, 5 and 10 (next levels), several partitions on one drive, SMART self-tests, checking and repairing a file system, encryption, growing or renaming volumes, network shares, mounting a plugged-in stick without a click, moving the system to another drive.

## Open questions for the owner (answered in A1)

1. **D-DRAFT-ST2-01: when.** (a) Now, right after the next release and before the containers, as part of the MVP; (b) after the containers; (c) after the MVP. **Recommendation: (a).** The hardware is there, the file manager gains a real use, and containers can later keep their data on the drives.

The other choices (default file systems, `mdadm`, one partition over the whole drive, `/mnt/<name>`) are recommendations that count as accepted when this document is accepted.

## Device facts (class D)

Read-only, 2026-12-22. No serial number, address or name was recorded.

| Fact | Ubuntu card (Raspberry Pi 5) | Raspberry Pi OS card (Raspberry Pi Zero 2 W) |
|---|---|---|
| System, kernel, systemd | Ubuntu 26.04.1, 7.0.0, 259 | Debian 13, 6.18.50, 257 |
| System medium | SD card: `/` ext4, `/boot/firmware` vfat | the same |
| Further drives | two NVMe, same model, 119.2 GiB each, not removable, PCIe 5.0 GT/s x1 each | none |
| Content of the NVMe drives | no signature (`wipefs`, `blkid`); 16 MiB at the start, at 1 GiB, in the middle and at the end: only zeros | — |
| `mkfs.ext4`, `wipefs`, `blkid`, `systemd-mount` | present | present |
| `mdadm` | installed (4.5) | not installed, available from the system's source |
| Btrfs and XFS tools | installed | not installed |
| `mkfs.exfat`, `sfdisk` | present | present |
| Kernel modules for exFAT, NTFS, Btrfs, XFS | present | present |
| Temperature sensor of the drives | both NVMe, as kernel sensor files | — |
| `udisks2` | active | installed, inactive |
| SMART and NVMe tools | not installed, `smartmontools` available from the system's source | the same |
| Health page of the NVMe drives, read as root | both answer: no warning, spare 100 %, used life 5 % and 13 %, no media errors | — |
| Kernel: `raid1` as module, ext4 and loop built in, `CGROUP_BPF` | yes | yes |
| `/proc/mdstat` | missing until the module is loaded | the same |
| Disk sequence number in sysfs | present | present |
| `/mnt`, `/media` | empty, owned by root | the same |
| Ordinary login accounts | 1 | 1 |

The samples do not prove that every block is zero. They and the missing signatures say that nothing usable is on the drives.

## Amendment A1: owner decisions

**A1 (2026-12-22).** The owner gave the scope in chat (formatting, and RAID 1 from two drives on; universal, so that it works with the drives that are there) and chose "Nach alpha.28, vor den Containern" on a decision card. Recorded as [D-C138](../DECISIONS.md).

| Question | Decided |
|---|---|
| D-DRAFT-ST2-01 | (a): after the next release and before the containers, as part of the MVP |
| The other choices | As recommended, accepted with the merge of this document |

**Later the same day** the owner added: find and show drives with details, mount, format with a choice of sensible file systems and a sensible default, RAID 1 where it is technically possible, other levels later; SMART values, read by Oarfish itself or with a program that can be installed from the page; the page follows the mockup V3.1 and uses few words. The sections above hold this state.

The specification has the texts of ST-10 since version 0.4.19. ADR 0014 points here (A10).

## Amendment A2: ST2 as implemented

**A2 (2026-12-22 to 2026-12-24).** Class C unless said otherwise; nothing is Verified.

- **Operations.** As ST-4, catalogue version 9, worker classes as ST-7 (ADR 0014 A11). A change with two runs (format, create, add) goes to its second run when someone asks for its state; the service asks every 3 s until the end, so a closed page does not stop it.
- **Routes of the service.** `GET /api/v1/storage`, `GET /api/v1/storage/health` (kept for 10 minutes, `fresh=1` asks again), `POST /api/v1/storage/action`, `GET /api/v1/storage/operation`. The look needs a session, a change also the administration mode.
- **Audit.** Actions and results as ADR 0009 A14. The count of drives, the file system and the level of ST-8 are not recorded: the audit entry has no free field, and the action says what was done.
- **Temperature.** It comes with the health reading, not with the live data: the sensor files do not name their drive in a form the page could match.
- **"SMART auffällig"** instead of "SMART Warnung": the word list of the page has no "Warnung".
- **Unmounting** has no dialog. It loses nothing and can be taken back with "Einhängen".

**What the spike showed (class D, 2026-12-22 and 2026-12-23).** Raspberry Pi Zero 2 W with Raspberry Pi OS (kernel 6.18, systemd 257) and Raspberry Pi 5 with Ubuntu 26.04 (kernel 7.0, systemd 259). The broker and the worker ran as built, with the image files as the only drives they could change, in a state folder and under unit names of their own, and without the check of the grant. The real drives were read only.

| Question | Raspberry Pi OS card | Ubuntu card |
|---|---|---|
| A look at the drives | 1.8 s, the first one | 0.2 s, the first one |
| Device rule: another drive, the SD card and the NVMe drives, also for reading | refused | refused |
| Format and mount ext4 | 9.8 s, of it 7 s for two reloads of systemd; now one reload (6.4 s) | 3.1 s (2.1 s) |
| Other file systems | exFAT; existing FAT32 and NTFS mounted | exFAT, Btrfs, XFS; existing FAT32 and NTFS mounted |
| Unmount with an open file | `volume_in_use` | `volume_in_use` |
| Mirror: create, lose a member, replace it, dissolve it | works, the data stayed until the last step | the same |
| Start with one member and one single drive missing | the mirror and the drive that is there are mounted, the service runs | the same; the system's rule starts the mirror 30 s after its member appeared |
| Health of the drives | no such drive | both NVMe drives answered in 0.2 s |
| Install `mdadm` with `storage.tool_install` | works in the class `storage-tools` | was installed already |

What it changed:

- **Rights of `storage`:** `mdadm` needs its folder `/run/mdadm` and `CAP_MKNOD`. Without the capability it cannot open the new mirror.
- **Class `storage-tools`** (ADR 0014 A11.4) in place of `packages`: installing `mdadm` has the system build its start image anew, and under `packages` that failed. The new class also has more tasks: with 16 its scripts could not fork.
- **One reload of systemd** for each change in place of two. A mount first waits, for 10 s at most, until the system has made the link by UUID; before, a link that never came cost 90 s.

What to know:

- **After a restart** the mirror has another kernel number (`md127`). Nothing depends on it: ids and the list of volumes use the UUID.
- **A missing drive** leaves one job of systemd waiting for 90 s. It delays neither the sign-in nor the service; until then the system calls itself "starting".
- **NTFS:** the kernel gives the top folder of a mounted NTFS drive the mode 0777, whatever the mount says. Each local account can write there. FAT32 and exFAT follow the mount options (0755).
- **Not checked:** an exFAT stick on Windows or macOS, the memory of the worker on the Zero 2 W, SATA and USB with `smartctl`, and with them the need for `CAP_SYS_RAWIO`. The real drives are below.

**The check with the real drives (stop point 3, class D, 2026-12-24).** Raspberry Pi 5 with Ubuntu 26.04 (kernel 7.0) and two NVMe drives of 119 GiB behind one PCIe link, both empty before, formatted with the owner's word. The broker and the worker were built from the code of v0.1.0-alpha.30 with the same limits to a state folder and unit names of their own, without the check of the grant, and could change these two drives only. The page itself and the installed root side did not make these changes.

| Question | Result |
|---|---|
| A look | both drives empty, the SD card is the system drive; both answered with their health |
| Format and mount | ext4 7.5 s, exFAT 6.4 s, Btrfs 12.6 s (its module loaded for the first time), XFS 2.6 s |
| Write and read 1 GiB | 312 to 367 MiB/s and about 400 MiB/s, the limit of the link |
| Refusals | `drive_busy` for a mounted drive, `drive_not_empty` without `erase` |
| Mirror of both drives | 12.5 s, usable at once; the first copy runs on at about 200 MiB/s, 10 minutes for 119 GiB |
| Restart in the middle of the first copy | the mirror was mounted 5 s after the kernel's start with its content, and the copy went on where it was |
| Lose a member, then add the same drive again | lost: seen, the content stayed readable. Adding was refused with `array_too_small`; with the correction below it took 1.7 s, and the copy ran on for 10 minutes and ended whole |
| Dissolve the mirror | 1.9 s, both drives empty |
| Kernel log | no error of a drive or of the link |

What it showed:

- **A restart while a mirror copies takes 90 s longer** on Ubuntu. On the way down the unit `blk-availability` of the package `lvm2` waits for the end of the copy until systemd stops it. Nothing is lost.
- **A new drive of the same size was refused** (`array_too_small`). The check took off 2 MiB for the partition table, but on these drives it takes 1.3 MiB, and a drive of the same model has no more room than the lost one. The image files had whole MiB sizes and did not show it. The check now counts what `sfdisk` leaves. The installed worker of alpha.30 still has the fault; the correction comes with the next component set.
- **Temperature:** at 73 to 75 °C while a mirror copies, one drive comes near the limit it names itself (82 °C); at rest it had 61 °C. The page shows the value and does not judge it.
- **Btrfs:** the kernel logged "unable to release extent buffer" when it was unmounted. No error followed and the unmount succeeded; the cause was not looked for.

## Amendment A3: managing an array

**A3 (2026-12-25, owner's word on a decision card).** The page had the actions of an array in a menu that was not found, no way to make its file system anew, and nothing about checking it.

- **Buttons on the array** (tab "Arrays") in place of the menu: "Einhängen" or "Aushängen", "Prüfen" or "Prüfung stoppen", "Laufwerk ersetzen" (only while a drive is missing), "Neu formatieren", "Array auflösen".

| Operation | Class | Values | Risk | Needs |
|---|---|---|---|---|
| `storage.array_format` | `storage` | array id, name, file system, `erase` | **H** | administration mode, dialog |
| `storage.array_check` | `storage` | array id | M | administration mode |
| `storage.array_check_stop` | `storage` | array id | M | administration mode |

- **Neu formatieren** unmounts, erases the old signature, makes the file system on the array and mounts it. The array and its members stay, so no first alignment is needed. `erase` must be true, exFAT is not offered, and every check comes before the unmount. All data is lost; the dialog needs the tick "Daten löschen". A file system is changed only this way; nothing converts data in place. It counts as an erasing operation.
- **Prüfen** writes `check` to `md/sync_action`: the kernel reads every copy and counts where they differ. The volume stays usable. It is refused while a drive is missing or the array aligns or rebuilds. "Prüfung stoppen" writes `idle`. Nothing is repaired by the check; a read error is corrected by the kernel from the other copy. Ubuntu starts such a check every month on its own (`mdcheck_start.timer`, seen on the Ubuntu card).
- **The last check.** `storage.drives` reads `last_sync_action`, `mismatch_cnt` and, with `journalctl`, the kernel's line "check done" or "check interrupted" (older kernels: "data-check") of this array since the start of the system. The page shows "Letzte Prüfung" with the date and the differences, "abgebrochen", or "Seit dem Neustart keine". The result is not kept across a restart, because the kernel does not keep it and Oarfish keeps no history of its own.
- **Catalogue version 19.** The worker classes and their limits are as before (ADR 0014 A11). Audit: ADR 0009 A19.
- **Not in this step:** a check and repair of the file system (`fsck`), other RAID levels, changing the number of drives, resizing.

## Amendment A4: a failing drive

**A4 (2026-12-25, owner's word: an alert on the page Speicher, with the details in a log view, plain, and clear about what to do).** On the Ubuntu card both NVMe drives of a mirror, behind one PCIe switch, stopped answering in the same moment. The page said "Nicht aktiv" and the alert "ein Laufwerk fehlt", which was wrong: nothing could be read.

- **The kernel's lines.** `storage.drives` answers with `faults`: at most 40 lines of the kernel's log since the start of the system, each with its time, its kind (`down`, `lost`, `io`, `array`, `fs`) and its drive or array. They are read with `journalctl` like the last data check (A3), by the class `storage-read`, whose limits are as before. The worker matches fixed patterns, cleans and bounds the text and leaves the name of the hardware out. When many accesses failed, the causes are asked for alone, so that they are not pushed out. No line, no fault: nothing is derived from a missing journal.
- **The alert on Speicher** stands above everything else: what is wrong, "Das ist zu tun" in numbered steps, and "Log anzeigen", closed at first, with a copy button. It can be folded and closed (owner's word, 2026-12-25); closed, one line stays while the problem does, so that a failed array is never without a sign.

| Case | Found by | Tone |
|---|---|---|
| Array not readable | the kernel's state `broken`, or an array that is off and whose members all failed | critical |
| Array misses a drive | a missing member, no rebuild running | critical |
| Drive does not answer | drive failed, and a line `down` or `lost` | critical |
| Drive was gone for a moment | such a line, and the drive answers now | warning |
| Errors on a drive | a line `io`, and the drive is there | warning |

- **An array that cannot be read offers no button**, and instead of numbered steps one hint: check how the drives are connected (owner's word, 2026-12-30). The box is narrower for it. A line about a drive that is no longer listed raises nothing, because a stick that was pulled out writes the same lines.
- **Dashboard:** new alert `raid_failed` (critical) in place of `raid_degraded` when the kernel calls the array `broken`. It comes from the live data and points to Speicher.
- **Older root side:** it sends no `faults`; the alert then comes from the state alone, without a log.
- **Not in this step:** a message when nobody has the page open, faults from before the last start, changes to the power saving of drives.

## Sources read on 2026-12-22

- systemd 257, `systemd.mount`: https://www.freedesktop.org/software/systemd/man/257/systemd.mount.html (ordering with `nofail`, unit names, time limit only in `/etc/fstab`, folders are created).
- `mdadm(8)`: https://man7.org/linux/man-pages/man8/mdadm.8.html (metadata, bitmap, first alignment, adding and removing members).
- `mke2fs(8)`: https://www.man7.org/linux/man-pages/man8/mke2fs.8.html (owner of the top folder, label of at most 16 bytes, discard).
