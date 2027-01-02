# ADR 0022: Backup plugin: one encrypted file with the settings of Oarfish, restored like a move to new hardware

- Status: **Accepted** (2026-12-24, the owner accepted the proposals of "Decided questions" and added the label of B-10). The scope is the owner's ([D-C146](../DECISIONS.md), specification 6.14, ORB-BAK-001 to -009). Nothing is built.
- Rests on [ADR 0009](0009-local-access-control-and-audit.md) (account, Argon2id), [ADR 0014](0014-privileged-system-service.md) (broker, workers, administration mode), [ADR 0015](0015-plugin-system.md) (plugins), [ADR 0018](0018-storage-management.md) (drives), [ADR 0019](0019-containers-plugin.md) (apps), [ADR 0020](0020-files-network-shares.md) (network shares).
- Release target: the release after the one with the file manager and the app templates (`v0.1.0-alpha.32`). The build starts after the write functions of Files and the network shares are merged.

## B-1. Shape

A First-Party plugin `backup` that can be left out. As with the other First-Party plugins, the plugin contributes the page, the menu notice and the capability; the collecting, encrypting and applying are typed operations of the root side. It has its own package in the code and can be worked on separately, but it is released and signed with Oarfish.

## B-2. What is saved

A closed list in the code, no paths from a request.

| Section | Content | Restored how |
|---|---|---|
| Account | user name, display name, start folder, password hash | B-6 |
| Settings | network reachability, tailnet access, notices, file settings, log and disk limits of apps, place for app data | written by the service through its own settings code |
| Hardware name | the name | offered; applied with the existing rename and its 3 minute confirmation |
| Shares | name, kind, host, share, user, password | added again with `shares.add` logic |
| Drives | name, file system identifier, mount point of the drives Oarfish mounts | mounted only when a drive with the same identifier is there; never formatted |
| Plugins | which are installed and switched on | installed again from the running release |
| Components | which programs Oarfish installed (engine, remote access, tools) | **offered for installation again** through the typed operations; never copied |
| Apps | template, port, data place | added again from the running release's template; the data is not in the backup |

Never saved: the operating system, packages, the TLS certificate and its key, sessions, the setup token, the broker's verifier and records, the audit, logs, caches, downloaded images, the sign-in of the remote access (the person signs in again), files on drives and shares.

Own containers, their variables and registry sign-ins are proposed elsewhere (ADR 0023, not yet accepted). If accepted, they join this list, the variables and sign-ins as secrets; images and app data stay out.

The root side's state files are never copied back. A restore states an intent, and the existing operations with their checks carry it out. This also keeps a backup from one hardware or release usable on another.

## B-3. File format

- One file, `oarfish-<date>.oarfish-backup`, at most 8 MiB.
- A clear header: magic `OARFISHBAK`, format version, Argon2id parameters, salt, nonce. The header is authenticated as additional data.
- The body: AES-256-GCM (Go standard library) over one JSON document with the sections of B-2, each with its own schema version. No archive format and no file names, so a file cannot write a path.
- Key: Argon2id (`golang.org/x/crypto`, already a reviewed dependency), proposed m = 64 MiB, t = 3, p = 1 (**Assumption**: fits the Pi Zero 2 W; measured in BK1 on both cards). A reader accepts parameters only within fixed bounds.
- Password: at least 12 characters, entered twice, never stored, never logged.

## B-4. Who sees the secrets

A worker of a new class `backup` receives the password on the connected socket (as `shares.add` does with the share password), reads the root parts, takes the service's parts from the request, encrypts, and returns **only ciphertext**. On restore it decrypts, returns a preview without any secret, and applies the root parts itself. The service never sees a share password. Plaintext exists only in the memory of the worker.

New operations, all in the administration mode: `backup.create` (M), `backup.inspect` (M), `backup.restore` (H). Audit: `backup_created`, `backup_restored`, with the target kind and the section names, no values.

## B-5. Targets

The worker returns bytes; no new code writes to drives.

- Download: the service hands the file to the browser.
- Drive or network share: the file is written and read with the write engine and the rules of Files (ADR 0017, ADR 0020), into a folder the person picks. A folder that Files cannot write is not a target.
- Restore reads from an upload or from a picked file.

## B-6. Restore

1. Pick the file, enter the backup password.
2. Preview: date, hardware name, release, sections, and what will differ here. A higher format or section version than the running release knows is refused; a lower one is read.
3. Choose the sections. Confirm.
4. Oarfish first writes a backup of the current state, with the same password, to the broker's state folder (0600, the last one only).
5. Order: account, settings, plugins, drives, shares; then the offers (programs, apps, hardware name). Each step goes through the existing operation and its check. A failed step stops the run; the changes of the run that can be taken back are taken back from the copy of step 4, and the page says what stayed.
6. Reachability: a restore never cuts the connection it runs on. A setting that would do that is shown and left to the person, with the existing confirmation window.

On new hardware the first-start assistant offers "restore from a backup" after the first account; it switches the plugin on and runs the same steps.

## B-7. The notice "settings not saved yet"

The service keeps a small marker file of its own (not in `settings.json`, so no schema change): set after each successful change of a saved item, cleared after a backup was written to a target or downloaded completely. While it is set, the user menu at the top right shows a dot and an entry "Einstellungen noch nicht gesichert" that leads to the page. A switch on the plugin's page turns the notice off; it is on by default. Without the plugin there is no notice.

## B-8. Threats

| | Threat | Answer | Rest risk |
|---|---|---|---|
| TB1 | The file is stolen and the password guessed | Argon2id, at least 12 characters, no unencrypted form | A weak password |
| TB2 | A changed or foreign file is restored | authenticated encryption, strict decoding, closed list, every value checked as if typed by hand, preview | A person restores a file they were given with its password |
| TB3 | Restore locks the person out | account proof (Q1), reachability rule of B-6, copy of step 4 | A forgotten password of the restored account: documented recovery of ADR 0009 |
| TB4 | A secret reaches a log or the page | secrets only in the worker, no values in audit and results, a test with a unique test password | Root on the hardware |
| TB5 | A taken-over service asks for a backup | administration mode at the root side; the password of the file is chosen by the asker, so this level is the protection | The rest risk of ADR 0014 S3 (a captured password) |
| TB6 | A crafted header uses up memory | fixed bounds before the key is derived, size limit | None known |

## B-9. Steps of the build (BK1)

1. BK1a: format, create and download, restore by upload of account, settings, shares.
2. BK1b: drive and share as targets, plugins, drives, apps and programs, the first-start entry, the notice.

Each step is tested on both cards with the unit properties of the worker. The proof of ORB-BAK-005 is a restore of one card's backup on the other. A new worker class means a new catalogue version and a newly signed component set.

## B-10. What is not saved is said where it matters

The data inside apps (containers and their folders) is **not** part of a settings backup. The page says so plainly, not only in a help text:

- on the page of the plugin, next to the button that creates a backup;
- in the preview of a restore, at the section Apps ("Apps are added again; their data is not included");
- in the report after a restore.

The same places say that the files on drives and shares are not included and that the remote access needs a new sign-in.

## Decided questions

| | Question | Decision |
|---|---|---|
| Q1 | Which password signs in after a restore? | The one from the backup, as in a move. The page asks for it once before it takes over the account; without it the current password stays and everything else is restored. |
| Q2 | Does a restore install the missing programs and apps by itself? | One list with a button "install all"; nothing is installed without that click. |
| Q3 | Sections to choose, or all or nothing? | All preselected, each can be left out. |

## Amendment A1 (BK1a): the worker of the class backup

- **Imports.** The workers import the standard library only. The class `backup` adds the file format of this module (`internal/backup`) and argon2 with what it needs, the same third-party code the broker carries (ADR 0014 S3). This widens what a root program contains; the owner decided it on 2026-12-24.
- **Input.** The class gets the connected socket of the service with `OpenFile=`, as the classes of Files do. The password and the parts of the service are read from it, never from the request file; the answer is one line with a code and a size, then the file. No result file. The service accepts only the main process of that unit, so the unit is one of those whose MainPID it may ask for.
- **Catalogue** 22 adds `backup.create` (risk M, administration mode, at most 6 a minute).

The vector of the class is kept in ADR 0014, where the test `TestWorkerArgvMatchesTheADR` reads it.


## Amendment A2 (BK1a): the restore runs in the service

**Proposed**, accepted when the pull request with the restore is merged. It replaces, for the restore only, the last part of B-4, the operations `backup.inspect` and `backup.restore`, and the order of B-6 item 5.

- **Who opens the file.** The browser gives the service the file and its password, so a service that was taken over could open the file in any design. The service therefore opens it itself (same format code, one at a time) and no root program reads a file from outside. The broker gets no new operation: a share is added with `shares.add`, as if a person typed it. The catalogue is not changed again.
- **Routes.** `POST /api/v1/backup/inspect` (preview without a secret) and `POST /api/v1/backup/restore`, both in the administration mode, with the plugin switched on. File up to 256 KiB, request up to 512 KiB.
- **What BK1a applies.** Settings: update notice, share of the trash, limits of new apps. Network reachability and tailnet access are shown and not changed. Shares: those whose name is not there; one that fails does not stop the others. Account: name, password and profile.
- **Order.** Settings, shares, account: taking over the account ends the administration mode and the sign-in. Both passwords are checked before the first change.
- **Format.** The section account holds the account file and the profile; the section settings holds the settings file, the trash share and the limits of apps. Both are schema 1.
- **Not yet built (ORB-BAK-006).** The copy of the current state on disk before a restore and the return to it, also after a power cut. Today a failed settings step takes itself back, and the account change is all or nothing.
- **Audit.** `backup_restored`, and aggregated `backup_restore_failed`, target `plugins`, no values.

## Amendment A3: a capability of its own for the shares (D-C158)

- Files is a plugin and can be off. `backup.create` saves the shares as before. The restore reads and adds shares with a capability of its own, `files.shares`, and names Backup in the request. It gets neither `files.read` nor `files.write`.
- Where Backup was approved before, the page asks once for the new capability. Until then a backup is created, and a restore leaves out the shares and says why.
- A restore with Files switched off adds and connects the shares; they can be used in Files after it is switched on.

## Amendment A3: the choice of parts and a page of its own

The owner approved the design on 2026-12-26.

- **Choice.** `POST /api/v1/backup` takes `sections`, any of `account`, `settings`, `shares`; absent means all. The worker of the class backup reads and writes the chosen parts only. No new operation and no new catalogue number; the helper changes, so a newly signed component set carries it. An older helper ignores the choice and saves all three.
- **Page.** "Sicherung" has its own entry below "Speicher" while the plugin is on.
- **Later.** The list of apps and the data of apps are shown as not yet there. The data needs a step of its own: it can be many gigabytes and the apps must stop while it is copied.

## Amendment A4: notice, drive and share as targets, the copy before a restore (BK1b, first part)

For `v0.1.0-alpha.35`. All three are in the service and the pages: no new root operation, no new catalogue number, no change of a helper.

- **Notice (B-7, ORB-BAK-007).** Instead of a marker that every change sets, the service keeps a hash of each part as it was last saved and compares it with the part as it is: account and profile, the settings it saves, and the list of shares without their passwords. A change that is taken back again is not "not saved", and a change by any way, also the recovery on the command line, is seen. A part counts as saved when the page says that the file has reached its target (`POST /api/v1/backup/saved` with the id of the made backup); a download counts when the browser has the file. A backup of some parts clears only those. The switch is on by default. The state is asked when a page is opened and when the user menu is opened.
- **Targets (B-5, ORB-BAK-003).** The page writes the file it received with the upload of Files and reads it with the download of Files, into or from a folder below `/media`, `/mnt` or `/srv`. The rules and the approval of Files hold; with Files off, only download and upload are offered. A new file gets the day and the time in its name and replaces none.
- **Copy before a restore (ORB-BAK-006).** Before the first change the service has a backup of all parts made with the password of the restored file and keeps it as `backup/before-restore.oarfish-backup` in its own state (0600, the last one only). If that fails, nothing is changed. The page offers it for loading; it is restored like any backup, with its sign-in password. **Not built:** an automatic return after a failed part or a power cut; the person loads the copy.

## Amendment A5: a drive and a folder name as the target (D-C201)

Replaces the choice of a folder in A4 "Targets". Only the page changes.

- **Drive.** The page offers the drives and the network shares below `/mnt`, the system drive, and "other folder" (a folder below `/media` or `/mnt` picked from lists). `/srv`, where the apps lie, is no longer offered as a target.
- **Folder.** A name, proposed as `oarfish-backups`. The page makes the folder with the change operation of Files (`mkdir`, never as root) and uses it when it is there already. No backup is made when the folder cannot be made.
- **System drive.** The folder lies in the home folder of the linked user, else of the only home folder there is. The page says that this backup is lost with the drive.
- **Reading.** A backup is still read from `/home`, `/media`, `/mnt` or `/srv`, so that an earlier file is found.

## Amendment A6: what was set per app and for Monitoring (D-C206)

- **Content.** A fourth section `apps` (schema 1): for each app of the list that is set up, port, memory step, log size, variables and the consent to automatic updates; for each own container its description. The settings section gains the settings of Monitoring: switch and interval of each check, the recording switch, the warning limits and the drive and folder of the history. The history itself, the apps and their data are not saved.
- **Who reads it.** The worker of the class backup reads the records of root, as for the shares; a record that does not read fails the backup. The values of variables are secrets and exist outside the encrypted file only in the memory of the worker. No new operation and no new catalogue number; the worker changes, so a newly signed component set carries it.
- **Restore.** As in A2 the service opens the file, so on a restore it sees the values of the variables, and hands them to the operation of the settings dialog. Each value goes through `containers.settings_set`, the plan and run of an own container, `containers.auto_set` or the settings of Monitoring, with their checks. Only apps and containers that are there are changed; the others are named, and the same file can be restored again after they are added. Nothing is set up, removed or downloaded by this. An own container is changed only where its image is the one of the file, and its folders stay as they are. The address of SafeBucket belongs to the hardware and is not saved. A recording that is on is not switched off by a restore.
- **Notice.** The service cannot read the values, so it counts the changes of app settings that it saw succeed.
- **Older releases** refuse a file with the section `apps` as one of a newer release.

## Amendment A7: existing folders of an app (D-C208)

- **Content.** An app in the section `apps` may name its existing folders (ADR 0019 A32): drive, path, place in the container and access. The files in them are not saved.
- **Restore.** They go through `containers.settings_set` with its checks. Where a folder is not there or cannot be used, the other values of the app are restored, the folders stay as they are here, and the report says so. A drive is known by its name, so on other hardware a folder of the same name and path is used.
- **Own containers** are restored as in A6: their folders stay as they are here.
