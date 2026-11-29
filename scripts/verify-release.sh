#!/usr/bin/env bash
# Verify a release directory the way an installer must (ADR 0013): the key list
# with the roots first, then the signature of checksums.txt with the release key of
# that list, then the hashes, then manifest, tarball and the signature of the
# component set with the component key of the list.
#
# Usage: scripts/verify-release.sh DIR ROOTS [--allow-unsigned-set]
#   DIR     holds release-keys.json and its signatures, checksums.txt,
#           checksums.txt.sig, manifest.json, the bundle, ...
#   ROOTS   a roots file (release/oarfish-roots.pub, or a dry run's throwaway one)
#   --allow-unsigned-set   accept a component set without a signature (set_number 0)
#           and say "set not signed (dry run)"; only the dry run passes it
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
command -v minisign >/dev/null || die "minisign not found"

DIR="${1:?usage: $0 DIR ROOTS [--allow-unsigned-set]}"
ROOTS="${2:?usage: $0 DIR ROOTS [--allow-unsigned-set]}"
UNSIGNED=()
[ "${3:-}" != "--allow-unsigned-set" ] || UNSIGNED=(-allow-unsigned-set)
[ -f "$ROOTS" ] || die "roots file $ROOTS not found"
for f in release-keys.json checksums.txt checksums.txt.sig manifest.json; do
  [ -f "$DIR/$f" ] || die "$DIR/$f is missing"
done
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
build_bundlegen "$TMP/bundlegen"

echo "== 1/4 key list, two of the roots (bundlegen keys, and minisign for each signature)"
"$TMP/bundlegen" keys -roots "$ROOTS" -dir "$DIR" -key-for "$DIR/checksums.txt.sig" -scope release -out "$TMP/release.pub" \
  || die "key list verification FAILED"
for s in "$DIR"/release-keys.json.sig.*; do
  id="${s##*.}"
  line="$(sed -n "s/^root $id \\(.*\\)\$/\\1/p" "$ROOTS")"
  [ -n "$line" ] || die "key list verification FAILED: $(basename "$s") names no root key"
  printf 'untrusted comment: minisign public key %s\n%s\n' "$id" "$line" > "$TMP/root.pub"
  minisign -V -p "$TMP/root.pub" -x "$s" -m "$DIR/release-keys.json" >/dev/null || die "key list verification FAILED: $(basename "$s")"
  [ "$(sig_algorithm "$s")" = "Ed" ] || die "key list verification FAILED: $(basename "$s") is not in legacy (Ed) format"
done

echo "== 2/4 signature of checksums.txt, release key of the list"
minisign -V -p "$TMP/release.pub" -x "$DIR/checksums.txt.sig" -m "$DIR/checksums.txt" \
  || die "signature verification FAILED"
# Releases are signed in legacy mode (plain Ed25519, ADR 0005); anything else is
# a different format than installer and updater will accept.
[ "$(sig_algorithm "$DIR/checksums.txt.sig")" = "Ed" ] \
  || die "signature verification FAILED: signature is not in legacy (Ed) format"

echo "== 3/4 file hashes (system sha256 tool)"
(cd "$DIR" && sha256_check checksums.txt) || die "hash check FAILED"

echo "== 4/4 manifest, tarball contents and component set (bundlegen check)"
"$TMP/bundlegen" check -dir "$DIR" -roots "$ROOTS" ${UNSIGNED[@]+"${UNSIGNED[@]}"} || die "manifest/content check FAILED"

echo "VERIFIED: $DIR"
