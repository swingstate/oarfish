#!/usr/bin/env bash
# The signing path of a dry run (pull requests and manual runs of release.yml)
# with throwaway keys only: three throwaway roots (written to ROOTS_OUT), a
# throwaway release key, and a throwaway key list that names that key, signed by
# two of the roots. The list replaces whatever list DIR holds, checksums.txt is
# written again so that it covers the throwaway list, and checksums.txt is signed
# with the throwaway release key through scripts/sign-release.sh. The component
# set is not signed: that needs the owner's offline component key (ADR 0013 R11),
# so scripts/verify-release.sh is then run with --allow-unsigned-set.
#
# Usage: scripts/sign-dry-run.sh DIR ROOTS_OUT
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
command -v minisign >/dev/null || die "minisign not found (scripts/install-minisign.sh)"
DIR="${1:?usage: $0 DIR ROOTS_OUT}"
OUT="${2:?usage: $0 DIR ROOTS_OUT}"
[ -f "$DIR/manifest.json" ] || die "$DIR/manifest.json not found"

umask 077
KEYS="$(mktemp -d)"
trap 'rm -rf "$KEYS"' EXIT
throwaway_trust "$KEYS"
rm -f "$DIR"/release-roots-*.json*
throwaway_list "$KEYS" "$DIR" 1 release:release:valid component:components:valid "root1 root2"
chmod 0644 "$DIR"/release-keys.json*
rm -f "$DIR/checksums.txt" "$DIR/checksums.txt.sig"
"$ROOT/scripts/make-checksums.sh" "$DIR" >/dev/null
OARFISH_RELEASE_SIGNING_KEY="$(cat "$KEYS/release.key")" OARFISH_SIGN_COMMENT="oarfish dry run" \
  "$ROOT/scripts/sign-release.sh" "$DIR" >/dev/null
cp "$KEYS/roots.pub" "$OUT"
echo "dry run: signed with throwaway roots, a throwaway key list and a throwaway release key"
