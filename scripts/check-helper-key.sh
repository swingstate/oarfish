#!/usr/bin/env bash
# The roots file embedded in the update helper and the service (go:embed cannot
# reach outside the Go module, so the trustkey package holds a copy) must be the
# committed roots file, byte for byte (ADR 0013 R6). Same rule as
# check-installer-key.sh for install.sh. The embedded key list (the floor of R4,
# backend/internal/trustkey/floor) is checked by the Go test
# TestEmbeddedFloorVerifies: it verifies against the roots and is not newer than
# release/keys/.
#
# Usage: scripts/check-helper-key.sh [EMBEDDED_COPY] [ROOTS_FILE]
#   defaults: backend/internal/trustkey/oarfish-roots.pub, release/oarfish-roots.pub
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
COPY="${1:-$ROOT/backend/internal/trustkey/oarfish-roots.pub}"
ROOTS="${2:-$ROOT/release/oarfish-roots.pub}"

[ -f "$COPY" ] || die "$COPY is missing"
ids="$(sed -n 's/^root \([0-9A-F]\{16\}\) .*$/\1/p' "$ROOTS" | tr '\n' ' ')"
[ -n "$ids" ] || die "cannot read the root key ids from $ROOTS"
cmp -s "$COPY" "$ROOTS" || die "$COPY differs from $ROOTS (copy the roots file into the trustkey package, or restore the copy)"
echo "update helper and service embed the roots ${ids% } (byte-identical to $(basename "$ROOTS"))"
