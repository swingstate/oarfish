#!/usr/bin/env bash
# Sign the board profile list (ADR 0026). For the owner only: it needs the
# private key of the scope apps, which no program of the project, no workflow
# and no implementation agent reads.
#
# Usage: scripts/sign-board-list.sh KEY_FILE
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
KEY="${1:?usage: $0 KEY_FILE}"
[ -f "$KEY" ] || die "$KEY is not a file"
command -v minisign >/dev/null || die "minisign is not installed"
LIST="$ROOT/release/boards/boards.json"
SIG="$LIST.sig"

# The strict reader of the programs.
(cd "$ROOT/backend" && go test -count=1 ./internal/boardlist >/dev/null) || die "the list does not pass the check of internal/boardlist"

number="$(sed -n 's/^  "list_number": \([1-9][0-9]*\),$/\1/p' "$LIST")"
[ -n "$number" ] || die "cannot read list_number of $LIST"
if command -v sha256sum >/dev/null; then hash="$(sha256sum "$LIST" | cut -d' ' -f1)"; else hash="$(shasum -a 256 "$LIST" | cut -d' ' -f1)"; fi

last="$(git -C "$ROOT" log -1 --format=%H -- release/boards/boards.json.sig)"
if [ -n "$last" ]; then
  echo "==> changes since the last signed list"
  git -C "$ROOT" --no-pager diff "$last" -- release/boards/boards.json
else
  echo "==> the first signed list, all of it"
  cat "$LIST"
fi

TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
printf 'board-list %s %s\n' "$number" "$hash" > "$TMP/line"
echo "==> you are signing: $(cat "$TMP/line")"
minisign -S -l -s "$KEY" -m "$TMP/line" -x "$SIG"
echo "==> written: release/boards/boards.json.sig"
