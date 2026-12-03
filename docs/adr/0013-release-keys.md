# ADR 0013: Release keys with offline root keys: three roots, two signatures, one signed list of valid release keys

- Status: **Accepted** (2026-11-28, accepted by the owner in chat with the changes of the second review of 2026-11-28; D-C107, [amendment A1](#amendment-a1-owner-decisions)). R11 amended by D-C109. Implemented in code by TR1a ([amendment A3](#amendment-a3-tr1a-as-implemented)); no key list and no signed component set exist before TR1d.
- Closes D-D12. Rests on D-C105 item 4, D-C101 item 5, D-C76 and D-C60
- Written against: `main` at commit `7da4e2678c3b74ccb9b859497f96a0203276cfc5` (merge of PR #76), release `v0.1.0-alpha.17`
- **Must land with the transition TR1:** the root public keys and the threshold are embedded at installation. A device installed before this exists needs the installer once more.

Labels as in [ADR 0012](0012-lan-access-https.md#how-to-read-this-adr); since the acceptance a proposal is decided design that is not implemented yet. Findings "F-1" and "F-3" are those of the interim assessment of 2026-11-27 (private, not in the repository). No key was read, made, printed or moved for this ADR.

## Context

| # | Statement | Source |
|---|---|---|
| K1 | One release key. The installer carries its line, helper and service embed the same file; no key is read from disk | **Fact** `install/install.sh:56`, `backend/internal/trustkey/trustkey.go` |
| K2 | Only `checksums.txt` is signed: minisign legacy mode, a plain Ed25519 signature, checked with `crypto/ed25519` and, in the installer, with `openssl` 3 | **Fact** ADR 0005 (amendment), ADR 0006 |
| K3 | The manifest names one `components.key_id`; the helper refuses a component update that declares another key (`key_changed`) | **Fact** `backend/internal/relverify/manifest.go:143-146`, D-C60, ADR 0010 U15 rule 5 |
| K4 | The device's manifest parser **ignores unknown fields** at the level of an object; only the producer check refuses them. The file set is closed to two bundle shapes | **Fact** `backend/internal/relverify/manifest.go:148-173`. This corrects the short note on F-1, which says that unknown fields are refused |
| K5 | The release key is a GitHub Actions secret; the job `sign` runs in the environment `release-signing` and waits for the owner's approval | **Fact** `.github/workflows/release.yml:188-214`, [`RELEASING.md`](../RELEASING.md#one-time-setup-signing-approval-owner-repository-settings) |
| K6 | The bytes of helper and broker depend only on code and toolchain, not on the version or the commit; the component set has a set hash over seven files | **Fact** D-C80, ADR 0010 A13 and A20.3 |
| K7 | Alpha devices are installed again; no GUI transition and no double key | D-C76 |
| K8 | The device has no battery-backed clock | ADR 0010 A8, ADR 0012 C8 |

The weakness (F-1, ADR 0010 T7 and T8): the GitHub account is the delivery path **and** holds the only signing key, and a key that leaked cannot be taken back.

## Decisions proposed

### R1. Three kinds of key

| Key | Where | Signs | Trusted because |
|---|---|---|---|
| **Root keys** (three, threshold two) | offline, D-C105 item 4 | the list of valid release keys, and a change of the roots | embedded at installation (R6) |
| **Component key** (one, offline) | offline, kept like a root key | the number and the set hash of a component set, that is root code | listed with the scope `components` |
| **Release key** (one, in GitHub) | environment secret behind the approval (K5) | `checksums.txt` of a release, as today | listed with the scope `release` |

**Why a component key.** With roots alone, a stolen GitHub account is still able to ship root code until the key is revoked. With the scope, the key in GitHub can ship only the unprivileged part (the service and its linted unit); helper, broker and everything else that runs as root needs a signature that never was on GitHub. This is the proposal of F-1. The roots do not sign component sets, because a key that is used for many releases is taken out of its storage many times.

**The signed line and the set hash.** The component key signs a one-line file `component-set <number> <sethash>`. `<number>` is a positive integer that rises by one with every signed set. `<sethash>` is the SHA-256 over the sorted lines `<name> <mode> <sha256>` of **every** file of the set, one per file, so that names, modes and the number of files are covered (the hash of ADR 0010 A20.3 covers seven digests in a fixed order only; the release check of D-C92 moves to the new hash with TR1).

**No way back to an older set.** The helper stores the highest accepted number root-owned (`/var/lib/oarfish-update/keys/`) and refuses a set with a lower number (`component_set_old`), even when its signature is valid. Without this, whoever holds the release key and the channel could ship an old, validly signed set with a known defect (second review, H1; ADR 0010 A22.5 selects a set by its digest only). The switch of `active` back to `known-good` inside a transaction (ADR 0010 U15 rule 4) is a link, not a new set, and stays allowed. The installer carries the number of its release as a minimum.

**How it fits the pipeline without a workflow secret.** The set hash depends only on code and toolchain (K6). The owner builds the set and signs it offline as R11 describes, and commits the signature as `release/component-sets/<number>.sig` in a pull request before the tag. The release check refuses a build whose set has no valid signature with the set's hash in the tree; the bundle carries the signature; the helper checks it before a component transaction, the installer before it installs. A release that does not change the set needs no new signature. **This rule holds only if the owner's build gives the same bytes as the runner's** (**Assumption**; ADR 0010 A13 assumes it for the Mac and the runner). TR1 checks it first; if the bytes differ, TR1 stops for an owner decision.

### R2. The list of valid release keys

A file `release-keys.json`, at most 16 KiB, strict (unknown fields, duplicate keys and wrong case fail):

```json
{
  "schema_version": 1,
  "list_version": 7,
  "roots_version": 1,
  "keys": [
    {"key_id": "0000000000000001", "public_key": "RW...", "scope": "release",    "status": "valid"},
    {"key_id": "0000000000000002", "public_key": "RW...", "scope": "components", "status": "valid"},
    {"key_id": "0000000000000003", "public_key": "RW...", "scope": "release",    "status": "revoked"}
  ]
}
```

- **Scopes.** `release` and `components`. An entry with a scope the verifier does not know is **unusable, not an error**: the rest of the list, its revocations included, stays valid, so a later scope (for example for plugins) does not lock out older helpers.
- **Signatures.** minisign legacy mode stays (K2). Each root signs the exact bytes of the file separately: `release-keys.json.sig.<root key id>`. The list is valid when at least **two different** embedded root keys verify. Two signatures of one key count once; a signature of an unknown key is ignored; the trusted comment is ignored, as everywhere (ADR 0005). Verifiers need nothing new: Ed25519 in Go, `openssl pkeyutl` in the installer.
- **At most** 8 keys. A revoked key stays in the list, so that a person can see it.
- **No expiry date.** The device has no reliable clock (K8), and a list that expires would cut off a device that was switched off for a year. The page shows the list version and when the device last fetched a list.

Alternatives: *TUF with its library* (four roles, expiry times, a large dependency in a root process); *a threshold signature scheme* (no tool the owner can use, no standard-library verifier); *one file with the signatures inside* (the signed bytes must then be cut out of the file); *keys in the manifest* (signed by the key they are to replace).

### R3. Publication and fetching

- The list and its signatures are **files in the repository** (`release/keys/`), changed by a pull request that the owner merges, and **assets of every release**.
- A device fetches them anonymously (D-C13) at the moments it asks for releases today: the person's check, the daily notice (D-C68) and an update. No timer and no new moment. First the copy from the default branch at `https://raw.githubusercontent.com/...`, so that a revocation needs no release. **Fact:** the updater starts at `api.github.com` and `github.com`, and its redirect list already allows every subdomain of `githubusercontent.com` (`backend/internal/updater/github.go:64`, `:80-86`); what is new is this host as a starting address. Then the copy of the release that is being staged. The service downloads, **the helper verifies and stores**; the channel is untrusted.
- **Freeze.** Whoever controls the channel can hide a new list, as they can hide a release (ADR 0010 U4, accepted). They cannot forge one. The page says when the last key list was fetched, and 30 failed fetches in a row become a notice.

### R4. No way back to an old list

- The helper stores the accepted list and its signatures in `/var/lib/oarfish-update/keys/` (root-owned, 0700), atomically.
- A list is accepted only if `list_version` is **higher** than the stored one; the same number must be byte-identical, anything else is `key_list_conflict`; a lower number is ignored as `key_list_old`.
- The stored list is verified again at every use against the embedded roots. If it is missing or damaged, the helper falls back to the list **embedded in its own binary** and refuses anything older than that, so deleting the file cannot revive an old list beyond that copy. The embedded copy is renewed **only together with a change of the component set** (R6), so a new list changes no helper byte by itself.
- The installer carries the list version of its release as a constant and refuses a lower one, so a fresh installation cannot be given an older list than the installer knows.

### R5. Adding, replacing and revoking a release key

| Case | Steps | What the device does |
|---|---|---|
| Add | New list with the added key, two root signatures, pull request | Accepts releases of both keys |
| Replace (planned) | Add the new key; sign the next release with it; later a list with the old key `revoked` | No installer, no confirmation beyond the update itself |
| Revoke (leak) | New key in GitHub, list with the old key `revoked` and the new one `valid` | From the first fetch on: a release signed by the revoked key is `key_revoked` at `stage`; a staged one is discarded at `activate` |

- **Installed releases are not removed.** The active release and the rollback target were verified when they were staged and are checked by their recorded hashes. If the installed version was signed by a key that is now revoked, the page shows a warning and offers the next valid release. Removing software from a running device on the word of a list would be a remote switch-off. Rejected.
- The helper picks the key by the key id in the signature file and requires the scope; a valid signature of a key with the wrong scope is `key_scope`.

### R6. What is embedded at installation

- **Installer:** the three root public key lines, the threshold 2, the minimum list version. It downloads the list and its signatures from the release, checks two of three with `openssl` (the negative control of ADR 0006 stays), takes the release key and the component key from the list, and then verifies as today. *Estimate:* 3,000 to 4,000 bytes.
- **Helper and service:** the same three lines and the threshold with `go:embed` from `release/oarfish-roots.pub`. A CI check keeps the roots of installer, helper and file equal, as today's checks do for one key. The helper also embeds a copy of the list that is renewed only when its component set changes for another reason; CI checks that this copy verifies against the roots and is not newer than `release/keys/`, and **does not** require it to equal `release/keys/`. So D-C80 (helper bytes depend on code and toolchain only) holds.
- [`INSTALL.md`](../INSTALL.md#the-release-key) prints the three root key ids instead of the release key id.

### R7. The embedded key of the helper (D-C60, U15 rule 5)

The helper no longer embeds a release key, so a new release key changes no helper byte. U15 rule 5 then protects the **roots**: the manifest declares `components.roots_version`, and `components.key_id` stays with the id of the component key that signed the set. A component update whose helper embeds other roots is refused with `key_changed` unless a valid root change (R8) with that `roots_version` is stored. D-C60 is lifted for release keys and stays for roots. Unknown fields are ignored on the device (K4), so the added field is compatible; the changed verification is not, which is why this comes with the installer run of TR1.

### R8. Changing the roots

`release-roots.json` holds `roots_version`, three public keys and the threshold. Version *n+1* is valid when **two roots of version *n*** and **two roots of version *n+1*** have signed it. The helper stores it beside the list and follows the chain one step at a time from its embedded version. Releases carry the whole chain. The next component update embeds the new roots.

| Event | Meaning | What the owner does |
|---|---|---|
| One root key lost (file or passphrase) | Nothing is at risk; two still sign | New root set with a new third key, signed by the two that are left |
| One root key stolen | Alone it signs nothing | The same, at once; the stolen key is gone with the next root version |
| Two lost | No new list and no new root set, ever. Valid release keys keep working until one must be revoked | New root keys, new installer, **every device is installed again** |
| Two stolen | With the download channel the attacker can make any key valid, so ship root code | As above; devices cannot be protected remotely |
| Component key lost or stolen | As a release key | New list (R5) |

**Said plainly:** D-C105 item 4 puts all three roots with one person and one password manager at the start. The threshold then protects against the loss or theft of one file or one passphrase, not against the theft of the whole password manager together with the passphrases, and not against the owner's computer being compromised while signing. It becomes a real threshold when a second person holds a root.

### R9. Where the release signing key stays

**In GitHub, as an environment secret behind the approval of `release-signing`** (K5). Reason: it now signs only the unprivileged part, it can be revoked within one list, and signing every release offline would make each alpha a manual ceremony that invites shortcuts. The step that moves it from a repository secret to an environment secret (the recommendation of `RELEASING.md`) becomes a condition of TR1; only the owner does it.

Alternatives: *sign every release offline* (safest; possible later without any device change, because the list only names keys); *a hardware token on the owner's computer* (good for roots later; minisign does not use one); *keyless signing* (rejected by ADR 0005).

### R10. The alpha key

The key of the alpha releases (K1) **never enters a list**. The last release signed with it is the last one before TR1. TR1 uses a new release key. Alpha devices are installed again (K7); what their update page shows for the TR1 release is an error about the signature, so the release notes of the last alpha and of the TR1 release say that the installer is needed. After the TR1 release is published and the owner's devices are installed, the owner deletes the secret and keeps the encrypted backup only as long as old releases are to be re-verified; the public key stays in the history for that.

### R11. The owner's procedure (owner only; the implementation agent never runs, reads or sees any of it)

Preparation: a computer the owner trusts, minisign 0.12, the network switched off during steps 2 to 6, no cloud-synchronised folder, no shell history for the session.

1. Choose four different passphrases (three roots, one component key), each at least six random words. Write them down on paper, or learn them. **They do not go into the password manager** (D-C105 item 4). Keep the paper apart from the computer, and a second copy at another place: a forgotten passphrase is a lost key.
2. Make a directory on a RAM disk or an encrypted volume.
3. For each key run `minisign -G -p root-1.pub -s root-1.key` (then `root-2`, `root-3`, `component-1`) and enter its passphrase. **Never use `-W`.**
4. Note the four key ids from the first line of each `.pub` file.
5. Test each key: sign a small text file with `minisign -S -l -s root-1.key -m test.txt`, verify it with `minisign -V -p root-1.pub -m test.txt`.
6. Store each `.key` file as an attachment of its own entry in the password manager. Read one back, compare its SHA-256 with the original, and repeat step 5 with the copy.
7. Delete the directory. Only the four `.pub` files are kept outside.
8. Give the four public key lines to the pull request of TR1 (public keys only), and compare the key ids in the merged files with the note of step 4.
9. To sign a list later: take **two** root keys out of the password manager into a RAM disk, read the file that is to be signed completely, sign it with each (`minisign -S -l -s root-1.key -m release-keys.json -x release-keys.json.sig.<key id>`, then with `root-2.key`), verify each with `minisign -V -p root-1.pub -m release-keys.json -x release-keys.json.sig.<key id>`, delete the copies. Commit only the signatures.
10. To sign a component set:
    1. Read every change to the files of the set (`backend/cmd/oarfish-update-helper`, `backend/cmd/oarfish-broker`, the packages they link, the units in `install/`, `go.mod`) since the last signed set.
    2. Build the set yourself from that commit with the Go toolchain that `go.mod` names and `-mod=readonly`, with the repository's build scripts, and compute the set hash of R1.
    3. Write `component-set <number> <your hash>`, with the next number. Sign **only your own hash**: `minisign -S -l -s component-1.key -m component-set.txt -x <number>.sig`. The hash that CI shows is only compared.
    4. If your hash and the CI hash differ, **do not sign**; the release waits.
11. Once a year: step 5 with every key, to notice a lost passphrase while two others still work.

### R12. Limits

- **First installation.** The component key does not protect a fresh installation from a taken-over account: `install.sh` comes from the account and is trusted as it is downloaded (ADR 0006); an attacker who replaces it replaces the roots as well. What helps is comparing the three root key ids printed in [`INSTALL.md`](../INSTALL.md) with an independent copy.
- **Revocation needs a fetch.** A revocation reaches a device only when its service fetches the list (R3). With a taken-over account the attacker can delay that (freeze); a device that never checks never learns it.
- **Threshold with one holder** (R8).

## Failure matrix (for TR1, class C unless said otherwise)

| # | Case | Expected |
|---|---|---|
| RK1 | List with one root signature, or twice the same root | refused, `key_list_invalid` |
| RK2 | List with a lower version, or the same version with other bytes | `key_list_old`, `key_list_conflict`; the stored list stays |
| RK3 | Release signed by a revoked, unknown or wrongly scoped key | `key_revoked`, `signature_invalid`, `key_scope` |
| RK4 | Component set without a signature of a component key | refused before any link moves |
| RK5 | Stored list deleted or damaged | embedded list, nothing older |
| RK6 | Root change signed by two old but only one new root, or a skipped version | refused |
| RK7 | Planned replacement of the release key over the GUI | class D in TR1's evidence: no installer run |
| RK8 | Power cut while the list is stored | old or new list, never a mixture |
| RK9 | Installer given an older list than its minimum | refuses, nothing changed |
| RK10 | Validly signed component set with a lower number than the stored one | `component_set_old`; nothing moves |
| RK11 | List with an entry of an unknown scope | the entry is unusable, the rest applies |

## Amendments this ADR needs when accepted

ADR 0005 (decision 3, the open point), ADR 0006 (decision 5), ADR 0010 (U2: a new request that stores the list and the set number, U3: the new starting host, U4, U8, U15 rule 5, A20.3: the set hash, A22.5, T7, T8, T17, the closed error set), D-C92 (the hash it compares), ADR 0009 A6 (results), D-C60 (lifted for release keys), specification 9.3 and 9.8, `RELEASING.md`, `INSTALL.md`. None is made by DB1; TR1 makes them with the code.

## Draft decisions for the owner (as proposed; decided in A1)

| # | Draft decision | Recommendation |
|---|---|---|
| D-DRAFT-DB1-15 | Kinds of key | Three roots (two of three), one offline component key for root code, one release key in GitHub for the unprivileged part |
| D-DRAFT-DB1-16 | Format | `release-keys.json` with one minisign legacy signature file per root; no expiry date |
| D-DRAFT-DB1-17 | Publication | Files in the repository and assets of every release; fetched at the existing moments; one more allowed download host |
| D-DRAFT-DB1-18 | No rollback | Strictly rising list version, stored root-owned; embedded list and installer minimum as the floor |
| D-DRAFT-DB1-19 | Revocation | Refuses new stages and activations; installed releases stay and the page warns |
| D-DRAFT-DB1-20 | Embedded at installation | Three root public keys, threshold 2, minimum list version; the helper embeds no release key; D-C60 stays for roots only |
| D-DRAFT-DB1-21 | Change of the roots | Signed by two old and two new roots, followed step by step |
| D-DRAFT-DB1-22 | Release signing key | Stays in GitHub as an environment secret behind the approval; the move to the environment secret is a condition of TR1 |
| D-DRAFT-DB1-23 | Alpha key | Never in a list; retired with the TR1 release; no double signature |
| D-DRAFT-DB1-24 | Owner procedure | As R11; passphrases on paper at two places |

## Not decided here

- Who else will hold a root key, and when (D-C101 item 5 names one per maintainer).
- Hardware tokens, a transparency log, reproducible builds of the main binary as a second check.
- Keys for plugins and board profiles (G8, ORB-NFR-016); the list format can take more scopes.
- The exact error texts and the place on the page (TR1).
- When stable releases start and whether they use their own release key.

## Amendment A1: owner decisions

Accepted by the owner in chat on 2026-11-28 after the review in chat and the second review of 2026-11-28 (private, not in the repository), recorded as **D-C107**. The body above already carries the changes.

- **As recommended:** D-DRAFT-DB1-17, 19, 21, 22, 23.
- **With changes:**
  - **15, 18:** the signed line is `component-set <number> <sethash>`; the helper stores the highest number root-owned and refuses a lower one, the link back to `known-good` stays allowed, the installer carries a minimum; the set hash covers the sorted name, mode and SHA-256 of every file (R1; second review H1, M1).
  - **16:** an unknown scope makes only that entry unusable (R2; N5).
  - **20:** the helper embeds the roots and a list that is renewed only with a set change; CI does not require that copy to equal `release/keys/` (R4, R6; M2).
  - **24:** R11 step 10 for signing a component set (read the changes, build yourself with the toolchain of `go.mod` and `-mod=readonly`, sign only your own hash, do not sign on a difference), and step 9 complete with `-s` and `-m`. Without a byte-identical build the rule of R1 does not hold, and TR1 stops for an owner decision (H2, N9).
- **Also applied:** the limits of this ADR as R12 (second review N11); the correction of the host fact in R3; the missing amendments of ADR 0010 U2 and U3 (N4).

Nothing of this is implemented; TR1 implements it. No key was made, read or moved. Nothing is Verified.

## Amendment A2: spike before TR1 (SPK1), the reproducible build

**A2 (SPK1, written 2026-11-29).** The condition of R1 and A1 item 24 (a byte-identical build by the owner) was checked for the two programs of the component set. One Mac, one moment; **no decision is taken here**, and nothing is Verified. No key was read, made or moved.

**Result: the Mac build gives the release's bytes.** From the tag `v0.1.0-alpha.17` (the helper, the broker, `go.mod`, `go.sum` and both build scripts are unchanged up to `main` at `1e64bce`), built on a Mac (Apple silicon, macOS) with the procedure below:

| Program | Bytes | SHA-256 of the Mac build | Release |
|---|---|---|---|
| `oarfish-update-helper` | 4,260,000 | `0c6f95d25fbb44d25af6f21a8d96ee9d0d0fa46a99ad4600ec67c32bc3e6400e` | equal |
| `oarfish-broker` | 3,276,960 | `07e80f81f260b3198c26dd7b86b49621aa384511c8d5d8338b9799012e5ede3a` | equal |

The release value is that of the files in the published bundle `oarfish_0.1.0-alpha.17_linux_arm64.tar.gz`, downloaded anonymously and hashed. The same bytes came out (1) twice with `--twice` (an empty build cache), (2) with an empty module cache, so that the toolchain was downloaded again, and (3) from another checkout path. Nothing had to be changed to get them.

**The Mac build procedure** (for R11 step 10.2):

1. A Go installation on the Mac with the default `GOTOOLCHAIN=auto` (here Go 1.27.3). `go.mod` names `go 1.27.4`, so `go` downloads exactly that toolchain from the module proxy and checks it against the checksum database. No `GOFLAGS` and no other Go variable is set in the environment; `GOARM64` stays at its default `v8.0`.
2. The source of the commit, for example `git archive <tag> | tar -x -C <empty folder>`. A working tree of the commit gives the same bytes, because the scripts pass `-buildvcs=false` and `-trimpath`.
3. In that folder: `scripts/build-helper.sh -o <file> --twice` and `scripts/build-broker.sh -o <file> --twice`. The scripts set `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 GOFLAGS=-mod=readonly` and `-ldflags "-s -w"` themselves.
4. Compare the SHA-256 that the scripts print.

**Limits.** Only the two programs were built; the set hash of R1 does not exist yet (TR1), and the unit texts of the set are copied, not built. One Mac and one toolchain version: a later toolchain or a Mac with other settings is checked again at each signing, as R11 step 10.4 says.

## Amendment A3: TR1a as implemented

**A3 (TR1a, 2026-11-29).** TR1a implements R1 to R8 in code (helper, service, installer, release tooling); TR1b to TR1d follow (D-C109 item 3). Nothing of it has run on a device. Nothing is Verified.

**D-C109.** R11 step 1 and D-C105 item 4: one shared passphrase for the three roots and the component key, on paper at two places; the encrypted key files are in the owner's password manager. The keys were made on 2026-11-29: root-1 `10D92EDB5C1AEA1A`, root-2 `2C7310B6ED516135`, root-3 `72AD771490F7A0AB`, component-1 `27B42831DD85FA1F`. The procedures are in [`RELEASING.md`](../RELEASING.md#release-keys-adr-0013).

**Owner answers in chat, 2026-11-29** (questions of the implementation, each as recommended):

1. TR1a has no key list and the binaries embed none (`backend/internal/trustkey/floor/` is empty): the first list needs the release key of TR1d. Until then a helper refuses every release (`key_list_invalid`), a tag build fails, and the dry run prints `key list not signed (dry run)` and `set not signed (dry run)` and stays green, signing with throwaway roots, list and release key (`scripts/sign-dry-run.sh`).
2. The list and its signatures are release assets beside the bundle (listed in `checksums.txt`), not in the tarball, because the installer needs the release key before it may trust the tarball. The set signature `component-set.sig` is in the tarball beside the set and is not a file of the set. The manifest's `components` carries `key_id` (the component key that signed), `protocol`, `roots_version`, `set_number` (0: unsigned) and `files`.
3. A changed set needs a number higher than every earlier release's; an unchanged set keeps the signature and number of the preceding release (R1). `bundlegen history` checks it; the helper refuses only a number below the highest it accepted.
4. The installer writes the floors: the list that it verified, with the root signatures that verified, to `/var/lib/oarfish-update/keys/list.<n>/`, and the set number to `keys/set-number`, never lower than the stored one.

**Formats as implemented.**

| Item | Form |
|---|---|
| Roots | `release/oarfish-roots.pub`: `oarfish-roots 1`, `roots_version <n>`, `threshold <t>`, then `root <key id> <key line>` per root (two to eight, threshold two to their number); a copy in `trustkey` for `go:embed`; in `install.sh` the constants `OARFISH_ROOTS_VERSION`, `OARFISH_ROOT_THRESHOLD`, `OARFISH_ROOT_KEYS` |
| Key list | R2; `key_id` is the printed (upper-case) id and must be the id of `public_key`; a scope is a lower-case word; the repository copy must be in the canonical layout of `RELEASING.md` (one key per line), which `install.sh` reads line by line |
| Signatures | `release-keys.json.sig.<printed root id>`, minisign legacy; the helper stores each under the id it carries |
| Root change | `release-roots-<n>.json`: `schema_version`, `roots_version`, `threshold`, `roots` (key lines); two old and two new roots; followed one step at a time |
| Set hash | SHA-256 over the lines `<name> <mode> <sha256>\n`, sorted bytewise by name, mode `0644` or `0755`; set names: `catalogue.json` or `oarfish-` and more, at most 64 characters of `[0-9A-Za-z._-]`; one to sixteen files, the seven linked files of ADR 0010 A20 among them |
| Set line | exactly `component-set <decimal number> <set hash>\n` |
| Store | `/var/lib/oarfish-update/keys/` (0700): `list.<n>/`, `roots.<n>/`, `set-number` (`<n>\n`), temporaries `.tmp.<id>` (helper) and `.installer.*` (installer); a directory is complete before its one rename |

**Helper** (ADR 0010 A23). Protocol 2 with the request `keys`; the roots in effect are the embedded ones and the stored chain; the list in effect is the higher of the embedded floor and the stored list that verify against them (RK5). `stage` takes the release key from that list, requires `components.roots_version` to be the roots in effect for a component update (R7, `key_changed`), verifies the set signature and refuses a lower number (RK4, RK10) before any link moves; `activate` looks the recorded keys up again and ends the staged release on a revocation (R5). The commit stores the number before `c_committed`. Error codes: `key_list_invalid`, `key_list_old`, `key_list_conflict`, `key_revoked`, `key_scope`, `component_set_old`.

**Service.** At a check and an update it fetches the list and any root changes from `https://raw.githubusercontent.com/swingstate/oarfish/main/release/keys/` and then from the release, verifies them, keeps the newest list for the advisory verification and hands them to a helper of protocol 2 through `<cache>/update/keys/`. `GET /api/v1/update` reports `keys` (list and roots version, the time of the last good fetch, the failures in a row, `stale` after 30). **Open:** the update page does not show these yet; the place on the page is for TR1d. **Assumption:** the default branch is `main`.

**Failure matrix.** RK1 to RK6 and RK8 to RK11 are tests (class C) in `internal/relverify`, the helper, `scripts/test-installer.sh`, `scripts/test-signing.sh` and `bundlegen`; RK7 is class D in TR1d. RK8 is a test that fails each mutating step of a store in turn.

**Not done in TR1a.** No real key list and no set signature (TR1d); `catalogue.json` and `oarfish-worker` (TR1b); the page display above; the confirmation dialog of a component update names only the seven linked files and `oarfish.service` (a further set file counts as a difference but is not named; TR1b, which adds files, extends it); an installer does not follow a root change (it embeds the roots of its release).

**Amendment to D-C109 (D-C116).** The roots and the component key were made again on 2026-12-03, before any release embedded the earlier ones, whose ids are void: root-1 `532CADCF1012F6C8`, root-2 `2CA59375C4BAAEEA`, root-3 `7B0C6CB921CAB341`, component-1 `C8D9D19D67956CB4`.
