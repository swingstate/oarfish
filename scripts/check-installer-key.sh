#!/usr/bin/env bash
# The root keys embedded in install.sh must be the committed roots file
# (release/oarfish-roots.pub, ADR 0013 R6): the same roots version, threshold,
# key ids and key lines, in the same order.
#
# Usage: scripts/check-installer-key.sh [INSTALL_SH] [ROOTS_FILE]
#   defaults: install/install.sh, release/oarfish-roots.pub
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
SH="${1:-$ROOT/install/install.sh}"
ROOTS="${2:-$ROOT/release/oarfish-roots.pub}"

want_version="$(sed -n 's/^roots_version \([1-9][0-9]*\)$/\1/p' "$ROOTS")"
want_threshold="$(sed -n 's/^threshold \([1-9][0-9]*\)$/\1/p' "$ROOTS")"
want_keys="$(sed -n 's/^root \([0-9A-F]\{16\}\) \([A-Za-z0-9+/=]\{56\}\)$/\1:\2/p' "$ROOTS" | tr '\n' ' ')"
want_keys="${want_keys% }"
[ -n "$want_version" ] && [ -n "$want_threshold" ] && [ -n "$want_keys" ] || die "cannot read the roots from $ROOTS"

have_version="$(sed -n "s/^OARFISH_ROOTS_VERSION='\\(.*\\)'\$/\\1/p" "$SH")"
have_threshold="$(sed -n "s/^OARFISH_ROOT_THRESHOLD='\\(.*\\)'\$/\\1/p" "$SH")"
have_keys="$(sed -n "s/^OARFISH_ROOT_KEYS='\\(.*\\)'\$/\\1/p" "$SH")"
[ "$have_version" = "$want_version" ] || die "$SH embeds roots version '$have_version', $ROOTS has '$want_version'"
[ "$have_threshold" = "$want_threshold" ] || die "$SH embeds threshold '$have_threshold', $ROOTS has '$want_threshold'"
[ "$have_keys" = "$want_keys" ] || die "$SH embeds other root keys than $ROOTS"
ids=""
for k in $want_keys; do ids="$ids ${k%%:*}"; done
echo "install.sh embeds the roots$ids, threshold $want_threshold (matches $(basename "$ROOTS"))"
