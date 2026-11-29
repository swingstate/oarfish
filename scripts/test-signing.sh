#!/usr/bin/env bash
# Positive and negative tests for signing and verification (ADR 0005, ADR 0013).
#
# Everything uses throwaway minisign keys generated inside this script: three
# roots, a release key, a component key, and key lists signed by roots. No key
# of a release is needed or touched. Each negative case must be rejected for the
# right reason, otherwise the test fails.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
command -v minisign >/dev/null || die "minisign not found (scripts/install-minisign.sh, or brew install minisign)"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
build_bundlegen "$TMP/bundlegen"

COMMIT=0123456789abcdef0123456789abcdef01234567
make_release() { # make_release DIR VERSION
  mkdir -p "$1"
  printf 'not a real binary %s\n' "$2" > "$TMP/fake-oarfish"
  "$TMP/bundlegen" bundle -binary "$TMP/fake-oarfish" -license "$ROOT/LICENSE" -notices "$ROOT/THIRD_PARTY_NOTICES.txt" \
  -unit "$ROOT/install/oarfish.service" \
    -version "$2" -commit "$COMMIT" -epoch 1700000000 -out "$1" >/dev/null
  printf '{"fixture":true}\n' > "$1/sbom.json"
  "$ROOT/scripts/stamp-installer.sh" "$2" "$1/install.sh" >/dev/null
  "$TMP/bundlegen" checksums -dir "$1" "oarfish_$2_linux_arm64.tar.gz" install.sh manifest.json sbom.json
}

N=0
expect_ok()   { N=$((N+1)); local name="$1"; shift; if "$@" >"$TMP/out" 2>&1; then echo "PASS  [$N] $name"; else cat "$TMP/out"; die "[$N] $name: expected success"; fi; }
# expect_reject NAME PATTERN CMD...: must fail and mention PATTERN.
expect_reject() {
  N=$((N+1)); local name="$1" pat="$2"; shift 2
  if "$@" >"$TMP/out" 2>&1; then cat "$TMP/out"; die "[$N] $name: ACCEPTED, must be rejected"; fi
  grep -qi "$pat" "$TMP/out" || { cat "$TMP/out"; die "[$N] $name: rejected, but not for the expected reason ($pat)"; }
  echo "PASS  [$N] $name: rejected ($pat)"
}
flip_byte() { # flip_byte FILE: invert one byte in the middle
  local f="$1" size; size="$(wc -c < "$f" | tr -d ' ')"
  printf '\377' | dd of="$f" bs=1 seek=$((size / 2)) count=1 conv=notrunc 2>/dev/null
}

# The trust: K holds three roots, the release key and the component key; the
# list names the release key and the component key, signed by root 1 and root 2.
K="$TMP/k"; throwaway_trust "$K"
sign_with_list() { # sign_with_list DIR [RELEASE_KEY_NAME]: the list into DIR, then checksums.txt signed
  throwaway_list "$K" "$1" 1 release:release:valid component:components:valid "root1 root2"
  rm -f "$1/checksums.txt" "$1/checksums.txt.sig"
  "$TMP/bundlegen" checksums -dir "$1" "oarfish_$2_linux_arm64.tar.gz" install.sh manifest.json sbom.json
  OARFISH_RELEASE_SIGNING_KEY="$(cat "$K/${3:-release}.key")" OARFISH_SIGN_COMMENT="oarfish test" "$ROOT/scripts/sign-release.sh" "$1" >/dev/null
}
REL="$TMP/rel"; make_release "$REL" 0.1.0-test.1
sign_with_list "$REL" 0.1.0-test.1
VERIFY=("$ROOT/scripts/verify-release.sh")
ROOTS="$K/roots.pub"

expect_ok "valid release verifies" "${VERIFY[@]}" "$REL" "$ROOTS"

cp -R "$REL" "$TMP/t1"; echo "extra line" >> "$TMP/t1/checksums.txt"
expect_reject "tampered checksums.txt" "signature verification" "${VERIFY[@]}" "$TMP/t1" "$ROOTS"

cp -R "$REL" "$TMP/t2"; flip_byte "$TMP/t2/oarfish_0.1.0-test.1_linux_arm64.tar.gz"
expect_reject "tampered bundle (signature and checksums intact)" "hash check failed" "${VERIFY[@]}" "$TMP/t2" "$ROOTS"

cp -R "$REL" "$TMP/t3"; echo " " >> "$TMP/t3/manifest.json"
expect_reject "tampered manifest.json" "hash check failed" "${VERIFY[@]}" "$TMP/t3" "$ROOTS"

cp -R "$REL" "$TMP/t4"; flip_byte "$TMP/t4/sbom.json"
expect_reject "tampered SBOM" "hash check failed" "${VERIFY[@]}" "$TMP/t4" "$ROOTS"

cp -R "$REL" "$TMP/t3b"; echo "# evil" >> "$TMP/t3b/install.sh"
expect_reject "tampered install.sh (signature and checksums intact)" "hash check failed" "${VERIFY[@]}" "$TMP/t3b" "$ROOTS"

# Replacing install.sh and rewriting checksums.txt to match breaks the signature.
cp -R "$REL" "$TMP/t3c"; echo "# evil" >> "$TMP/t3c/install.sh"
(cd "$TMP/t3c" && "$TMP/bundlegen" checksums -dir . oarfish_0.1.0-test.1_linux_arm64.tar.gz install.sh manifest.json sbom.json release-keys.json)
expect_reject "install.sh replaced and checksums.txt rewritten" "signature verification" "${VERIFY[@]}" "$TMP/t3c" "$ROOTS"

# Even a correctly signed release must not carry an installer stamped for another version
# or an unstamped one.
for variant in other-version unstamped; do
  cp -R "$REL" "$TMP/t3d-$variant"; rm "$TMP/t3d-$variant/checksums.txt.sig"
  if [ "$variant" = other-version ]; then
    "$ROOT/scripts/stamp-installer.sh" 9.9.9 "$TMP/t3d-$variant/install.sh" >/dev/null
  else
    cp "$ROOT/install/install.sh" "$TMP/t3d-$variant/install.sh"
  fi
  sign_with_list "$TMP/t3d-$variant" 0.1.0-test.1
  expect_reject "validly signed release with install.sh ($variant)" "manifest/content check failed" "${VERIFY[@]}" "$TMP/t3d-$variant" "$ROOTS"
done

cp -R "$REL" "$TMP/t5"; flip_byte "$TMP/t5/checksums.txt.sig"
expect_reject "tampered signature file" "verification failed" "${VERIFY[@]}" "$TMP/t5" "$ROOTS"

cp -R "$REL" "$TMP/t6"; rm "$TMP/t6/checksums.txt.sig"
expect_reject "missing signature" "missing" "${VERIFY[@]}" "$TMP/t6" "$ROOTS"

# A well-formed release signed by a key that the list does not name, or names with
# another scope, or names as revoked, must not verify (RK3).
cp -R "$REL" "$TMP/t7"; rm "$TMP/t7/checksums.txt.sig"
"$ROOT/scripts/sign-release.sh" --ephemeral "$TMP/b.pub" "$TMP/t7" >/dev/null
expect_reject "release signed by a key that is not in the list" "not in the key list" "${VERIFY[@]}" "$TMP/t7" "$ROOTS"
cp -R "$REL" "$TMP/t7b"; sign_with_list "$TMP/t7b" 0.1.0-test.1 component
expect_reject "release signed by the component key" "has the scope components" "${VERIFY[@]}" "$TMP/t7b" "$ROOTS"
cp -R "$REL" "$TMP/t7c"
throwaway_list "$K" "$TMP/t7c" 2 release:release:revoked component:components:valid "root1 root3"
rm -f "$TMP/t7c/checksums.txt" "$TMP/t7c/checksums.txt.sig"
"$TMP/bundlegen" checksums -dir "$TMP/t7c" oarfish_0.1.0-test.1_linux_arm64.tar.gz install.sh manifest.json sbom.json
OARFISH_RELEASE_SIGNING_KEY="$(cat "$K/release.key")" "$ROOT/scripts/sign-release.sh" "$TMP/t7c" >/dev/null
expect_reject "release signed by a revoked key" "is revoked" "${VERIFY[@]}" "$TMP/t7c" "$ROOTS"

# The key list itself (RK1): one root, a root of other roots, a changed list.
cp -R "$REL" "$TMP/t9"; rm "$TMP/t9"/release-keys.json.sig.*
throwaway_sign "$K/root2.key" "$TMP/t9/release-keys.json" "$TMP/t9/release-keys.json.sig.$(pub_id "$K/root2.pub")"
expect_reject "key list signed by one root" "different roots" "${VERIFY[@]}" "$TMP/t9" "$ROOTS"
K2="$TMP/k2"; throwaway_trust "$K2"
expect_reject "key list checked with other roots" "not a valid signature of a root key" "${VERIFY[@]}" "$REL" "$K2/roots.pub"
cp -R "$REL" "$TMP/t10"; sed -i.bak 's/"list_version": 1/"list_version": 2/' "$TMP/t10/release-keys.json"; rm "$TMP/t10/release-keys.json.bak"
expect_reject "key list changed after the roots signed it" "not a valid signature of a root key" "${VERIFY[@]}" "$TMP/t10" "$ROOTS"

# Replay: a valid signature from release 1 must not validate release 2's checksums.
make_release "$TMP/rel2" 0.1.0-test.2
cp "$REL/checksums.txt.sig" "$TMP/rel2/checksums.txt.sig"
throwaway_list "$K" "$TMP/rel2" 1 release:release:valid component:components:valid "root1 root2"
expect_reject "signature replayed from another release" "signature verification" "${VERIFY[@]}" "$TMP/rel2" "$ROOTS"

# Format is pinned to legacy Ed25519: a valid prehashed (ED) signature from the
# trusted key must not be accepted by verify-release.sh.
cp -R "$REL" "$TMP/t8"; rm "$TMP/t8/checksums.txt.sig"
minisign -S -s "$K/release.key" -x "$TMP/t8/checksums.txt.sig" -m "$TMP/t8/checksums.txt" </dev/null >/dev/null
expect_ok     "prehashed signature is valid for minisign itself" minisign -V -p "$K/release.pub" -x "$TMP/t8/checksums.txt.sig" -m "$TMP/t8/checksums.txt"
expect_reject "prehashed (ED) signature format" "legacy (Ed)" "${VERIFY[@]}" "$TMP/t8" "$ROOTS"
[ "$(sig_algorithm "$REL/checksums.txt.sig")" = "Ed" ] || die "release signature is not legacy format"
N=$((N+1)); echo "PASS  [$N] sign-release.sh produces legacy (Ed) signatures"

echo "ALL $N SIGNING CHECKS PASSED"
