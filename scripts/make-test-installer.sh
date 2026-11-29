#!/usr/bin/env bash
# Write a TEST copy of install.sh that trusts throwaway root keys instead of the
# roots of the repository, stamped with VERSION (or left unstamped with "none"),
# with the given minimum list version and set number. Used by the installer tests
# only; the copy must never be published. The production script has no way to swap
# its roots, which is why tests need a modified copy.
#
# Usage: scripts/make-test-installer.sh VERSION|none ROOTS_FILE OUTFILE [MIN_LIST [MIN_SET]]
#   ROOTS_FILE  a roots file in the format of release/oarfish-roots.pub
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
VER="${1:?usage: $0 VERSION|none ROOTS_FILE OUTFILE [MIN_LIST [MIN_SET]]}"
ROOTS="${2:?usage: $0 VERSION|none ROOTS_FILE OUTFILE [MIN_LIST [MIN_SET]]}"
OUT="${3:?usage: $0 VERSION|none ROOTS_FILE OUTFILE [MIN_LIST [MIN_SET]]}"
MIN_LIST="${4:-0}"
MIN_SET="${5:-0}"

TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
if [ "$VER" = none ]; then cp "$ROOT/install/install.sh" "$TMP/stamped.sh"
else "$ROOT/scripts/stamp-installer.sh" "$VER" "$TMP/stamped.sh" >/dev/null; fi

version="$(sed -n 's/^roots_version \([1-9][0-9]*\)$/\1/p' "$ROOTS")"
threshold="$(sed -n 's/^threshold \([1-9][0-9]*\)$/\1/p' "$ROOTS")"
keys="$(sed -n 's/^root \([0-9A-F]\{16\}\) \([A-Za-z0-9+/=]\{56\}\)$/\1:\2/p' "$ROOTS" | tr '\n' ' ')"
keys="${keys% }"
[ -n "$version" ] && [ -n "$threshold" ] && [ -n "$keys" ] || die "cannot read the roots from $ROOTS"
sed -e "s|^OARFISH_ROOTS_VERSION='.*'\$|OARFISH_ROOTS_VERSION='$version'|" \
  -e "s|^OARFISH_ROOT_THRESHOLD='.*'\$|OARFISH_ROOT_THRESHOLD='$threshold'|" \
  -e "s|^OARFISH_ROOT_KEYS='.*'\$|OARFISH_ROOT_KEYS='$keys'|" \
  -e "s|^OARFISH_MIN_LIST_VERSION='.*'\$|OARFISH_MIN_LIST_VERSION='$MIN_LIST'|" \
  -e "s|^OARFISH_MIN_SET_NUMBER='.*'\$|OARFISH_MIN_SET_NUMBER='$MIN_SET'|" "$TMP/stamped.sh" > "$OUT"
[ "$(grep -c -F "$keys" "$OUT")" = 1 ] || die "could not substitute the test roots"
