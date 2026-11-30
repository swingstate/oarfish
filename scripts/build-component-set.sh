#!/usr/bin/env bash
# Build the component set (ADR 0013 R1, ADR 0014 S5) into an empty directory
# and print its set hash: the update helper, the privilege broker and the worker
# program built with scripts/build-helper.sh, scripts/build-broker.sh and
# scripts/build-worker.sh (mode 0755), the five units of install/ and
# install/catalogue.json (mode 0644). The set hash is the SHA-256 over the sorted
# lines "<name> <mode> <sha256>" of every file (bundlegen sethash).
#
# The release build calls it (scripts/release-bundle.sh), and the owner calls it
# on the Mac to sign a set (docs/RELEASING.md, "Sign a component set"): the
# owner signs only the hash of their own build, never one that CI shows.
#
# Usage: scripts/build-component-set.sh -o DIR [--twice] [--number N]
#   -o DIR       empty or missing output directory
#   --twice      build each program twice with an empty Go cache and fail
#                unless both builds are identical
#   --number N   print only the line to sign, "component-set N <hash>", on
#                standard output (everything else goes to standard error)
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
OUT=""
TWICE=()
NUMBER=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) [ $# -ge 2 ] || die "usage: $0 -o DIR [--twice] [--number N]"; OUT="$2"; shift 2 ;;
    --twice) TWICE=(--twice); shift ;;
    --number) [ $# -ge 2 ] || die "--number needs a value"; NUMBER="$2"; shift 2 ;;
    *) die "usage: $0 -o DIR [--twice] [--number N]" ;;
  esac
done
[ -n "$OUT" ] || die "usage: $0 -o DIR [--twice] [--number N]"
[ -z "$NUMBER" ] || [[ "$NUMBER" =~ ^[1-9][0-9]{0,9}$ ]] || die "--number must be a positive integer"
mkdir -p "$OUT"
[ -z "$(ls -A "$OUT")" ] || die "$OUT is not empty"
OUT="$(cd "$OUT" && pwd)"

{
  "$ROOT/scripts/build-helper.sh" -o "$OUT/oarfish-update-helper" ${TWICE[@]+"${TWICE[@]}"}
  "$ROOT/scripts/build-broker.sh" -o "$OUT/oarfish-broker" ${TWICE[@]+"${TWICE[@]}"}
  "$ROOT/scripts/build-worker.sh" -o "$OUT/oarfish-worker" ${TWICE[@]+"${TWICE[@]}"}
} >&2
chmod 0755 "$OUT/oarfish-update-helper" "$OUT/oarfish-broker" "$OUT/oarfish-worker"
# catalogue.json is the readable form of the broker's operation table; the
# broker's test keeps it equal to the code (ADR 0014 S2).
for u in oarfish-update-helper.service oarfish-update-helper.socket oarfish-update-recover.service \
  oarfish-broker.service oarfish-broker.socket catalogue.json; do
  cp "$ROOT/install/$u" "$OUT/$u"
  chmod 0644 "$OUT/$u"
done

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
build_bundlegen "$TMP/bundlegen"
HASH="$("$TMP/bundlegen" sethash -dir "$OUT" 2>"$TMP/lines")"
sed 's/^/    /' "$TMP/lines" >&2
if [ -n "$NUMBER" ]; then
  echo "==> the line to sign (check the number: the next one after the last signed set)" >&2
  printf 'component-set %s %s\n' "$NUMBER" "$HASH"
else
  echo "==> component set hash $HASH"
fi
