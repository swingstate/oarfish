#!/usr/bin/env bash
# Build a release of this commit that is signed completely with throwaway keys:
# three throwaway roots, a key list signed by two of them, a throwaway release key
# that signs checksums.txt, and a throwaway component key that signs the component
# set (ADR 0013). For the installer test in an arm64 container, which needs a
# release that an installer trusting KEYDIR/roots.pub accepts. Nothing of it may be
# published; the keys are made fresh in KEYDIR.
#
# Usage: scripts/make-test-release.sh OUTDIR KEYDIR
#   VERSION, COMMIT as for scripts/release-bundle.sh; OARFISH_BUNDLE_SHAPE=legacy
#   builds the legacy shape (no component set).
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
OUT="${1:?usage: $0 OUTDIR KEYDIR}"
KEYS="${2:?usage: $0 OUTDIR KEYDIR}"
command -v minisign >/dev/null || die "minisign not found (scripts/install-minisign.sh)"

[ -f "$KEYS/roots.pub" ] || throwaway_trust "$KEYS"
mkdir -p "$KEYS/keys" "$KEYS/component-sets"
throwaway_list "$KEYS" "$KEYS/keys" 1 release:release:valid component:components:valid "root1 root2"
if [ "${OARFISH_BUNDLE_SHAPE:-components}" = components ]; then
  rm -rf "$KEYS/set"
  "$ROOT/scripts/build-component-set.sh" -o "$KEYS/set" --number 1 > "$KEYS/set-line"
  throwaway_sign "$KEYS/component.key" "$KEYS/set-line" "$KEYS/component-sets/1.sig"
  export OARFISH_COMPONENTS_DIR="$KEYS/set"
fi
OARFISH_TRUST_DIR="$KEYS" "$ROOT/scripts/release-bundle.sh" -o "$OUT"
"$ROOT/scripts/make-checksums.sh" "$OUT" >/dev/null
OARFISH_RELEASE_SIGNING_KEY="$(cat "$KEYS/release.key")" OARFISH_SIGN_COMMENT="oarfish test release" \
  "$ROOT/scripts/sign-release.sh" "$OUT" >/dev/null
echo "test release in $OUT, signed with the throwaway keys of $KEYS"
