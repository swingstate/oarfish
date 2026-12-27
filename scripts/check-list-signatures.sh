#!/usr/bin/env bash
# Check that the app list and the board profile list of this commit carry a
# signature of exactly their bytes. A list that is newer than its signature is
# safe, but devices refuse it when they download it from the main branch, so run
# this before a release. It is no check of each pull request: only the owner can
# sign, and a list may be merged before that.
#
# Usage: scripts/check-list-signatures.sh
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
command -v minisign >/dev/null || die "minisign is not installed"

key="$(grep '"scope": "apps", "status": "valid"' "$ROOT/release/keys/release-keys.json" | sed -n 's/.*"public_key": "\([A-Za-z0-9+/=]*\)".*/\1/p')"
[ "$(printf '%s\n' "$key" | grep -c .)" = 1 ] || die "cannot read the one key with the scope apps"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
bad=0
check() {
  local list="$ROOT/$1" number hash
  number="$(sed -n 's/^  "list_number": \([1-9][0-9]*\),$/\1/p' "$list")"
  if command -v sha256sum >/dev/null; then hash="$(sha256sum "$list" | cut -d' ' -f1)"; else hash="$(shasum -a 256 "$list" | cut -d' ' -f1)"; fi
  printf '%s %s %s\n' "$2" "$number" "$hash" > "$TMP/line"
  if minisign -V -q -P "$key" -m "$TMP/line" -x "$list.sig" >/dev/null 2>&1; then
    echo "ok   $1 (number $number)"
  else
    echo "FAIL $1 (number $number): the signature is of another list; sign it with scripts/$3"
    bad=1
  fi
}
check release/apps/apps.json app-list sign-app-list.sh
check release/boards/boards.json board-list sign-board-list.sh
exit "$bad"
