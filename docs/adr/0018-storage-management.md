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
4. **The two drives cannot be told apart by model or size.** They are the same product with the same capacity. The page numbers them by their connection, and the root side checks the identity of the drive again before it writes.
5. **RAID 1 works on the Ubuntu card with what is installed.** On Raspberry Pi OS the program `mdadm` is missing; the page offers to install it when a mirror is possible (ST-6).

## The proposal in ten lines

1. The page Speicher gets the card "Laufwerke" with every drive, its state and what can be done with it.
2. "Einrichten" formats one drive with ext4 and mounts it at `/mnt/<name>`, also after every restart.
3. "Spiegeln (RAID 1)" does the same with 2 to 8 drives as one mirror.
4. "Trennen" and "Einbinden" unmount and mount; the data stays.
5. A broken mirror raises an alert, and a new drive can be added to it on the page.
6. The system drive is shown and never offered. The worker that writes gets only the chosen drives as devices, so it cannot open the system drive even if a check were wrong.
7. A drive that holds anything needs a separate confirmation, checked at the root side.
8. No path, program, option or file system type comes from a request; only drive ids and one short name.
9. No partition table is written; the file system uses the whole drive.
10. One build step, one component set, one release, after a spike.

## ST-1. What exists

- **Fact:** the page Speicher is read-only. The service reads `/proc/self/mountinfo` and sysfs, and knows only drives with a mounted file system. An empty drive does not appear at all.
- **Fact:** ADR 0014 S4 plans `storage.mounts` (read-only). It is not built, and `storage.drives` below replaces it.
- **Fact:** Files (F2) enters a mount below `/mnt` when it is a whole ext4 file system that is not on a system partition. A drive set up here appears there without further code.
- **Fact:** Files will write with the rights of the owner of the target folder and never in a folder of root (ORB-FIL-006). A new file system belongs to root, so its top folder has to get another owner, otherwise step F3 could not write to it.

## ST-2. Which drives, and in which state

**Universal rule (owner, 2026-12-22).** Oarfish finds the drives of the device at run time and offers what each one allows. No model, size, count, slot, board or distribution is assumed or compiled in.

- A **drive** is every whole disk the kernel reports: NVMe, SATA, USB (sticks, disks, card readers), eMMC, a second SD card, and virtual disks (`nvme*n*`, `sd*`, `mmcblk*`, `vd*`). Loop, RAM and compressed-memory devices, optical drives and the boot areas of an eMMC are not drives. The kind is read from sysfs; an unknown kind is shown as "Laufwerk".
- **No further drive** is a normal case: the page shows the system drive and one sentence. **One** drive can be set up, **two or more** also mirrored. Up to 16 are listed; if there are more, the page says how many are missing.
- Drives of different kind and size can be mirrored together; the dialog says which size results, and that a USB drive slows the mirror down.
- What a system lacks (a program, a kernel module) switches off only the function that needs it, with the reason on the page (specification: capabilities are detected, not derived from the name of the system).

| State | Meaning | Actions |
|---|---|---|
| `system` | The drive carries something the running system uses (ST-3) | none, with the reason |
| `empty` | No signature of a partition table, file system, RAID or encryption | set up, mirror |
| `ready` | Set up by Oarfish, not mounted | mount, format |
| `mounted` | Set up by Oarfish, mounted | unmount |
| `mirror` | Member of a mirror | actions of the mirror |
| `foreign` | Holds something Oarfish did not set up; the kinds are named, for example "2 Partitionen, NTFS" | set up or mirror, with the second confirmation |
| `busy` | Mounted, used as swap or held by another device, not by Oarfish | none, with the reason |
| `unknown` | Not readable, read-only or a contradiction between sources | none |

- **Mounting a foreign drive** without formatting it is not in this step. It brings owners, file systems and partitions of other systems with it and needs its own rules.
- **Shown:** kind, model, size, number, state, name. The number follows the order of the physical connections, so it stays the same after a restart as long as nothing is plugged differently. **Never read or shown:** serial number, WWN, NVMe identifiers (as in ADR 0008).
- **Health values** are not shown: no program that reads them is installed on either card, and ORB-STO-006 forbids guesses.

## ST-3. The system drive

The worker decides for every request anew, from the kernel's tables and not from the request. A drive is `system` when a mount point of `/`, `/boot`, `/boot/firmware`, `/efi`, `/usr`, `/var`, `/home`, `/etc`, `/opt`, `/root` or `/srv`, a swap area, or a folder of Oarfish is on it. The way goes down through partitions, mirrors, mapped devices and loop files to every physical drive.

- **When the drive of `/` cannot be found, no drive is offered at all.**
- **Second barrier:** the unit that writes has `DevicePolicy=closed` and one `DeviceAllow=` line for each chosen drive. The kernel refuses to open any other block device, whatever the program does. The control-group feature for it is enabled in both kernels (**Device observation**).
- **This changes one sentence of ADR 0014 S1** ("No part of it comes from a request"). The argument list stays compiled in except for these lines. The broker builds them from kernel names that it found itself and that match a fixed pattern; no text of the request reaches the list.

## ST-4. The operations

| Operation | Class | Arguments | Risk | Proof |
|---|---|---|---|---|
| `storage.drives` | `storage-read` | none | L | session |
| `storage.format` | `storage` | one drive id, name, `erase` | **H** | administration mode, second dialog |
| `storage.mirror_create` | `storage` | 2 to 8 drive ids, name, `erase` | **H** | administration mode, second dialog |
| `storage.mirror_add` | `storage` | mirror id, one drive id, `erase` | **H** | administration mode, second dialog |
| `storage.mirror_remove` | `storage` | mirror id | **H** | administration mode, second dialog |
| `storage.mirror_tool_install` | `packages` | none | M | administration mode |
| `storage.mount`, `storage.unmount` | `storage` | volume id | M | administration mode |

- **Drive id:** a hash over the kernel name, the kernel's disk sequence number, the size and the state with its signatures. It is valid only as long as nothing changes. The worker computes it again; a difference is `drive_changed` and nothing is written. After opening the drive, the worker asks the kernel for the sequence number of the open device and compares once more, so a drive that was swapped in between is not touched.
- **`erase`** must be true for a drive that is not `empty`; otherwise the answer is `drive_not_empty`. The page can therefore never erase data because it showed an old state.
- **Name:** 1 to 16 characters `a` to `z` and `0` to `9`, starting with a letter. It is the label and the folder below `/mnt`. A name that exists there is `name_taken`, also when it is only a folder.
- **Refusals:** `drive_unknown`, `drive_changed`, `drive_system`, `drive_busy`, `drive_not_empty`, `name_invalid`, `name_taken`, `volume_in_use`, `mirror_unsupported`, `mirror_too_small`, `storage_failed`, and the general codes.
- **Limits:** one worker of the class at a time; not during an Oarfish update, a package operation or a reboot (the shared lock of ADR 0011 B6); 10 changing operations per hour; 10 minutes per operation.
- **Plugins and Assist never get these operations.**

## ST-5. What setting up a drive does

1. Check id, state, system rule and name. Open the drive exclusively; a drive in use is refused by the kernel. Then close it and go on.
2. Remove old signatures (`wipefs`), only with `erase`, and let the kernel read the drive again so that old partitions disappear.
3. `mkfs.ext4` with a fixed argument list: the label, no question, the top folder owned by the ordinary account of the device.
4. Write a mount unit `mnt-<name>.mount` from a compiled-in text with two values, the UUID of the new file system and the name. Options: `nofail,nodev,nosuid,noatime`. Enable and start it.
5. Read everything again: mounted at the right place, right UUID, right owner. Only then is the answer `success`.

- **Owner of the top folder:** the one ordinary login account. Both cards have exactly one (**Device observation**). With none or several, the folder stays with root and the page says that Files can only read there.
- **Why ext4:** both systems have it built into the kernel and the tool installed (**Device observation**). There is no choice in the dialog. *exFAT* is for drives that move between computers, has no owners and no journal, and can follow.
- **Why no partition table:** nothing needs one, and one writing step less can fail. The price: Windows calls such a drive "not initialised". *Alternative:* a GPT with one partition, the common form; it adds a second program and a second identity to check.
- **Why a mount unit and not `/etc/fstab`:** each volume is one file of its own, and a mistake in it cannot damage the lines of the system. With `nofail` the mount is not ordered before `local-fs.target` and is only wanted by it, so the start continues without the drive (**Documentation**). The time limit for a missing drive cannot be set in a mount unit (**Documentation**), so the spike measures the start with a missing drive.
- **"Schnell formatieren" is all there is.** Old data is no longer reachable in normal use, but it is not destroyed safely. The dialog does not promise that.
- **Interrupted in the middle:** the drive has no complete unit, shows as `foreign` or `empty`, and can be set up again. The system is not affected.

## ST-6. RAID 1

**The Linux software mirror (`mdadm`) with ext4 on top.** The steps are those of ST-5 with the mirror created in between: metadata 1.2, internal bitmap, a fixed name prefix. The size is that of the smallest drive; the dialog says so when the sizes differ.

| Option | For | Against | Verdict |
|---|---|---|---|
| `mdadm` and ext4 | Installed on the Ubuntu card; keeps working with one drive; its state can be read from sysfs without a program | Does not notice silently wrong data | **Recommended** |
| Btrfs mirror | Checksums find and repair wrong data | With one drive missing it does not mount without a special option, so the volume would be gone after a restart; the tool is missing on Raspberry Pi OS | No |
| LVM or ZFS | Flexible | Much more to manage; ZFS is not in the kernel | No |

- **On every supported system.** When at least two drives could be mirrored and only `mdadm` is missing, the page offers "RAID-Unterstützung installieren". That is the typed operation `storage.mirror_tool_install`: exactly this one package, from the sources the system already has, without recommended packages (a mail server, for example), after a plan as in ADR 0016. Without the kernel module the button does not exist, and the page says in one line why.
- **The first alignment** copies one whole drive to the other in the background. The volume can be used at once; the page shows the progress. It is not skipped, because the manual advises against it (**Documentation**).
- **State without a program:** the service reads `array_state`, `degraded`, `sync_action` and `sync_completed` below `/sys/block/md*/md/`. These four file names join its allow-list.
- **A drive fails:** alert `raid_degraded` (critical) on the Dashboard and on Speicher: "Ein Laufwerk des Spiegels fehlt. Die Daten sind noch da, aber nicht mehr doppelt." Next step: "Laufwerk ersetzen".
- **Replacing:** `storage.mirror_add` takes failed or missing members out and adds the new drive, which must be at least as large as the mirror. It is refused while the mirror is complete.
- **Restart with one drive:** the mirror has to start with the remaining drive and mount by itself. The system's own rules do that after a short wait (**Assumption**; the units for it are installed on the Ubuntu card).
- **Dissolving:** unmount, remove the unit, stop the mirror, erase the marks on all members. All data is lost, and the dialog says so.
- **The dialog says once:** "Ein Spiegel schützt vor dem Ausfall eines Laufwerks. Er ersetzt keine Sicherung: Gelöschtes ist auf beiden gelöscht."
- **Not offered:** RAID 0, 5, 6 and 10, turning a volume with data into a mirror, spare drives.

## ST-7. The worker classes

| Class | Rights |
|---|---|
| `storage-read` | As `hostread`, plus read-only access to block devices (`DeviceAllow=block-* r`), because only a look at the drive itself shows whether it is empty. No capability. Runs `blkid` in its probing mode |
| `storage` | `CAP_SYS_ADMIN`, the chosen drives (ST-3) and mirror devices, write access to `/etc/systemd/system`; no network; runs `wipefs`, `mkfs.ext4`, `mdadm` and `systemctl` by fixed absolute paths, with fixed argument lists and an empty environment |

**Said plainly:** `CAP_SYS_ADMIN` and write access to the unit folder are close to full root rights. Creating a mirror and reading a changed drive again need the capability (**Assumption**, the spike tries without it for formatting alone). What limits this class is its closed list of operations, the device rule and its short life, not its sandbox. The alternative, asking the installed `udisks2` over the system bus, moves the same rights into a service that also accepts free options, and it is inactive on Raspberry Pi OS (**Device observation**).

**Only what Oarfish made is changed.** The broker keeps a list of its volumes (name, UUID, kind) in its state folder. Unmounting, mounting and removing work only for entries of that list whose unit file still has the text Oarfish wrote. Mounts of the system or of an administrator are shown, never touched. Removing Oarfish leaves drives, data and mount units as they are.

## ST-8. The page

The card "Laufwerke" stands first on the page Speicher, one tile per drive and one per mirror. Texts say "Hardware" and "Laufwerk", never "Gerät".

- **Tile:** "Laufwerk 1", kind, model, size, one badge with the state, for a mounted volume its name and the free space, and at most two buttons.
- **"Einrichten":** one field "Name" (proposal `daten`), one sentence "Das Laufwerk wird formatiert und unter /mnt/daten eingebunden", buttons "Einrichten" and "Abbrechen".
- **When the drive holds something,** the dialog names drive, size and content, and "Endgültig löschen" is enabled only after the tick at "Alles auf diesem Laufwerk löschen".
- **"Spiegeln (RAID 1)"** stands above the tiles when at least two drives can be used: pick the drives, one name, the same confirmation.
- **"Trennen"** with open files answers "Das Laufwerk wird noch benutzt"; nothing is forced.
- **After success:** a link "In Dateien öffnen".
- **Reading** happens when the page opens, after an action and on "Neu laden", never on a timer. An idle device starts no worker.
- **Audit:** operation, kind, count of drives, result, correlation id. No name, model or UUID.

## ST-9. Build plan (step ST2)

1. **Spike on the Ubuntu card, with image files as drives, never with the real ones** (class T), after the owner's yes: rights really needed for formatting and for the mirror; the device rule refuses another drive; the unit with `nofail`; a mirror that starts with one member; whether a new mount is visible in the running service and in Files; formatting through `/dev` when names change. On the Raspberry Pi OS card the same, with the installation of `mdadm` and its removal afterwards, after the owner's yes; memory is measured there. Table tests with synthetic sysfs trees cover the kinds no card has: USB, SATA, eMMC, a second SD card, virtual disks, none, one, and more than 16.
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
| All | A drive that changed between the display and the click is refused; no serial number reaches a page, a log, a record or a test file |

## Threats

| # | Threat | Control | Residual |
|---|---|---|---|
| TS1 | The wrong drive is formatted | Number, kind, model, size and content in the dialog; id and sequence number checked at the root side; device rule | A person who confirms the wrong one of two filled drives |
| TS2 | The system drive is formatted | ST-3: rule from the kernel's tables, nothing offered when unknown, device rule as second barrier | A fault in both |
| TS3 | A service that is taken over erases data drives | Administration mode, limits, record at the root side | With the captured password it can erase every drive that is not the system drive (TP1 of ADR 0014) |
| TS4 | A prepared USB drive attacks the parser of its content | Probing only in a worker without network and capabilities; no foreign file system is mounted | A fault in `blkid` or the kernel's own probing, which runs when a drive is plugged in, with or without Oarfish |
| TS5 | A label or model text with control characters | Bounded, cleaned, shown as text | None known |
| TS6 | Programs with special rights or device files on the volume | `nosuid`, `nodev` | Programs without special rights can run |
| TS7 | A volume keeps the device from starting | `nofail`, ORB-STO-009 | Measured only on the two cards |

## ST-10. Changes to the specification (made with D-C138, except ADR 0008, which changes with the code)

- **4.1:** add "Laufwerke einrichten: Formatieren, Ein- und Aushängen und RAID 1 für Laufwerke, die nicht das System tragen, im Administrationsmodus." **4.3:** "Partitionieren von Datenträgern, Ändern des Systemlaufwerks und andere RAID-Arten als RAID 1."
- **5.3:** add "Ausnahme: Das Formatieren eines Laufwerks, das nicht das System trägt, hat keinen Rückfallweg. Es ist nur mit eigener Bestätigung zulässig, die Laufwerk und Inhalt nennt (ADR 0018)."
- **6.5:** ORB-STO-005 with the new text, ORB-STO-008 to -011.
- **ADR 0014:** S1 (the device lines), S4 (`storage.mounts` replaced), a pointer amendment. **ADR 0008:** the four sysfs names and the alert.
- **`DECISIONS.md`:** D-C138.

## Not in this step

Foreign drives without formatting, partitions, exFAT, encryption, SMART values, growing or renaming volumes, network shares, automatic mounting of USB sticks, moving the system to another drive.

## Open questions for the owner (answered in A1)

1. **D-DRAFT-ST2-01: when.** (a) Now, right after the next release and before the containers, as part of the MVP; (b) after the containers; (c) after the MVP. **Recommendation: (a).** The hardware is there, the file manager gains a real use, and containers can later keep their data on the drives.

The other choices (ext4, `mdadm`, whole drive, `/mnt/<name>`, only empty or erased drives) are recommendations that count as accepted when this document is accepted.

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
| Btrfs tools | installed | not installed |
| `udisks2` | active | installed, inactive |
| SMART and NVMe tools | not installed | not installed |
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

The specification has the texts of ST-10 since version 0.4.19. ADR 0014 points here (A10).

## Sources read on 2026-12-22

- systemd 257, `systemd.mount`: https://www.freedesktop.org/software/systemd/man/257/systemd.mount.html (ordering with `nofail`, unit names, time limit only in `/etc/fstab`, folders are created).
- `mdadm(8)`: https://man7.org/linux/man-pages/man8/mdadm.8.html (metadata, bitmap, first alignment, adding and removing members).
- `mke2fs(8)`: https://www.man7.org/linux/man-pages/man8/mke2fs.8.html (owner of the top folder, label of at most 16 bytes, discard).
