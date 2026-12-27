#!/usr/bin/env bash
# Sign the app list (ADR 0023 A2). For the owner only: it needs the private key
# of the scope apps, which no program of the project, no workflow and no
# implementation agent reads.
#
# The script shows what changed since the last commit that held a signature,
# checks the list, writes the line "app-list <number> <sha256>" and asks
# minisign to sign it (the passphrase is typed into minisign). The signature is
# written to release/apps/apps.json.sig; commit it in a pull request.
#
# Usage: scripts/sign-app-list.sh KEY_FILE
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
ROOT="$(repo_root)"
KEY="${1:?usage: $0 KEY_FILE}"
[ -f "$KEY" ] || die "$KEY is not a file"
command -v minisign >/dev/null || die "minisign is not installed"
LIST="$ROOT/release/apps/apps.json"
SIG="$LIST.sig"

# The strict reader of the programs, and the carried copy is the same file.
(cd "$ROOT/backend" && go test -count=1 ./internal/applist >/dev/null) || die "the list does not pass the check of internal/applist"

number="$(sed -n 's/^  "list_number": \([1-9][0-9]*\),$/\1/p' "$LIST")"
[ -n "$number" ] || die "cannot read list_number of $LIST"
if command -v sha256sum >/dev/null; then hash="$(sha256sum "$LIST" | cut -d' ' -f1)"; else hash="$(shasum -a 256 "$LIST" | cut -d' ' -f1)"; fi

last="$(git -C "$ROOT" log -1 --format=%H -- release/apps/apps.json.sig)"
if [ -n "$last" ]; then
  echo "==> changes since the last signed list"
  git -C "$ROOT" --no-pager diff "$last" -- release/apps/apps.json
else
  echo "==> the first signed list, all of it"
  cat "$LIST"
fi

TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
printf 'app-list %s %s\n' "$number" "$hash" > "$TMP/line"
echo "==> you are signing: $(cat "$TMP/line")"
minisign -S -l -s "$KEY" -m "$TMP/line" -x "$SIG"
echo "==> written: release/apps/apps.json.sig"
