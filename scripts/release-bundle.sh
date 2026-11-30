#!/usr/bin/env bash
# Build the unsigned Linux ARM64 release bundle and its manifest.
#
# This is the only place that packages a release; `make release-bundle`, ci.yml
# and release.yml all call it, so local and CI builds cannot diverge.
#
# Usage: scripts/release-bundle.sh [-o OUTDIR]
#   VERSION  SemVer without leading "v" (default: 0.0.0-dev.<short commit>)
#   COMMIT   full commit hash (default: HEAD); build_date and tar mtimes are the
#            timestamp of that commit, which makes the output reproducible.
#
# Bundle shape (ADR 0010, G6.3b, A20; ADR 0013, ADR 0014 S5). The default is the
# COMPONENTS shape: the bundle carries the component set that
# scripts/build-component-set.sh builds (the update helper and the privilege broker,
# whose bytes do not depend on VERSION or COMMIT, D-C80, and their five units from
# install/), components protocol 3 and the roots version of release/oarfish-roots.pub.
# The set is signed when release/component-sets/ holds a signature <number>.sig that
# verifies over "component-set <number> <set hash>" with a component key of the key
# list in release/keys/ (verified with the roots); the bundle then carries it as
# component-set.sig and the manifest names its number and key. Without one the set is
# unsigned (set_number 0): fine for a local build or a dry run, refused by the release
# check of a tag (scripts/check-release-keys.sh) and by every helper. The key list and
# its signature files (release/keys/*) are copied into OUTDIR, so checksums.txt lists
# them and the release publishes them.
#   OARFISH_BUNDLE_SHAPE=legacy  explicit opt-out, for tests and comparison: the
#                                legacy five-entry bundle. It cannot be combined with
#                                OARFISH_COMPONENTS_DIR.
#   OARFISH_BUNDLE_SHAPE=components   the default
#   OARFISH_COMPONENTS_DIR       use the set files in this directory instead of
#                                building them (tests); the signature lookup is the
#                                same.
#   OARFISH_TRUST_DIR            tests only (scripts/make-test-release.sh): take the
#                                roots, the key list and the set signatures from
#                                DIR/roots.pub, DIR/keys and DIR/component-sets instead
#                                of release/. A release of the repository never sets it.
# These two apply to both shapes when set:
#   OARFISH_MIN_INSTALLED_VERSION     manifest requirements.min_installed_version
#   OARFISH_REQUIRES_HELPER_PROTOCOL  manifest requirements.helper_protocol
#
# Requires the frontend to be built already (backend/internal/web/dist). Output:
#   OUTDIR/oarfish_<version>_linux_arm64.tar.gz, OUTDIR/manifest.json and
#   OUTDIR/install.sh (install/install.sh stamped with the version)
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
OUT="$ROOT/dist/release"

while getopts "o:" opt; do
  case "$opt" in
    o) OUT="$(mkdir -p "$OPTARG" && cd "$OPTARG" && pwd)" ;;
    *) die "usage: $0 [-o OUTDIR]" ;;
  esac
done

cd "$ROOT"
COMMIT="${COMMIT:-$(git rev-parse HEAD)}"
EPOCH="$(git log -1 --format=%ct "$COMMIT")"
if [ -z "${VERSION:-}" ]; then
  VERSION="0.0.0-dev.$(git rev-parse --short=7 "$COMMIT")"
  [ -z "$(git status --porcelain --untracked-files=no)" ] || VERSION="$VERSION.dirty"
fi
[ -f backend/internal/web/dist/index.html ] || die "frontend is not built; run 'make frontend-build' first"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "==> oarfish $VERSION ($COMMIT, commit time $EPOCH)"

# -trimpath and -buildvcs=false keep checkout paths and VCS state out of the
# binary; -mod=readonly forbids silent go.mod changes.
LDFLAGS="-s -w \
 -X github.com/swingstate/oarfish/backend/internal/version.Version=$VERSION \
 -X github.com/swingstate/oarfish/backend/internal/version.Commit=$COMMIT \
 -X github.com/swingstate/oarfish/backend/internal/version.BuildTime=$EPOCH"
(
  cd backend
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 GOFLAGS=-mod=readonly \
    go build -trimpath -buildvcs=false -ldflags "$LDFLAGS" -o "$WORK/oarfish" ./cmd/oarfish
)

SHAPE="${OARFISH_BUNDLE_SHAPE:-components}"
case "$SHAPE" in
  components|legacy) ;;
  *) die "OARFISH_BUNDLE_SHAPE must be 'components' (the default) or 'legacy', not '$SHAPE'" ;;
esac
[ "$SHAPE" = components ] || [ -z "${OARFISH_COMPONENTS_DIR:-}" ] || die "OARFISH_BUNDLE_SHAPE=legacy cannot be combined with OARFISH_COMPONENTS_DIR"

build_bundlegen "$WORK/bundlegen"
TRUST="$ROOT/release"
ROOTS="$TRUST/oarfish-roots.pub"
if [ -n "${OARFISH_TRUST_DIR:-}" ]; then TRUST="$OARFISH_TRUST_DIR"; ROOTS="$TRUST/roots.pub"; fi
EXTRA=()
SET_ID=""
if [ "$SHAPE" = components ]; then
  if [ -z "${OARFISH_COMPONENTS_DIR:-}" ]; then
    "$ROOT/scripts/build-component-set.sh" -o "$WORK/components"
    OARFISH_COMPONENTS_DIR="$WORK/components"
  fi
  ROOTS_VERSION="$(sed -n 's/^roots_version \([1-9][0-9]*\)$/\1/p' "$ROOTS")"
  [ -n "$ROOTS_VERSION" ] || die "cannot read roots_version from $ROOTS"
  SET_HASH="$("$WORK/bundlegen" sethash -dir "$OARFISH_COMPONENTS_DIR" 2>/dev/null)"
  EXTRA+=(-components-dir "$OARFISH_COMPONENTS_DIR" -components-protocol 3 -roots-version "$ROOTS_VERSION")
  set +e
  found="$("$WORK/bundlegen" setsig -roots "$ROOTS" -keys "$TRUST/keys" -sets "$TRUST/component-sets" -hash "$SET_HASH" 2>&1)"
  rc=$?
  set -e
  case $rc in
    0) SET_NUMBER="${found%% *}"; SET_ID="${found#* }"
       EXTRA+=(-set-number "$SET_NUMBER" -set-sig "$TRUST/component-sets/$SET_NUMBER.sig" -components-key-id "$SET_ID")
       echo "==> component set $SET_HASH: signed, number $SET_NUMBER, key $SET_ID" ;;
    3) echo "==> component set $SET_HASH: not signed ($found)" ;;
    *) printf '%s\n' "$found" >&2; die "the set signatures in release/component-sets cannot be checked" ;;
  esac
fi
[ -z "${OARFISH_MIN_INSTALLED_VERSION:-}" ] || EXTRA+=(-min-installed-version "$OARFISH_MIN_INSTALLED_VERSION")
[ -z "${OARFISH_REQUIRES_HELPER_PROTOCOL:-}" ] || EXTRA+=(-requires-helper-protocol "$OARFISH_REQUIRES_HELPER_PROTOCOL")

mkdir -p "$OUT"
# ${EXTRA[@]+...} keeps an empty array valid under `set -u` in older bash.
"$WORK/bundlegen" bundle \
  -binary "$WORK/oarfish" -license "$ROOT/LICENSE" -notices "$ROOT/THIRD_PARTY_NOTICES.txt" \
  -unit "$ROOT/install/oarfish.service" \
  -version "$VERSION" -commit "$COMMIT" -epoch "$EPOCH" -out "$OUT" \
  ${EXTRA[@]+"${EXTRA[@]}"}
"$ROOT/scripts/stamp-installer.sh" "$VERSION" "$OUT/install.sh" >/dev/null
# The key list and its root signatures, and any root changes, travel with the
# release (ADR 0013 R3).
for f in "$TRUST"/keys/release-keys.json "$TRUST"/keys/release-keys.json.sig.* "$TRUST"/keys/release-roots-*.json*; do
  [ -f "$f" ] || continue
  cp "$f" "$OUT/$(basename "$f")"
done
if [ -n "$SET_ID" ]; then
  # The components key id must be the signer's. `check` wants a checksums.txt,
  # which only exists once a release is assembled, so it runs on a throwaway copy.
  mkdir "$WORK/check"
  cp "$OUT"/* "$WORK/check/"
  names=()
  for f in "$WORK"/check/*; do names+=("$(basename "$f")"); done
  "$WORK/bundlegen" checksums -dir "$WORK/check" "${names[@]}"
  "$WORK/bundlegen" check -dir "$WORK/check" -expect-key-id "$SET_ID" -roots "$ROOTS"
fi
echo "==> wrote $OUT"
