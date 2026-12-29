# Releasing

How a version tag becomes a signed GitHub Release (Gate G2) that includes the installer (Gate G3). The release path is pull-based: GitHub-hosted runners build and publish, nothing connects to a device (ADR 0003, ORB-CICD-005). What a user does with a release is in [`INSTALL.md`](INSTALL.md).

## Version numbers (D-C170)

| Version | Meaning |
|---|---|
| `0.1.0-alpha.N` | Up to `0.1.0-alpha.35`. |
| `0.1.0-beta.N` | The functions of the MVP are being finished and tested. |
| `0.1.0` | The MVP. |
| `0.2.0`, `0.3.0` | New functions. |
| `0.2.1` | Fixes only. |
| `1.0.0` | Both reference boards are Verified and updates have proven themselves. |

A tag is the version with a leading `v`. A published tag is never moved or reused.

### Update channels and development builds (D-C175)

| Channel on the update page | Offers |
|---|---|
| Stable | versions without a hyphen |
| Preview (beta) | those and the betas |
| Dev | all, development builds included |

The names are `X.Y.Z-dev.N` (development build), `X.Y.Z-preview.N` (preview) and `X.Y.Z` (stable, without any suffix), in this order for one `X.Y.Z`. Once `X.Y.Z-preview.1` exists, the next development build is named `X.Y.(Z+1)-dev.1`, because an `X.Y.Z-dev` build would count as older. No `beta` name follows the first `dev` build, because it would count as older too. A development build is tagged `dev-<version>`. Never tag a development build `v…`: releases before D-C175 would offer it to every beta device. The release workflow accepts `dev-*` tags; the environment `release-signing` has to allow them too (a repository setting of the owner). A `v` tag with `.dev.` and a `dev-` tag without it are refused. Inside the release (manifest, signature comment) the name stays `v<version>`. The release checks compare with the `v` releases only. The component rules still apply: a device that took a development build with a changed component set refuses a later release with a lower set number.

## What a release contains

| File | Purpose |
|---|---|
| `oarfish_<version>_linux_arm64.tar.gz` | Bundle: `oarfish_<version>_linux_arm64/oarfish` (static binary, frontend embedded), `oarfish.service`, since G6.3b also the update helper `oarfish-update-helper` and the units `oarfish-update-helper.socket`, `oarfish-update-helper.service` and `oarfish-update-recover.service`, since G7.3a also the privilege broker `oarfish-broker` and the units `oarfish-broker.socket` and `oarfish-broker.service` (see "Bundle shapes"), `LICENSE` and `THIRD_PARTY_NOTICES.txt` (licence texts of the Svelte runtime, the Vite helper snippet, the Go runtime and, since G5.1, `golang.org/x/crypto`, which are compiled into the binary and whose licences require the notice to travel with it) |
| `install.sh` | The installer ([`INSTALL.md`](INSTALL.md)): `install/install.sh` with the release version written into one line (below). Listed in `checksums.txt`, so the signature covers it |
| `manifest.json` | Machine-readable metadata (see below) |
| `checksums.txt` | SHA-256 of the bundle, `install.sh`, `manifest.json`, the SBOMs and the key list files, in `sha256sum` format |
| `checksums.txt.sig` | minisign signature of `checksums.txt`, legacy mode: plain Ed25519 over the file bytes (ADR 0005), by a release key of the key list |
| `release-keys.json`, `release-keys.json.sig.<root key id>` | Since TR1a: the list of valid release keys and one signature file per root key that signed it, copied from `release/keys/` ([Release keys](#release-keys-adr-0013)); a device verifies them with two of its three root keys |
| `sbom-backend.cdx.json`, `sbom-frontend.cdx.json` | CycloneDX SBOMs (ORB-SEC-009, SOLL) |

`<version>` is the tag without the leading `v`. A tag with a hyphen (`v0.1.0-alpha.1`) is published as a prerelease.

The bundle contains `oarfish`, `oarfish.service` (the systemd unit the installer installs), `LICENSE` and `THIRD_PARTY_NOTICES.txt`. The manifest schema did not change for the installer: `install.sh` is a release asset next to the bundle, covered by `checksums.txt`, not part of the tarball, so the manifest's `contents` do not list it. `bundlegen check` requires it in `checksums.txt` and checks its stamp instead.

`manifest.json` fields: `schema_version`, `name`, `version`, `tag`, `prerelease`, `commit` (40 hex), `build_date` (RFC 3339, equal to the commit timestamp so the file is reproducible), `os`, `architecture`, `requirements` (`os`, `architecture`, `cpu`, `libc`, `runtime_dependencies`), `bundle` (`file`, `sha256`, `size`) and `contents` (path, mode, size, SHA-256 of every file in the tarball). Kernel and memory minimums are not included yet because they have not been measured on a device (ORB-REL-002 is met for architecture, OS and libc only). Three optional fields are added by ADR 0010 and described in the next section; a manifest without them is exactly the manifest above.

## Bundle shapes (ADR 0010, steps G6.2 and G6.3b, amendment A20)

The release tooling knows two bundle shapes. `bundlegen check` accepts exactly these two and nothing in between.

| Shape | Tarball entries (root directory `oarfish_<version>_linux_arm64/`) | Manifest |
|---|---|---|
| **Legacy** (explicit opt-out only) | the root directory and the four files above: `LICENSE` 0644, `THIRD_PARTY_NOTICES.txt` 0644, `oarfish` 0755, `oarfish.service` 0644 | no `components` object |
| **Components** (the default since G6.3b; the open set form since TR1a) | the five entries of the legacy shape plus the component set and, when it is signed, `component-set.sig`. The set (ADR 0014 S5) has the seven files the installed links name, `oarfish-update-helper` 0755 and `oarfish-broker` 0755 (ARM64 ELF executables) and the units `oarfish-update-helper.service`, `oarfish-update-helper.socket`, `oarfish-update-recover.service`, `oarfish-broker.service` and `oarfish-broker.socket`, each 0644, and may have further files named `oarfish-*` or `catalogue.json` (0644, or 0755 for an ARM64 executable), at most sixteen | the object `components` with `key_id` (the component key that signed the set, `0000000000000000` when unsigned), `protocol`, `roots_version`, `set_number` (0: unsigned) and `files` (the set's names, sorted); `contents` lists every file |

The components shape of before G7.3a (nine entries, without the broker's three files) is no longer produced and is refused by `bundlegen check`, by `relverify` (the helper and the service) and by the installer, like a bundle with only some of the seven component files (ADR 0010 A20.4). This is class C evidence (tests and CI); no bundle of the new shape has been installed on a device yet. (Pointer, G7.6: the first release in this shape is `v0.1.0-alpha.13`; it was installed with its official installer on the reference device, class D, not Verified, [`INSTALL.md`](INSTALL.md#results-on-the-reference-device-g76c).)

**What the installer does with the twelve-entry bundle (G7.3b).** It stores the seven component files below `/opt/oarfish/components/<id>`, links the helper as before and the broker into `components/active` (`/usr/libexec/oarfish-broker` and the two broker units in `/etc/systemd/system`), creates the relative wants link of `oarfish-broker.socket` (none for the broker service), starts the broker socket, restarts it only when its text changed, and requires it to be active in the health check; `--uninstall` removes the broker's links again ([`INSTALL.md`](INSTALL.md#the-update-helper-layout-g63b)). This installer run is the only way a device gets the broker: the first release that carries it needs one installer run on every device (ADR 0011 B1, consequence 1; D-C87 item 18), also on devices of `v0.1.0-alpha.12`. That release is step G7.6b; its notes are in [Release notes for the first broker release](#release-notes-for-the-first-broker-release), which also says what a device of `v0.1.0-alpha.12` shows for it and how such a device learns that it needs the installer. `sudo sh install.sh --dry-run` prints these steps for the components shape without downloading anything (the shape is known only after the download, so the plan lists the components steps separately). Class C only (fake root, stub `systemctl`, the arm64 containers); not verified on a device. (Pointer, G7.6c: the installer run of `v0.1.0-alpha.13` over a device of `v0.1.0-alpha.12` and the update page of that device for it were observed on one device, class D, not Verified; [`INSTALL.md`](INSTALL.md#results-on-the-reference-device-g76c), [`UPDATE.md`](UPDATE.md#v010-alpha13-class-d).)

**Since G6.3b the default output of `scripts/release-bundle.sh` is the components shape, and so is what `ci.yml` and `release.yml` build** (neither workflow was changed: they call the script without arguments). `install/install.sh` installs both shapes and accepts exactly these two ([`INSTALL.md`](INSTALL.md#the-update-helper-layout-g63b)). The helper in the bundle is the update helper of `backend/cmd/oarfish-update-helper` (the stub of G6.3a was replaced from G6.5 on; the component transaction of G6.10 is in the code since step b and in the releases since `v0.1.0-alpha.11`). The legacy shape stays reachable only through the explicit opt-out `OARFISH_BUNDLE_SHAPE=legacy` (for tests and comparison); with it, `VERSION=0.0.0-g63a` and `COMMIT=ef7441cb5615a0ae35f846c4a38866a9f8dc6ec4` produce the same tarball and manifest as G6.3a (sha256 of the tarball `f7d76eeceb5afe600e958d71904691e1deb415c2207500c093e96dbe44b8dce4`, of the manifest `b83a74bf2db3932a50d2b7e81b64ed5c1280719faf360ec083300190773b48f9`; `install.sh` differs, as the installer changed). `scripts/bundlegen/testdata/legacy/` still holds the reference output of the tool before G6.2 and a test compares against it. The components bundle is exercised by the installer tests with fake files and by the CI jobs below; none of it is evidence that a helper works on a device, except that a test release in the components shape (throwaway key, test copy of the installer, never published) was installed on one device at the G6.3 owner stop (device observation, 2026-11-03; see [`INSTALL.md`](INSTALL.md#results-on-the-reference-device-g63)). The production key path with the real installer was not exercised there, and nothing is Verified.

Additive manifest fields (all optional, all absent from a legacy manifest, `schema_version` stays 1; the readers on the device (the update helper and the service, later steps) ignore fields they do not know, while `bundlegen check` rejects them):

| Field | Type and rule | Meaning |
|---|---|---|
| `requirements.min_installed_version` | SemVer (no leading `v`), not greater than `version` | The oldest installed version the update helper accepts an update from |
| `requirements.helper_protocol` | integer, at least 1; not greater than `components.protocol` when both are present | The lowest helper protocol the release's service needs |
| `components` | object, present if and only if the seven component files are in the bundle | Describes the helper the bundle delivers (its fields are about the helper; the broker adds none) |
| `components.key_id` | 16 lowercase hexadecimal digits | The key id embedded in the delivered helper. (Key id files and documents often print it in upper case; the manifest and `-expect-key-id` use lower case.) |
| `components.protocol` | integer, at least 1 | The highest protocol the delivered helper implements |

Building the components shape. `bundlegen bundle` takes the seven files, the protocol and the key id as one set: all nine flags or none. A partial set is an error, so a missing helper or broker never silently yields the legacy shape. Without the nine flags the output is the legacy bundle.

| Flag | Meaning |
|---|---|
| `-helper`, `-helper-service`, `-helper-socket`, `-recover-service` | Paths of the helper's four component files (the helper must be an ARM64 ELF) |
| `-broker`, `-broker-service`, `-broker-socket` | Paths of the broker's three component files (the broker must be an ARM64 ELF), since G7.3a |
| `-components-protocol N` | `components.protocol` |
| `-components-key-id HEX16` | `components.key_id` |
| `-min-installed-version V`, `-requires-helper-protocol N` | Optional, independent of the set above: `requirements.min_installed_version` and `requirements.helper_protocol` (both are valid in either shape) |
| `check -expect-key-id HEX16` | `bundlegen check` requires `components.key_id` to equal this value; a release without `components` then fails. `scripts/release-bundle.sh` passes it for a signed set (below) |
| `check -roots FILE [-allow-unsigned-set]` | `bundlegen check` also verifies the key list of the directory with these roots and the set signature with a component key of that list; an unsigned set fails unless `-allow-unsigned-set` |

`scripts/release-bundle.sh` selects the shape:

| Setting | Result |
|---|---|
| nothing set (the default) | **Components shape.** `scripts/build-component-set.sh` builds the set: the helper with `scripts/build-helper.sh` and the broker with `scripts/build-broker.sh` (both without the release `VERSION` and `COMMIT`, see "The helper does not carry the release version" below) and the five units of `install/`, with the modes 0755 and 0644. `components.protocol` is 2 and `components.roots_version` that of `release/oarfish-roots.pub`. The script looks for a signature in `release/component-sets/` that verifies over the set's line with a component key of `release/keys/` (`bundlegen setsig`); with one, the bundle carries it as `component-set.sig`, the manifest names its number and key, and `bundlegen check -expect-key-id -roots` runs on a throwaway copy; without one the set is unsigned and the script says so. It copies `release/keys/release-keys.json` and its signature files into the output directory. |
| `OARFISH_BUNDLE_SHAPE=legacy` | The legacy bundle, byte for byte as before ADR 0010. Cannot be combined with `OARFISH_COMPONENTS_DIR`. |
| `OARFISH_COMPONENTS_DIR` | The set files in this directory instead of a build (tests); the signature lookup is the same. |
| `OARFISH_TRUST_DIR` | Tests only (`scripts/make-test-release.sh`): roots, key list and set signatures from `DIR/roots.pub`, `DIR/keys` and `DIR/component-sets` instead of `release/`. |
| `OARFISH_MIN_INSTALLED_VERSION`, `OARFISH_REQUIRES_HELPER_PROTOCOL` | Independent of the above; both are valid in either shape. |
| any other value of `OARFISH_BUNDLE_SHAPE` | An error. |

The release workflow's dry run (and `release.yml`) therefore builds, signs with throwaway keys or the production key, and verifies the components shape; the size budget (35,000,000 bytes) applies to the bundle with the helper in it. Reproducibility is checked on the components bundle by `scripts/check-reproducible.sh`.

**The helper does not carry the release version** (D-C80, ADR 0010 A13). The update helper on the device compares the helper, its three units and `oarfish.service` of a staged release with the installed files by SHA-256 and answers `installer_required` when one differs. (Since G7.3a it compares eight files: the broker and its two units as well, ADR 0010 A20; the broker's bytes depend only on its code and the toolchain in the same way, `scripts/check-broker-independent.sh`.) So the helper's bytes depend only on its code, the packages it links and the Go toolchain: `scripts/build-helper.sh` passes no `-X` flag, the helper does not link `backend/internal/version`, and `helper_version` in its `status` answer is the constant `protocol-1`, not the release version (the main binary `oarfish` keeps its version). A release that does not change the helper code, a package it links, the Go version or a unit text therefore needs no installer run. A release that changes one of them needs one installer run on a device whose helper is older than G6.10 step b; a device with the helper of step b replaces them from the GUI after a second confirmation (ADR 0010 A16, E1), and the release notes say what changes (see [Release notes for G6.10](#release-notes-for-g610)). A device on `v0.1.0-alpha.7` needs one installer run for the next release, because that helper embeds its release version. Check it before tagging:

```bash
scripts/check-helper-independent.sh   # two helper builds with different VERSION and COMMIT are identical
make check-reproducible               # also: two bundles of different versions carry the same compared files (ten since TR1b-2: the eight, `oarfish-worker` and `catalogue.json`)
```

CI runs both in the job "Reproducible bundle". To see whether a release changes the components compared with the one before, compare the `contents` entries of the eight compared files (the seven files of the component set and `oarfish.service`, ADR 0010 A20) in the two manifests. The first components bundle measured for this change was 4,361,895 bytes against 3,008,364 bytes for the legacy bundle of the same commit (the helper stub is 3,342,496 bytes uncompressed).

`bundlegen check` rejects, in addition to everything it rejected before: a missing or extra tarball entry in either shape, a wrong mode, a helper that is not an ARM64 ELF (the installer's header check: 64-bit, little-endian, machine `0xB7`), `components` without the files or the files without `components`, a malformed `key_id`, a protocol below 1, `requirements.helper_protocol` greater than `components.protocol`, an invalid or too new `min_installed_version`, a path listed or stored twice, and any difference between `contents` and the tarball. It also rejects unknown manifest fields, as before G6.2: it validates the manifest the release tooling wrote, so every field must be one this tool knows. This is not the rule for the readers on the device, which ignore unknown fields so that additive changes stay compatible (ADR 0010, U4). The main binary is still not checked for its ELF header by `bundlegen`; the installer does that.

## Release keys (ADR 0013)

Since TR1a a device does not trust one release key but three **root keys** (threshold two of three), which sign a **list of valid release keys**; the list names the **release key** (scope `release`, in GitHub, signs `checksums.txt`) and the **component key** (scope `components`, offline, signs the component set, the part that runs as root). The root keys and the component key are the owner's, made on 2026-12-03 (D-C116) and kept as encrypted files in the owner's password manager under one shared passphrase on paper at two places (D-C109). The implementation agent never runs, reads or sees anything of the procedures below.

| File in the repository | What it is |
|---|---|
| `release/oarfish-roots.pub` | The three root public keys, threshold 2, `roots_version 1`: line 1 `oarfish-roots 1`, then `roots_version <n>`, `threshold <t>` and one line `root <key id> <key line>` per root. `backend/internal/trustkey/oarfish-roots.pub` is a byte-identical copy (`scripts/check-helper-key.sh`), `install/install.sh` carries the same values (`scripts/check-installer-key.sh`). Key ids in [`INSTALL.md`](INSTALL.md#the-root-keys) |
| `release/keys/release-keys.json` and `release-keys.json.sig.<root key id>` | The key list in the canonical layout below and one minisign legacy signature per root that signed it. Changed by a pull request that the owner merges; the service fetches the copy of the default branch, so a revocation needs no release. List 1 is signed by root-1 and root-2 (D-C116) |
| `release/keys/release-roots-<n>.json` and its signature files | A change of the roots to version `n` (ADR 0013 R8), signed by two old and two new roots. None exists |
| `release/component-sets/<number>.sig` | The signature of the line `component-set <number> <set hash>` by the component key. None exists yet |
| `backend/internal/trustkey/floor/` | The key list the helper and the service embed as their floor (R4); renewed only together with a change of the component set. Holds list 1 |

**The canonical layout of the key list.** One key per line, single spaces, a final line feed; `install.sh` reads it line by line and `bundlegen keys` refuses anything else. `key_id` is the 16 upper-case digits that `minisign` prints for the key, `public_key` the second line of its `.pub` file, `scope` `release` or `components` (another lower-case word makes only that entry unusable), `status` `valid` or `revoked`. `list_version` rises by one with every list; a revoked key stays in the list.

```json
{
  "schema_version": 1,
  "list_version": 1,
  "roots_version": 1,
  "keys": [
    {"key_id": "0123456789ABCDEF", "public_key": "RW...", "scope": "release", "status": "valid"},
    {"key_id": "C8D9D19D67956CB4", "public_key": "RW...", "scope": "components", "status": "valid"}
  ]
}
```

**What a release needs** (the release check `scripts/check-release-keys.sh` and `bundlegen history` refuse a tag build without it): `release/keys/` with a list signed by two roots; `OARFISH_MIN_LIST_VERSION` in `install/install.sh` equal to its `list_version`; a signature in `release/component-sets/` over the set hash of the release's build, with a number higher than every earlier release's when the set changed, or the signature of the preceding release when the set is unchanged; `OARFISH_MIN_SET_NUMBER` in `install/install.sh` equal to that number. The owner signs both in a pull request before the tag.

### Sign a key list with two root keys (owner only)

Preparation as ADR 0013 R11: a computer you trust, `minisign` 0.12, the network off while a key is outside the password manager, no cloud-synchronised folder, no shell history (`unset HISTFILE`).

1. Write the new `release/keys/release-keys.json` in a branch: the next `list_version`, the keys in the canonical layout. Read the whole file.
2. Make a folder on a RAM disk or an encrypted volume, for example `diskutil erasevolume APFS keys $(hdiutil attach -nomount ram://65536)` on a Mac, and copy two root key files from the password manager into it (for example `root-1.key` and `root-2.key`).
3. For each of the two, enter the shared passphrase when asked:
   ```bash
   minisign -S -l -s /Volumes/keys/root-1.key -m release/keys/release-keys.json -x release/keys/release-keys.json.sig.532CADCF1012F6C8
   minisign -S -l -s /Volumes/keys/root-2.key -m release/keys/release-keys.json -x release/keys/release-keys.json.sig.2CA59375C4BAAEEA
   ```
   The file name ends in the key id of the root that signed (`532CADCF1012F6C8` root-1, `2CA59375C4BAAEEA` root-2, `7B0C6CB921CAB341` root-3).
4. Verify each with its public key (the `.pub` file of R11 step 3), and the list as a whole with the roots of the repository:
   ```bash
   minisign -V -p oarfish-root-1.pub -m release/keys/release-keys.json -x release/keys/release-keys.json.sig.532CADCF1012F6C8
   minisign -V -p oarfish-root-2.pub -m release/keys/release-keys.json -x release/keys/release-keys.json.sig.2CA59375C4BAAEEA
   (cd scripts/bundlegen && go run . keys -roots ../../release/oarfish-roots.pub -dir ../../release/keys)
   ```
5. Eject the RAM disk (`diskutil eject /Volumes/keys`); the key copies are gone. Commit the list and the two signature files only, and set `OARFISH_MIN_LIST_VERSION` in `install/install.sh` to the new `list_version` in the same pull request.

### Sign a component set (owner only)

ADR 0013 R11 step 10 with the Mac build of [ADR 0013 A2](adr/0013-release-keys.md#amendment-a2-spike-before-tr1-spk1-the-reproducible-build). Sign **only the hash of your own build**; the hash that CI prints is only compared.

1. Read every change since the last signed set to `backend/cmd/oarfish-update-helper`, `backend/cmd/oarfish-broker`, the packages they link, the units in `install/` and `go.mod`.
2. Build the set from the commit that will be tagged, with the default `GOTOOLCHAIN=auto` and no other Go variable set, in an empty folder:
   ```bash
   git archive <commit> | tar -x -C ~/oarfish-set-src && cd ~/oarfish-set-src
   scripts/build-component-set.sh -o ~/oarfish-set --twice --number <n> > ~/component-set.txt
   cat ~/component-set.txt            # component-set <n> <your set hash>
   ```
   `<n>` is the number after the highest one in `release/component-sets/`. Compare your hash with the line `==> component set <hash>` of the dry run of the pull request. **If they differ, do not sign**; the release waits.
3. With the component key copied to a RAM disk as above and the shared passphrase:
   ```bash
   minisign -S -l -s /Volumes/keys/component-1.key -m ~/component-set.txt -x release/component-sets/<n>.sig
   minisign -V -p oarfish-component-1.pub -m ~/component-set.txt -x release/component-sets/<n>.sig
   ```
4. Eject the RAM disk. Commit `release/component-sets/<n>.sig` and set `OARFISH_MIN_SET_NUMBER` in `install/install.sh` to `<n>`. The dry run of that pull request then prints `component-set <n> <hash> signed by C8D9D19D67956CB4`.

A release whose set is unchanged needs no new signature: the build finds the signature of the earlier release.

### The app list and its key (owner only)

The app list (`release/apps/apps.json`, [ADR 0023](adr/0023-app-list-and-own-containers.md) A) is signed by a key of its own, with the scope `apps`. The service downloads the list and the signature from the main branch when a person asks for it, and the root side verifies them.

**Once:** make the key as in ADR 0013 R11 (`minisign -G -p oarfish-apps-1.pub -s apps-1.key`, on the RAM disk, passphrase of D-C109), put the secret file into the password manager, add the public key to `release/keys/release-keys.json` as a third entry with `"scope": "apps"` and the next `list_version`, and sign the list with two roots as above. Set `OARFISH_MIN_LIST_VERSION` in the same pull request.

**Each new list:** raise `list_number`, copy the file to `backend/internal/applist/floor.json`, and after its merge-ready review run `scripts/sign-app-list.sh /Volumes/keys/apps-1.key`. Commit `release/apps/apps.json.sig`.

A list that ships only with a release needs no signature of its own: its copy `floor.json` is part of the worker, and the owner signs the component set that contains it. Devices still refuse such a list when they download it, until it is signed too.

**Before a release:** `scripts/check-list-signatures.sh` says whether the signatures of the app list and the board list belong to the lists of this commit. If one does not, the owner signs it once, after the last change of the list.

### The board profile list

The board list (`release/boards/boards.json`, [ADR 0026](adr/0026-board-profile-lists.md)) is signed by the same key. For a new list: change the profiles, raise `list_number`, run `scripts/sign-board-list.sh /Volumes/keys/apps-1.key` and commit `release/boards/boards.json.sig`.

## One-time setup: signing key (maintainer, local machine)

This is how the key of the alpha releases was made (ADR 0005). Since TR1a nothing embeds it and it never enters a key list (ADR 0013 R10); the new release key of TR1d is made the same way and is named in the key list.

The private key must never enter the repository, a log or a chat. The implementation agent does not generate or read it. Run these on your own machine:

```bash
brew install minisign        # macOS; Debian/Ubuntu: sudo apt install minisign

# 1. Key pair. The public key is written into the repository working tree,
#    the private key outside it. -W = no password (see ADR 0005).
mkdir -p -m 700 ~/.config/oarfish-release
minisign -G -W -p release/oarfish-release.pub -s ~/.config/oarfish-release/oarfish-release.key

# 2. Store the private key as a repository secret, read from the file (not printed).
gh secret set OARFISH_RELEASE_SIGNING_KEY --repo swingstate/oarfish < ~/.config/oarfish-release/oarfish-release.key
gh secret list --repo swingstate/oarfish

# 3. Back up ~/.config/oarfish-release/oarfish-release.key in a password manager.
#    Losing it means devices that embed the public key cannot accept new releases.
```

Commit only `release/oarfish-release.pub`. `*.key` is git-ignored as a safety net. Recommended, not configured by this gate: a tag protection rule for `v*` so only maintainers can create release tags.

## One-time setup: signing approval (owner, repository settings)

Decision D-C101 item 7: the job `sign` of `release.yml`, the only job that reads the release secret, runs in the GitHub environment `release-signing`, which waits for the owner's approval. The implementation agent does not change repository settings; the owner does this once, before the next release tag:

1. Repository → Settings → Environments → **New environment**, name exactly `release-signing`. Create it before the next tag: a job that names an environment that does not exist makes GitHub create it without any protection.
2. In the environment, **Deployment protection rules**: tick **Required reviewers**, add your own account, **Save protection rules**. Leave **Prevent self-review** off, because you push or confirm the tag and approve the same run.
3. **Deployment branches and tags**: choose **Selected branches and tags** and add the tag patterns `v*` and `dev-*`.
4. Recommended: make the key an environment secret, so that only a job in this environment can read it (a repository secret can be read by any workflow run that a person with write access starts):
   ```bash
   gh secret set OARFISH_RELEASE_SIGNING_KEY --env release-signing --repo swingstate/oarfish < ~/.config/oarfish-release/oarfish-release.key
   gh secret delete OARFISH_RELEASE_SIGNING_KEY --repo swingstate/oarfish
   gh secret list --env release-signing --repo swingstate/oarfish
   ```

On a tag push, `ci` and `build` run as before; then `sign` shows **Waiting for review** and GitHub notifies you. Open the run, choose **Review deployments**, tick `release-signing` and **Approve and deploy**; `sign` and then `publish` run. **Reject**, or no answer within 30 days, fails the run and publishes nothing; the tag stays, and the repair is the one under "Release procedure". Pull requests and manual runs skip `sign` and use `sign-dry-run`, which has no environment: they never wait and never read the secret.

## Dry run

Actions → Release → Run workflow, or:

```bash
gh workflow run release.yml --ref <branch>
```

It runs CI, builds the bundle, runs the release checks ([Release checks](#release-checks-d-c92-and-the-two-step-rule)), checks reproducibility, size budgets and the ARM64 smoke test, generates SBOMs and checksums, runs the release-key check (`scripts/check-release-keys.sh --dry-run`), signs with throwaway roots, a throwaway key list and a throwaway release key (`scripts/sign-dry-run.sh`), and verifies (`scripts/verify-release.sh`). It also signs the component set with a throwaway component key, in its copy of the bundle only, so the signed-set path is verified too; the owner's signature is checked before that by the release-key check, with the real list. Until the owner has signed a key list and a component set, the dry run prints `key list not signed (dry run)` and `set not signed (dry run)` and stays green; a tag build fails at the same step. A manual run is always a dry run, and so is the run triggered by a pull request that touches the release files. It uses version `0.0.0-dryrun.<sha>` and publishes nothing; the signed output is discarded. The job that references the release secret (`sign`) is skipped in these runs, so the secret is never sent to a runner; they use the job `sign-dry-run`.

## Release checks (D-C92 and the two-step rule)

Two checks compare the release being built with the releases before it, and a third checks its release keys. They run in the job `build` of `release.yml`, right after the bundle is built and before anything is signed, on a tag push and in every dry run. Both are class C: they are tested against fixtures only (`scripts/test-release-history.sh`, `scripts/bundlegen/history_test.go`) and ran once by hand against the published releases (below). Their first run on a real tag is the release of G7.6b. (Pointer: it ran for `v0.1.0-alpha.13` and passed; see "Verification status" below.)

**Which releases count, and which is "directly preceding".** The release tags of the checkout (every tag that matches the tag rule of the workflow), ordered by creation: the tagger date of an annotated tag, the commit date of a lightweight one (the alpha tags are of both kinds), ties by name. The tags created before the tag being built are the earlier releases; in a dry run, whose tag is not a tag of the repository, all of them. The last one is the directly preceding release. A shallow clone or a clone without tags fails both checks, because it would look like a repository without releases; the job `build` checks out with `fetch-depth: 0`. Locally: `git fetch --tags`.

**1. No older component set (D-C92, path A).** `scripts/check-component-history.sh` with `bundlegen history`.

- What it compares: the files of the component set (`components.files`; for a manifest before TR1a the seven files of ADR 0010 A20.1). Since TR1a the check computes the set hash of ADR 0013 R1 (SHA-256 over the sorted lines `<name> <mode> <sha256>`) from `contents`, for the release being built and for every earlier release; two sets are equal if and only if their set hashes are equal. The printed hash is the one the helper records as `components_set_hash` and the one the component key signs.
- The number (ADR 0013 R1): the set of the release being built must be signed (`components.set_number` at least 1); a changed set needs a number higher than every earlier release's, an unchanged set keeps the number of the preceding release. A manifest before TR1a has the number 0. In a dry run an unsigned set prints `component-set: set not signed (dry run); the number rule is not checked`; the hash rule still applies.
- The earlier manifests are downloaded anonymously, `https://github.com/swingstate/oarfish/releases/download/<tag>/manifest.json`, without a token (also in the workflow; `OARFISH_RELEASES_URL` overrides the base for tests). At most 1 MiB, https only, also for redirects.
- The rule: equal to the set of the directly preceding release passes (unchanged); equal to the set of any other earlier release fails; otherwise it passes. A legacy manifest (no `components`) and a four-file set (before G7.3a) are not comparable and are skipped with a line each; a skipped preceding release leaves no set that may be equal.
- Fail closed: a manifest that cannot be downloaded, a missing tag on the release page, or a manifest that is malformed (not JSON, another tag, a bad digest, a path twice, component files without `components`, a set of neither four nor seven files) fails the job. Nothing is skipped because it could not be read.
- The lines it prints, and a failure:

  ```text
  component-set: v0.1.0-alpha.12: skipped, four-file component set (before G7.3a), not comparable
  component-set: directly preceding release: v0.1.0-alpha.12
  component-set: PASS: no earlier release carries a seven-file set; nothing to compare

  bundlegen: component-set: FAIL: v0.1.0-alpha.15 brings the component set of v0.1.0-alpha.13, which is not the directly preceding release v0.1.0-alpha.14. D-C92: no release brings an older component set. An exception needs the owner's approval in chat for this tag, a line in release/release-exceptions.txt and a sentence in the release notes (docs/RELEASING.md)
  bundlegen: component-set: FAIL: cannot read the manifest of v0.1.0-alpha.3: HTTP status 404 (the check fails closed, D-C92)
  ```

**2. The release keys (ADR 0013).** `scripts/check-release-keys.sh`, after `checksums.txt` is written: `install.sh` embeds the roots of `release/oarfish-roots.pub`; the key list of `release/keys/` verifies with two different roots, is carried unchanged by the release and its `list_version` is `OARFISH_MIN_LIST_VERSION` of `install.sh`; the embedded floor (`trustkey/floor`) verifies and is not newer; the component set is signed by a component key of the list over the bundle's set hash (`bundlegen check -roots`) and its number is `OARFISH_MIN_SET_NUMBER`. A tag build fails on a missing list or an unsigned set; a dry run prints `key list not signed (dry run)` or `set not signed (dry run)` instead and goes on. A list or signature that is there and wrong fails in a dry run too.

**3. The two-step rule (ADR 0010 U15 rule 3, A15, D-C83).** `scripts/check-unit-forms.sh`.

- What it compares: the unit files of the bundle with the unit lint of the update helper of the directly preceding release, which is what that helper runs when a device stages this release. The lint is taken from the repository history, not downloaded: the script extracts `backend/` at the preceding tag, leaves out the helper's own tests, adds one test that calls that source's `lintUnit` for every name in its `lintedUnits`, and runs it with this repository's Go toolchain, offline (`GOPROXY=off`, an empty module cache). No helper binary is downloaded or run.
- A change in comments, blank lines, `Description=` or `Documentation=` passes, because the lint removes them; a text equal to an accepted form of that helper (for `oarfish.service`: within its rule table) passes; every other text fails. A unit that helper does not lint (the two broker units, for a helper before G7.3a) is listed and not judged. A preceding helper without the lint (before G6.10 step a, up to `v0.1.0-alpha.10`) answers `installer_required` for every difference; the check says so and passes.
- Fail closed: a preceding source that cannot be extracted or built, a unit that the preceding helper lints and the release lacks, or a result that names no unit fails the job.
- Dry run (D-C111): with `--dry-run`, which the workflow passes exactly when it passes it to the other checks (manual runs and pull requests), a unit text that the preceding helper would refuse is printed as `unit form not accepted by the preceding helper (dry run)` and the check passes. A missing unit and a source that cannot be built still fail. A tag build does not pass the flag and is unchanged.
- The lines it prints, and a failure:

  ```text
  unit-forms: oarfish-update-helper.service: accepted by the unit lint of the helper of v0.1.0-alpha.12
  unit-forms: oarfish-broker.socket: not linted by the helper of v0.1.0-alpha.12 (not a unit of its component set), not judged
  unit-forms: PASS: every unit that the helper of v0.1.0-alpha.12 lints passes its lint

  error: unit-forms: FAIL: oarfish-update-helper.service (form_mismatch) of v0.1.0-alpha.15 would be refused by the helper of v0.1.0-alpha.14 (unit_rejected on a device that stages it). Two-step rule (ADR 0010 U15 rule 3, A15, D-C83): first release a helper that lists the new form in unitForms (or the row in serviceRules), then change the unit (docs/RELEASING.md)
  ```

**The exception.** Both checks accept one exception per tag and check, and only from the committed file [`release/release-exceptions.txt`](../release/release-exceptions.txt), which the workflow passes with `--exceptions`. A line is `TAG CHECK REASON`, with `CHECK` either `component-set` or `unit-forms`; the file holds no active line by default. The owner's explicit action for that tag is needed twice: the approval in chat for that tag (D-C92 item 2), and the merge of the pull request that adds the line, before the tag is pushed. Tag names are never reused, so a line cannot apply to another release; a malformed line, an unknown check, a missing reason or a second line for the same tag and check fails the check. With an exception the check passes and prints `EXCEPTION:` with the files and the reason. The release notes of that release say so (a sentence that names the older release whose set returns, or the unit a device on the previous release refuses and that such a device needs one installer run). Nothing else switches an exception on: no workflow input, no environment variable, no default. **Owner step for TR1d (D-C111, D-C109):** TR1b changes the broker, service and helper units and no release carries an accepting helper before TR1d, so the TR1d tag fails the two-step check without a line. Before that tag the owner approves the exception in chat and merges a pull request that adds `TAG unit-forms REASON`; the release notes say that a device needs one installer run. The line for the TR1 release, `v0.1.0-alpha.18`, was approved on 2026-12-03 and added by TR1d-2; it takes effect when the owner merges that pull request.

**A tag whose release was never published (open point for the owner).** Both checks read the manifest of every earlier release tag and fail when one cannot be read; they do not retry (D-C99, fail closed). If the release job failed after the tag was pushed and no release exists for that tag, its manifest cannot be read, and both checks fail for every later release. The usual repair is to run the failed jobs of that tag again (as for the 504 of `v0.1.0-alpha.8`), which publishes the missing release. A tag is never deleted or reused (AGENT_RULES 10.9). If a tag can never be published, the checks need a change, and the owner decides which; an exception kind for an unreadable tag is not built. **Open:** whether such a change is wanted, and what it would be.

**Run them locally** (before tagging, after `git fetch --tags`):

```bash
make release-bundle            # the bundle of this commit in dist/release
make check-release-history     # both checks against dist/release (downloads the earlier manifests)
make test-release-history      # the fixture tests (also part of make test-release-tools)
```

CI runs the fixture tests in the job "Signing and tamper tests" and the Go tests of `bundlegen history` in "Go checks"; the release workflow runs both checks against the real releases.

**Verification status.** Class C only. Read-only run against the published releases on 2026-11-26, for the bundle of `main` at the R-check base (`c2e86f9c3e7e6ef8dc769843f750d91a7d42d29f`): `v0.1.0-alpha.1` to `v0.1.0-alpha.6` skipped (legacy), `v0.1.0-alpha.7` to `v0.1.0-alpha.12` skipped (four-file sets), nothing comparable, PASS; the four units that the helper of `v0.1.0-alpha.12` lints passed its lint and the two broker units were listed as not linted, PASS. First run on a real tag: `v0.1.0-alpha.13` (G7.6b, 2026-11-26, the job `build` of the release workflow, before signing): `component-set` printed the set hash `887757cffa9e4046d39fc56e5c476eb898cb19ba4f7e89aded8585650590d219`, skipped `v0.1.0-alpha.1` to `v0.1.0-alpha.6` (legacy) and `v0.1.0-alpha.7` to `v0.1.0-alpha.12` (four-file sets), named `v0.1.0-alpha.12` as the directly preceding release and passed with nothing to compare; `unit-forms` accepted the four units that the helper of `v0.1.0-alpha.12` lints, listed the two broker units as not linted, and passed. The local run before the tag printed the same lines and the same set hash. Not verified: a real network failure in the workflow, a comparable earlier set (`v0.1.0-alpha.13` is the first published release with a seven-file set, so the next release is the first that has one to compare with), an exception line, a failing check on a real tag.

## Release notes

The update page shows the release notes as they are, as plain text and at most 4 KiB. They are for the person who decides whether to update.

- Only what changed, as a few short lines in simple English. Each line starts with `- `.
- No Markdown beyond that: no headings, backticks, links or quote marks, because the page does not render them.
- No install commands, no commit, no key IDs, no verification text and no test status. Installing and verifying are in [`INSTALL.md`](INSTALL.md) and below in this document; what was tested on hardware is in the pull request and in the documents.
- One further line only if the person has to do something (for example run the installer once), or for an exception of [Release checks](#release-checks-d-c92-and-the-two-step-rule).

The notes of a release are the file `release/notes/<version>.md` (`<version>` without the leading `v`), merged to `main` before the tag. The release workflow publishes exactly that file; without it the release has no notes. This rule replaces the form of the sections "Release notes for ..." further down, which stay as the record of earlier releases.

The same file travels into the build: the frontend build embeds it as `/release-notes.txt` next to `index.html` when `VERSION` names exactly that version (the Makefile passes its `VERSION`, the release workflow its resolved version; at most 4 KiB, cut on a character boundary like the update path). The About page shows it in the dialog of "Was ist neu" ([`UI.md`](UI.md#about-page)). A build whose version has no notes file of its own — a development build (`git describe` with a commit suffix), a dry run, CI — embeds none, so it never shows the notes of an older release; the dialog says "Keine Release Notes." then. The file is served with `Cache-Control: no-cache` like every frontend file without a content hash, so a device shows the notes of the version that serves the page.

## Release procedure

1. Merge the change to `main`; wait for CI. **Since TR1a** the merged `main` must hold the key list and the signature of the component set of exactly that commit, and the two minimums of `install.sh` ([Release keys](#release-keys-adr-0013)); the release-key check refuses the tag otherwise.
2. **Before tagging the first release that reports the process ID in `/healthz` and serves `/readyz`** (ADR 0010, A11.2, D-C68): confirm or adjust the constant `strictHealthFrom` in `backend/cmd/oarfish-update-helper/health.go` so that it equals the version of that release (it is set to `0.1.0-alpha.7` at the time of writing). A wrong value either skips the stricter health check for that release or makes the helper refuse a healthy one.
3. **Every release after the bootstrap (`v0.1.0-alpha.8`)**: compare the files the update helper compares (`oarfish-update-helper`, `oarfish-update-helper.socket`, `oarfish-update-helper.service`, `oarfish-update-recover.service`, `oarfish.service`, and since G7.3a also `oarfish-broker`, `oarfish-broker.socket` and `oarfish-broker.service`: eight files, ADR 0010 A20) with the previous release before tagging. Build the bundle of the commit (`make release-bundle`) and compare the `sha256` of these entries in `contents` of its `manifest.json` with the published `manifest.json` of the previous release. All equal: a device on the previous release updates from the GUI without a second confirmation. One differs: a device whose helper is older than G6.10 step b (every release up to and including `v0.1.0-alpha.10`) answers `installer_required`, and the release notes must say that this release needs one installer run on such a device (`sudo sh install.sh` from the release page), and why. A device with the helper of step b applies it from the GUI with the second confirmation; the release notes name what changes ([Release notes for G6.10](#release-notes-for-g610)). Devices on `v0.1.0-alpha.7` or earlier always need one installer run ([`UPDATE.md`](UPDATE.md#when-the-installer-is-required)); say that in the notes as well. `components.protocol` of the release must be the protocol of the helper of the release before it, or one more (D5); otherwise a device answers `requirements_not_met` and needs the installer. The release check of D-C92 ([Release checks](#release-checks-d-c92-and-the-two-step-rule)) prints the set hash of the seven component files for this release and for the previous one, so "the seven are unchanged" can be read from its log line `brings the set of the preceding release ... unchanged`; which file differs, and `oarfish.service`, are still compared by hand as above. A release whose seven files equal those of an older release that is not the previous one fails that check (D-C92).
4. **A release that changes one of the five component units** (`oarfish-update-helper.socket`, `oarfish-update-helper.service`, `oarfish-update-recover.service`, and since G7.3a `oarfish-broker.socket`, `oarfish-broker.service`) in more than comments, blank lines, `Description=` or `Documentation=`, or that gives `oarfish.service` a directive or a value outside the lint table: the two-step rule (ADR 0010 U15 rule 3, amendment A15, D-C83). The update helper on a device lints the units of the release it stages with the tables compiled into the installed helper, and answers `unit_rejected` for a text it does not know. A component unit must equal one of the accepted forms in `backend/cmd/oarfish-update-helper/unitrules.go` (`unitForms`, named `helperForms` before G7.3a: at most two per unit, the current one and the next one). Checklist:
   - [ ] **Step one, release N.** Add the new form as the second entry of the unit's list in `unitForms` (for `oarfish.service`: add the row to `serviceRules`), with an ADR amendment or a decision. The unit files in `install/` stay as they are, so release N still passes the lint of the helper before it. Release N changes the helper's bytes, so it is a release of item 3: a device with a helper older than G6.10 step b needs one installer run for it, a device with the helper of step b takes it from the GUI with the second confirmation.
   - [ ] **Step two, release N+1 or later.** Change the unit file in `install/`. `TestInstallUnitsAreTheFirstForms` requires the shipped unit to be the first entry of its list, so the same change makes the new form the first entry and keeps the old one as the second; the old form is removed only by a later amendment or decision.
   - [ ] `make check-helper` and the helper tests are green: `TestInstallUnitsPassTheLint` proves that the units and the tables of this commit agree. The units of this release against the helper of the previous release are checked by `scripts/check-unit-forms.sh` in the release workflow, before signing ([Release checks](#release-checks-d-c92-and-the-two-step-rule)): it runs the lint of the previous release's source over the unit files of the bundle and fails on a text that helper does not accept. Run it before tagging with `make release-bundle && make check-release-history`. Step one passes it (the units are unchanged); step two passes it only when release N is the previous release.
   - [ ] A device whose helper does not list the new form cannot take the release from the GUI; the release notes say that it needs one installer run (the installer does not lint). A release that changes the socket unit text says in its notes that the new text takes effect at the next boot or installer run (ADR 0010 A2, A9).
   - Until the first release whose helper has the lint is installed on a device, this item changes nothing there: an earlier helper answers `installer_required` for every difference (item 3).
   - The release notes of step two say which unit changes and, for the socket unit, that its new text takes effect after the next reboot of the device (below).
5. **Rehearse the tag build, then tag.** In a clean clone of the commit to be tagged, outside the working tree, with all release tags fetched and the frontend built, set `VERSION` to the tag without its `v` and `COMMIT` to the full commit ID, and run, in this order and **without `--dry-run`**: `scripts/release-bundle.sh -o dist/release`, `scripts/check-component-history.sh` (`bundlegen history`) and `scripts/check-unit-forms.sh` (both with `--exceptions release/release-exceptions.txt dist/release`), `scripts/check-reproducible.sh --rebuild-frontend dist/release`, `scripts/check-budgets.sh`, `scripts/make-sbom.sh dist/release`, `scripts/make-checksums.sh dist/release` and `scripts/check-release-keys.sh dist/release`. A dry run only reports what a tag build refuses, so it does not replace this step; if a check fails, do not tag. Not covered: the job `sign` needs the release secret, `scripts/verify-release.sh` (in `sign` and `publish`) needs the release it signed, `publish` creates the release, and the ARM64 smoke test of the job `build` needs `qemu-user` on Linux.

   Then tag a commit that is on `main` and push the tag:
   ```bash
   git tag v0.1.0-alpha.1 && git push origin v0.1.0-alpha.1
   ```
   The workflow rejects tags that are not `vMAJOR.MINOR.PATCH[-prerelease]` and tags whose commit is not on `main`.
6. Watch it: `gh run watch`. Jobs: `ci` (the full CI workflow) → `build` → `sign` → `publish`. Only `sign` references the secret, it only starts for a tag push, and it waits for the owner's approval in the environment `release-signing` ([One-time setup: signing approval](#one-time-setup-signing-approval-owner-repository-settings)); only `publish` has `contents: write`.
7. Verify the published assets (below).
8. **Release notes of the G5.1 release (and any release a device may reach from `v0.1.0-alpha.5` or earlier)** must say: "After this update the device has no administrator account and starts in setup mode. The GUI shows the setup page; read the setup token on the device with `sudo cat /var/lib/oarfish/setup-token`. The dashboard and the device page show data only after setup and login. Every `/api/v1` route except the session status, login and setup now needs a session; `/healthz` stays public." (ADR 0009, Consequences; D-C46)

Publishing happens only from a tag push; there is no manual publish path. If a release job fails, the release step stops and reports. No tag and no release is deleted or reused without the owner's decision (AGENT_RULES 10.9, 10.10). The usual repair is to run the failed jobs of that tag again; see "A tag whose release was never published" in "Release checks".

## Checklist for the release step G7.6b

The first broker release is made by its own step, G7.6b, with the procedure above. This is what that step does, in order; it adds no step of its own and points to the procedure for each one.

1. **Precondition.** The owner reported the merge of the documentation step G7.6a in chat and confirmed the exact tag name, a name that was never used (AGENT_RULES 10.7). Without both, nothing below starts.
2. Procedure item 1: the change is merged to `main`, and CI on `main` is green.
3. Procedure items 3 and 4: compare the eight compared files with the previous release and apply the two-step rule. For this release the three broker files are new against `v0.1.0-alpha.12`, so a device of that release needs the installer (procedure item 3); the notes of this release are the section [Release notes for the first broker release](#release-notes-for-the-first-broker-release).
4. Locally, after `git fetch --tags`: `make release-bundle && make check-release-history` ([Release checks](#release-checks-d-c92-and-the-two-step-rule)). Read both outputs.
5. **No exception line.** `release/release-exceptions.txt` holds no active line, unless the owner approved an exception for this tag in chat and merged the pull request with that line before the tag is pushed (D-C96). A line is not added by this step.
6. Procedure item 5: the tag is created on the full commit ID of the commit on `origin/main` and pushed, with the confirmed tag name.
7. Procedure item 6: `gh run watch`. **Both release checks pass in the real run**; their log lines are the first ever from a real tag. If a job fails, the step stops and reports (AGENT_RULES 10.10); it does not retry with changes and changes no workflow file.
8. **The broker files are in the bundle and the set is new.** The bundle has the twelve tarball entries (the root directory and eleven files), and the `contents` of the published `manifest.json` list the eleven files, including `oarfish-broker`, `oarfish-broker.service` and `oarfish-broker.socket`, with `components.key_id` equal to the key id of `release/oarfish-release.pub`; the log line of the component-set check prints a set hash that differs from the set hash of every earlier release.
9. Append the notes with `gh release edit`: the section [Release notes for the first broker release](#release-notes-for-the-first-broker-release) with `<TAG>` replaced, and the further texts that procedure item 3 or 4 requires.
10. Procedure item 7: verify the published assets, anonymously ([Verify a release anonymously](#verify-a-release-anonymously)); `scripts/verify-release.sh` prints `VERIFIED`.
11. Report, with the evidence class: the release is class C and anonymous verification only. Nothing of the broker is Verified, and the device evidence is the step G7.6c.

## Release notes for the first broker release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8, item 9 of the checklist above). Replace `<TAG>` with the tag of the release, which is known only in step G7.6b. Keep the meaning.

**What a device of `v0.1.0-alpha.12` shows for this release.** Read from the code of the tag `v0.1.0-alpha.12`; not run on a device with this release, which does not exist yet.

- The service verifies the three small files of the newest release when the update page checks (`doCheck`, `advisory`, `verifyMetadata` in `backend/internal/updater/check.go`) with `relverify.VerifyMetadata`. Its layout allows eight files in `contents` for the components shape (`layout` in `backend/internal/relverify/layout.go`; nine tarball entries with the root directory); the `contents` of this release list eleven files (twelve tarball entries), so `buildContents` in `manifest.go` answers `manifest_invalid`.
- The card "Verfügbare Version" (`Update.svelte`) shows the version and "Vorabversion", the download size `0 B` (it is not filled), the signature as "Nicht bestätigt", and a critical notice with two sentences: "Die Beschreibung des Releases (Manifest) ist ungültig. Diese Version wird nicht installiert." (`updErr.manifest_invalid`) and "Diese Version wird nicht angeboten." (`updSignatureFailedNote`). It shows the release notes below, labelled "Von GitHub, nicht signiert". The English page reads "The release description (manifest) is not valid. This version is not installed." and "This version is not offered."
- There is no button to apply it: `canApply` needs `verified`. `stage` never runs, so the installer view ("Installer nötig", `InstallerView`) is never built; it exists only for a refusal of `stage` (`installerCase`). **The page shows no hint about the installer.** The release notes on that card are the only text of this release that such a device shows, so the first lines of the notes carry the hint. This is the only channel the code of that release offers for the question that this document and `UPDATE.md` left to step G7.6 (how a device of `v0.1.0-alpha.12` learns that the first broker release needs the installer); whether another way is wanted is for the owner.
- The code of releases before `v0.1.0-alpha.12` was not read for this. Whatever those devices show, every device needs the installer.

**English**

> This release (`<TAG>`) brings the privilege broker and the new page "Aktivität". Every device needs one run of the installer to get it: the update helper of earlier releases cannot install the broker. Download `install.sh` from this release page, read it, and run it on the device with `sudo sh install.sh`. Your settings and your account are kept.
>
> A device with `v0.1.0-alpha.12` cannot take this release from its update page. The page lists it as "Nicht bestätigt" and says that the release description (manifest) is not valid and that this version is not offered. That is expected: the old update page does not know the new layout of the release, and it gives no hint about the installer. The message does not mean that your device is damaged. Use the installer as described above.
>
> New: the page "Aktivität" shows the services of the device, and you can start, stop and restart them, and restart or shut down the device, each after you enter your password. The broker that does this is a separate process with root rights and a short fixed list of actions; the Oarfish service itself keeps running without root rights. The release process also has two new checks: no release may bring an older set of the update helper and the broker than an earlier release, and a changed unit file must be accepted by the update helper of the release before it.
>
> Known limit: if the first run of the installer is interrupted (for example by a power loss), run the installer again. In the rare case that the update page then reports a damaged known-good set of the update helper, remove `/var/lib/oarfish-update/state.json` with `sudo rm` while no update is running, and run the installer again.
>
> Not verified: nothing of the broker has been verified on a device at the time of this release. Evidence from a device follows in the next step (G7.6c). The reference device stays "Compatible".

**German**

> Dieses Release (`<TAG>`) bringt den Privilege Broker und die neue Seite „Aktivität“. Jedes Gerät braucht einmal den Installer, um ihn zu erhalten: Der Update Helper früherer Releases kann den Broker nicht installieren. Laden Sie `install.sh` von dieser Release-Seite, lesen Sie es und führen Sie es auf dem Gerät mit `sudo sh install.sh` aus. Ihre Einstellungen und Ihr Konto bleiben erhalten.
>
> Ein Gerät mit `v0.1.0-alpha.12` kann dieses Release nicht über seine Update-Seite installieren. Die Seite zeigt es als „Nicht bestätigt“ und meldet, dass die Beschreibung des Releases (Manifest) ungültig ist und diese Version nicht angeboten wird. Das ist zu erwarten: Die alte Update-Seite kennt den neuen Aufbau des Releases nicht und gibt keinen Hinweis auf den Installer. Die Meldung bedeutet nicht, dass Ihr Gerät beschädigt ist. Nutzen Sie den Installer wie oben beschrieben.
>
> Neu: Die Seite „Aktivität“ zeigt die Dienste des Geräts. Sie können sie starten, stoppen und neu starten sowie das Gerät neu starten oder herunterfahren, jeweils nach Eingabe Ihres Passworts. Der Broker, der das ausführt, ist ein eigener Prozess mit Root-Rechten und einer kurzen, festen Liste von Aktionen; der Oarfish-Dienst selbst läuft weiterhin ohne Root-Rechte. Der Release-Prozess hat außerdem zwei neue Prüfungen: Kein Release darf einen älteren Satz aus Update Helper und Broker bringen als ein früheres, und eine geänderte Unit-Datei muss vom Update Helper des vorherigen Releases akzeptiert werden.
>
> Bekannte Grenze: Wird der erste Lauf des Installers unterbrochen (zum Beispiel durch einen Stromausfall), führen Sie den Installer erneut aus. Meldet die Update-Seite danach im seltenen Fall einen beschädigten bekannten guten Stand des Update Helpers, entfernen Sie `/var/lib/oarfish-update/state.json` mit `sudo rm`, solange kein Update läuft, und führen Sie den Installer erneut aus.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Releases ist nichts vom Broker auf einem Gerät verifiziert. Nachweise vom Gerät folgen im nächsten Schritt (G7.6c). Das Referenzgerät bleibt „Compatible“.

## Release notes for G7-FIX1

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for the release that carries the fix of [ADR 0011 amendment A8](adr/0011-privilege-broker.md#amendment-a8-g7-fix1-quoted-names-in-show). Replace `<TAG>` with the tag of the release, which is known only after the owner confirmed it. Keep the meaning. Against `v0.1.0-alpha.13`, only the broker's executable `oarfish-broker` differs among the eight compared files (procedure item 3); no unit changes, so the two-step rule (item 4) does not apply. Add the paragraph that item 3 asks for (the files that differ) when the release is published.

**English**

> This release (`<TAG>`) replaces the privilege broker (`oarfish-broker`). On a device with `v0.1.0-alpha.13`, apply it from the update page: the page asks for a second confirmation that names the privilege broker, and for your password again. No installer run is needed there. If the update fails, the previous version is restored. The broker is started for each action and exits when idle, so the new one is used from its next start.
>
> A device older than `v0.1.0-alpha.13` still needs one run of the installer, as described for `v0.1.0-alpha.13`: download `install.sh` from this release page, read it, and run it on the device with `sudo sh install.sh`. Your settings and your account are kept. The update page of such a device lists this release as "Nicht bestätigt" and does not offer it; that is expected and does not mean that the device is damaged.
>
> What changes: services whose name holds an escape sequence such as `\x2d` (systemd writes some characters of a name this way, for example a `-` in the instance part of a name that holds a device path) are now judged by the broker by the same rules as every other service on the page "Aktivität". Before, the broker refused every action on them with an internal error. The rules themselves are unchanged: a service that they refuse, such as every service whose name begins with `systemd-`, stays refused.
>
> The page "Aktivität" also has three small corrections. A wrong password in the dialog for restart and shutdown now reads "Das Passwort ist falsch." ("The password is wrong."). The count line now adds up: services that are just starting, stopping or reloading are counted as their own group ("in transition"), and the state filter can show them. After a restart, when the device can be reached again, the page says to set up an SSH tunnel again now and then sign in.
>
> Not verified: at the time of this release, the fix, the three corrections of the page and the replacement of the broker from the update page are checked by tests only, not on a device. The reference device stays "Compatible".

**German**

> Dieses Release (`<TAG>`) ersetzt den Privilege Broker (`oarfish-broker`). Auf einem Gerät mit `v0.1.0-alpha.13` installieren Sie es über die Update-Seite: Die Seite fragt nach einer zweiten Bestätigung, die den Privilege Broker nennt, und noch einmal nach Ihrem Passwort. Der Installer ist dort nicht nötig. Schlägt das Update fehl, wird die vorherige Version wiederhergestellt. Der Broker startet für jede Aktion und beendet sich, wenn er nichts zu tun hat. Der neue Broker gilt deshalb ab seinem nächsten Start.
>
> Ein Gerät mit einer älteren Version als `v0.1.0-alpha.13` braucht weiterhin einmal den Installer, wie für `v0.1.0-alpha.13` beschrieben: Laden Sie `install.sh` von dieser Release-Seite, lesen Sie es und führen Sie es auf dem Gerät mit `sudo sh install.sh` aus. Ihre Einstellungen und Ihr Konto bleiben erhalten. Die Update-Seite eines solchen Geräts zeigt dieses Release als „Nicht bestätigt“ und bietet es nicht an. Das ist zu erwarten und bedeutet nicht, dass das Gerät beschädigt ist.
>
> Was sich ändert: Dienste, deren Name eine Escape-Folge wie `\x2d` enthält (systemd schreibt manche Zeichen eines Namens so, zum Beispiel ein `-` im Instanzteil eines Namens, der einen Gerätepfad enthält), prüft der Broker jetzt nach denselben Regeln wie jeden anderen Dienst auf der Seite „Aktivität“. Bisher lehnte der Broker jede Aktion für sie mit einem internen Fehler ab. Die Regeln selbst ändern sich nicht: Ein Dienst, den sie ablehnen, zum Beispiel jeder Dienst, dessen Name mit `systemd-` beginnt, bleibt abgelehnt.
>
> Die Seite „Aktivität“ hat außerdem drei kleine Korrekturen. Ein falsches Passwort im Dialog für Neustart und Herunterfahren meldet jetzt „Das Passwort ist falsch.“. Die Zeile mit den Anzahlen geht jetzt auf: Dienste, die gerade starten, stoppen oder neu laden, zählen als eigene Gruppe („im Übergang“), und der Zustandsfilter kann sie anzeigen. Nach einem Neustart sagt die Seite, sobald das Gerät wieder erreichbar ist, dass Sie einen SSH-Tunnel jetzt neu aufbauen und sich dann anmelden.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Releases sind die Korrektur des Brokers, die drei Korrekturen der Seite und der Austausch des Brokers über die Update-Seite nur durch Tests geprüft, nicht auf einem Gerät. Das Referenzgerät bleibt „Compatible“.

## Release notes for G6.10

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8). Adapt the versions; keep the meaning. The first release that carries it is `v0.1.0-alpha.11`; its notes listed what was not verified at that time. Since then the GUI update from `v0.1.0-alpha.11` to `v0.1.0-alpha.12` was observed on one device (class D, not Verified; [`UPDATE.md`](UPDATE.md#v010-alpha12-class-d)).

**The first release that carries the helper of G6.10 step b** (every device needs one installer run; used for `v0.1.0-alpha.11`, whose published notes also named the file that differs from `v0.1.0-alpha.10` and what was not verified at that time):

> This release replaces the update helper with a version that can update itself and its units from the GUI. Every device needs one run of the installer to get it: the update helper of every earlier release cannot replace itself, and the update page shows "Installer nötig" for this release. Download `install.sh` from this release page, read it, and run it on the device with `sudo sh install.sh`. Your settings and your account are kept. From the next release on, a release that changes the update helper or its units is installed from the GUI after a second confirmation.

Before this release was tagged: the observation on the device that the helper can read its own executable image under its sandbox (ADR 0010 D1), and item 3 above. For `v0.1.0-alpha.11` D1 was inferred from `c_verified` in one component update with a test build (class T, kit Phase 5), and later with the production key in the GUI update to `v0.1.0-alpha.12` (class D; [`UPDATE.md`](UPDATE.md#results-on-the-reference-device)).

**A later release that changes components** (the update helper, one of its units, or `oarfish.service`; item 3 shows which of the eight compared files differ):

> This release also replaces privileged components of Oarfish: <the names, for example the update helper (`oarfish-update-helper`) and its socket unit (`oarfish-update-helper.socket`)>. On a device with the update helper of `v0.1.0-alpha.11` or later, the update page asks for a second confirmation that names them, and for the password again. If the update fails, the previous version is restored; a new update helper that passed its own check stays installed. A device with an older update helper needs one run of the installer (`sudo sh install.sh` from this release page).

Add, when the socket unit `oarfish-update-helper.socket` changes in more than comments, `Description=` or `Documentation=` (ADR 0010 A2, A15 D4):

> The new socket unit of the update helper takes effect after the next reboot of the device. Until then the update page shows a notice. Nothing else is needed.

Add, when a helper unit changes in a directive: the release follows the two-step rule of item 4, and the notes of step two say that a device whose helper does not list the new form needs one installer run (the update page shows "Installer nötig" with the reason that a unit file does not match the rules of the installed helper).

Add, when the trust key changes (D-C60, D-C76): every device needs the installer; the update page shows "Installer nötig" with the reason that the release brings another trusted key.

## Release notes for the TR1 release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `v0.1.0-alpha.18`, the first release with [ADR 0012](adr/0012-lan-access-https.md), [ADR 0013](adr/0013-release-keys.md) and the root-side parts of [ADR 0014](adr/0014-privileged-system-service.md) (TR1). Keep the meaning. It passes the two-step check only through the exception line for this tag, so the notes must say that a device on `v0.1.0-alpha.17` needs one installer run. Before publishing, update the "Not verified" paragraph if something has been checked on a device by then.

**English**

> **A device on `v0.1.0-alpha.17` or earlier needs one run of the installer.** This release cannot be installed from the update page. It is signed with a new release key, so the update page of such a device reports a signature error. It also changes unit files in a way the installed update helper would refuse. The keys this release trusts are put on the device at installation. Download `install.sh` from this release page, read it, and run it on the device with `sudo sh install.sh`. Your settings and your account are kept.
>
> **Before you run it: the installer switches on HTTPS in your local network.** Oarfish then also listens on port 8484 of each private address of a physical network interface, never on a public address. To keep it reachable on the device itself only, run `sudo sh install.sh --loopback-only`. The SSH tunnel to `127.0.0.1:8484` keeps working either way.
>
> What changes:
>
> - **Access in the local network over HTTPS.** The certificate is made by Oarfish itself, so the browser warns. The installer prints the SHA-256 fingerprints of the certificate and of its public key on the terminal. Compare the fingerprint in the warning with the printed one, and continue only if they are the same. On a device without an account the installer also prints a one-time setup link, to a terminal only; open it after the comparison. A device that already has an account gets no setup link: sign in as before.
> - **Administration mode.** Restarting and shutting down, actions on services and updates need the administration mode. You enter your password once; the mode ends 15 minutes later, or earlier when you end it or sign out.
> - **New release keys.** Three offline root keys, of which two must sign, decide which keys may sign a release and the privileged components. The key of the earlier alpha releases is no longer accepted.
>
> Not verified: at the time of writing, this release has not been tested on any device. That includes the installer run on a device with an earlier release, the access over HTTPS and the administration mode; they are checked by tests only. On Ubuntu Server (systemd 255), the open items about the new privileged parts have not been checked.

**German**

> **Ein Gerät mit `v0.1.0-alpha.17` oder älter braucht einmal den Installer.** Dieses Release lässt sich nicht über die Update-Seite installieren. Es ist mit einem neuen Release-Schlüssel signiert, deshalb meldet die Update-Seite eines solchen Geräts einen Signaturfehler. Außerdem ändert es Unit-Dateien so, dass der installierte Update-Helper sie ablehnen würde. Die Schlüssel, denen dieses Release vertraut, kommen bei der Installation auf das Gerät. Laden Sie `install.sh` von dieser Release-Seite, lesen Sie es und führen Sie es auf dem Gerät mit `sudo sh install.sh` aus. Ihre Einstellungen und Ihr Konto bleiben erhalten.
>
> **Vorab: Der Installer schaltet HTTPS in Ihrem lokalen Netz ein.** Oarfish ist dann auch über Port 8484 jeder privaten Adresse einer physischen Netzwerkschnittstelle erreichbar, nie über eine öffentliche Adresse. Soll Oarfish nur auf dem Gerät selbst erreichbar sein, führen Sie `sudo sh install.sh --loopback-only` aus. Der SSH-Tunnel zu `127.0.0.1:8484` funktioniert in beiden Fällen.
>
> Was sich ändert:
>
> - **Zugriff im lokalen Netz über HTTPS.** Das Zertifikat erstellt Oarfish selbst, deshalb warnt der Browser. Der Installer zeigt im Terminal die SHA-256-Fingerabdrücke des Zertifikats und seines öffentlichen Schlüssels an. Vergleichen Sie den Fingerabdruck in der Warnung mit dem angezeigten. Fahren Sie nur fort, wenn beide gleich sind. Auf einem Gerät ohne Konto zeigt der Installer außerdem einen einmaligen Einrichtungslink an, nur im Terminal. Öffnen Sie ihn erst nach dem Vergleich. Ein Gerät mit Konto bekommt keinen Einrichtungslink: Melden Sie sich wie bisher an.
> - **Administrationsmodus.** Neustart und Herunterfahren, Aktionen für Dienste und Updates brauchen den Administrationsmodus. Sie geben Ihr Passwort einmal ein. Der Modus endet nach 15 Minuten, oder früher, wenn Sie ihn beenden oder sich abmelden.
> - **Neue Release-Schlüssel.** Drei offline aufbewahrte Stammschlüssel, von denen zwei unterschreiben müssen, legen fest, welche Schlüssel ein Release und die privilegierten Komponenten signieren dürfen. Der Schlüssel der früheren Alpha-Releases wird nicht mehr angenommen.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Textes wurde dieses Release auf keinem Gerät getestet. Das gilt auch für den Installer auf einem Gerät mit einem früheren Release, den Zugriff über HTTPS und den Administrationsmodus. Sie sind nur durch Tests geprüft. Unter Ubuntu Server (systemd 255) sind die offenen Punkte zu den neuen privilegierten Teilen nicht geprüft.

## Release notes for the G8.2 release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release of step G8.2 ([ADR 0015 A4](adr/0015-plugin-system.md#amendment-a4-g82-as-implemented)). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. The release changes the broker, the worker and the catalogue of the component set (catalogue version 2) and no unit file, so a device on the release before it updates from the update page with the second confirmation of the privileged parts and needs no installer run (read from the code and the unit comparison, ADR 0010 A20; not yet run on a device when this was written). Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

**English**

> **Update from the update page.** On a device with `v0.1.0-alpha.20`, the update page offers `<TAG>`. Because the release also replaces privileged parts of Oarfish (the privilege broker and its helper program), the page asks for a second confirmation before it installs. No installer run is needed. Your settings and your account are kept.
>
> What changes:
>
> - **The groundwork for plugins.** The privileged side of Oarfish now knows plugins: which plugins are installed and allowed, which permissions they have, and how they are started in their own protected environment. **No plugin runs yet**, and nothing on the pages offers plugins; that comes with the next step.
> - **Emergency switch for plugins.** If a plugin ever makes the device unusable, create the file `/etc/oarfish/no-plugins` (for example `sudo touch /etc/oarfish/no-plugins`); while it exists, no plugin starts. Delete it to allow plugins again. Oarfish never creates or deletes this file by itself.
> - **The card "Host" on the device page.** It shows, read only, what else is set up on the device: network management, name resolution, firewall, default route, virtual network interfaces, open ports, kernel features and other management tools. Oarfish only reads this and changes nothing.
>
> Not verified: at the time of writing, the update from `v0.1.0-alpha.20` to this release has not been run on a device. The privileged plugin operations were checked by tests only; the device checks of step G8.2 are listed in ADR 0015, amendment A4. Ubuntu Server (systemd 255) is not qualified.

**German**

> **Update über die Update-Seite.** Auf einem Gerät mit `v0.1.0-alpha.20` bietet die Update-Seite `<TAG>` an. Weil das Release auch privilegierte Teile von Oarfish ersetzt (den Privilege Broker und sein Hilfsprogramm), fragt die Seite vor der Installation ein zweites Mal nach. Der Installer ist nicht nötig. Ihre Einstellungen und Ihr Konto bleiben erhalten.
>
> Was sich ändert:
>
> - **Die Grundlage für Erweiterungen.** Der privilegierte Teil von Oarfish kennt jetzt Erweiterungen (Plugins): welche installiert und erlaubt sind, welche Rechte sie haben und wie sie in einer eigenen geschützten Umgebung starten. **Noch läuft keine Erweiterung**, und keine Seite bietet Erweiterungen an. Das kommt mit dem nächsten Schritt.
> - **Notschalter für Erweiterungen.** Wenn eine Erweiterung das Gerät einmal unbenutzbar macht, legen Sie die Datei `/etc/oarfish/no-plugins` an (zum Beispiel mit `sudo touch /etc/oarfish/no-plugins`). Solange sie existiert, startet keine Erweiterung. Löschen Sie die Datei, um Erweiterungen wieder zu erlauben. Oarfish legt diese Datei nie selbst an und löscht sie nie selbst.
> - **Die Karte „Host“ auf der Seite Gerät.** Sie zeigt nur lesend, was sonst auf dem Gerät eingerichtet ist: Netzwerkverwaltung, Namensauflösung, Firewall, Standardroute, virtuelle Netzwerkschnittstellen, offene Ports, Kernel-Funktionen und andere Verwaltungsprogramme. Oarfish liest das nur und ändert nichts.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Textes wurde das Update von `v0.1.0-alpha.20` auf dieses Release auf keinem Gerät ausgeführt. Die privilegierten Vorgänge für Erweiterungen sind nur durch Tests geprüft. Die Geräteprüfungen des Schritts G8.2 stehen in ADR 0015, Nachtrag A4. Ubuntu Server (systemd 255) ist nicht qualifiziert.

## Release notes for the G8.3 releases

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the first release of step G8.3 ([ADR 0015 A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented), D-C124). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. The release changes the broker (the argument list of `plugin.run`) and no unit file, so a device on the release before it updates from the update page with the second confirmation of the privileged parts and needs no installer run (read from the code and the unit comparison, ADR 0010 A20; not yet run on a device when this was written). Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

**English**

> **Update from the update page.** On a device with `v0.1.0-alpha.21`, the update page offers `<TAG>`. Because the release also replaces a privileged part of Oarfish (the privilege broker), the page asks for a second confirmation before it installs. No installer run is needed. Your settings and your account are kept.
>
> What changes:
>
> - **Extensions.** The new page "Extensions" (in the group System) lists the extensions that fit your device. You install, allow, activate, deactivate and remove an extension there; each change needs the administration mode. The installation dialog names every permission the extension asks for, what it may change, and what Oarfish found on the device.
> - **A first extension for testing: "Diagnostic extension".** It changes nothing on the device. It shows a page, a card on the dashboard, a section on the device page and a small form in the settings, so that the way extensions appear can be checked. It is not needed for normal use.
> - **Extensions cannot break Oarfish.** Each extension runs as its own unprivileged process, only while a page needs it. If it fails or is slow, its part shows an error and the rest of the page stays usable. After three failures in ten minutes Oarfish stops starting it until you choose "Try again".
> - **Emergency switch.** While the file `/etc/oarfish/no-plugins` exists, no extension starts, and the page "Extensions" says so.
> - **Fix.** The privilege broker now reads `/etc/os-release` through its link (it is a link on Raspberry Pi OS, Debian and Ubuntu). Before, the platform check of extensions refused every extension on a real device.
>
> Not verified: at the time of writing, the update from `v0.1.0-alpha.21` to this release has not been run on a device. The extensions were checked by tests; the device checks of step G8.3 are listed in ADR 0015, amendment A5. Ubuntu Server (systemd 255) is not qualified.

**German**

> **Update über die Update-Seite.** Auf einem Gerät mit `v0.1.0-alpha.21` bietet die Update-Seite `<TAG>` an. Weil das Release auch einen privilegierten Teil von Oarfish ersetzt (den Privilege Broker), fragt die Seite vor der Installation ein zweites Mal nach. Der Installer ist nicht nötig. Ihre Einstellungen und Ihr Konto bleiben erhalten.
>
> Was sich ändert:
>
> - **Erweiterungen.** Die neue Seite „Erweiterungen“ (in der Gruppe System) zeigt die Erweiterungen, die zu Ihrem Gerät passen. Dort installieren, erlauben, aktivieren, deaktivieren und entfernen Sie eine Erweiterung; jede Änderung braucht den Verwaltungsmodus. Der Installationsdialog nennt jedes Recht, das die Erweiterung verlangt, was sie ändern darf und was Oarfish auf dem Gerät vorgefunden hat.
> - **Eine erste Erweiterung zum Prüfen: „Diagnose-Erweiterung“.** Sie ändert nichts am Gerät. Sie zeigt eine Seite, eine Karte auf dem Dashboard, einen Abschnitt auf der Seite Gerät und ein kleines Formular in den Einstellungen, damit sich prüfen lässt, wie Erweiterungen erscheinen. Für den normalen Betrieb wird sie nicht gebraucht.
> - **Erweiterungen können Oarfish nicht lahmlegen.** Jede Erweiterung läuft als eigener Prozess ohne Rechte, nur solange eine Seite sie braucht. Wenn sie ausfällt oder zu langsam ist, zeigt ihr Teil einen Fehler, und der Rest der Seite bleibt benutzbar. Nach drei Ausfällen in zehn Minuten startet Oarfish sie nicht mehr, bis Sie „Erneut versuchen“ wählen.
> - **Notschalter.** Solange die Datei `/etc/oarfish/no-plugins` existiert, startet keine Erweiterung, und die Seite „Erweiterungen“ sagt das.
> - **Korrektur.** Der Privilege Broker liest `/etc/os-release` jetzt über den Link (auf Raspberry Pi OS, Debian und Ubuntu ist die Datei ein Link). Vorher hat die Plattformprüfung auf einem echten Gerät jede Erweiterung abgelehnt.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Textes wurde das Update von `v0.1.0-alpha.21` auf dieses Release auf keinem Gerät ausgeführt. Die Erweiterungen sind durch Tests geprüft; die Geräteprüfungen des Schritts G8.3 stehen in ADR 0015, Nachtrag A5. Ubuntu Server (systemd 255) ist nicht qualifiziert.

The second release of G8.3 has its own section below.

## Release notes for the G8.3 results release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the second release of step G8.3, made from its results pull request with component set 3 unchanged (D-C124 item 6; ADR 0015 [A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented)). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. The release changes no privileged part, so a device on `v0.1.0-alpha.22` updates from the update page without the second confirmation (read from the component set; not yet run on a device when this was written). Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

**English**

> **Update from the update page.** On a device with `v0.1.0-alpha.22`, the update page offers `<TAG>` and installs it without a second confirmation: no privileged part of Oarfish changes. No installer run is needed.
>
> What changes:
>
> - **Extensions checked on a device.** The extensions of `v0.1.0-alpha.22` were checked on a Raspberry Pi Zero 2 W with Raspberry Pi OS: every place an extension can appear, a hanging and a crashing extension, the emergency switch, and removal with its data.
> - **Fix.** An extension that failed three times now keeps its parts and its page, each with "failed" and a link to the page "Extensions". Before, they disappeared.
> - **Fix.** While the emergency switch is set, no part of an extension is shown. Before, its parts showed an error.
> - **Fix.** The installation dialog names the operating systems by their names, and an action of an extension no longer shows the extension's name twice.
>
> Not verified: Ubuntu Server (systemd 255) is not qualified; the extensions on the Ubuntu card, and the update to this release with an extension active, are checked after publication.

**German**

> **Update über die Update-Seite.** Auf einem Gerät mit `v0.1.0-alpha.22` bietet die Update-Seite `<TAG>` an und installiert es ohne zweite Nachfrage: Kein privilegierter Teil von Oarfish ändert sich. Der Installer ist nicht nötig.
>
> Was sich ändert:
>
> - **Erweiterungen auf einem Gerät geprüft.** Die Erweiterungen von `v0.1.0-alpha.22` wurden auf einem Raspberry Pi Zero 2 W mit Raspberry Pi OS geprüft: jede Stelle, an der eine Erweiterung erscheinen kann, eine hängende und eine abstürzende Erweiterung, der Notschalter und das Entfernen mit ihren Daten.
> - **Korrektur.** Eine Erweiterung, die dreimal ausgefallen ist, behält jetzt ihre Teile und ihre Seite, jeweils mit „fehlgeschlagen“ und einem Link zur Seite „Erweiterungen“. Vorher verschwanden sie.
> - **Korrektur.** Solange der Notschalter gesetzt ist, wird kein Teil einer Erweiterung gezeigt. Vorher zeigten ihre Teile einen Fehler.
> - **Korrektur.** Der Installationsdialog nennt die Betriebssysteme mit ihrem Namen, und eine Aktion einer Erweiterung zeigt den Namen der Erweiterung nicht mehr doppelt.
>
> Nicht verifiziert: Ubuntu Server (systemd 255) ist nicht qualifiziert; die Erweiterungen auf der Ubuntu-Karte und das Update auf dieses Release mit einer aktiven Erweiterung werden nach der Veröffentlichung geprüft.

## Release notes for the set 4 release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release of component set 4 (D-C127; ADR 0015 [A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented)). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. The release changes one file of the component set, the worker (`oarfish-worker`), and no unit file; the eight compared files of a device on `v0.1.0-alpha.23` therefore differ in that one file (compared with the bundle of `v0.1.0-alpha.23`, read from the build of this commit), so the update page asks for the second confirmation of the privileged parts and no installer run is needed (ADR 0010 A20, read from the code and the comparison; the check on a device is in A5). Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

**English**

> **Update from the update page.** On a device with `v0.1.0-alpha.23`, the update page offers `<TAG>`. Because the release also replaces a privileged part of Oarfish (the worker of the privilege broker), the page asks for a second confirmation before it installs. No installer run is needed. Your settings, your account and your extensions are kept; extensions are stopped for the update and start again when a page needs them.
>
> What changes:
>
> - **Fix.** The worker that the privilege broker starts for read-only tasks now refuses a request file that names a member twice, also when the two names differ only in letter case. The file is written by the broker alone, so this closes a gap in the strict form and not an open door.
> - **New look, first part.** The header, the three choices Light, Dark and Automatic for the appearance (on the settings page) and the layout of the Dashboard follow the new design. The look is not final: the other pages keep their earlier layout and are refined later.
> - **Extensions.** The extensions of `v0.1.0-alpha.22` and `v0.1.0-alpha.23` are included unchanged.
>
> Not verified: at the time of writing, the update from `v0.1.0-alpha.23` to this release has not been run on a device, and neither have the rollback with an extension installed and the extensions on Ubuntu Server (systemd 255). The new look has not been checked on a device; Safari, Firefox and screen readers are not checked.

**German**

> **Update über die Update-Seite.** Auf einem Gerät mit `v0.1.0-alpha.23` bietet die Update-Seite `<TAG>` an. Weil das Release auch einen privilegierten Teil von Oarfish ersetzt (den Worker des Privilege Brokers), fragt die Seite vor der Installation ein zweites Mal nach. Der Installer ist nicht nötig. Ihre Einstellungen, Ihr Konto und Ihre Erweiterungen bleiben erhalten; Erweiterungen werden für das Update beendet und starten wieder, wenn eine Seite sie braucht.
>
> Was sich ändert:
>
> - **Korrektur.** Der Worker, den der Privilege Broker für lesende Aufgaben startet, lehnt eine Anfrage-Datei jetzt ab, in der ein Feld zweimal vorkommt, auch wenn sich die beiden Namen nur in der Groß- und Kleinschreibung unterscheiden. Die Datei schreibt nur der Broker; die Korrektur schließt also eine Lücke in der strengen Form und keine offene Tür.
> - **Neues Aussehen, erster Teil.** Die Kopfzeile, die drei Auswahlmöglichkeiten Hell, Dunkel und Automatisch für die Darstellung (auf der Seite Einstellungen) und das Layout des Dashboards folgen dem neuen Entwurf. Das Aussehen ist nicht endgültig: Die übrigen Seiten behalten ihr bisheriges Layout und werden später überarbeitet.
> - **Erweiterungen.** Die Erweiterungen von `v0.1.0-alpha.22` und `v0.1.0-alpha.23` sind unverändert enthalten.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Textes wurde das Update von `v0.1.0-alpha.23` auf dieses Release auf keinem Gerät ausgeführt, ebenso wenig das Zurückrollen mit einer installierten Erweiterung und die Erweiterungen auf Ubuntu Server (systemd 255). Das neue Aussehen wurde auf keinem Gerät geprüft; Safari, Firefox und Screenreader sind nicht geprüft.

## Release notes for the G9.1 and G9.2 release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release of component set 5 ([ADR 0016 A2](adr/0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented), D-C129). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. The release changes files of the component set (the broker, the worker, the catalogue) and no unit file, so a device on `v0.1.0-alpha.24` updates from the update page with the second confirmation of the privileged parts and needs no installer run (ADR 0010 A20, read from the code and the comparison of `install/`; not yet run on a device when this was written). Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

**English**

> **Update from the update page.** On a device with `v0.1.0-alpha.24`, the update page offers `<TAG>`. Because the release also replaces privileged parts of Oarfish (the privilege broker and its worker), the page asks for a second confirmation before it installs. No installer run is needed. Your settings, your account and your extensions are kept.
>
> What changes:
>
> - **New extension: Tailscale.** It is optional. A device on which you do not install it changes in nothing.
> - **Install and remove from the interface.** Oarfish installs the package from the vendor's own repository, after a dialog that shows the source, the packages, their sizes and the effects. The package starts its service at once, and the service sends log data to the vendor. Removing the package keeps the service's state on the device.
> - **Sign in, connect, disconnect, sign out** from the page Network. Oarfish sets the service so that name resolution, routes and firewall of the device stay as they are, and nothing on the device is reachable from your tailnet yet.
> - **A Tailscale that is already there** is shown. After your confirmation Oarfish reads its state, connects and disconnects it. It changes none of its settings and does not remove it.
>
> Not verified: at the time of writing, no part of this extension has been run through the interface on a device. Installation, sign-in, disconnect, connect, sign-out and removal were tried on a Raspberry Pi 5 with Ubuntu 26.04 by a test script that runs the same main commands. Ubuntu 24.04 is not tried. Whether the settings block all access from the tailnet is not checked. Safari, Firefox and screen readers are not checked.

**German**

> **Update über die Update-Seite.** Auf einem Gerät mit `v0.1.0-alpha.24` bietet die Update-Seite `<TAG>` an. Weil das Release auch privilegierte Teile von Oarfish ersetzt (den Privilege Broker und seinen Worker), fragt die Seite vor der Installation ein zweites Mal nach. Der Installer ist nicht nötig. Ihre Einstellungen, Ihr Konto und Ihre Erweiterungen bleiben erhalten.
>
> Was sich ändert:
>
> - **Neue Erweiterung: Tailscale.** Sie ist optional. Auf einem Gerät, auf dem Sie sie nicht installieren, ändert sich nichts.
> - **Installieren und Entfernen aus der Oberfläche.** Oarfish installiert das Paket aus der eigenen Paketquelle des Herstellers, nach einem Dialog, der Quelle, Pakete, Größen und Wirkungen zeigt. Das Paket startet seinen Dienst sofort, und der Dienst schickt Protokolldaten an den Hersteller. Beim Entfernen bleibt der Zustand des Dienstes auf dem Gerät.
> - **Anmelden, Verbinden, Trennen, Abmelden** auf der Seite Netzwerk. Oarfish stellt den Dienst so ein, dass Namensauflösung, Wege und Firewall des Geräts bleiben, wie sie sind, und aus Ihrem Tailnet am Gerät noch nichts erreichbar ist.
> - **Ein bereits vorhandenes Tailscale** wird angezeigt. Nach Ihrer Bestätigung liest Oarfish seinen Zustand, verbindet und trennt es. Es ändert keine seiner Einstellungen und entfernt es nicht.
>
> Nicht verifiziert: Zum Zeitpunkt dieses Textes wurde kein Teil dieser Erweiterung über die Oberfläche auf einem Gerät ausgeführt. Installieren, Anmelden, Trennen, Verbinden, Abmelden und Entfernen wurden auf einem Raspberry Pi 5 mit Ubuntu 26.04 mit einem Testskript ausprobiert, das dieselben wichtigen Befehle ausführt. Ubuntu 24.04 ist nicht ausprobiert. Ob die Einstellungen jeden Zugriff aus dem Tailnet sperren, ist nicht geprüft. Safari, Firefox und Screenreader sind nicht geprüft.

## Release notes for the Tailscale takeover release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release that carries component set 6 ([ADR 0016 A3](adr/0016-tailscale-plugin.md#amendment-a3-taking-over-and-removing-an-existing-tailscale)). Keep the meaning; replace `<TAG>` with the tag the owner confirmed. Before publishing, update the "Not verified" paragraph with what has been checked on a device by then.

> **Existing Tailscale.** A Tailscale that was not set up with Oarfish can now be taken over, used, or removed completely from the page "Netzwerk". After a takeover you can sign the device in and out there.
>
> **Corrected.** The installation of Tailscale from the interface works. A device deleted in the tailnet is no longer shown as connected. The network page shows the address of the Tailscale interface.
>
> **Update from the update page.** `<TAG>` replaces privileged parts of Oarfish, so the page asks for a second confirmation. No installer run is needed.
>
> **Not verified.** The takeover, the complete removal and the sign-in have not yet been run on a device.

German:

> **Vorhandenes Tailscale.** Ein Tailscale, das nicht mit Oarfish eingerichtet wurde, lässt sich jetzt auf der Seite "Netzwerk" übernehmen, nur verwenden oder vollständig entfernen. Nach einer Übernahme können Sie das Gerät dort anmelden und abmelden.
>
> **Behoben.** Die Installation von Tailscale aus der Oberfläche funktioniert. Ein im Tailnet gelöschtes Gerät wird nicht mehr als verbunden angezeigt. Die Netzwerkseite zeigt die Adresse der Tailscale-Schnittstelle.
>
> **Update über die Update-Seite.** `<TAG>` ersetzt privilegierte Teile von Oarfish, deshalb fragt die Seite ein zweites Mal nach. Der Installer ist nicht nötig.
>
> **Nicht geprüft.** Übernahme, vollständiges Entfernen und Anmeldung liefen noch auf keinem Gerät.

## Release notes for the G9.3 and G9.4 release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release that carries component set 7 ([ADR 0016 A5](adr/0016-tailscale-plugin.md#amendment-a5-g93-as-observed), [ADR 0012 A6](adr/0012-lan-access-https.md#amendment-a6-reachability-through-the-tailnet-g94)).

> **Reachable through the tailnet.** The new setting "Zugriff über Tailnet" (off by default) lets devices in your tailnet reach Oarfish. It needs administration mode, asks for a confirmation within 3 minutes and takes itself back if you do not give it. Other services of the device that listen on all addresses, such as SSH, become reachable from your tailnet too.
>
> **Network page.** The page Netzwerk is compact: the home network with its IPv4 address in front, the remote access card and the traffic on one screen.
>
> **Update from the update page.** `<TAG>` replaces privileged parts of Oarfish, so the page asks for a second confirmation. No installer run is needed.
>
> **Not verified.** The workflow was run on one Raspberry Pi 5 with Ubuntu 26.04 and is not Verified. Confirming the setting over the tailnet address, the update with the extension active and its rollback were not run before this release.

German:

> **Erreichbar über das Tailnet.** Die neue Einstellung "Zugriff über Tailnet" (standardmäßig aus) lässt Geräte in Ihrem Tailnet Oarfish erreichen. Sie braucht den Administrationsmodus, fragt innerhalb von 3 Minuten nach einer Bestätigung und nimmt sich selbst zurück, wenn Sie sie nicht geben. Auch andere Dienste des Geräts, die auf allen Adressen lauschen, zum Beispiel SSH, sind dann aus Ihrem Tailnet erreichbar.
>
> **Netzwerkseite.** Die Seite Netzwerk ist kompakt: Heimnetz mit der IPv4-Adresse vorn, die Karte Fernzugriff und der Datenverkehr auf einem Bildschirm.
>
> **Update über die Update-Seite.** `<TAG>` ersetzt privilegierte Teile von Oarfish, deshalb fragt die Seite ein zweites Mal nach. Der Installer ist nicht nötig.
>
> **Nicht geprüft.** Der Ablauf lief auf einem Raspberry Pi 5 mit Ubuntu 26.04 und ist nicht Verified. Die Bestätigung über die Tailnet-Adresse, das Update bei aktiver Erweiterung und sein Rückfall liefen vor diesem Release nicht.

## Release notes for the Files release

These texts go into the release notes with `gh release edit` after the release workflow (AGENT_RULES 10.8), for `<TAG>`, the release that carries component set 8 ([ADR 0017 A2](adr/0017-files.md#amendment-a2-f2-as-implemented)). The same release carries the first-start assistant and the change of the device name; their texts are in the next section.

> **Files.** The new page Dateien shows the folders `/home`, `/media`, `/mnt` and `/srv` in two panes, side by side. You can look at text files and download files. It only reads: nothing on the hardware can be changed with it yet. Key stores stay blocked. The content of files is not masked.
>
> **Update from the update page.** `<TAG>` replaces privileged parts of Oarfish, so the page asks for a second confirmation. No installer run is needed.
>
> **Not verified.** See the results of the device tests in the pull request.

German:

> **Dateien.** Die neue Seite Dateien zeigt die Ordner `/home`, `/media`, `/mnt` und `/srv` in zwei Fenstern nebeneinander. Sie können Textdateien ansehen und Dateien herunterladen. Die Seite liest nur: Sie kann auf der Hardware noch nichts ändern. Schlüssel-Ordner bleiben gesperrt. Dateiinhalte werden nicht geschwärzt.
>
> **Update über die Update-Seite.** `<TAG>` ersetzt privilegierte Teile von Oarfish, deshalb fragt die Seite ein zweites Mal nach. Der Installer ist nicht nötig.
>
> **Nicht geprüft.** Die Ergebnisse der Gerätetests stehen im Pull Request.

## Release notes for the first start and the device name

These texts go into the notes of the same release as the Files texts above, before the paragraph about the update ([ADR 0014 A9](adr/0014-privileged-system-service.md#amendment-a9-the-device-name-as-a-typed-operation-onb2), [ADR 0012 A7](adr/0012-lan-access-https.md#amendment-a7-a-new-device-name-onb2)).

> **First start.** After the first sign-in on a new installation an assistant leads through the basic settings.
>
> **Name of the hardware.** The name can be changed in the assistant and on the page Einstellungen. It takes effect at once, without a restart, and you stay signed in. Confirm it within 3 minutes, otherwise the previous name comes back. The browser may warn once about the new certificate.
>
> **Not verified.** The change of the name ran in containers only, not on a device, before this release.

German:

> **Erststart.** Nach der ersten Anmeldung an einer neuen Installation führt ein Assistent durch die Grundeinstellungen.
>
> **Name der Hardware.** Der Name lässt sich im Assistenten und auf der Seite Einstellungen ändern. Er gilt sofort, ohne Neustart, und Sie bleiben angemeldet. Bestätigen Sie ihn innerhalb von 3 Minuten, sonst kommt der vorige Name zurück. Der Browser warnt möglicherweise einmal vor dem neuen Zertifikat.
>
> **Nicht geprüft.** Das Ändern des Namens lief vor diesem Release nur in Containern, nicht auf einem Gerät.

## Verify a release manually

**A release with a key list (from TR1d on):** `scripts/verify-release.sh <dir> release/oarfish-roots.pub` checks the key list with two of the roots (also with `minisign`), the signature of `checksums.txt` with the release key of the list, the hashes, the manifest, the tarball and the signature of the component set. By hand: `minisign -V` each `release-keys.json.sig.<id>` with the root whose id it names (two must verify), then `checksums.txt.sig` with the key of the list whose `key_id` `minisign -V` prints, then the hashes.

**A release up to `v0.1.0-alpha.17`** carries no key list and is signed with the alpha key. Needs `minisign` and the public key `release/oarfish-release.pub` from the repository at the release commit (the file stays in the repository for this, ADR 0013 R10).

```bash
mkdir verify && cd verify
gh release download v0.1.0-alpha.1 --repo swingstate/oarfish
minisign -Vm checksums.txt -x checksums.txt.sig -p /path/to/oarfish-release.pub   # 1. signature
sha256sum -c checksums.txt                                                      # 2. hashes (macOS: shasum -a 256 -c checksums.txt)
jq . manifest.json                                                              # 3. metadata
tar -tzvf oarfish_0.1.0-alpha.1_linux_arm64.tar.gz                                # 4. contents
```

Since TR1a `scripts/verify-release.sh` verifies the new layout only; an alpha release is verified with the four commands above.

Order matters: check the signature first, because the hashes are only as trustworthy as the signed `checksums.txt`.

### Signature format

Releases are signed with `minisign -S -l` (legacy mode, algorithm id `Ed`), so the signature is plain Ed25519 over the bytes of `checksums.txt` and can be verified with Go's `crypto/ed25519` without BLAKE2b. `minisign -V` accepts both modes; `scripts/verify-release.sh` additionally rejects anything that is not `Ed`. **The format is fixed once `v0.1.0-alpha.1` is published:** installer and updater will be written against it, so `-l` in `scripts/sign-release.sh` must not be removed afterwards. Rationale and file layout: ADR 0005, Amendment.

## Verify a release anonymously

For a reader without a GitHub account, token or `gh`. The repository is public (D-C17), so the URLs answer without a login. Needs `curl` and `minisign`.

```bash
TAG=v0.1.0-alpha.2
VER=${TAG#v}
mkdir verify && cd verify
base="https://github.com/swingstate/oarfish/releases/download/$TAG"
for f in checksums.txt checksums.txt.sig install.sh manifest.json sbom-backend.cdx.json sbom-frontend.cdx.json \
         "oarfish_${VER}_linux_arm64.tar.gz"; do
  curl -fsSLO "$base/$f"
done
# The public key at the tagged commit (the file the release workflow verifies against).
curl -fsSL -o oarfish-release.pub \
  "https://raw.githubusercontent.com/swingstate/oarfish/$TAG/release/oarfish-release.pub"

minisign -Vm checksums.txt -x checksums.txt.sig -p oarfish-release.pub   # 1. signature
sha256sum -c checksums.txt                                               # 2. hashes (macOS: shasum -a 256 -c checksums.txt)
```

`minisign` prints `Signature and comment signature verified` and the trusted comment `oarfish <tag> <commit>`. Only then are the hashes in `checksums.txt` worth anything. Download every file listed in `checksums.txt` (the loop does), otherwise `sha256sum -c` reports the missing ones.

What this does and does not prove: the signature proves the release files were signed with the private key behind `release/oarfish-release.pub`. The public key comes from the same repository, so it does not protect against someone who controls the repository itself. For that, compare the key id (`11F1C52777090BFC`, the number in the `untrusted comment` line of the key file) and the key line with a copy obtained through an independent channel. No such second channel exists yet. From TR1d on, a release is verified with the root keys instead (above); their ids are in [`INSTALL.md`](INSTALL.md#the-root-keys).

Status: verified on 2026-10-26 for `v0.1.0-alpha.2`: anonymous `curl` without a token, the signature, the SHA-256 of the files and the version stamp in `install.sh`. Verified again for `v0.1.0-alpha.6` (2026-10-31): token-free download, the signature against `release/oarfish-release.pub`, the SHA-256 of all listed files, `scripts/verify-release.sh` printed `VERIFIED`, and the version stamp and commit in `install.sh` and `manifest.json` matched. Verified again for `v0.1.0-alpha.12` (2026-11-13): download with `curl` and without a token (`GH_TOKEN` and `GITHUB_TOKEN` unset), the public key from the tag, `scripts/verify-release.sh` printed `VERIFIED` (signature, the SHA-256 of all listed files, the manifest and the tarball contents), the version stamp in `install.sh` is `0.1.0-alpha.12`, and the commit in `manifest.json` is that of the tag. Verified again for `v0.1.0-alpha.13`, the first release with the broker and now the most recent release checked (2026-11-26): download with `curl` and without a token (`GH_TOKEN` and `GITHUB_TOKEN` unset), the public key from the tag, `scripts/verify-release.sh` printed `VERIFIED` with the trusted comment `oarfish v0.1.0-alpha.13 7babf046074e5b09d268e2830e86bcfc9b2ba734`, the version stamp in `install.sh` is `0.1.0-alpha.13`, and the commit in `manifest.json` is that of the tag. Verified again the same way for `v0.1.0-alpha.16` (2026-11-28): `VERIFIED`, trusted comment `oarfish v0.1.0-alpha.16 4b165eab7567e8b6c7b25c079f4591a701f6f78e`, version stamp `0.1.0-alpha.16`. (`v0.1.0-alpha.1` has no `install.sh`; the loop above does not fit it.) The `releases/latest/download/` address is not covered by this; it is to be verified with the first stable release (see `INSTALL.md`).

## Build a bundle locally (unsigned)

```bash
make release-bundle        # frontend build + scripts/release-bundle.sh -> dist/release/
```

This is the same script CI uses. `VERSION=<semver>` and `COMMIT=<sha>` can be set; the default version is `0.0.0-dev.<short sha>` (plus `.dirty` with local changes). The bundle is only reproducible for the same commit, the same version string and the same Go toolchain (`backend/go.mod`).

## Reproducibility

The bundle is a pure function of commit, version and toolchain:

- Go: `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-mod=readonly`, version and commit via `-ldflags`.
- Tar and gzip are written by `scripts/bundlegen` (Go standard library), not by the platform `tar`: entries sorted, mtime = commit timestamp, owner 0:0 numeric without names, gzip header without name or timestamp, fixed compression level. `build_date` in the manifest is the commit timestamp.

Check it:

```bash
make check-reproducible    # rebuilds the frontend and the bundle twice, empty Go cache each time
```

`scripts/check-reproducible.sh` compares the SHA-256 of both bundles and the manifests, runs `scripts/check-helper-independent.sh` and builds a third bundle with another version, whose helper, helper units and `oarfish.service` must equal those of the first (D-C80). CI runs it on every change (job "Reproducible bundle"), and the release workflow additionally compares two rebuilds with the bundle it is about to publish. Not covered: a different Go version or Node version can change the output (the Go version is pinned through `go.mod`, Node through `frontend/.node-version` and the lockfile); SBOM files contain timestamps and UUIDs and are not reproducible.

## How `install.sh` is built and checked

Since TR1a `release/oarfish-roots.pub` is the single source of the trust: `install/install.sh` carries its roots version, threshold and `<key id>:<key line>` of each root as constants (ADR 0013 R6), the helper and the service embed the file with `go:embed`. All three verify the key list with two of the roots, take the release key from it and verify `checksums.txt.sig` before trusting any hash; the installer and the helper also verify the component set with the component key of the list. `install.sh` also carries `OARFISH_MIN_LIST_VERSION` and `OARFISH_MIN_SET_NUMBER`, the key list version and set number of its release ([Release keys](#release-keys-adr-0013)).

- `scripts/release-bundle.sh` calls `scripts/stamp-installer.sh`, which copies `install/install.sh` and replaces the single line `OARFISH_STAMPED_VERSION='@@OARFISH_VERSION@@'` with the release version. No timestamps, no host data: the result is a pure function of the file and the version, and `check-reproducible.sh` compares it across two builds. An installer taken from the release installs that release; `--version` overrides.
- `bundlegen check` (part of `verify-release.sh`, run in the dry run, in `sign` and again in `publish`) requires `install.sh` in `checksums.txt`, a `#!/bin/sh` first line, no remaining placeholder and exactly one stamp line equal to the manifest's version. A tampered installer fails the hash, a replaced one fails the signature, a wrongly stamped one fails the check; `scripts/test-signing.sh` tests all three.
- `scripts/check-installer-key.sh` (CI, and in the `sign` job against the file being released) requires the embedded roots to equal `release/oarfish-roots.pub`; `scripts/check-release-keys.sh` requires the two minimums to be those of the release.
- `scripts/check-budgets.sh` keeps `install.sh` under 80,000 bytes (D-C89 item 1; it was 50,000). G7.3b moved it from 50,244 to 54,304 bytes, TR1a to 64,110 bytes, TR1c-3 (the LAN option, the setting and the output) to 70,853 bytes.
- The installer tests use a copy with throwaway roots (`scripts/make-test-installer.sh`) and releases signed with throwaway keys (`scripts/lib.sh`, `scripts/make-test-release.sh`). Such copies are never part of a release.

## Before making the repository public

Decision D-C17 makes the repository public after Gate G2 and this review, before Gate G3. Gate G2.1 did the review; the visibility change is a manual step by the maintainer. Run through this list again right before flipping the switch, because history and workflows may have changed since.

- [ ] **Secret scan, full history and tree.** `gitleaks git --redact --log-opts="--all" .` and `gitleaks dir --redact .` report no leaks. `--redact` keeps values out of the output.
- [ ] **Authors.** `git log --all --format='%an <%ae>%n%cn <%ce>' | sort -u` lists only GitHub noreply addresses (plus `GitHub <noreply@github.com>` for web merges and the `Co-Authored-By` trailer address).
- [ ] **Machine-specific values.** No hits for home directories, local user or host names, private IPs or e-mail addresses in `git grep -I -n -E '<pattern>' $(git rev-list --all)` (zsh: use an array, the list is not word-split).
- [ ] **No private key, `.env` or build artifact ever committed.** `git log --all --diff-filter=A --name-only --format= | sort -u` shows none. Only `release/oarfish-release.pub` and the public test fixtures under `scripts/bundlegen/testdata/` carry minisign material.
- [ ] **Workflows.** No `pull_request_target`, no `workflow_run`, no untrusted `github.event` field in a shell, every third-party action pinned to a full commit SHA, minimal `permissions`, `OARFISH_RELEASE_SIGNING_KEY` referenced in one step of one job that only starts for a tag push.
- [ ] **License.** `LICENSE` is Apache-2.0, `README.md` names it, no manifest claims another one, no dependency with an incompatible license.
- [ ] **GitHub settings and visibility.** The steps of the publication in the old [publication checklist](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/PUBLICATION_CHECKLIST.md) (done; the repository is public).

Rewriting history is not part of this list. If a scan ever finds a real secret in history, rotate it first (for the release key: new key pair, new public key, and the consequences in ADR 0005), then decide about a rewrite.

## Known limitations

- The installer is described in `INSTALL.md`, including what has and has not been verified. It has run on one Raspberry Pi Zero 2 W (single data point, see the hardware test results there); nothing else has run on real hardware. The components shape was installed once on one device with a test release and a test copy of the installer (device observation, G6.3 owner stop, 2026-11-03), so the installer's rollback after a failed health check, `--purge` and a first installation without a previous release have not run on a device. The release-key path of the installer for that shape ran later, in the G6.9 run, with the official installers of `v0.1.0-alpha.7`, `v0.1.0-alpha.8` and `v0.1.0-alpha.10` (class D, observed on one device; [`UPDATE.md`](UPDATE.md#results-on-the-reference-device)).
- `v0.1.0-alpha.1` was published before the installer existed. It has no `install.sh`, no `oarfish.service` and no `THIRD_PARTY_NOTICES.txt` in the bundle, so the current `verify-release.sh` and the installer reject it by design. Releases from `v0.1.0-alpha.2` on follow the layout described here.

- The dry run exercises everything except the publish job, `gh release create`, the prerelease flag and the secret-based signing path; those run only on a tag (every published release since `v0.1.0-alpha.1`). The approval of the environment `release-signing` ran for the first time for `v0.1.0-alpha.16` (2026-11-28, [`UPDATE.md`](UPDATE.md#v010-alpha16-class-d)).
- The ARM64 smoke test runs under qemu-user on an x86-64 runner. It proves the binary starts and serves; it is not a test on real hardware (the hardware tests, G3, G4, G5, G5.1 and the G6.3 owner stop, are recorded in `INSTALL.md`).
- No SLSA provenance or artifact attestation, no signature on the SBOMs other than through `checksums.txt`.
- Key rotation and revocation are designed in ADR 0013 and implemented since TR1a, key list 1 is in the repository (D-C116), but no signed component set exists before TR1d, and nothing of it has run on a device. Until then no release can be built from `main` (a tag build fails the release-key check), and `install.sh` of `main` installs no published release: each alpha release is installed with its own `install.sh`.
