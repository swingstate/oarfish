# ADR 0023: Apps: a signed app list, updates per app, the app mark "Verified", own containers and registry sign-in

- Status: **Accepted** (2026-12-24, by the owner's merge of its pull request; D-C147). The [questions](#questions-for-the-owner-answered) were answered on 2026-12-24. Documents only: nothing is built, nothing is Verified.
- Requirements: ORB-CNT-007 to -010, new ORB-CNT-012 to -017, ORB-SEC-007 and -012, ORB-NFR-016 and -017, UC-07, AT-017, new AT-032 and AT-033
- Builds on: [ADR 0019](0019-containers-plugin.md) (rootless Podman, templates), [ADR 0013](0013-release-keys.md) (offline keys, key list), [ADR 0020](0020-files-network-shares.md) N-6 (a stored password), [`VERIFIED.md`](../VERIFIED.md)
- Written against `main` at `4369a29` and the open pull request for app data folders (ADR 0019 A10). The numbers 0021 and 0022 are left to designs that are being written at the same time.

Labels: **Fact** (with its source), **Assumption** (with the step that checks it), everything else is a proposal.

## Read this first

1. Today an app is data compiled into the worker, and its id is a closed list in the broker. Every new app version therefore needs a component set, a signature and a release (**Fact:** `backend/cmd/oarfish-worker/deploy.go`, `backend/cmd/oarfish-broker/containers.go`).
2. The data moves into **one signed file, the app list**. It is signed offline by the owner and fetched apart from releases. A list can never widen what an app may do: that stays in the code of the root side.
3. "Verified" for an app is a mark of its own, for one app version on one hardware with one system. It says nothing about the support tier of the hardware, which stays "Compatible" (specification 3.6).
4. Own containers break one rule of ADR 0019 (C4, C6: nothing typed by a person reaches the engine). The rule becomes: **typed and checked fields, never an engine option or a command line; the only folders of the hardware a person can name are existing ones on a mounted drive** (D1a).
5. Going back after an app update is not only a matter of the image. An app may have converted its data; the old version then cannot read it. The design therefore copies the app's settings before every update.
6. Oarfish cannot hide a registry password from root on the hardware or from somebody who has the card. This is stated, not solved.

## A. The app list

### A1. The file

`release/apps/apps.json` in the repository, at most 256 KiB and 64 apps, parsed strictly (unknown members, members twice and trailing data fail).

| Member | Content |
|---|---|
| `schema_version`, `list_number` | the format; a number that rises with every signed list |
| per app: `id`, `name`, `summary` (de, en), `website`, `licence`, `version` | shown as text, never as markup |
| `image` | `repository@sha256:…` of a multi-architecture index, never a tag alone |
| `port`, `extra_ports` | the port inside; further ports only from a table in the worker |
| `folders` | name, path inside, and the kind: `state` (settings, database) or `content` (music, films, synchronised files) |
| `env`, `generated_secrets` | fixed values; names of secrets the worker makes itself |
| `memory_mb`, `min_free_memory_mb`, `architectures`, `health` | limits, and the path and time of the health check |
| `requires` | features of the root side the entry needs (for example a second container); an unknown one shows the app as "Braucht ein neueres Oarfish" and leaves the rest of the list usable |
| `state` | `offered` or `withdrawn` with a reason |
| `verified` | the marks of section C |

The schema has **no** member for a command, an engine option, a host path, a device, a capability, privileged mode or the host's network. The nine apps of D-C145 are the first list; their special needs (port 53, two containers) are designed in the amendments of ADR 0019 and appear here only as words of `requires`.

### A2. Signature

- The owner signs one line, `app-list <number> <sha256 of apps.json>`, with minisign in legacy mode, as with a component set (ADR 0013 R1). The word `app-list` keeps a signature from being used for anything else.
- **Key: a new offline key with the scope `apps`** (owner decision, 2026-12-24). ADR 0013 R2 foresaw further scopes; a verifier that does not know a scope ignores that entry and keeps the rest (**Fact:** R2, RK11). It needs one new key list signed by two root keys, once.
- Not the release key in GitHub: a taken-over account could then bring images onto every hardware. Not the component key: it signs code that runs as root and would come out of its storage for every small app update.
- No program, workflow or implementation agent reads, makes or moves a private key. The owner gets a script that prints what changed, takes the hash and signs, like the one for component sets.

### A3. Fetching and accepting

1. The service downloads the list and its signature anonymously from the default branch, the same way as the key list (ADR 0013 R3): when a person presses "Nach App-Updates suchen", and at most once in 24 hours when the page Apps is opened, if the update notice is on. No timer.
2. The service is not trusted with the result. A worker without network reads the two files from one fixed place, verifies them against the stored key list and keeps them root-owned (`/var/lib/oarfish-broker/apps/`). Only this copy counts for a deploy.
3. A lower number is refused (`app_list_old`), the same number must be byte-identical. The exact bytes of the list in use are accepted without looking at the signature beside them: they are trusted already, and nothing changes. Every component set carries a copy of the list as the floor, so a fresh installation works without a second download. That copy is renewed only when the set changes anyway.
4. Somebody who controls the download can hide a new list but not forge one (accepted as in ADR 0013 R3). The page shows the date of the last successful fetch.
5. `withdrawn` stops new installations and shows a warning at a running app. **Oarfish never stops or removes an app because of a list**; that would be a remote switch-off (refused in ADR 0013 R5).

## B. Updating an app

A button "Aktualisieren" per app, never automatic, in the administration mode. The dialog shows the old and the new version, the download size and whether the new version carries the mark here.

| Step | What happens | If it fails |
|---|---|---|
| 1 | Check space, memory and architecture; download the new image while the old app runs | Nothing has changed |
| 2 | Stop the app; copy its `state` folders | Start the old app again |
| 3 | Remove the old container; create the new one with the same port, place and limits | Go to 5 |
| 4 | Health check: the page of the app answers within the time of its entry | Go to 5 |
| 5 | Way back: remove the new container, put the copy of the `state` folders back, create the old version again from its recorded digest | Reported as failed, data copy kept |

- `content` folders are never copied (they can be huge); the dialog says so. If there is no room for the copy of the `state` folders, the update is refused, not run without a way back.
- After a good update the old image, its record and the copy stay **until the next update of this app** or until the person deletes them ("Alte Version löschen", with the size). Until then "Zurück zur vorigen Version" works and says that changes since the update are lost.
- A record per installed app (`apps/installed/<id>.json`, root-owned) holds the whole entry it was made from and the person's choices. The way back never needs an old list.
- The old container is removed, not kept stopped, because the engine's start after a reboot could start both (**Assumption**, spike AP1).
- A power cut leaves a record of the step; the next start of the page or the next operation finishes the way back. No second app operation runs meanwhile.
- The copy is made as the engine's user inside its user namespace, so that owners stay right (**Assumption**, spike AP1).

## C. The mark "Verified" for an app

**Text on the page:** "Verified: Oarfish auf Raspberry Pi OS 13, Raspberry Pi Zero 2 W", with the date and the tested app version. In English the same with "on".

1. **What it covers.** One app version (its digest) + one board profile + one system version + the Oarfish version from which it holds. Another hardware shows "Auf dieser Hardware nicht geprüft". If the app does not fit the hardware, it is refused as today (ORB-CNT-008).
2. **What it does not say.** It is no statement about the security of the app's code and not the support tier of the hardware. The page Hardware keeps showing "Compatible" until VER1.
3. **Evidence, class D only,** with a published release and the signed list, on real hardware:

| # | Check |
|---|---|
| V1 | Add the app through the page; its own page answers; one named main function works (for example: play one file) |
| V2 | Stop, start, restart; reboot of the hardware, the app comes back |
| V3 | Remove and add again: the data is still there |
| V4 | Update from the previous listed version and the way back (from the second listed version on; until then the evidence says "not applicable") |
| V5 | One hour in use: memory below its limit, Oarfish answers, enough memory left |
| V6 | Firewall, routes, Tailscale and access to Oarfish are the same before and after |
| V7 | The app cannot reach Oarfish on loopback and sees no host folder but its own |

4. **Record.** `docs/evidence/apps/<id>.md`: app version and digest, hardware model, system, release, date, result per check; no names, addresses or serial numbers.
5. **Who gives it.** A script runs the checks on both test cards. The implementation agent reports the result and proposes the entry; **the owner gives the mark by signing the list that contains it**.
6. **When it ends.** A new app version starts without the mark until V1, V2, V4 and V5 passed for it. A release that changes the container classes, or a new version of the system, needs V1, V2 and V6 again; without them the next list drops the mark.
7. A list may offer an app without a mark. For the MVP the goal is: each of the nine apps carries the mark on at least one of the two test cards. An app that fails is shown without it, not hidden.

**Effort that stays:** each new app version needs a test run and a signature of the owner. Realistic is one collected list a month, and one in between for a serious security fault.

## D. Own containers

A second way beside the list: "Eigenen Container anlegen". Always marked **"Nicht geprüft"**; the mark of section C is impossible here. Only rootless Podman, never an existing Docker (ADR 0019 C1 stays).

### D1. What a person may set

| Field | Rule |
|---|---|
| Name | 1 to 32 letters, digits, hyphens; the container is named `oarfish-own-<name>` |
| Image | `registry/path:tag` or with a digest. A short name like `nginx` becomes `docker.io/library/nginx:latest`, shown before the click; Oarfish never searches several registries |
| Registry | any host name with a valid certificate; no plain HTTP, no switched-off certificate check |
| Ports | up to 8, TCP or UDP; on the hardware from 1024 up, never 8484 and never one in use |
| Folders | up to 4 paths inside the container; on the hardware either an own folder, `<place>/oarfish-apps/own-<name>/<folder>`, or an existing folder on a drive (D1a). Inside the container not `/`, `/proc`, `/sys`, `/dev`, `/run` |
| Variables | up to 32; checked name, value up to 1 KiB without control characters |
| Arguments | up to 16 single fields for the program **inside** the container, handed over one by one after the image name, so none can become an engine option and no shell reads them |
| Memory | a closed list from 64 MB up to what the hardware has; a limit is mandatory |
| Start | after a reboot: yes or no |

### D1a. Existing folders on drives (owner decision, 2026-12-24)

A person may give an own container existing folders, for example a music collection.

- **Which.** A folder below a drive that is mounted under `/mnt` as in ADR 0018, chosen from a list, not typed. The request carries the drive's name and the path below it. Not the drive's top folder, not `oarfish-apps` (the data of other apps), not the trash or another hidden folder, nothing on the system card, no network share.
- **Read only by default.** "Darf ändern und löschen" is a choice per folder. The dialog then says: "Dieses ungeprüfte Image kann alle Dateien in diesem Ordner ändern und löschen."
- **Checked by the root side.** The worker opens every step of the path without following a link and checks the mount table again, at creation and before every update.
- **Rights.** The engine mounts the folder as its unprivileged user, so a container never gets more than that user may read or write. Oarfish changes no owner and no mode of existing files. If the user cannot read the folder, or not write where writing was chosen, the check of D3 says so before the download. How often that happens with folders made by Files, and whether an extra right for the engine's user is a good way out, is measured in AP1 (**Assumption:** reading works with the usual modes 0755 and 0644, writing often does not).
- **Drive missing.** The container is not started into an empty folder: without the mounted drive it stays stopped and the page says why (**Assumption**, AP1, also after a reboot).
- **Updates and removal.** Existing folders are never copied before an update and never deleted with the container; the update dialog says that the way back does not cover them.

### D2. What is not possible, also not in an "expert mode"

Privileged mode, host network or host processes, added capabilities, devices (USB, GPIO, graphics), engine sockets, folders of the system or of other apps, whole drives, security options, ports below 1024, images of another architecture, building images, Compose files, a terminal in the container. The page says for a wish like that: "Das lässt Oarfish nicht zu." Compose and Quadlet stay behind the MVP (ORB-CNT-010).

### D3. Two steps, and why this is no shell

1. **Check** (`containers.own_plan`): asks the registry for the image, picks the hardware's architecture, reads the size, resolves the tag to a digest. The answer is a plan that names all of it; a wrong architecture or too little space is refused before the download.
2. **Create** (`containers.own_create`): runs exactly that plan by its id, once.

The content of an image is foreign code whoever chooses it. What protects the hardware is the box, not the choice: an unprivileged user, a user namespace, the default capabilities of the engine or fewer, `no-new-privileges` (**Assumption** that common images run with it, spike AP1), limits for memory, processes and logs. No field of the request is ever put into a command line as text, and nothing of it runs as root on the hardware. So "no generic privileged executor" holds. The broker checks every field, the worker checks it again.

**Update:** "Nach neuer Version suchen" resolves the tag again; if the digest changed, section B applies, with "the port answers" as the health check, and all own folders count as `state` with the size shown; existing folders (D1a) are left out. An image given by digest has no updates.

**Changing** a container in place is not in alpha.32: remove it and create it with the same name; its folders stay.

### D4. What remains risky

| Threat | Control | Residual |
|---|---|---|
| Hostile image | The box above, "Nicht geprüft", a dialog that names registry and publisher path | It can use the internet and reach devices in the home network, like any computer there |
| A container damages an existing folder it was given | Read only by default, a warning per folder, the drive is chosen by the person | With the right to write, everything in that folder can be lost; Oarfish has no copy of it |
| Escape from a container | Unprivileged user | It reaches the data of the other apps and what the engine's user may read on the drives, because all share one engine user. A second user was considered: about 16 MB more memory (measured in ADR 0019) and a second image store, too much for the Raspberry Pi Zero 2 W. To be looked at again before external lists |
| A container attacks Oarfish | Loopback is not reachable (**Fact:** the engine's default `--no-map-gw`, podman-run manual; measured in AP1); the HTTPS address needs the sign-in | Attempts to sign in, slowed down by the login limiter |
| Variables hold passwords | All values are treated as secret: never on a command line, not in the audit, never shown again, only the names | Readable for root and inside the container |
| Card fills up | Size checked before, minimum free space, log limit | A container can fill its folders; no disk quota (ADR 0019 C7) |
| Tag points to something new | The digest is fixed at creation; changes only by the update button | The person cannot judge the new content |

## E. Signing in to a registry

Needed for private images; useful for Docker Hub, which allows 100 downloads in 6 hours per address without an account and 200 with a free one (**Fact:** Docker documentation, read on 2026-12-24). Without a sign-in everything public works.

- **Where:** settings page under "Apps": "Registry-Anmeldungen", at most 8, one per registry host. Fields: registry, user name, access token. For Docker Hub the page explains the way to a **token with read rights only**, and advises against the account password. A token is accepted in place of the password (**Fact:** Docker documentation).
- **Path of the secret:** once from the page over TLS in the administration mode to the service and from there on the connected socket to a worker, by the mechanism that ADR 0020 N-6 uses for share passwords; never in a request file, an argument, a log or an answer.
- **Check, then keep:** the worker tries the sign-in with the password on standard input; only a working one is stored.
- **At rest:** `/var/lib/oarfish-broker/registries/<id>.json`, 0600, root. Not in the engine's own `auth.json`: that file is only base64 text (**Fact:** podman-login manual) and belongs to the user that runs the containers, so an escaped container could read it.
- **In use:** only while the check or the download runs, as a temporary file for the engine's user, handed over with `--authfile` and removed afterwards, also after a crash. Only the entry of the image's registry is in it.
- **Shown:** registry and user name after the sign-in, never the token. Audit: "registry added / removed" and the result, no name.
- **Stated limit:** encrypting the file with a key on the same card would only look safer. Root on the hardware, or somebody with the card, can read it. This is why the token should have read rights only and can be revoked at the registry.

## F. Operations (names are proposals; one catalogue version)

| Operation | Class | Proof | Capability |
|---|---|---|---|
| `apps.list_accept` | new, reads only, no network | session (the signature decides) | none, core |
| `containers.deploy` (app id and list number instead of a compiled-in id) | `containers-deploy` | administration mode | `container.deploy` |
| `containers.app_update`, `.app_rollback`, `.previous_remove` | `containers-deploy` | administration mode | `container.deploy` |
| `containers.own_plan`, `.own_create` | `containers-deploy` | administration mode | **new** `container.create` |
| `containers.registry_set`, `.registry_remove` | `containers-deploy` | administration mode | **new** `registry.credentials` |
| `containers.registry_list` (host and user name) | broker | session | `container.read` |

The two new capabilities must be granted by the person before own containers appear; the list apps work without them. A request of the broker is at most 4 KiB (**Fact:** `protocol.go`); the values of an own container take the same connected socket as the registry token.

## G. After the MVP: external lists

D-C142 asks for them. An entry of an external list is turned into the request of section D: it fills in the fields, passes the same checks and is marked "Nicht geprüft, Quelle: …". What section D forbids, an external list cannot bring. Nothing more is prepared now.

## H. Build plan

| Step | Content | Accepted when | Model |
|---|---|---|---|
| AP0 | This design | Merge of its pull request | Opus |
| AP1 | Spike on **both** cards: copy of a state folder and way back, start after a reboot, `no-new-privileges` with ten common images, reading size and architecture before the download, loopback not reachable, sign-in without traces | Every **Assumption** here has a result | Sonnet |
| AP2 | App list: format, strict reader with fuzz test, key scope, signing script, accepting, the page with versions; compiled-in templates removed | A list with a higher number brings a new app version without a release; forged, old and damaged lists are refused | Sonnet; Opus reviews the verification |
| AP3 | Update and way back per app | A prepared faulty version returns by itself to the old one with its data; power cut at every step | Sonnet |
| AP4 | Own containers and registry sign-in | AT-033; each forbidden item of D2 has a refusing test; a test token is found nowhere outside its file | Opus for the root side, Sonnet for the page |
| AP5 | Test script, evidence for the nine apps on both cards, first list with marks | AT-032 | Sonnet |

One step after the other, each with its own pull request. Opus is worth its price in two places only: the check of the signature and the root side of own containers.

**Release `v0.1.0-alpha.32`.** alpha.31 stays as it is. The backup plugin is planned for the same release. Both change the broker, the catalogue and the component set, so they share **one** component set and one signature. Order: AP1 to AP4, then the backup build, then AP5 on the finished state, because a backup has to know the final list of things it saves: the installed-app records, own containers with their variables, and registry sign-ins (secret, only inside the encrypted file). Images and app data are not part of it. If alpha.32 takes too long, the clean cut is after AP3: app list and updates first, own containers and registry sign-in in the release after.

**The owner's part:** make the `apps` key and sign the new key list once (A2); sign one component set and the first app list; click through one own container and one app update.

## Questions for the owner (answered)

| No. | Question | Options | Recommendation |
|---|---|---|---|
| D-DRAFT-AP-01 (**answered: a**, 2026-12-24) | Which key signs the app list? | (a) an own key, one-time effort with two root keys; (b) the existing component key | (a): a mistake with it can never touch the part that runs as root |
| D-DRAFT-AP-02 (**answered: b**, 2026-12-24, see D1a) | Which folders may an own container use? | (a) only its own folder; (b) also existing folders on a drive, chosen by the person | (a) for the MVP: with (b) a foreign image could read, change or delete existing files, and file owners often do not fit |

## Assumptions and where each is checked

| Assumption | Checked by |
|---|---|
| Two containers of one app would both start after a reboot | AP1 |
| A folder can be copied with right owners inside the engine user's namespace | AP1 |
| Common images run with `no-new-privileges` | AP1; if not, it is a per-list-entry fact and a shown choice for own containers |
| Architecture, size and digest can be read before the download with the engine's own program, also with a sign-in | AP1 |
| Signing in and downloading leave no copy of the token in the engine user's folder | AP1 |
| Rights on existing folders, and no start into an empty folder when a drive is missing (D1a) | AP1 |
| The measured facts of ADR 0019 hold for the Podman versions of both cards at that time | AP1 |

## Sources read on 2026-12-24

- Docker, [Docker Hub pull usage and limits](https://docs.docker.com/docker-hub/usage/pulls/)
- Docker, [Personal access tokens](https://docs.docker.com/security/access-tokens/personal-access-tokens/)
- Debian, [podman-login(1), trixie](https://manpages.debian.org/trixie/podman/podman-login.1.en.html)
- Debian, [podman-run(1), trixie](https://manpages.debian.org/trixie/podman/podman-run.1.en.html)

## A4. PhotoPrism (proposal, accepted by the merge)

A tenth app for the list. One container, SQLite, no engine socket and no added right. Its entry requires `photoprism-setup`: the person types the first password of the account `admin` in the wizard, the worker writes it to `app.env` in the app's folder (0600, the engine's user; no container mounts that file) and hands it over with `--env-file`. With data from before, PhotoPrism keeps the old password.

- **Memory:** 3072 MB limit, offered from 3000 MB of hardware memory on (**Fact:** PhotoPrism asks for at least 3 GB, its "getting started" page, read on 2026-12-26).
- **Updates:** `storage` (database, settings, sidecar files) is copied before an update; `originals` and the cache are not.
- **Tried in the cloud, not on hardware** (2026-12-26, amd64, Docker with its default seccomp profile, the variables of the entry): the image starts without `seccomp:unconfined` (the vendor's example sets it), the sign-in with the chosen password works, and a later start with another password keeps the first one.
- **Not tested on hardware:** rootless Podman on arm64, indexing, the memory under load, an update and the way back.

## A5. Vaultwarden (proposal, accepted by the merge)

An eleventh app for the list (D-C163). One container, SQLite in the folder `data`, no engine socket and no added right. Its entry requires `https` (ADR 0012 A10).

- **Settings:** none of the app's own. The admin page stays off (no `ADMIN_TOKEN` is set), so there is no secret to make or show. **Registration stays open** as the app ships: whoever reaches the address can create an account of their own and sees nothing of others.
- **Not set:** `DOMAIN` (a hardware has several addresses), so hardware security keys as a second step, invitations by e-mail and push to phones do not work.
- **Memory:** 256 MB limit; about 8 MB at idle and 17 MB after a first account (measured in the cloud).
- **Tried in the cloud, not on hardware** (2026-12-26, amd64, Docker): the image starts with the two variables, `/alive` answers, and through the front of ADR 0012 A10 a browser created an account, opened the vault and held the connection for notices.
- **Not tested on hardware:** rootless Podman on arm64, the Bitwarden apps with the own certificate authority, an update and the way back.

## Kurzfassung (Deutsch)

1. Es gibt eine eigene App-Liste, die du signierst. Neue App-Versionen brauchen dann kein Oarfish-Release mehr.
2. Jede App bekommt den Knopf „Aktualisieren“. Klappt die neue Version nicht, kommt die alte mit ihren Daten zurück.
3. Das Zeichen „Verified“ gilt für eine App-Version auf einer bestimmten Hardware mit einem bestimmten System. Es gibt das Zeichen nur nach einem echten Test, und du vergibst es mit deiner Signatur.
4. Eigene Container aus dem Netz gehen auch, mit fester Eingabemaske. Sie tragen immer „Nicht geprüft“ und bekommen nie Zugriff auf das System. Vorhandene Ordner auf Laufwerken kannst du ihnen geben, zuerst nur zum Lesen.
5. Für private Images meldest du dich bei Docker Hub oder einer anderen Quelle an, am besten mit einem Lese-Token. Der liegt nur für root lesbar auf der Karte.

## A1. Result of the spike AP1 (2026-12-25)

Run on both test cards (Raspberry Pi OS 13 with Podman 5.4.2, Ubuntu 26.04 with Podman 5.7.0) as the engine's user, inside a unit with the properties of the class `containers-deploy`. All test objects were removed; firewall rules and routes were the same before and after on both. No reboot was made.

| Assumption | Result |
|---|---|
| A stopped old container would come back | **Confirmed.** `podman-restart.service` starts a stopped container with the restart policy `always` too, so the old container is removed (B). Checked by restarting the service; a real reboot is open. |
| State folders can be copied with their owners | **Yes.** `podman unshare cp -a` and the way back kept owners, modes and links. The class has no `CAP_FOWNER`: the worker cannot change the mode of a folder it gave away. |
| Common images run with `no-new-privileges` | **Yes as far as measured:** eight of ten ran (nginx, httpd, Caddy, Redis, memcached, Mosquitto, PostgreSQL, MariaDB); Vaultwarden without a data folder and filebrowser on port 80 failed the same way with and without it. Mosquitto stopped on one card, with and without it. |
| Architecture and size can be read before the download | **Architecture yes, size no.** `podman manifest inspect <image>:<tag>` gives the index with the digest per architecture. For the manifest of one architecture, and for an image without an index, the command fails, so the layer sizes are not available. |
| Loopback is not reachable from a container | **Yes.** A listener on the hardware's loopback refused every address a container has. The HTTPS listener in the home network is reachable, as D4 says. |
| Sign-in without traces | **Yes** for login, push and pull with `--authfile`: without it the pull is refused, and after the file is removed neither the token nor its base64 form is in the engine user's folders, its runtime folder, `/tmp` or the journal. Reading a private index with a sign-in was not measured (AP4). |
| Rights on existing folders; no start into a missing folder | Reading works with 0755 and 0644, not with 0700. A folder of root can be mounted read-only; writing to it fails. A container whose folder is gone does not start. A drive that is really unmounted, also after a reboot, is open. |

**Change to D3 (proposal, accepted by the merge).** The plan of an own container names registry, image, digest and architecture, not the size. Before the download the free space is checked against the setting; after it the size is shown, and an image that leaves less than the minimum free is removed again. No further program (such as `skopeo`) is installed for this.

**Texts of the engine for fixed codes (AP4).** Matched on parts of the engine's error text, which is never shown or logged: `no image found in image index for architecture` (wrong architecture), `manifest unknown` (tag not found), `requested access to the resource is denied` (not found or private; Docker Hub does not tell the two apart), `authentication required` and `invalid username/password` (sign-in), `dial tcp` (registry not reachable), `tls: failed to verify certificate` (certificate or clock). An unreachable registry is retried three times before the engine gives up. The limit of Docker Hub was not provoked.

**Still open:** one reboot per card (start after a reboot, drive missing after a reboot).

## A2. The root side of the list is built (AP2, catalogue 24)

`apps.list_accept` takes no argument (proof: session; at most 3 a minute). The worker of the class `apps-list` reads `apps.json` and `apps.json.sig` from `/var/cache/oarfish/update/apps/`, without following a link, and verifies them with a key of the scope `apps` of the key list the update helper stored (`internal/keystore` reads that store and nothing writes it). An accepted list lies in `/var/lib/oarfish-broker/apps/`; the stored copy is verified again at every use, so a revoked key ends it. Refusals: `app_list_missing`, `_invalid`, `_signature`, `_old`, `_conflict`. The containers classes take their templates from the list in use; an app that a newer list withdraws, or that needs more than this program, is not set up any more and can still be removed.

Not built yet: the service does not download a list or call the operation, the page does not offer it, and an app that only a newer list names cannot be chosen, because the broker checks ids against the carried list.

## A3. The service downloads the list (AP2)

`POST /api/v1/apps/check` (session and CSRF token, no administration mode) downloads `release/apps/apps.json` and `apps.json.sig` from the default branch into `<cache>/update/apps/` and calls `apps.list_accept`. A download that fails leaves nothing of an earlier one. Success answers with the time of the check; a refusal of the root side is passed on as its code.

The settings tab of the page Apps has the button (card "App-Updates", "Nach Updates suchen").

Not built yet: the check when the page Apps is opened (at most once in 24 hours, with the update notice on), the kept date of the last successful fetch, and apps that only a newer list names.

## A4. The place, failures and the mark on the page (alpha.34)

- **The place first.** Before a download the worker makes and removes a folder in the place and waits until the drive has it. A drive that stopped answering is still mounted, so a look alone does not tell. The refusal is `app_folder_unusable`, before the download instead of after it. The choice of the place names a drive that cannot be read and does not offer it.
- **A failure stays.** The service keeps the last work on an app in memory (`work` in the answer of the containers: operation, step, app, result) while it runs and after it failed. The page picks a running one up and shows a failed one until it is closed, also after it was left. A restart of the service forgets it; the activity log has it.
- **The first password.** The broker empties the request file of a setup when it has ended: for Safebucket it held the first password until it was pruned. The empty file stays, so that the id is not used twice.
- **The mark (section C).** The list of containers names the marks of the versions in the list and says which apps run just those. `board` is the id of the board profile, `system` the system adapter and its version (`raspberry_pi_os 13`, `ubuntu 24.04`), `oarfish` the version from which it holds. The service passes on only the marks that hold for this hardware, system and version. The page shows "Verified", and on what and when it was tested in the details and before an app is added.
- No new operation; the catalogue stays at 28. The worker and the broker change, so the next release needs a new component set.

## B1. Updating an app is built (AP3, catalogue 26)

`containers.update` (administration mode; class `containers-deploy`, followed like a deploy with the steps checking, downloading, copying, starting). The worker: checks space and memory, downloads the version of the list while the app runs, stops the app, copies its `state` folders (and the folder of its second container) to `.before-update` in the app's folder as the engine's user, starts the new version and waits for its page on the loopback port. No answer: the copy goes back and the old digest starts again (`update_rolled_back`); if that fails, `update_failed` and the record stays. A record `apps/installed/<id>.json` says whether the copy is whole, so the next update or deploy finishes the way back after a power cut without taking a half copy.

Differences from section B: the record holds the choices and the two digests, not the whole list entry. Not built: the download size in the dialog (A1), and the way back right after a restart of the hardware; it runs with the next update of any app.

## B2. The version before an update (AP3, catalogue 28)

After a good update the record keeps the old digest, for an own container also its old description. The list of containers says `previous`, the sizes say `previous_kib`: the copy and the old image, layers shared with other images included, so it is the most that gets free. The details of the app offer both steps.

- `containers.update_back` ("Zurück zur vorigen Version"; administration mode, class `containers-deploy`, steps checking and starting) first checks the copy, the room and the image while the app still runs. Then it writes the record that makes a power cut end in the old version, puts the copy back and starts the old digest. Only when the old version answers are the copy and the newer image removed. What changed in the copied folders since the update is lost.
- `containers.update_forget` ("Alte Version löschen"; same class and proof, steps checking and removing) takes the old version out of the record before it removes the copy and the image, so half a copy is never a way back.

The next update does the same as `containers.update_forget` after its download. Removing an app removes the image of the version before; its folder stays, with the copy.

## D5. The root side and the service of own containers are built (AP4, catalogue 27)

**Rules.** `internal/owncontainer` holds what a description may say: name, image, ports, folders, place, variables, arguments, memory (64 to 4096 MB) and start with the hardware. Service, broker and worker use the same package. There is no member for privileges, devices, host networking, capabilities or free Podman options, and an unknown member is refused.

**Plan and create.** The class `containers-own` (120 s, 256 MB) takes the description over the connected socket, never in a request file, an argument or a log. `containers.own_plan` checks it, asks the registry for the image and keeps one plan for 30 minutes; the answer names registry, image, digest, architecture and the folders. `containers.own_create` names only the id of the plan, uses it once and runs in the class `containers-deploy`. While a plan waits, its variables lie on the card in a file only root reads.

**Folders.** `containers.own_folders` lists the folders of a drive for the choice (not planned in D). A given folder is opened without following a link, must be on the chosen drive and hold no other mount.

**Differences from D.** The size is not in the plan (A1). For an image without an index the architecture is checked after the download. An update counts as good when the container stays up for 15 seconds and the TCP ports that listened inside before listen again; otherwise the way back of B1 runs.

**Start.** A new container has to stay up for 15 seconds. Only then it is started again whenever it ends and after a restart of the hardware; one that ends at once is removed (`app_setup_failed`), its folders stay. Measured before this rule: an image that ended at once was started again about six times a second, without an end.

**Sign-ins (E).** `containers.registry_set` takes the token over the same socket, tries it with the registry and keeps only one that works: at most 8, one per registry, in a file only root reads. For a download the engine gets a file in the user's runtime folder that is removed afterwards. `containers.registry_list` and `containers.registry_remove` run in the broker and answer registry and user, never the token.

**Capabilities.** `container.create` and `registry.credentials` are new and separate from `container.deploy`; the extension asks for them again after the update.

**Correction to B1.** The service did not know the operation `containers.update` and its two failure codes, so following an update would have ended as an internal error. Corrected together with this part.

Checked with tests and, for the engine's behaviour only, on both test cards (index with a sign-in file, literal values of an env file, listening ports in `/proc`). **Page.** "Eigener Container" is the last choice of "App hinzufügen" and has the same three steps: the image, what it gets, the plan as an overview. A folder that exists is chosen from a list. The list of apps marks the container "Nicht geprüft"; "Aktualisieren" looks for a new version of its tag. The settings tab has the card "Registry-Anmeldungen".

**Run on hardware.** The worker with the unit properties of its classes and a state folder of its own ran on both cards, Ubuntu (Podman 5.7.0) and Raspberry Pi OS (Podman 5.4.2, with the memory controller switched on in the boot line): listing folders, refusals of a registry, a wrong sign-in, plan, create, an update to another version with its data kept, and the way back from a version that ends at once. Neither the journal, the request files nor the short-lived files held a value or a token afterwards.

The containers ran again after a reboot of the Ubuntu card; on the Raspberry Pi OS card this was checked by restarting `podman-restart.service`, not by a second reboot.

Not tested yet: a private image with a sign-in, and the whole way through broker and page, which needs the signed component set.

## A6. Checking when the page is opened (AP2)

The list of apps asks for a newer signed list when it is opened, at most once a day, if the hint about updates is switched on in the settings and the person may add apps. It shows when the list was last checked. An app that only a newer list names still needs a release that brings its template.

## B3. The way back right after a restart (AP3)

An update that was cut off is put back when the service starts ([ADR 0019](0019-containers-plugin.md) A22).
