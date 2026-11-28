# ADR 0013: Release keys with offline root keys: three roots, two signatures, one signed list of valid release keys

- Status: **Proposed** (2026-11-28, design block DB1; not accepted, nothing is implemented)
- Closes D-D12 when accepted. Rests on D-C105 item 4, D-C101 item 5, D-C76 and D-C60
- Written against: `main` at commit `7da4e2678c3b74ccb9b859497f96a0203276cfc5` (merge of PR #76), release `v0.1.0-alpha.17`
- **Must land with the transition TR1:** the root public keys and the threshold are embedded at installation. A device installed before this exists needs the installer once more.

Labels as in [ADR 0012](0012-lan-access-https.md#how-to-read-this-adr). Findings "F-1" and "F-3" are those of the interim assessment of 2026-11-27 (private, not in the repository). No key was read, made, printed or moved for this ADR.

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
| **Component key** (one, offline) | offline, kept like a root key | the set hash of a component set, that is root code | listed with the scope `components` |
| **Release key** (one, in GitHub) | environment secret behind the approval (K5) | `checksums.txt` of a release, as today | listed with the scope `release` |

**Why a component key.** With roots alone, a stolen GitHub account is still able to ship root code until the key is revoked. With the scope, the key in GitHub can ship only the unprivileged part (the service and its linted unit); helper, broker and everything else that runs as root needs a signature that never was on GitHub. This is the proposal of F-1. The roots do not sign component sets, because a key that is used for many releases is taken out of its storage many times.

**How it fits the pipeline without a workflow secret.** The set hash depends only on code and toolchain (K6). The owner builds the component set from the commit on their own computer, compares the set hash with the one the release check computes for that commit (**Assumption**: a cross-build on macOS gives the same bytes as the runner; TR1 checks it before this rule is relied on), signs a one-line file `component-set <sethash>` offline, and commits the signature as `release/component-sets/<sethash>.sig` in a pull request before the tag. The release check refuses a build whose set has no valid signature in the tree; the bundle carries the signature; the helper checks it before a component transaction, the installer before it installs. A release that does not change the set needs no new signature.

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

- **Signatures.** minisign legacy mode stays (K2). Each root signs the exact bytes of the file separately: `release-keys.json.sig.<root key id>`. The list is valid when at least **two different** embedded root keys verify. Two signatures of one key count once; a signature of an unknown key is ignored; the trusted comment is ignored, as everywhere (ADR 0005). Verifiers need nothing new: Ed25519 in Go, `openssl pkeyutl` in the installer.
- **At most** 8 keys. A revoked key stays in the list, so that a person can see it.
- **No expiry date.** The device has no reliable clock (K8), and a list that expires would cut off a device that was switched off for a year. The page shows the list version and when the device last fetched a list.

Alternatives: *TUF with its library* (four roles, expiry times, a large dependency in a root process); *a threshold signature scheme* (no tool the owner can use, no standard-library verifier); *one file with the signatures inside* (the signed bytes must then be cut out of the file); *keys in the manifest* (signed by the key they are to replace).

### R3. Publication and fetching

- The list and its signatures are **files in the repository** (`release/keys/`), changed by a pull request that the owner merges, and **assets of every release**.
- A device fetches them anonymously (D-C13) at the moments it asks for releases today: the person's check, the daily notice (D-C68) and an update. No timer and no new moment. First the copy from the default branch over `raw.githubusercontent.com` (one more allowed host in the updater, **Fact**: today `api.github.com`, `github.com` and its asset host, `backend/internal/updater/github.go:64-82`), so that a revocation needs no release; then the copy of the release that is being staged. The service downloads, **the helper verifies and stores**; the channel is untrusted.
- **Freeze.** Whoever controls the channel can hide a new list, as they can hide a release (ADR 0010 U4, accepted). They cannot forge one. The page says when the last key list was fetched, and 30 failed fetches in a row become a notice.

### R4. No way back to an old list

- The helper stores the accepted list and its signatures in `/var/lib/oarfish-update/keys/` (root-owned, 0700), atomically.
- A list is accepted only if `list_version` is **higher** than the stored one; the same number must be byte-identical, anything else is `key_list_conflict`; a lower number is ignored as `key_list_old`.
- The stored list is verified again at every use against the embedded roots. If it is missing or damaged, the helper falls back to the list **embedded in its own binary** at build time and refuses anything older than that, so deleting the file cannot revive an old list beyond the helper's build.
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
- **Helper and service:** the same three lines and the threshold with `go:embed` from `release/oarfish-roots.pub`, plus the list of the build. A CI check keeps installer, helper and file equal, as today's checks do for one key.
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
9. To sign a list later: take **two** root keys out of the password manager into a RAM disk, read the file that is to be signed completely, sign it with each (`minisign -S -l -x release-keys.json.sig.<key id>`), verify, delete the copies. Commit only the signatures.
10. Once a year: step 5 with every key, to notice a lost passphrase while two others still work.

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

## Amendments this ADR needs when accepted

ADR 0005 (decision 3, the open point), ADR 0006 (decision 5), ADR 0010 (U4, U8, U15 rule 5, T7, T8, T17, the closed error set), ADR 0009 A6 (results), D-C60 (lifted for release keys), specification 9.3 and 9.8, `RELEASING.md`, `INSTALL.md`. None is made by DB1.

## Draft decisions for the owner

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
