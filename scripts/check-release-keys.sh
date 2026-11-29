#!/usr/bin/env bash
# The release check of ADR 0013 for the release in RELEASE_DIR, run in the build
# job of release.yml after checksums.txt is written and before anything is signed.
#
#   1. install.sh embeds the roots of release/oarfish-roots.pub.
#   2. The key list release/keys/release-keys.json is signed by two different roots,
#      in the canonical layout, carried unchanged by the release, and its
#      list_version is the minimum of install.sh (OARFISH_MIN_LIST_VERSION). The
#      floor that the helper and the service embed (backend/internal/trustkey/floor)
#      verifies and is not newer.
#   3. The component set is signed (components.set_number at least 1) by a component
#      key of that list, over the set hash of the bundle (bundlegen check -roots),
#      and its number is the minimum of install.sh (OARFISH_MIN_SET_NUMBER). That the
#      number is higher than the previous release's is the check of
#      scripts/check-component-history.sh.
#
# A tag build fails on a missing list or an unsigned set. With --dry-run (pull
# requests and manual runs) each prints one line and the check goes on:
#   key list not signed (dry run)
#   set not signed (dry run)
# A list or a signature that is there but wrong fails in a dry run as well.
#
# Usage: scripts/check-release-keys.sh [--dry-run] RELEASE_DIR
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
DRY=0
if [ "${1:-}" = "--dry-run" ]; then DRY=1; shift; fi
REL="${1:?usage: $0 [--dry-run] RELEASE_DIR}"
ROOTS="$ROOT/release/oarfish-roots.pub"
KEYS="$ROOT/release/keys"
FLOOR="$ROOT/backend/internal/trustkey/floor"
for f in manifest.json install.sh checksums.txt; do [ -f "$REL/$f" ] || die "$REL/$f is missing"; done
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
build_bundlegen "$TMP/bundlegen"

"$ROOT/scripts/check-installer-key.sh" "$REL/install.sh" "$ROOTS"
min_list="$(sed -n "s/^OARFISH_MIN_LIST_VERSION='\\([0-9]*\\)'\$/\\1/p" "$REL/install.sh")"
min_set="$(sed -n "s/^OARFISH_MIN_SET_NUMBER='\\([0-9]*\\)'\$/\\1/p" "$REL/install.sh")"
[ -n "$min_list" ] && [ -n "$min_set" ] || die "cannot read the minimums of $REL/install.sh"

# 2. The key list.
LIST_VERSION=0
if [ ! -f "$KEYS/release-keys.json" ]; then
  [ "$DRY" = 1 ] || die "release/keys/release-keys.json does not exist: a release needs a key list signed by two root keys (docs/RELEASING.md)"
  echo "key list not signed (dry run)"
else
  "$TMP/bundlegen" keys -roots "$ROOTS" -dir "$KEYS" | tee "$TMP/keys.out"
  LIST_VERSION="$(sed -n 's/^keys: list_version \([1-9][0-9]*\),.*/\1/p' "$TMP/keys.out")"
  for f in "$KEYS"/release-keys.json "$KEYS"/release-keys.json.sig.* "$KEYS"/release-roots-*.json*; do
    [ -f "$f" ] || continue
    cmp -s "$f" "$REL/$(basename "$f")" || die "the release does not carry $(basename "$f") of release/keys unchanged"
  done
  [ "$min_list" = "$LIST_VERSION" ] || die "install.sh has OARFISH_MIN_LIST_VERSION='$min_list', the key list is version $LIST_VERSION"
  echo "key list: version $LIST_VERSION, signed by two different roots, carried by the release"
fi
if [ -f "$FLOOR/release-keys.json" ]; then
  "$TMP/bundlegen" keys -roots "$ROOTS" -dir "$FLOOR" > "$TMP/floor.out" || die "the embedded key list (trustkey/floor) does not verify"
  floor="$(sed -n 's/^keys: list_version \([1-9][0-9]*\),.*/\1/p' "$TMP/floor.out")"
  [ "$floor" -le "$LIST_VERSION" ] || die "the embedded key list (version $floor) is newer than release/keys (version $LIST_VERSION)"
  echo "embedded key list: version $floor, verifies, not newer than release/keys"
else
  echo "embedded key list: none (the helper and the service have no floor list)"
fi

# 3. The component set.
SET_NUMBER="$(sed -n 's/^    "set_number": \([0-9]*\),\{0,1\}$/\1/p' "$REL/manifest.json")"
[ -n "$SET_NUMBER" ] || die "manifest.json has no components.set_number"
if [ "$SET_NUMBER" = 0 ]; then
  [ "$DRY" = 1 ] || die "the component set of this release is not signed: the owner signs it before the tag (docs/RELEASING.md, \"Sign a component set\")"
  echo "set not signed (dry run)"
else
  "$TMP/bundlegen" check -dir "$REL" -roots "$ROOTS" || die "the signature of the component set does not verify"
  [ "$min_set" = "$SET_NUMBER" ] || die "install.sh has OARFISH_MIN_SET_NUMBER='$min_set', the component set has the number $SET_NUMBER"
fi
echo "release keys: PASS$([ "$DRY" = 1 ] && echo ' (dry run)')"
