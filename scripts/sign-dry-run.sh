#!/usr/bin/env bash
# The signing path of a dry run (pull requests and manual runs of release.yml)
# with throwaway keys only: three throwaway roots (written to ROOTS_OUT), a
# throwaway release key and component key, and a throwaway key list that names
# them, signed by two of the roots. The list replaces whatever list DIR holds. The set line
# "component-set <number> <hash>" of the bundle (number 1 if its set is unsigned)
# is signed with the throwaway component key, and bundle and manifest in DIR are
# written again with that signature in place of the owner's, which the throwaway
# list could not verify. checksums.txt is then written again and signed with the
# throwaway release key through scripts/sign-release.sh. DIR must be a throwaway
# copy of a release; nothing of the repository is written.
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
build_bundlegen "$KEYS/bundlegen"
"$KEYS/bundlegen" setline -dir "$DIR" > "$KEYS/set-line"
throwaway_sign "$KEYS/component.key" "$KEYS/set-line" "$KEYS/component-set.sig"
"$KEYS/bundlegen" resign -dir "$DIR" -set-sig "$KEYS/component-set.sig"
rm -f "$DIR"/release-roots-*.json*
throwaway_list "$KEYS" "$DIR" 1 release:release:valid component:components:valid "root1 root2"
chmod 0644 "$DIR"/release-keys.json*
rm -f "$DIR/checksums.txt" "$DIR/checksums.txt.sig"
"$ROOT/scripts/make-checksums.sh" "$DIR" >/dev/null
OARFISH_RELEASE_SIGNING_KEY="$(cat "$KEYS/release.key")" OARFISH_SIGN_COMMENT="oarfish dry run" \
  "$ROOT/scripts/sign-release.sh" "$DIR" >/dev/null
cp "$KEYS/roots.pub" "$OUT"
echo "dry run: signed with throwaway roots, a throwaway key list, a throwaway release key and a throwaway component key"
