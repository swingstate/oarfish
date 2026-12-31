#!/bin/sh
# Oarfish installer for Linux ARM64 (Gate G3, ADR 0006).
#
# Recommended use: download, read, then run (do not pipe into a shell):
#
#   curl -fsSLO https://github.com/swingstate/oarfish/releases/download/<tag>/install.sh
#   less install.sh
#   sudo sh install.sh --dry-run        # prints what would happen, changes nothing
#   sudo sh install.sh
#
# What it does, in this order (specification 9.4): checks the system, downloads the
# list of valid release keys and VERIFIES IT WITH TWO OF THE THREE ROOT KEYS embedded
# below (Ed25519, with the system openssl; ADR 0013), downloads checksums.txt and its
# signature and verifies it with the release key of that list, downloads the bundle and
# manifest, verifies their SHA-256 against the signed checksums.txt and the signature of
# the component set with the component key of the list, and only then creates
# the service user and directories, installs the release to
# /opt/oarfish/releases/<version>, switches /opt/oarfish/current atomically,
# installs the systemd unit, starts the service and checks /healthz.
#
# A release can carry the update helper (ADR 0010, "components" bundle shape): the
# installer then also installs it below /opt/oarfish/components, links it into /usr
# and /etc/systemd/system and locks /var/lib/oarfish-update (waits at most 30 s). The
# set also holds the privilege broker (ADR 0011): it is linked the same way and its
# socket is started; the broker itself starts on demand (G7.3b). A release without the
# helper ("legacy") is installed as before, and refused where the helper layout exists.
#
# Nothing is downloaded from anywhere but GitHub Releases over HTTPS, no token is
# used, nothing is sent anywhere. Re-running is safe. Failed downloads or
# verification leave an existing installation untouched.
#
# Options:
#   --version TAG   install this release (v0.1.0-alpha.2 or 0.1.0-alpha.2)
#   --dry-run       check the system and print the plan; change nothing
#   --lan           set LAN access on (HTTPS, private addresses only; ADR 0012). A first
#                   installation without an option sets it on; a later run keeps the value
#   --loopback-only set LAN access off (also the recovery "reset the binding to loopback")
#   --uninstall     remove service, units, binaries and cache; keep your data
#   --purge         with --uninstall: also remove /etc/oarfish, /var/lib/oarfish,
#                   /var/lib/oarfish-update, /var/lib/oarfish-broker and the oarfish user
#   --help
#
# Tests only: when OARFISH_TEST_ROOT is set, all paths live below that directory,
# root and a running systemd are not required, and OARFISH_RELEASE_BASE_URL,
# OARFISH_OPENSSL, OARFISH_SYSTEMCTL, OARFISH_HEALTH_URL, OARFISH_HEALTH_TIMEOUT,
# OARFISH_HEALTHCHECK=skip and OARFISH_TEST_USERS=1 (act as root for the user and
# ownership steps, with stub tools on PATH), OARFISH_LOCK_WAIT (seconds, default 30)
# and OARFISH_TEST_ROOT_UID/_GID (the ids that stand for root when the owner of
# /var/lib/oarfish-update is checked; default: the caller's) are honoured. Without
# OARFISH_TEST_ROOT they are ignored.

set -eu
umask 022

# ---- constants -------------------------------------------------------------
OARFISH_REPO='swingstate/oarfish'
# Replaced by scripts/stamp-installer.sh with the release version at build time.
OARFISH_STAMPED_VERSION='@@OARFISH_VERSION@@'
# The root keys of release/oarfish-roots.pub (ADR 0013 R6), "<key id>:<key line>" each:
# a key list is valid when OARFISH_ROOT_THRESHOLD different roots signed it, and the
# release key and the component key come from it. scripts/check-installer-key.sh keeps
# these equal to the roots file.
OARFISH_ROOTS_VERSION='1'
OARFISH_ROOT_THRESHOLD='2'
OARFISH_ROOT_KEYS='532CADCF1012F6C8:RWTI9hIQz60sU8aVBUW0yz1IBBafzUt/RmugHnM3kcSei1yA5KMpePft 2CA59375C4BAAEEA:RWTqrrrEdZOlLJUWg0ZLOO9TZ3xaJR2GVzIty+Qdw1Fl4caYBY2n8/OO 7B0C6CB921CAB341:RWRBs8ohuWwMe3B7RZEda8PkGU1iNL49SGPXyLDZSA93BaFnE9d6RyOn'
# The lowest key list version and component set number accepted (R4, R1): those of this
# installer's release (scripts/check-release-keys.sh). An older list or set is refused.
OARFISH_MIN_LIST_VERSION='2'
OARFISH_MIN_SET_NUMBER='19'

SERVICE_USER='oarfish'
LISTEN_ADDR='127.0.0.1:8484'
MIN_FREE_KB=65536

# ---- paths -----------------------------------------------------------------
TESTMODE=0
ROOT=''
if [ -n "${OARFISH_TEST_ROOT:-}" ]; then
  TESTMODE=1
  ROOT=${OARFISH_TEST_ROOT%/}
fi
OPT_DIR=$ROOT/opt/oarfish
RELEASES_DIR=$OPT_DIR/releases
CURRENT_LINK=$OPT_DIR/current
ETC_DIR=$ROOT/etc/oarfish
STATE_DIR=$ROOT/var/lib/oarfish
CACHE_DIR=$ROOT/var/cache/oarfish
COMP_DIR=$OPT_DIR/components
UPDATE_STATE_DIR=$ROOT/var/lib/oarfish-update
BROKER_STATE_DIR=$ROOT/var/lib/oarfish-broker
BROKER_RESULTS_DIR=$BROKER_STATE_DIR/results
LIBEXEC_DIR=$ROOT/usr/libexec
HELPER_LINK=$LIBEXEC_DIR/oarfish-update-helper
UNIT_DIR=$ROOT/etc/systemd/system
UNIT_PATH=$UNIT_DIR/oarfish.service
SOCKET_UNIT=$UNIT_DIR/oarfish-update-helper.socket
HELPER_UNIT=$UNIT_DIR/oarfish-update-helper.service
RECOVER_UNIT=$UNIT_DIR/oarfish-update-recover.service
BROKER_LINK=$LIBEXEC_DIR/oarfish-broker
BROKER_SOCKET_UNIT=$UNIT_DIR/oarfish-broker.socket
BROKER_UNIT=$UNIT_DIR/oarfish-broker.service
MULTI_WANTS=$UNIT_DIR/multi-user.target.wants
SOCKETS_WANTS=$UNIT_DIR/sockets.target.wants
# Link targets are written as on the real system, without the test root.
REAL_OPT=/opt/oarfish
# The files of the component set that the links name (ADR 0010 A20): the helper and its
# units, the broker and its units. A set has these and may have more (ADR 0014 S5).
COMP_FILES='oarfish-update-helper oarfish-update-helper.socket oarfish-update-helper.service oarfish-update-recover.service oarfish-broker oarfish-broker.socket oarfish-broker.service'

OPENSSL=openssl
SYSTEMCTL=systemctl
HEALTH_URL="http://$LISTEN_ADDR/healthz"
HEALTH_TIMEOUT=30
LAN_WAIT=10
LAN_OPT=''
BASE_URL_OVERRIDE=''
ROOT_UID=0
ROOT_GID=0
LOCK_WAIT=30
if [ "$TESTMODE" = 1 ]; then
  ROOT_UID=${OARFISH_TEST_ROOT_UID:-$(id -u)}
  ROOT_GID=${OARFISH_TEST_ROOT_GID:-$(id -g)}
  LOCK_WAIT=${OARFISH_LOCK_WAIT:-$LOCK_WAIT}
  OPENSSL=${OARFISH_OPENSSL:-openssl}
  SYSTEMCTL=${OARFISH_SYSTEMCTL:-systemctl}
  HEALTH_URL=${OARFISH_HEALTH_URL:-$HEALTH_URL}
  HEALTH_TIMEOUT=${OARFISH_HEALTH_TIMEOUT:-$HEALTH_TIMEOUT}
  LAN_WAIT=${OARFISH_LAN_WAIT:-$LAN_WAIT}
  BASE_URL_OVERRIDE=${OARFISH_RELEASE_BASE_URL:-}
fi

# ---- output ----------------------------------------------------------------
say()  { printf '%s\n' "$*"; }
warn() { printf 'oarfish-install: warning: %s\n' "$*" >&2; }
die()  { printf 'oarfish-install: error: %s\n' "$*" >&2; exit 1; }

WORK=''
STAGE=''
cleanup() {
  if [ -n "$STAGE" ]; then rm -rf "$STAGE"; fi
  if [ -n "$WORK" ]; then rm -rf "$WORK"; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

usage() {
  cat <<'EOF'
Usage: sh install.sh [--version TAG] [--lan | --loopback-only] [--dry-run]
       sh install.sh --uninstall [--purge] [--dry-run]

  --version TAG   install this release (v0.1.0-alpha.2 or 0.1.0-alpha.2)
  --dry-run       check the system and print the plan; change nothing
  --lan           set LAN access on (HTTPS, private addresses only)
  --loopback-only set LAN access off: the service listens on loopback only
                  (without either, a first installation sets it on and a later run keeps the value)
  --uninstall     remove service, units, binaries and cache; keep your data
  --purge         with --uninstall: also remove /etc/oarfish, /var/lib/oarfish,
                  /var/lib/oarfish-update, /var/lib/oarfish-broker and the oarfish user
  --help          this text
EOF
}

# ---- small helpers ---------------------------------------------------------
file_sha() { sha256sum "$1" | awk '{print $1}'; }

# True when we may really create users and change ownership.
can_manage_users() { [ "$TESTMODE" = 0 ] || [ "$(id -u)" = 0 ] || [ "${OARFISH_TEST_USERS:-}" = 1 ]; }

valid_version() {
  case $1 in *[!0-9A-Za-z.-]*) return 1 ;; esac
  printf '%s\n' "$1" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'
}

# Remove a path only if it is one of the directories this installer owns.
safe_rm_rf() {
  case $1 in
    "$OPT_DIR"|"$CACHE_DIR"|"$ETC_DIR"|"$STATE_DIR"|"$UPDATE_STATE_DIR"|"$BROKER_STATE_DIR") rm -rf "$1" ;;
    *) die "internal error: refusing to remove $1" ;;
  esac
}

# File descriptor 9 holds the lock (take_lock); a child must not inherit it.
systemctl_cmd() { "$SYSTEMCTL" "$@" 9<&-; }

# ---- platform checks (ORB-INS-002) -----------------------------------------
os_release_value() {
  [ -r "$ROOT/etc/os-release" ] || return 0
  sed -n "s/^$1=//p" "$ROOT/etc/os-release" | head -n 1 | sed 's/^"//; s/"$//'
}

check_platform() {
  [ "$(uname -s)" = Linux ] || die "unsupported operating system '$(uname -s)'. Oarfish needs Linux."
  case $(uname -m) in
    aarch64|arm64) ;;
    *) die "unsupported CPU architecture '$(uname -m)'. This release is built for 64-bit ARM (aarch64) only." ;;
  esac
  OS_NAME=$(os_release_value PRETTY_NAME)
  if [ -z "$OS_NAME" ]; then
    warn "no readable /etc/os-release; continuing in generic mode"
    OS_NAME=unknown
  fi
  # /run/systemd/system exists only when systemd is the running init (sd_booted).
  [ -d "$ROOT/run/systemd/system" ] \
    || die "systemd is not the running init system. Oarfish installs a systemd service and cannot continue."
  command -v "$SYSTEMCTL" >/dev/null 2>&1 || die "systemctl was not found."
}

check_tools() {
  missing=''
  for t in curl tar gzip sha256sum od base64 mktemp awk df id mv ln rm mkdir chmod cat cp sed grep tr head tail wc sleep uname readlink dirname ls flock; do
    command -v "$t" >/dev/null 2>&1 || missing="$missing $t"
  done
  if can_manage_users; then
    command -v chown >/dev/null 2>&1 || missing="$missing chown"
    command -v getent >/dev/null 2>&1 || missing="$missing getent"
    command -v setpriv >/dev/null 2>&1 || missing="$missing setpriv"
    command -v useradd >/dev/null 2>&1 || command -v adduser >/dev/null 2>&1 || missing="$missing useradd-or-adduser"
  fi
  command -v "$OPENSSL" >/dev/null 2>&1 || missing="$missing openssl"
  [ -z "$missing" ] || die "required tools are missing:$missing. Install them with your package manager (for example: apt install curl openssl; flock is part of util-linux) and run the installer again."
}

# Only OpenSSL 3.x can verify a raw Ed25519 signature on the command line
# (pkeyutl -rawin). LibreSSL and OpenSSL 1.x cannot (ADR 0006).
check_openssl() {
  ver=$("$OPENSSL" version 2>/dev/null) || die "could not run '$OPENSSL version'."
  # shellcheck disable=SC2086 # splitting into words is intended
  set -- $ver
  [ "${1:-}" = OpenSSL ] || die "'$ver' is not OpenSSL. OpenSSL 3.0 or newer is required to verify the release signature."
  major=${2%%.*}
  case $major in ''|*[!0-9]*) die "cannot read the OpenSSL version from '$ver'." ;; esac
  [ "$major" -ge 3 ] || die "OpenSSL $2 is too old. OpenSSL 3.0 or newer is required to verify the release signature. Use a current Raspberry Pi OS (Bookworm or newer) or Ubuntu Server LTS."
  OPENSSL_VERSION=$ver
}

nearest_existing() {
  d=$1
  while [ ! -d "$d" ] && [ "$d" != / ] && [ -n "$d" ]; do d=$(dirname "$d"); done
  printf '%s\n' "$d"
}

check_space() {
  for d in "$OPT_DIR" "${TMPDIR:-/tmp}"; do
    probe=$(nearest_existing "$d")
    free=$(df -Pk "$probe" | awk 'NR == 2 { print $4 }')
    case $free in ''|*[!0-9]*) die "cannot determine free space on $probe." ;; esac
    [ "$free" -ge "$MIN_FREE_KB" ] || die "not enough free space on $probe: $((free / 1024)) MB free, $((MIN_FREE_KB / 1024)) MB needed."
  done
}

require_root() {
  if [ "$TESTMODE" = 0 ] && [ "$(id -u)" != 0 ]; then
    die "this installer must run as root. Use: sudo sh $0"
  fi
}

# ---- signature verification (ADR 0006, ADR 0013) ----------------------------
# key_der LINE NAME: the 42-byte minisign key of LINE ('Ed' + 8-byte key id + 32-byte
# Ed25519 key), wrapped in the fixed 12-byte SubjectPublicKeyInfo header, as the DER key
# $WORK/NAME.der that openssl reads. Prints the id bytes in file order.
key_der() {
  printf '%s' "$1" | base64 -d > "$WORK/$2.bin" 2>/dev/null || return 1
  [ "$(wc -c < "$WORK/$2.bin" | tr -d ' ')" = 42 ] || return 1
  [ "$(od -An -tx1 -N2 "$WORK/$2.bin" | tr -d ' \n')" = 4564 ] || return 1
  { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; tail -c 32 "$WORK/$2.bin"; } > "$WORK/$2.der"
  od -An -tx1 -j2 -N8 "$WORK/$2.bin" | tr -d ' \n'
}

# minisign prints a key id with the bytes reversed, in upper case.
shown_id() { printf '%s' "$1" | sed 's/\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)/\8\7\6\5\4\3\2\1/' | tr 'a-f' 'A-F'; }

sig_id() { # sig_id SIGFILE: the printed key id of a legacy-mode signature file
  printf '%s' "$(sed -n 2p "$1")" | base64 -d > "$WORK/sigid.bin" 2>/dev/null || return 1
  [ "$(wc -c < "$WORK/sigid.bin" | tr -d ' ')" = 74 ] || return 1
  shown_id "$(od -An -tx1 -j2 -N8 "$WORK/sigid.bin" | tr -d ' \n')"
}

# verify_signature FILE SIGFILE DER IDBYTES: success only for a legacy-mode ('Ed')
# minisign signature made by that key over exactly the bytes of FILE. The trusted
# comment is ignored, as ADR 0005 requires of a verifier that does not check it.
verify_signature() {
  vdir=$(mktemp -d "$WORK/verify.XXXXXX") || return 1
  sig_b64=$(sed -n 2p "$2")
  [ -n "$sig_b64" ] || return 1
  printf '%s' "$sig_b64" | base64 -d > "$vdir/sig.bin" 2>/dev/null || return 1
  [ "$(wc -c < "$vdir/sig.bin" | tr -d ' ')" = 74 ] || return 1
  [ "$(od -An -tx1 -N2 "$vdir/sig.bin" | tr -d ' \n')" = 4564 ] || return 1
  [ "$(od -An -tx1 -j2 -N8 "$vdir/sig.bin" | tr -d ' \n')" = "$4" ] || return 1
  tail -c 64 "$vdir/sig.bin" > "$vdir/sig.raw"
  "$OPENSSL" pkeyutl -verify -pubin -inkey "$3" -keyform DER -rawin \
    -in "$1" -sigfile "$vdir/sig.raw" >/dev/null 2>&1
}

# Negative control: a file with its first byte changed must be rejected. If it
# is not, this openssl does not really verify and nothing it says can be trusted.
verifier_self_test() { # verifier_self_test FILE SIGFILE DER IDBYTES
  { printf '#'; tail -c +2 "$1"; } > "$WORK/modified.txt"
  if verify_signature "$WORK/modified.txt" "$2" "$3" "$4"; then
    die "the signature verifier accepted a modified file. Refusing to continue: this openssl cannot be trusted."
  fi
}

# The list of valid release keys (ADR 0013 R2) in its canonical layout, one key per
# line. list_key ID SCOPE WHAT prints the key line of ID if the list allows it to sign
# WHAT; otherwise it fails with the reason (in a command substitution: || exit 1).
list_key() {
  entry=$(grep -E "^    \{\"key_id\": \"$1\", \"public_key\": \"[A-Za-z0-9+/=]{56}\", \"scope\": \"[a-z][a-z0-9_]*\", \"status\": \"(valid|revoked)\"\},?\$" "$WORK/release-keys.json") \
    || die "$3 was signed by the key $1, which is not in the list of valid release keys. Nothing was changed."
  [ "$(printf '%s\n' "$entry" | wc -l | tr -d ' ')" = 1 ] || die "the list of release keys names $1 twice. Nothing was changed."
  scope=$(printf '%s' "$entry" | sed 's/.*"scope": "\([a-z0-9_]*\)".*/\1/')
  [ "$scope" = "$2" ] || die "$3 was signed by the key $1, which may not sign it (its scope is $scope). Nothing was changed."
  case $entry in *'"status": "valid"'*) ;; *) die "$3 was signed by the key $1, which is revoked. Nothing was changed." ;; esac
  printf '%s' "$entry" | sed 's/.*"public_key": "\([A-Za-z0-9+\/=]*\)".*/\1/'
}

# The list with OARFISH_ROOT_THRESHOLD different roots (two of three), its version
# against this installer's minimum (RK9), then the release key from it.
verify_key_list() {
  fetch release-keys.json
  signed=0
  checked=0
  n=0
  for r in $OARFISH_ROOT_KEYS; do
    n=$((n + 1))
    id=${r%%:*}
    idb=$(key_der "${r#*:}" "root$n") || die "internal error: embedded root key $id is not a minisign Ed25519 key."
    [ "$(shown_id "$idb")" = "$id" ] || die "internal error: embedded root key does not match its id $id."
    fetch_optional "release-keys.json.sig.$id" || continue
    if [ "$checked" = 0 ]; then
      verifier_self_test "$WORK/release-keys.json" "$WORK/release-keys.json.sig.$id" "$WORK/root$n.der" "$idb"
      checked=1
    fi
    if verify_signature "$WORK/release-keys.json" "$WORK/release-keys.json.sig.$id" "$WORK/root$n.der" "$idb"; then
      signed=$((signed + 1))
      LIST_SIGS="$LIST_SIGS release-keys.json.sig.$id"
    fi
  done
  [ "$signed" -ge "$OARFISH_ROOT_THRESHOLD" ] \
    || die "KEY LIST VERIFICATION FAILED: release-keys.json is signed by $signed of the root keys of this installer, $OARFISH_ROOT_THRESHOLD are needed. Nothing was changed."
  LIST_VERSION=$(sed -n 's/^  "list_version": \([1-9][0-9]\{0,9\}\),$/\1/p' "$WORK/release-keys.json")
  if [ -z "$LIST_VERSION" ] || [ "$(sed -n 2p "$WORK/release-keys.json")" != '  "schema_version": 1,' ] \
    || [ "$(sed -n 4p "$WORK/release-keys.json")" != "  \"roots_version\": $OARFISH_ROOTS_VERSION," ]; then
    die "release-keys.json is not a key list of these root keys in the expected layout. Nothing was changed."
  fi
  [ "$LIST_VERSION" -ge "$OARFISH_MIN_LIST_VERSION" ] \
    || die "release-keys.json has the list version $LIST_VERSION, older than $OARFISH_MIN_LIST_VERSION, the one this installer knows. Nothing was changed."
  say "    key list OK (version $LIST_VERSION, signed by $signed root keys, verified with $OPENSSL_VERSION)"
}

verify_release_key() {
  REL_ID=$(sig_id "$WORK/checksums.txt.sig") || die "checksums.txt.sig is not a minisign signature. Nothing was changed."
  rel_line=$(list_key "$REL_ID" release "This release") || exit 1
  rel_idb=$(key_der "$rel_line" release) || die "the list names a release key that is not a minisign Ed25519 key. Nothing was changed."
  [ "$(shown_id "$rel_idb")" = "$REL_ID" ] || die "the list names the key $REL_ID with another key. Nothing was changed."
  verifier_self_test "$WORK/checksums.txt" "$WORK/checksums.txt.sig" "$WORK/release.der" "$rel_idb"
  verify_signature "$WORK/checksums.txt" "$WORK/checksums.txt.sig" "$WORK/release.der" "$rel_idb" \
    || die "SIGNATURE VERIFICATION FAILED for checksums.txt. This release was not signed with the release key $REL_ID of the list. Nothing was changed."
  say "    signature OK (release key $REL_ID, Ed25519, verified with $OPENSSL_VERSION)"
}

# The component set (ADR 0013 R1): the SHA-256 over the sorted lines "<name> <mode>
# <sha256>" of every set file, signed as the line "component-set <number> <hash>" by a
# component key of the list, with a number not below this installer's minimum.
verify_component_set() {
  src=$WORK/extract/$BUNDLE_ROOT
  SET_NUMBER=$(sed -n 's/^    "set_number": \([0-9]\{1,12\}\),\{0,1\}$/\1/p' "$WORK/manifest.json")
  case $SET_NUMBER in ''|0) die "COMPONENT SET NOT SIGNED: this release carries no signature of its component set. Nothing was changed." ;; esac
  [ "$SET_NUMBER" -ge "$OARFISH_MIN_SET_NUMBER" ] \
    || die "this release brings the component set $SET_NUMBER, older than $OARFISH_MIN_SET_NUMBER, the one this installer knows. Nothing was changed."
  [ -f "$src/component-set.sig" ] || die "the bundle has no signature of its component set. Nothing was changed."
  : > "$WORK/set.lines"
  for f in $SET_FILES; do
    printf '%s %s %s\n' "$f" "$(set_mode "$f")" "$(file_sha "$src/$f")" >> "$WORK/set.lines"
  done
  LC_ALL=C sort "$WORK/set.lines" > "$WORK/set.sorted"
  SET_HASH=$(file_sha "$WORK/set.sorted")
  printf 'component-set %s %s\n' "$SET_NUMBER" "$SET_HASH" > "$WORK/component-set.txt"
  CSET_ID=$(sig_id "$src/component-set.sig") || die "component-set.sig is not a minisign signature. Nothing was changed."
  grep -q "^    \"key_id\": \"$(printf '%s' "$CSET_ID" | tr 'A-F' 'a-f')\",\$" "$WORK/manifest.json" \
    || die "manifest.json names another component key than the one that signed the set. Nothing was changed."
  c_line=$(list_key "$CSET_ID" components "The component set") || exit 1
  c_idb=$(key_der "$c_line" component) || die "the list names a component key that is not a minisign Ed25519 key. Nothing was changed."
  verify_signature "$WORK/component-set.txt" "$src/component-set.sig" "$WORK/component.der" "$c_idb" \
    || die "SIGNATURE VERIFICATION FAILED for the component set. It was not signed with the component key $CSET_ID. Nothing was changed."
  say "    component set OK (number $SET_NUMBER, component key $CSET_ID, set hash $SET_HASH)"
}

# ---- download --------------------------------------------------------------
fetch() { # fetch FILE_NAME: download one release file into $WORK
  proto='=https'
  if [ "$TESTMODE" = 1 ]; then proto='=https,file'; fi
  curl --proto "$proto" --proto-redir '=https' --tlsv1.2 -fsSL --retry 3 --connect-timeout 20 \
    --max-filesize 100000000 -o "$WORK/$1" "$BASE_URL/$1" \
    || die "download of $BASE_URL/$1 failed. Nothing was changed."
  [ -s "$WORK/$1" ] || die "downloaded $1 is empty. Nothing was changed."
}

fetch_optional() { # fetch_optional FILE_NAME: like fetch, but a missing file is no error
  proto='=https'
  if [ "$TESTMODE" = 1 ]; then proto='=https,file'; fi
  curl --proto "$proto" --proto-redir '=https' --tlsv1.2 -fsSL --retry 3 --connect-timeout 20 \
    --max-filesize 65536 -o "$WORK/$1" "$BASE_URL/$1" 2>/dev/null && [ -s "$WORK/$1" ]
}

hash_listed() { # hash_listed NAME: SHA-256 of NAME from the (verified) checksums.txt
  h=$(awk -v n="$1" '$2 == n { c++; v = $1 } END { if (c == 1) print v }' "$WORK/checksums.txt")
  printf '%s\n' "$h" | grep -Eq '^[0-9a-f]{64}$' || die "checksums.txt does not list $1 exactly once."
  printf '%s\n' "$h"
}

check_listed_file() { # check_listed_file NAME
  want=$(hash_listed "$1")
  [ "$(file_sha "$WORK/$1")" = "$want" ] \
    || die "$1 does not match the SHA-256 in the signed checksums.txt. The download is corrupt or has been tampered with. Nothing was changed."
}

manifest_string() { # top-level string field of manifest.json (two-space indent)
  sed -n "s/^  \"$1\": \"\\([^\"]*\\)\",\\{0,1\\}\$/\\1/p" "$WORK/manifest.json"
}

check_manifest() {
  [ "$(manifest_string name)" = oarfish ] || die "manifest.json: unexpected product name."
  [ "$(manifest_string version)" = "$VERSION" ] || die "manifest.json: version differs from the requested $VERSION."
  [ "$(manifest_string tag)" = "v$VERSION" ] || die "manifest.json: tag differs from v$VERSION."
  [ "$(manifest_string os)" = linux ] || die "manifest.json: not a Linux release."
  [ "$(manifest_string architecture)" = arm64 ] || die "manifest.json: not an arm64 release."
  grep -q '^  "schema_version": 1,$' "$WORK/manifest.json" || die "manifest.json: unsupported schema version."
  grep -q "^    \"file\": \"$BUNDLE\",\$" "$WORK/manifest.json" || die "manifest.json: bundle file name differs from $BUNDLE."
}

# The bundle has exactly one of two shapes, all entries regular files, checked before
# anything is extracted: legacy (the directory, oarfish, oarfish.service, LICENSE,
# THIRD_PARTY_NOTICES.txt: five entries) or components: those plus a component set of the
# open form (ADR 0014 S5: the seven files the links name, the helper and its three units
# and the broker and its two, and further files named oarfish-* or catalogue.json, at
# most sixteen) and its signature component-set.sig. The shape must agree with the
# manifest, which has a "components" object if and only if the bundle does.
check_bundle_entries() {
  tar -tvzf "$WORK/$BUNDLE" > "$WORK/listing" || die "cannot list the bundle."
  awk '{ t = substr($1, 1, 1); if (t != "-" && t != "d") bad = 1 } END { exit bad }' "$WORK/listing" \
    || die "the bundle contains something other than regular files and directories."
  tar -tzf "$WORK/$BUNDLE" > "$WORK/entries" || die "cannot list the bundle."
  n=0
  sig=0
  SET_FILES=''
  SET_COUNT=0
  seen=' '
  while IFS= read -r e; do
    case $e in
      "$BUNDLE_ROOT"/|"$BUNDLE_ROOT"/oarfish|"$BUNDLE_ROOT"/oarfish.service|"$BUNDLE_ROOT"/LICENSE|"$BUNDLE_ROOT"/THIRD_PARTY_NOTICES.txt) ;;
      "$BUNDLE_ROOT"/component-set.sig) sig=1 ;;
      "$BUNDLE_ROOT"/catalogue.json|"$BUNDLE_ROOT"/oarfish-?*)
        f=${e#"$BUNDLE_ROOT"/}
        case $f in *[!0-9A-Za-z._-]*) die "the bundle contains an unexpected entry '$e'." ;; esac
        [ "${#f}" -le 64 ] || die "the bundle contains an unexpected entry '$e'."
        SET_FILES="$SET_FILES $f"
        SET_COUNT=$((SET_COUNT + 1)) ;;
      *) die "the bundle contains an unexpected entry '$e'." ;;
    esac
    case $seen in *" $e "*) die "the bundle lists the entry '$e' twice." ;; esac
    seen="$seen$e "
    n=$((n + 1))
  done < "$WORK/entries"
  if [ "$SET_COUNT" = 0 ] && [ "$sig" = 0 ] && [ "$n" = 5 ]; then
    BUNDLE_SHAPE=legacy
  elif [ "$SET_COUNT" -le 16 ] && [ "$n" = $((5 + SET_COUNT + sig)) ]; then
    BUNDLE_SHAPE=components
    for f in $COMP_FILES; do
      case "$SET_FILES " in *" $f "*) ;; *) die "the bundle has a component set without $f." ;; esac
    done
  else
    die "the bundle has neither the legacy shape (five entries) nor the components shape (the release files, at most sixteen set files and the set signature)."
  fi
  has_components=0
  if grep -q '^  "components": {$' "$WORK/manifest.json"; then has_components=1; fi
  if [ "$BUNDLE_SHAPE" = components ] && [ "$has_components" = 0 ]; then
    die "the bundle has the components shape but manifest.json has no components object."
  fi
  if [ "$BUNDLE_SHAPE" = legacy ] && [ "$has_components" = 1 ]; then
    die "manifest.json declares components but the bundle does not carry them."
  fi
}

set_mode() { # set_mode NAME: 0755 or 0644, the mode of a set file in the bundle
  m=$(awk -v n="$BUNDLE_ROOT/$1" '$NF == n { print $1 }' "$WORK/listing")
  case $m in
    -rwxr-xr-x) echo 0755 ;;
    -rw-r--r--) echo 0644 ;;
    *) die "the set file $1 has the mode '$m' in the bundle, not 0755 or 0644." ;;
  esac
}

# An ELF64 little-endian executable for machine 0xB7 (AArch64).
check_binary() { # check_binary FILE NAME
  magic=$(od -An -tx1 -N6 "$1" | tr -d ' \n')
  machine=$(od -An -tx1 -j18 -N2 "$1" | tr -d ' \n')
  if [ "$magic" != 7f454c460201 ] || [ "$machine" != b700 ]; then
    die "the $2 binary in the bundle is not a 64-bit ARM (aarch64) executable."
  fi
}

download_and_verify() {
  say "==> downloading and verifying $TAG"
  LIST_SIGS=''
  verify_key_list
  fetch checksums.txt
  fetch checksums.txt.sig
  verify_release_key
  fetch manifest.json
  fetch "$BUNDLE"
  check_listed_file manifest.json
  check_listed_file "$BUNDLE"
  say "    SHA-256 of manifest.json and $BUNDLE OK"
  check_manifest
  check_bundle_entries
  mkdir "$WORK/extract"
  tar -xzf "$WORK/$BUNDLE" -C "$WORK/extract"
  check_binary "$WORK/extract/$BUNDLE_ROOT/oarfish" oarfish
  if [ "$BUNDLE_SHAPE" = components ]; then
    for f in $SET_FILES; do
      if [ "$(set_mode "$f")" = 0755 ]; then check_binary "$WORK/extract/$BUNDLE_ROOT/$f" "$f"; fi
    done
    if [ "$(set_mode oarfish-update-helper)" != 0755 ] || [ "$(set_mode oarfish-broker)" != 0755 ]; then
      die "the helper and the broker in the bundle are not executable."
    fi
  fi
  say "    bundle contents OK ($BUNDLE_SHAPE shape)"
  if [ "$BUNDLE_SHAPE" = components ]; then verify_component_set; fi
}

# ---- installation ----------------------------------------------------------
set_owner() { # set_owner OWNER:GROUP PATH...: the owner applies to every path
  owner=$1
  shift
  if can_manage_users; then
    for path in "$@"; do chown "$owner" "$path"; done
  fi
}

make_dir() { # make_dir PATH MODE OWNER:GROUP (mode and owner only for new directories)
  if [ -d "$1" ]; then return 0; fi
  mkdir -p "$1"
  chmod "$2" "$1"
  set_owner "$3" "$1"
}

ensure_user() {
  if ! can_manage_users; then
    say "    (test mode: not creating user $SERVICE_USER)"
    return 0
  fi
  if id -u "$SERVICE_USER" >/dev/null 2>&1; then
    [ "$(id -u "$SERVICE_USER")" != 0 ] || die "the user $SERVICE_USER has uid 0; refusing to use it as service user."
    say "    service user $SERVICE_USER exists"
    return 0
  fi
  nologin=$(command -v nologin 2>/dev/null || true)
  [ -n "$nologin" ] || nologin=/usr/sbin/nologin
  if command -v useradd >/dev/null 2>&1; then
    if getent group "$SERVICE_USER" >/dev/null 2>&1; then grp='--gid'; else grp='--user-group'; fi
    if [ "$grp" = '--gid' ]; then
      useradd --system --gid "$SERVICE_USER" --no-create-home --home-dir /var/lib/oarfish --shell "$nologin" "$SERVICE_USER"
    else
      useradd --system --user-group --no-create-home --home-dir /var/lib/oarfish --shell "$nologin" "$SERVICE_USER"
    fi
  else
    adduser --system --group --no-create-home --home /var/lib/oarfish --shell "$nologin" "$SERVICE_USER"
  fi
  say "    created system user $SERVICE_USER (no login shell)"
}

ensure_dirs() {
  make_dir "$OPT_DIR" 0755 root:root
  make_dir "$RELEASES_DIR" 0755 root:root
  make_dir "$ETC_DIR" 0750 "root:$SERVICE_USER"
  make_dir "$ETC_DIR/secrets" 0700 "$SERVICE_USER:$SERVICE_USER"
  make_dir "$STATE_DIR" 0750 "$SERVICE_USER:$SERVICE_USER"
  make_dir "$CACHE_DIR" 0750 "$SERVICE_USER:$SERVICE_USER"
}

# Move the verified release into place. A release directory is immutable: if the
# version is already installed it must be identical, otherwise we stop.
check_release_dir() {
  src=$WORK/extract/$BUNDLE_ROOT
  RELEASE_DIR=$RELEASES_DIR/$VERSION
  [ -e "$RELEASE_DIR" ] || return 0
  for f in oarfish oarfish.service LICENSE THIRD_PARTY_NOTICES.txt; do
    if [ ! -f "$RELEASE_DIR/$f" ] || [ "$(file_sha "$RELEASE_DIR/$f")" != "$(file_sha "$src/$f")" ]; then
      die "$RELEASE_DIR already exists and differs from the verified release (file $f). Releases are immutable; remove that directory if it is damaged and run the installer again. Nothing was changed."
    fi
  done
}

install_release() {
  check_release_dir
  if [ -e "$RELEASE_DIR" ]; then
    say "    release $VERSION is already installed and identical"
    return 0
  fi
  # Copy next to the destination (same file system), then rename: the release
  # directory appears complete or not at all.
  STAGE=$(mktemp -d "$RELEASES_DIR/.stage.XXXXXX") || die "cannot create a staging directory below $RELEASES_DIR."
  cp -R "$src" "$STAGE/release"
  chmod 0755 "$STAGE/release" "$STAGE/release/oarfish"
  chmod 0644 "$STAGE/release/oarfish.service" "$STAGE/release/LICENSE" "$STAGE/release/THIRD_PARTY_NOTICES.txt"
  set_owner root:root "$STAGE/release" "$STAGE/release/oarfish" "$STAGE/release/oarfish.service" "$STAGE/release/LICENSE" "$STAGE/release/THIRD_PARTY_NOTICES.txt"
  mv "$STAGE/release" "$RELEASE_DIR"
  rm -rf "$STAGE"
  STAGE=''
  say "    installed $RELEASE_DIR"
}

install_unit() { # install_unit SRC: replace the unit only if it differs
  mkdir -p "$(dirname "$UNIT_PATH")"
  if [ -f "$UNIT_PATH" ] && [ "$(file_sha "$UNIT_PATH")" = "$(file_sha "$1")" ]; then return 0; fi
  tmp=$UNIT_PATH.new.$$
  had_unit=0
  if [ -e "$UNIT_PATH" ]; then had_unit=1; fi
  cp "$1" "$tmp"
  chmod 0644 "$tmp"
  mv -f "$tmp" "$UNIT_PATH"
  UNIT_CHANGED=1
  if [ "$had_unit" = 1 ]; then
    say "    replaced the existing $UNIT_PATH (local changes belong in a drop-in: systemctl edit oarfish)"
  else
    say "    installed $UNIT_PATH"
  fi
}

# Atomic switch: build the new symlink beside the old one, then rename over it.
# GNU mv -T never follows the destination; mv -h is the BSD spelling, only used
# on developer machines.
switch_current() { # switch_current VERSION
  tmp=$OPT_DIR/.current.new.$$
  rm -f "$tmp"
  ln -s "releases/$1" "$tmp"
  mv -T "$tmp" "$CURRENT_LINK" 2>/dev/null || mv -fh "$tmp" "$CURRENT_LINK" \
    || { rm -f "$tmp"; die "could not switch $CURRENT_LINK."; }
}

# LINK points to TARGET afterwards, replaced in one rename; left alone if it already does.
replace_link() { # replace_link TARGET LINK
  LINK_CHANGED=0
  if [ -L "$2" ] && [ "$(readlink "$2")" = "$1" ]; then return 0; fi
  tmp=$2.new.$$
  rm -f "$tmp"
  ln -s "$1" "$tmp"
  mv -T "$tmp" "$2" 2>/dev/null || mv -fh "$tmp" "$2" \
    || { rm -f "$tmp"; die "could not replace $2."; }
  LINK_CHANGED=1
}

link_step() { # link_step TARGET LINK
  replace_link "$1" "$2"
  if [ "$LINK_CHANGED" = 1 ]; then
    LAYOUT_CHANGED=1
    say "    $2 -> $1"
  fi
}

# ---- lock (ADR 0010, U7, U8, T14) -------------------------------------------
# The installer and, from G6.5, the helper take an exclusive flock on the directory
# /var/lib/oarfish-update, so an installer run and an update cannot overlap.
check_state_dir() {
  if [ -L "$UPDATE_STATE_DIR" ] || [ ! -d "$UPDATE_STATE_DIR" ]; then
    die "$UPDATE_STATE_DIR exists and is not a directory (it holds the update lock and state). Nothing was changed."
  fi
  # shellcheck disable=SC2012 # numeric owner and mode of one directory; find has no portable spelling
  info=$(ls -ldn "$UPDATE_STATE_DIR" | awk '{ print substr($1, 1, 10), $3, $4 }')
  if [ "$info" != "drwx------ $ROOT_UID $ROOT_GID" ]; then
    die "$UPDATE_STATE_DIR must be owned by root:root with mode 0700 (it is security relevant), but permissions, uid and gid are '$info'. Fix or remove it. Nothing was changed."
  fi
}

ensure_state_dir() {
  if [ -e "$UPDATE_STATE_DIR" ] || [ -L "$UPDATE_STATE_DIR" ]; then check_state_dir; return 0; fi
  (umask 077; mkdir -p "$UPDATE_STATE_DIR")
  chmod 0700 "$UPDATE_STATE_DIR"
  set_owner root:root "$UPDATE_STATE_DIR"
  say "    created $UPDATE_STATE_DIR (root:root, mode 0700)"
}

# The broker's root-only directory (ADR 0014 S3): the verifier of the
# administration mode and the operations record. The unit makes it as well
# (StateDirectory=); the installer makes it so that it exists before the first
# start of the broker. The check is read-only and runs before anything changes.
check_broker_dir() {
  if [ -L "$BROKER_STATE_DIR" ] || { [ -e "$BROKER_STATE_DIR" ] && [ ! -d "$BROKER_STATE_DIR" ]; }; then
    die "$BROKER_STATE_DIR exists and is not a directory. Nothing was changed."
  fi
  if [ -L "$BROKER_RESULTS_DIR" ] || { [ -e "$BROKER_RESULTS_DIR" ] && [ ! -d "$BROKER_RESULTS_DIR" ]; }; then
    die "$BROKER_RESULTS_DIR exists and is not a directory. Nothing was changed."
  fi
}

# The results folder of the workers (ADR 0014 A4): root:oarfish, mode 2750, so that
# a worker's result file belongs to the group of the service user. The broker has
# no capability to set a group, so it only checks the folder; it makes the
# requests folder (root, 0700) itself.
ensure_broker_dir() {
  if [ ! -d "$BROKER_STATE_DIR" ]; then
    (umask 077; mkdir -p "$BROKER_STATE_DIR")
    chmod 0700 "$BROKER_STATE_DIR"
    set_owner root:root "$BROKER_STATE_DIR"
    say "    created $BROKER_STATE_DIR (root:root, mode 0700)"
  fi
  if [ ! -d "$BROKER_RESULTS_DIR" ]; then
    mkdir -p "$BROKER_RESULTS_DIR"
    set_owner "root:$SERVICE_USER" "$BROKER_RESULTS_DIR"
    chmod 2750 "$BROKER_RESULTS_DIR"
    say "    created $BROKER_RESULTS_DIR (root:$SERVICE_USER, mode 2750)"
  fi
}

# Held until the run ends: descriptor 9 closes when the shell exits, however it exits.
take_lock() {
  command -v flock >/dev/null 2>&1 || die "flock (util-linux) was not found, but $UPDATE_STATE_DIR has to be locked. Nothing was changed."
  check_state_dir
  [ -r "$UPDATE_STATE_DIR" ] || die "cannot open $UPDATE_STATE_DIR to lock it. Nothing was changed."
  exec 9< "$UPDATE_STATE_DIR"
  if ! flock -x -w "$LOCK_WAIT" 9; then
    die "another update or installer run is in progress (waited ${LOCK_WAIT} s for the lock on $UPDATE_STATE_DIR). Nothing was changed. Run the installer again when it has finished."
  fi
}

# ---- the update helper layout (ADR 0010, U5) ---------------------------------
helper_layout_exists() {
  for p in "$COMP_DIR" "$HELPER_LINK" "$SOCKET_UNIT" "$HELPER_UNIT" "$RECOVER_UNIT"; do
    if [ -e "$p" ] || [ -L "$p" ]; then HELPER_LAYOUT_PATH=$p; return 0; fi
  done
  return 1
}

# Read-only check of a legacy-shape run: going back to a release without the helper
# is not supported (its units and links would stay behind).
preflight_legacy() {
  if helper_layout_exists; then
    die "this device has the update helper layout ($HELPER_LAYOUT_PATH), but $TAG is a legacy bundle without the helper. Going back to a release without the helper is not supported: install a release with the helper, or remove everything first with: sh install.sh --uninstall. Nothing was changed."
  fi
}

check_unit_link() { # check_unit_link PATH TARGET: absent, or a link to TARGET
  if [ -L "$1" ]; then
    [ "$(readlink "$1")" = "$2" ] || die "$1 is a link to '$(readlink "$1")', not to $2. Nothing was changed."
  elif [ -e "$1" ]; then
    die "$1 exists and is not a link to $2 (a foreign file). Nothing was changed."
  fi
}

check_wants_link() { # check_wants_link PATH [UNIT]: absent or a symbolic link (to a file named UNIT if given), never a file or directory
  if [ -e "$1" ] && [ ! -L "$1" ]; then die "$1 exists and is not a symbolic link. Nothing was changed."; fi
  if [ -n "${2:-}" ] && [ -L "$1" ]; then
    t=$(readlink "$1")
    [ "${t##*/}" = "$2" ] || die "$1 is a link to '$t', not to $2. Nothing was changed."
  fi
}

comp_same() { # comp_same DIR SRC: DIR holds exactly the set files of SRC, regular files with the same bytes and modes
  [ "$(find "$1/" -mindepth 1 -maxdepth 1 | wc -l | tr -d ' ')" = "$SET_COUNT" ] || return 1
  for f in $SET_FILES; do
    if [ ! -f "$1/$f" ] || [ -L "$1/$f" ] || [ "$(file_sha "$1/$f")" != "$(file_sha "$2/$f")" ]; then return 1; fi
    case "$(set_mode "$f")" in 0755) [ -x "$1/$f" ] || return 1 ;; *) [ ! -x "$1/$f" ] || return 1 ;; esac
  done
  return 0
}

# Read-only checks of a components-shape run and the decisions that follow. Run before
# the lock, so that a refusal changes nothing, and again under it.
preflight_components() {
  src=$WORK/extract/$BUNDLE_ROOT
  for d in "$LIBEXEC_DIR" "$UNIT_DIR" "$MULTI_WANTS" "$SOCKETS_WANTS"; do
    if { [ -e "$d" ] || [ -L "$d" ]; } && [ ! -d "$d" ]; then die "$d exists and is not a directory. Nothing was changed."; fi
  done
  if [ -L "$UNIT_PATH" ]; then
    [ "$(readlink "$UNIT_PATH")" = "$REAL_OPT/current/oarfish.service" ] \
      || die "$UNIT_PATH is a link to '$(readlink "$UNIT_PATH")', not to $REAL_OPT/current/oarfish.service. Nothing was changed."
  elif [ -e "$UNIT_PATH" ] && [ ! -f "$UNIT_PATH" ]; then
    die "$UNIT_PATH is neither a regular file nor the expected link. Nothing was changed."
  fi
  check_unit_link "$HELPER_LINK" "$REAL_OPT/components/active/oarfish-update-helper"
  check_unit_link "$SOCKET_UNIT" "$REAL_OPT/components/active/oarfish-update-helper.socket"
  check_unit_link "$HELPER_UNIT" "$REAL_OPT/components/active/oarfish-update-helper.service"
  check_unit_link "$RECOVER_UNIT" "$REAL_OPT/components/known-good/oarfish-update-recover.service"
  check_unit_link "$BROKER_LINK" "$REAL_OPT/components/active/oarfish-broker"
  check_unit_link "$BROKER_SOCKET_UNIT" "$REAL_OPT/components/active/oarfish-broker.socket"
  check_unit_link "$BROKER_UNIT" "$REAL_OPT/components/active/oarfish-broker.service"
  check_wants_link "$MULTI_WANTS/oarfish.service"
  check_wants_link "$SOCKETS_WANTS/oarfish-update-helper.socket"
  check_wants_link "$MULTI_WANTS/oarfish-update-recover.service"
  check_wants_link "$SOCKETS_WANTS/oarfish-broker.socket" oarfish-broker.socket
  if [ -e "$UPDATE_STATE_DIR" ] || [ -L "$UPDATE_STATE_DIR" ]; then check_state_dir; fi
  if [ -L "$UPDATE_STATE_DIR/keys" ] || { [ -e "$UPDATE_STATE_DIR/keys" ] && [ ! -d "$UPDATE_STATE_DIR/keys" ]; }; then
    die "$UPDATE_STATE_DIR/keys exists and is not a directory. Nothing was changed."
  fi
  check_broker_dir

  if [ -L "$COMP_DIR" ] || { [ -e "$COMP_DIR" ] && [ ! -d "$COMP_DIR" ]; }; then
    die "$COMP_DIR exists and is not a directory. Nothing was changed."
  fi
  ACTIVE_ID=''
  KNOWN_ID=''
  for l in active known-good; do
    pth=$COMP_DIR/$l
    if [ -L "$pth" ]; then
      id=$(readlink "$pth")
      if ! valid_version "$id" || [ ! -d "$COMP_DIR/$id" ] || [ -L "$COMP_DIR/$id" ]; then
        die "$pth points to '$id', which is not a component directory. Nothing was changed."
      fi
      if [ "$l" = active ]; then ACTIVE_ID=$id; else KNOWN_ID=$id; fi
    elif [ -e "$pth" ]; then
      die "$pth exists and is not a symbolic link. Nothing was changed."
    fi
  done

  # <id> is the version of the release that first delivered these exact bytes.
  COMP_DIR_EXISTS=0
  HELPER_CHANGED=1
  if [ -n "$ACTIVE_ID" ] && comp_same "$COMP_DIR/active" "$src"; then
    COMP_NEW_ID=$ACTIVE_ID
    COMP_ACTIVE_MOVES=0
    HELPER_CHANGED=0
  else
    COMP_NEW_ID=$VERSION
    COMP_ACTIVE_MOVES=1
    if [ -e "$COMP_DIR/$VERSION" ] || [ -L "$COMP_DIR/$VERSION" ]; then
      if [ -L "$COMP_DIR/$VERSION" ] || ! comp_same "$COMP_DIR/$VERSION" "$src"; then
        die "$COMP_DIR/$VERSION already exists and differs from the verified release. Component sets are immutable; remove it if it is damaged. Nothing was changed."
      fi
      COMP_DIR_EXISTS=1
    fi
    # A running socket keeps its text: only a changed helper or socket unit needs a restart.
    if [ -n "$ACTIVE_ID" ] \
      && [ "$(file_sha "$COMP_DIR/active/oarfish-update-helper")" = "$(file_sha "$src/oarfish-update-helper")" ] \
      && [ "$(file_sha "$COMP_DIR/active/oarfish-update-helper.socket")" = "$(file_sha "$src/oarfish-update-helper.socket")" ]; then
      HELPER_CHANGED=0
    fi
  fi
  # The broker socket (ADR 0011 B8): new when the active set has none (a set of before A20),
  # changed when its text differs; a running socket keeps its old text until restarted (A20.5).
  BROKER_NEW=0
  BROKER_SOCKET_CHANGED=0
  if [ "$COMP_ACTIVE_MOVES" = 1 ] && [ -n "$ACTIVE_ID" ]; then
    if [ ! -f "$COMP_DIR/active/oarfish-broker.socket" ]; then
      BROKER_NEW=1
    elif [ "$(file_sha "$COMP_DIR/active/oarfish-broker.socket")" != "$(file_sha "$src/oarfish-broker.socket")" ]; then
      BROKER_SOCKET_CHANGED=1
    fi
  fi
}

ensure_comp_dirs() {
  make_dir "$COMP_DIR" 0755 root:root
  make_dir "$LIBEXEC_DIR" 0755 root:root
  make_dir "$UNIT_DIR" 0755 root:root
  make_dir "$MULTI_WANTS" 0755 root:root
  make_dir "$SOCKETS_WANTS" 0755 root:root
}

# The files of the component set below components/<id>, through a staging directory and one
# rename, only when these bytes are new.
install_components() {
  src=$WORK/extract/$BUNDLE_ROOT
  if [ "$COMP_ACTIVE_MOVES" = 0 ] || [ "$COMP_DIR_EXISTS" = 1 ]; then
    say "    components $COMP_NEW_ID are already installed and identical"
    return 0
  fi
  STAGE=$(mktemp -d "$COMP_DIR/.stage.XXXXXX") || die "cannot create a staging directory below $COMP_DIR."
  mkdir "$STAGE/set"
  for f in $SET_FILES; do
    cp "$src/$f" "$STAGE/set/$f"
    chmod "$(set_mode "$f")" "$STAGE/set/$f"
  done
  chmod 0755 "$STAGE/set"
  set_owner root:root "$STAGE/set"
  for f in $SET_FILES; do set_owner root:root "$STAGE/set/$f"; done
  mv "$STAGE/set" "$COMP_DIR/$VERSION"
  rm -rf "$STAGE"
  STAGE=''
  say "    installed $COMP_DIR/$VERSION"
}

# The floors of the update helper (ADR 0013 R4, R1): the verified key list with the root
# signatures that verified, in keys/list.<version>/, and the set number, in
# keys/set-number, each written completely and then renamed into place. The helper
# verifies them again at every use and only ever moves them up.
store_trust() {
  kd=$UPDATE_STATE_DIR/keys
  make_dir "$kd" 0700 root:root
  for t in "$kd"/.installer.*; do [ -e "$t" ] && rm -rf "$t"; done
  if [ ! -d "$kd/list.$LIST_VERSION" ]; then
    t=$(mktemp -d "$kd/.installer.XXXXXX") || die "cannot write below $kd."
    for f in release-keys.json $LIST_SIGS; do cp "$WORK/$f" "$t/$f"; chmod 0600 "$t/$f"; set_owner root:root "$t/$f"; done
    chmod 0700 "$t"
    set_owner root:root "$t"
    mv "$t" "$kd/list.$LIST_VERSION"
    say "    stored the key list $LIST_VERSION for the update helper"
  fi
  cur=0
  if [ -f "$kd/set-number" ]; then cur=$(sed -n '1s/^\([1-9][0-9]\{0,11\}\)$/\1/p' "$kd/set-number"); fi
  if [ "${cur:-0}" -lt "$SET_NUMBER" ]; then
    printf '%s\n' "$SET_NUMBER" > "$kd/.installer.set"
    chmod 0600 "$kd/.installer.set"
    set_owner root:root "$kd/.installer.set"
    mv "$kd/.installer.set" "$kd/set-number"
  fi
}

# All links of the layout, each created or replaced atomically.
install_layout() {
  if [ -z "$ACTIVE_ID" ]; then
    link_step "$COMP_NEW_ID" "$COMP_DIR/active"
    if [ -z "$KNOWN_ID" ]; then link_step "$COMP_NEW_ID" "$COMP_DIR/known-good"; KNOWN_ID=$COMP_NEW_ID; fi
  else
    if [ "$COMP_ACTIVE_MOVES" = 1 ]; then
      ACTIVE_MOVED_FROM=$ACTIVE_ID
      link_step "$COMP_NEW_ID" "$COMP_DIR/active"
    fi
    # known-good moves after the health check (move_known_good); a missing one is created.
    if [ -z "$KNOWN_ID" ]; then link_step "$ACTIVE_ID" "$COMP_DIR/known-good"; KNOWN_ID=$ACTIVE_ID; fi
  fi
  PREV_UNIT_SHA=''
  if [ -L "$UNIT_PATH" ]; then
    # A link into current: the text of the release current points to.
    if [ -n "$PREV" ] && [ -f "$RELEASES_DIR/$PREV/oarfish.service" ]; then PREV_UNIT_SHA=$(file_sha "$RELEASES_DIR/$PREV/oarfish.service"); fi
  elif [ -f "$UNIT_PATH" ]; then
    PREV_UNIT_SHA=$(file_sha "$UNIT_PATH")
  fi
  if [ "$PREV_UNIT_SHA" != "$(file_sha "$RELEASE_DIR/oarfish.service")" ]; then UNIT_TEXT_CHANGED=1; fi

  if [ "$PREV" != "$VERSION" ]; then
    switch_current "$VERSION"
    SWITCHED=1
    say "    $CURRENT_LINK -> releases/$VERSION"
  else
    say "    $CURRENT_LINK already points to releases/$VERSION"
  fi

  link_step "$REAL_OPT/components/active/oarfish-update-helper" "$HELPER_LINK"
  if [ -e "$UNIT_PATH" ] && [ ! -L "$UNIT_PATH" ]; then
    say "    replacing the regular file $UNIT_PATH by a link into the active release (local changes belong in a drop-in, which is kept: systemctl edit oarfish)"
  fi
  link_step "$REAL_OPT/current/oarfish.service" "$UNIT_PATH"
  link_step "$REAL_OPT/components/active/oarfish-update-helper.socket" "$SOCKET_UNIT"
  link_step "$REAL_OPT/components/active/oarfish-update-helper.service" "$HELPER_UNIT"
  link_step "$REAL_OPT/components/known-good/oarfish-update-recover.service" "$RECOVER_UNIT"
  # The broker follows active like the helper; it has no recover unit (ADR 0011 B1).
  link_step "$REAL_OPT/components/active/oarfish-broker" "$BROKER_LINK"
  link_step "$REAL_OPT/components/active/oarfish-broker.socket" "$BROKER_SOCKET_UNIT"
  link_step "$REAL_OPT/components/active/oarfish-broker.service" "$BROKER_UNIT"
  # Relative wants links; systemctl enable would link the resolved release path (A5).
  # The broker service has no [Install] section and no wants link: only its socket is enabled.
  link_step ../oarfish.service "$MULTI_WANTS/oarfish.service"
  link_step ../oarfish-update-helper.socket "$SOCKETS_WANTS/oarfish-update-helper.socket"
  link_step ../oarfish-update-recover.service "$MULTI_WANTS/oarfish-update-recover.service"
  link_step ../oarfish-broker.socket "$SOCKETS_WANTS/oarfish-broker.socket"
}

# A socket cannot be (re)started while its service is active (ADR 0010, A9): stop that first.
restart_socket() { # restart_socket NAME: stop NAME.service, then restart NAME.socket
  systemctl_cmd stop "$1.service" || return 1
  systemctl_cmd restart "$1.socket" || return 1
}

# known-good moves only once the new release and helper have proven healthy.
move_known_good() {
  [ "$BUNDLE_SHAPE" = components ] || return 0
  if [ "$KNOWN_ID" = "$COMP_NEW_ID" ]; then return 0; fi
  old_recover=$COMP_DIR/$KNOWN_ID/oarfish-update-recover.service
  link_step "$COMP_NEW_ID" "$COMP_DIR/known-good"
  if [ ! -f "$old_recover" ] || [ "$(file_sha "$old_recover")" != "$(file_sha "$COMP_DIR/$COMP_NEW_ID/oarfish-update-recover.service")" ]; then
    systemctl_cmd daemon-reload
  fi
  KNOWN_ID=$COMP_NEW_ID
}

health_check() {
  if [ "$TESTMODE" = 1 ] && [ "${OARFISH_HEALTHCHECK:-}" = skip ]; then
    say "    health check skipped (test mode)"
    return 0
  fi
  i=0
  while [ "$i" -lt "$HEALTH_TIMEOUT" ]; do
    if body=$(curl -fsS --max-time 2 "$HEALTH_URL" 2>/dev/null); then
      case $body in
        *'"status":"ok"'*)
          if systemctl_cmd is-active --quiet oarfish.service; then
            [ "$BUNDLE_SHAPE" = components ] || return 0
            # socket activated and idle-exiting: the sockets must be active, not the services;
            # the broker's only where the active set carries it (a rollback may restore an older set)
            if systemctl_cmd is-active --quiet oarfish-update-helper.socket \
              && { [ ! -f "$COMP_DIR/active/oarfish-broker.socket" ] || systemctl_cmd is-active --quiet oarfish-broker.socket; }; then return 0; fi
          fi ;;
      esac
    fi
    i=$((i + 1))
    sleep 1
  done
  return 1
}

# Switch back to the previous release after a failed health check and prove that
# it works. Always ends the run with an error.
roll_back() {
  warn "rolling back to $PREV"
  UNIT_CHANGED=0
  if [ "$BUNDLE_SHAPE" = components ]; then
    # The unit is a link into current and moves with it. The layout stays; known-good is untouched.
    switch_current "$PREV"
    if [ -n "$ACTIVE_MOVED_FROM" ]; then replace_link "$ACTIVE_MOVED_FROM" "$COMP_DIR/active"; fi
    systemctl_cmd daemon-reload
    if [ -n "$ACTIVE_MOVED_FROM" ]; then
      restart_socket oarfish-update-helper || warn "could not restart oarfish-update-helper.socket"
      # The broker socket goes back with active: stopped when the restored set has no broker, restarted when its text changed.
      if [ "$BROKER_NEW" = 1 ]; then
        systemctl_cmd stop oarfish-broker.socket || warn "could not stop oarfish-broker.socket"
        systemctl_cmd stop oarfish-broker.service || warn "could not stop oarfish-broker.service"
      elif [ "$BROKER_SOCKET_CHANGED" = 1 ]; then
        restart_socket oarfish-broker || warn "could not restart oarfish-broker.socket"
      fi
    fi
  else
    if [ -f "$RELEASES_DIR/$PREV/oarfish.service" ]; then install_unit "$RELEASES_DIR/$PREV/oarfish.service"; fi
    switch_current "$PREV"
    if [ "$UNIT_CHANGED" = 1 ]; then systemctl_cmd daemon-reload; fi
  fi
  # The failed start counts against systemd's start limit; clear it so the restart is not refused.
  systemctl_cmd reset-failed oarfish.service || true
  systemctl_cmd restart oarfish.service || true
  if health_check; then
    die "installation of $VERSION failed its health check; the previous version $PREV is active again and healthy. See: journalctl -u oarfish"
  fi
  die "installation of $VERSION failed its health check AND the rollback to $PREV did not become healthy either. The service is probably not running. See: journalctl -u oarfish and systemctl status oarfish"
}

do_install() {
  UNIT_CHANGED=0
  UNIT_TEXT_CHANGED=0
  LAYOUT_CHANGED=0
  ACTIVE_MOVED_FROM=''
  PREV=''

  # Read-only checks first, then the lock, then the checks again under it.
  if [ "$BUNDLE_SHAPE" = components ]; then
    preflight_components
    ensure_state_dir
    take_lock
    preflight_components
    check_release_dir
  else
    preflight_legacy
    if [ -e "$UPDATE_STATE_DIR" ] || [ -L "$UPDATE_STATE_DIR" ]; then
      take_lock
      preflight_legacy
    fi
  fi

  if [ -L "$CURRENT_LINK" ]; then
    PREV=$(readlink "$CURRENT_LINK")
    PREV=${PREV#releases/}
  elif [ -e "$CURRENT_LINK" ]; then
    die "$CURRENT_LINK exists and is not a symlink; refusing to touch it."
  fi

  say "==> installing"
  ensure_user
  ensure_dirs
  write_lan_setting
  if [ "$BUNDLE_SHAPE" = components ]; then ensure_comp_dirs; ensure_broker_dir; fi
  install_release
  SWITCHED=0
  if [ "$BUNDLE_SHAPE" = components ]; then
    install_components
    install_layout
    store_trust
  else
    install_unit "$RELEASE_DIR/oarfish.service"
    if [ "$PREV" != "$VERSION" ]; then
      switch_current "$VERSION"
      SWITCHED=1
      say "    $CURRENT_LINK -> releases/$VERSION"
    else
      say "    $CURRENT_LINK already points to releases/$VERSION"
    fi
  fi

  # One daemon-reload makes systemd read every unit and link written above.
  if [ "$BUNDLE_SHAPE" = components ]; then
    if [ "$LAYOUT_CHANGED" = 1 ] || [ "$UNIT_TEXT_CHANGED" = 1 ]; then systemctl_cmd daemon-reload; fi
    if [ "$HELPER_CHANGED" = 1 ] || ! systemctl_cmd is-active --quiet oarfish-update-helper.socket; then
      restart_socket oarfish-update-helper || die "could not (re)start oarfish-update-helper.socket. See: systemctl status oarfish-update-helper.socket and journalctl -u oarfish-update-helper"
      say "    update helper socket (re)started"
    fi
    # The same rule for the broker socket; the broker service is started only by its socket.
    if [ "$BROKER_SOCKET_CHANGED" = 1 ] || ! systemctl_cmd is-active --quiet oarfish-broker.socket; then
      restart_socket oarfish-broker || die "could not (re)start oarfish-broker.socket. See: systemctl status oarfish-broker.socket oarfish-broker.service and journalctl -u oarfish-broker.socket"
      say "    broker socket (re)started"
    fi
    if [ "$SWITCHED" = 1 ] || [ "$UNIT_TEXT_CHANGED" = 1 ]; then
      UNIT_CHANGED=1
    fi
  else
    if [ "$UNIT_CHANGED" = 1 ]; then systemctl_cmd daemon-reload; fi
    systemctl_cmd is-enabled --quiet oarfish.service 2>/dev/null || systemctl_cmd enable oarfish.service
  fi
  # Without an account a new run makes a new setup token (ADR 0012 N4): the service keeps the file it
  # finds, so it is removed (as the service user) and the service restarted.
  TOKEN_RESET=0
  if [ ! -e "$STATE_DIR/auth/account.json" ] && [ ! -L "$STATE_DIR/auth/account.json" ] \
    && { [ -e "$STATE_DIR/setup-token" ] || [ -L "$STATE_DIR/setup-token" ]; }; then
    as_service rm -f "$STATE_DIR/setup-token" || die "could not remove the old setup token."
    TOKEN_RESET=1
    say "    old setup token removed"
  fi
  if [ "$SWITCHED" = 1 ] || [ "$UNIT_CHANGED" = 1 ] || [ "$TOKEN_RESET" = 1 ]; then
    systemctl_cmd restart oarfish.service
    say "    service (re)started"
  elif ! systemctl_cmd is-active --quiet oarfish.service; then
    systemctl_cmd start oarfish.service
    say "    service started"
  else
    say "    service already running, nothing to restart"
  fi

  say "==> checking $HEALTH_URL"
  if ! health_check; then
    warn "the service did not become healthy within ${HEALTH_TIMEOUT}s."
    if [ -n "$PREV" ] && [ "$SWITCHED" = 1 ] && [ -d "$RELEASES_DIR/$PREV" ]; then
      roll_back
    fi
    if [ -z "$PREV" ]; then
      # First installation: nothing to go back to. Do not leave a failing service
      # restarting in the background or starting at the next boot; keep the files.
      systemctl_cmd disable --now oarfish.service || warn "could not disable oarfish.service"
      if [ "$BUNDLE_SHAPE" = components ]; then
        systemctl_cmd disable --now oarfish-update-helper.socket || warn "could not disable oarfish-update-helper.socket"
        systemctl_cmd stop oarfish-update-helper.service || warn "could not stop oarfish-update-helper.service"
        systemctl_cmd disable oarfish-update-recover.service || warn "could not disable oarfish-update-recover.service"
        systemctl_cmd disable --now oarfish-broker.socket || warn "could not disable oarfish-broker.socket"
        systemctl_cmd stop oarfish-broker.service || warn "could not stop oarfish-broker.service"
        die "Oarfish $VERSION is installed but its service did not become healthy (or the helper or broker socket is not active), so oarfish.service, the helper socket, the recover unit and the broker socket were stopped and disabled. The files and links are kept in $OPT_DIR. See: journalctl -u oarfish and systemctl status oarfish oarfish-update-helper.socket oarfish-broker.socket. Run this installer again to start everything."
      fi
      die "Oarfish $VERSION is installed but its service did not become healthy, so it was stopped and disabled. The files are kept in $OPT_DIR. See: journalctl -u oarfish and systemctl status oarfish. Start it again with: systemctl enable --now oarfish"
    fi
    if [ "$BUNDLE_SHAPE" = components ]; then
      die "the service did not become healthy, or the update helper socket or the broker socket is not active. See: systemctl status oarfish oarfish-update-helper.socket oarfish-broker.socket and journalctl -u oarfish"
    fi
    die "the service did not become healthy. See: systemctl status oarfish and journalctl -u oarfish"
  fi
  say "    healthy"
  move_known_good

  say ""
  say "Oarfish $VERSION is installed and running."
  say "  Open the GUI on this device:  http://$LISTEN_ADDR"
  rc=0; lan_report || rc=$?
  if [ "$rc" != 0 ]; then
    if [ "$rc" = 1 ]; then
      say "  LAN access is off: the service listens on loopback only. From another computer, use an SSH tunnel:"
      say "      ssh -L 8484:$LISTEN_ADDR <user>@<this-device>     then browse http://127.0.0.1:8484"
    fi
    if [ ! -f "$STATE_DIR/auth/account.json" ]; then
      say "  No administrator account exists yet. The GUI asks for the setup token; show it on this device with:"
      say "      sudo cat /var/lib/oarfish/setup-token"
    fi
  fi
  if [ "$BUNDLE_SHAPE" = components ]; then
    say "  Update helper: components $COMP_NEW_ID, socket oarfish-update-helper.socket is active"
    say "  Privilege broker: socket oarfish-broker.socket is active (the broker starts on demand)"
  fi
  say "  Release key checked: $REL_ID (key list $LIST_VERSION, signed by root keys of this installer)"
}

# ---- LAN access (ADR 0012 N4, N8, N11) ---------------------------------------
# Runs a command as the service user, who owns /var/lib/oarfish: root never follows a link there.
as_service() { if can_manage_users; then setpriv --reuid="$SERVICE_USER" --regid="$SERVICE_USER" --clear-groups "$@"; else "$@"; fi; }

write_lan_setting() {
  f=$STATE_DIR/settings.json
  old=''; there=0
  if [ -L "$f" ]; then there=1
  elif [ -e "$f" ]; then there=1; old=$(as_service cat "$f" 2>/dev/null) || old=''; fi
  if [ "$there" = 1 ]; then v=$LAN_OPT; else v=${LAN_OPT:-on}; fi
  [ -n "$v" ] || return 0
  # Schema 3 of the service (internal/settings). The update notice is kept (on when there is none). A pending
  # change and a rollback notice are dropped on purpose: the installer sets LAN access explicitly.
  case $old in *'"update_notice":"off"'*) n=off ;; *) n=on ;; esac
  new="{\"schema_version\":3,\"lan\":\"$v\",\"update_notice\":\"$n\"}"
  if [ -L "$f" ] || [ "$old" != "$new" ]; then
    # shellcheck disable=SC2016 # the script is for the service user's shell, not this one
    as_service sh -c 'umask 077; printf "%s\n" "$1" > "$2.tmp" && mv -f "$2.tmp" "$2"' sh "$new" "$f" || die "could not write $f as $SERVICE_USER."
  fi
  say "    LAN access: $v"
}

# The two fingerprints of the certificate, as a browser shows them: upper case, colons.
fingerprints() {
  CFP=$("$OPENSSL" x509 -in "$WORK/lan.pem" -noout -fingerprint -sha256 2>/dev/null | sed 's/.*=//')
  KFP=$("$OPENSSL" x509 -in "$WORK/lan.pem" -noout -pubkey 2>/dev/null | "$OPENSSL" pkey -pubin -outform DER 2>/dev/null \
    | "$OPENSSL" dgst -sha256 -binary | od -An -tx1 | tr -d ' \n' | tr a-f A-F | sed 's/../&:/g;s/:$//')
}

# After the health check: what works over the network, both fingerprints and the setup link
# (the token goes to the terminal only, never to the journal or a file). Returns 1 when LAN access is off, 2 without an address.
lan_report() {
  case $(as_service cat "$STATE_DIR/settings.json" 2>/dev/null) in *'"lan":"on"'*) ;; *) return 1 ;; esac
  i=0
  while :; do
    body=$(curl -fsS --max-time 2 "$HEALTH_URL" 2>/dev/null) || body=''
    # Untrusted input: only entries made of address characters are kept, one per line, never split or expanded first.
    addrs=$(printf '%s' "$body" | sed -n 's/.*"addresses":\[\([^]]*\)\].*/\1/p' | tr -d '"' | tr ',' '\n' | LC_ALL=C grep -x '[0-9a-fA-F:.][0-9a-fA-F:.]*' | tr '\n' ' ')
    i=$((i + 1))
    if [ -n "$addrs" ] || [ "$i" -ge "$LAN_WAIT" ]; then break; fi
    sleep 1
  done
  [ -n "$addrs" ] || { say "  LAN access is on, but this device has no private network address yet; the GUI is reachable over loopback only."; return 2; }
  hosts=''
  for a in $addrs; do case $a in *:*) a="[$a]" ;; esac; hosts="$hosts $a"; done
  first=${hosts# }; first=${first%% *}
  name=$(hostname 2>/dev/null | sed 's/\..*//')
  list=$hosts
  if [ -n "$name" ] && systemctl_cmd is-active --quiet avahi-daemon.service; then list=" $name.local$hosts"
  else say "  No mDNS responder runs here, so the name does not work; use the address."; fi
  CFP=''; KFP=''
  if as_service cat "$STATE_DIR/tls/cert.pem" > "$WORK/lan.pem" 2>/dev/null && [ -s "$WORK/lan.pem" ]; then
    fingerprints
    if curl -fsS --max-time 5 --cacert "$WORK/lan.pem" "https://$first:8484/healthz" >/dev/null 2>&1; then say "    HTTPS over $first works"
    else warn "HTTPS over $first did not answer; see: journalctl -u oarfish"; fi
  fi
  say "  From another computer in this network (HTTPS, a certificate that Oarfish made itself):"
  for h in $list; do say "      https://$h:8484"; done
  say "  Your browser warns about the certificate. Compare what the warning shows with:"
  say "      certificate SHA-256:  $CFP"
  say "      public key SHA-256:   $KFP"
  [ ! -f "$STATE_DIR/auth/account.json" ] || return 0
  say "  No administrator account exists yet. In this order (a machine in the middle would receive the token):"
  say "    1. compare the fingerprint in the browser warning with the one above"
  say "    2. only if it is the same, continue past the warning"
  say "    3. then open the one-time setup link (valid until the setup is done):"
  tok=$(as_service cat "$STATE_DIR/setup-token" 2>/dev/null) || tok=''
  case $tok in ''|*[!A-Za-z0-9_-]*) tok='' ;; esac
  if [ -n "$tok" ] && { [ -t 1 ] || { [ "$TESTMODE" = 1 ] && [ "${OARFISH_TEST_TTY:-}" = 1 ]; }; }; then
    for h in $list; do say "      https://$h:8484/#/setup?token=$tok"; done
  else
    say "      The output is not a terminal, so the link is not printed. Show it on the device with:"
    cat <<'EOF'
      sudo sh -c 'printf "https://%s.local:8484/#/setup?token=%s\n" "$(hostname -s)" "$(cat /var/lib/oarfish/setup-token)"'
EOF
  fi
}

# ---- uninstall -------------------------------------------------------------
remove_link_into_opt() { # remove_link_into_opt PATH: remove PATH only if it is a link into /opt/oarfish
  if [ -L "$1" ]; then
    t=$(readlink "$1")
    case $t in
      "$REAL_OPT"/*) rm -f "$1"; say "    removed $1"; return 0 ;;
    esac
    say "    left $1 alone: it is a link to '$t', not into $REAL_OPT"
  elif [ -e "$1" ]; then
    say "    left $1 alone: it is not a link into $REAL_OPT"
  fi
}

remove_wants_link() { # remove_wants_link PATH UNIT: only a link that names the unit
  if [ -L "$1" ]; then
    t=$(readlink "$1")
    if [ "${t##*/}" = "$2" ]; then rm -f "$1"; say "    removed $1"; return 0; fi
    say "    left $1 alone: it is a link to '$t', not to $2"
  elif [ -e "$1" ]; then
    say "    left $1 alone: it is not a symbolic link"
  fi
}

do_uninstall() {
  say "==> uninstalling"
  # The same lock as an installer run takes; without the directory there is nothing to lock.
  if [ -e "$UPDATE_STATE_DIR" ] || [ -L "$UPDATE_STATE_DIR" ]; then
    take_lock
  fi
  RELOAD=0
  if [ -f "$UNIT_PATH" ] || [ -L "$UNIT_PATH" ] || systemctl_cmd cat oarfish.service >/dev/null 2>&1; then
    systemctl_cmd stop oarfish.service 2>/dev/null || warn "could not stop oarfish.service (not running?)"
    systemctl_cmd disable oarfish.service 2>/dev/null || warn "could not disable oarfish.service (not enabled?)"
  fi
  for u in oarfish-update-helper.socket oarfish-update-helper.service oarfish-update-recover.service oarfish-broker.socket oarfish-broker.service; do
    if [ -e "$UNIT_DIR/$u" ] || [ -L "$UNIT_DIR/$u" ]; then
      systemctl_cmd stop "$u" 2>/dev/null || warn "could not stop $u (not running?)"
      systemctl_cmd disable "$u" 2>/dev/null || warn "could not disable $u (not enabled?)"
    fi
  done
  remove_wants_link "$MULTI_WANTS/oarfish.service" oarfish.service
  remove_wants_link "$SOCKETS_WANTS/oarfish-update-helper.socket" oarfish-update-helper.socket
  remove_wants_link "$MULTI_WANTS/oarfish-update-recover.service" oarfish-update-recover.service
  remove_wants_link "$SOCKETS_WANTS/oarfish-broker.socket" oarfish-broker.socket
  for u in "$SOCKET_UNIT" "$HELPER_UNIT" "$RECOVER_UNIT" "$BROKER_SOCKET_UNIT" "$BROKER_UNIT"; do
    if [ -e "$u" ] || [ -L "$u" ]; then remove_link_into_opt "$u"; RELOAD=1; fi
  done
  remove_link_into_opt "$HELPER_LINK"
  remove_link_into_opt "$BROKER_LINK"
  if [ -L "$UNIT_PATH" ]; then
    remove_link_into_opt "$UNIT_PATH"
    RELOAD=1
  elif [ -f "$UNIT_PATH" ]; then
    rm -f "$UNIT_PATH"
    RELOAD=1
    say "    removed $UNIT_PATH"
  fi
  if [ "$RELOAD" = 1 ]; then systemctl_cmd daemon-reload; fi
  # Publishing (ADR 0030 V11, review PUB1 blocker 6): the two hidden
  # containers of the engine user must not outlive Oarfish — with
  # restart=always and lingering a reboot would bring them back. The engine
  # user is the fixed rule of the worker (backend/cmd/oarfish-worker/
  # engine.go: engineUser); when it exists and podman is still installed,
  # remove the two containers as that user, before the binaries go. The
  # record and the folders stay: uninstall keeps the data.
  if id -u oarfish-containers >/dev/null 2>&1 && command -v podman >/dev/null 2>&1; then
    uid=$(id -u oarfish-containers)
    if runuser -u oarfish-containers -- env XDG_RUNTIME_DIR="/run/user/$uid" \
        podman rm --force --ignore oarfish-publish-proxy oarfish-publish-login >/dev/null 2>&1; then
      say "    removed the two publishing containers of oarfish-containers"
    else
      warn "could not remove the publishing containers of oarfish-containers (remove them by hand: podman rm --force oarfish-publish-proxy oarfish-publish-login as that user)"
    fi
  fi
  for d in "$OPT_DIR" "$CACHE_DIR"; do
    if [ -e "$d" ] || [ -L "$d" ]; then safe_rm_rf "$d"; say "    removed $d"; fi
  done
  if [ "$PURGE" = 1 ]; then
    for d in "$ETC_DIR" "$STATE_DIR" "$UPDATE_STATE_DIR" "$BROKER_STATE_DIR"; do
      if [ -e "$d" ] || [ -L "$d" ]; then safe_rm_rf "$d"; say "    removed $d"; fi
    done
    if can_manage_users && id -u "$SERVICE_USER" >/dev/null 2>&1; then
      if userdel "$SERVICE_USER" 2>/dev/null; then say "    removed user $SERVICE_USER"; else warn "could not remove user $SERVICE_USER"; fi
    fi
  else
    say "    kept your data: $ETC_DIR, $STATE_DIR and the user $SERVICE_USER (use --purge to remove them)"
    if [ -e "$UPDATE_STATE_DIR" ]; then
      say "    kept the update state and lock directory $UPDATE_STATE_DIR (use --purge to remove it)"
    fi
  fi
  say "    users of this system, their folders and SSH keys are never removed"
  say "Oarfish is uninstalled."
}

# ---- plan ------------------------------------------------------------------
print_plan_install() {
  say "Oarfish installer"
  say "  system:      $OS_NAME ($(uname -m)), kernel $(uname -r)"
  say "  openssl:     $OPENSSL_VERSION"
  say "  release:     $TAG"
  say "  source:      $BASE_URL/ (HTTPS, anonymous)"
  say "  root keys:   $(for r in $OARFISH_ROOT_KEYS; do printf '%s ' "${r%%:*}"; done)(compare with docs/INSTALL.md)"
  say ""
  say "It will, in this order:"
  say "  1. download the list of release keys, verify it with two of the three root keys, then"
  say "     download checksums.txt and checksums.txt.sig and verify it with the release key of the list"
  say "  2. download manifest.json and $BUNDLE, verify their SHA-256 against the signed checksums.txt"
  say "     and check the bundle shape (legacy, or components with the update helper) against the manifest"
  say "  3. only then: create system user '$SERVICE_USER' (no login shell) if missing"
  say "  4. create $OPT_DIR, $ETC_DIR, $STATE_DIR, $CACHE_DIR (and /run/oarfish via systemd)"
  say "  5. install the release to $RELEASES_DIR/$VERSION"
  say "  6. install $UNIT_PATH, switch $CURRENT_LINK atomically"
  say "  7. enable and start oarfish.service, check $HEALTH_URL"
  say "  LAN access: ${LAN_OPT:-on for a first installation, otherwise the value stays} (HTTPS on private addresses only, port 8484)"
  say ""
  say "The bundle shape is only known after the download. For the components shape (with the update helper):"
  say "  3. create $UPDATE_STATE_DIR (root:root, 0700) and take an exclusive lock on it (at most 30 s wait)"
  say "  2b. verify the signature of the component set with the component key of the list"
  say "  5. install the release and the component set (the helper and its units, the broker and its units) below $COMP_DIR/<id>,"
  say "     and the key list and the set number for the update helper below $UPDATE_STATE_DIR/keys"
  say "  6. replace atomically: $CURRENT_LINK, $COMP_DIR/active and known-good, $HELPER_LINK, $BROKER_LINK,"
  say "     $UNIT_PATH (a regular file there is replaced; oarfish.service.d is kept), the helper and broker units,"
  say "     and the relative wants links of oarfish.service, the helper socket, the recover unit and the broker socket"
  say "     (systemctl enable is not used)"
  say "  7. one daemon-reload; if the helper or its socket changed: stop the helper service, restart its socket; if the"
  say "     broker socket's text changed or it is not active: stop the broker service, restart the broker socket;"
  say "     restart oarfish.service when something changed; the recover unit is enabled, not started; the broker"
  say "     service is neither enabled nor started (its socket starts it on demand)"
  say "  8. check $HEALTH_URL, the helper socket and the broker socket; only then move components/known-good"
  say "A legacy-shape release is installed as before, and is refused on a device that has the helper layout."
  say ""
}

print_plan_uninstall() {
  say "Oarfish uninstall"
  say "  will remove: oarfish.service and $UNIT_PATH, $OPT_DIR, $CACHE_DIR"
  say "  update helper: if present, takes the lock on $UPDATE_STATE_DIR, stops and disables its socket, service and"
  say "                 recover unit, removes their links, the wants links and $HELPER_LINK where they link"
  say "                 into $REAL_OPT (anything else stays and is reported)"
  say "  broker:        if present, stops and disables its socket and service, removes their links, the wants link of"
  say "                 the socket and $BROKER_LINK where they link into $REAL_OPT"
  if [ "$PURGE" = 1 ]; then
    say "  --purge:     will also remove $ETC_DIR, $STATE_DIR, $UPDATE_STATE_DIR, $BROKER_STATE_DIR and the user $SERVICE_USER"
  else
    say "  will keep:   $ETC_DIR, $STATE_DIR, $UPDATE_STATE_DIR and the user $SERVICE_USER"
  fi
  say ""
}

# ---- main ------------------------------------------------------------------
main() {
  MODE=install
  DRY_RUN=0
  PURGE=0
  REQ_VERSION=''
  while [ $# -gt 0 ]; do
    case $1 in
      --version) [ $# -ge 2 ] || die "--version needs a value."; REQ_VERSION=$2; shift 2 ;;
      --version=*) REQ_VERSION=${1#--version=}; shift ;;
      --dry-run) DRY_RUN=1; shift ;;
      --uninstall) MODE=uninstall; shift ;;
      --purge) PURGE=1; shift ;;
      --lan) [ "$LAN_OPT" != off ] || die "--lan and --loopback-only exclude each other."; LAN_OPT=on; shift ;;
      --loopback-only) [ "$LAN_OPT" != on ] || die "--lan and --loopback-only exclude each other."; LAN_OPT=off; shift ;;
      -h|--help) usage; exit 0 ;;
      *) die "unknown option '$1'. Try --help." ;;
    esac
  done
  [ "$PURGE" = 0 ] || [ "$MODE" = uninstall ] || die "--purge only makes sense together with --uninstall."
  [ -z "$LAN_OPT" ] || [ "$MODE" = install ] || die "--lan and --loopback-only only make sense when installing."

  if [ "$TESTMODE" = 1 ]; then
    [ -d "$ROOT" ] || die "OARFISH_TEST_ROOT is not a directory."
    warn "TEST MODE: working below $ROOT, not touching the real system"
  fi

  if [ "$MODE" = uninstall ]; then
    print_plan_uninstall
    if [ "$PURGE" = 1 ] && can_manage_users && ! command -v userdel >/dev/null 2>&1; then
      die "userdel was not found, but --purge has to remove the user $SERVICE_USER. Nothing was changed."
    fi
    if [ "$DRY_RUN" = 1 ]; then say "Dry run: nothing was changed."; exit 0; fi
    require_root
    do_uninstall
    exit 0
  fi

  # Which release? The one this script was stamped with, unless --version says otherwise.
  case $OARFISH_STAMPED_VERSION in @@*@@) STAMPED='' ;; *) STAMPED=$OARFISH_STAMPED_VERSION ;; esac
  VERSION=${REQ_VERSION#v}
  if [ -z "$VERSION" ]; then
    [ -n "$STAMPED" ] || die "this copy of install.sh is not tied to a release (it is a repository or local copy), so it does not know what to install. Pass the release explicitly, for example: sh install.sh --version v0.1.0-alpha.2. Or download install.sh from the release page of the version you want."
    VERSION=$STAMPED
  elif [ -n "$STAMPED" ] && [ "$VERSION" != "$STAMPED" ]; then
    warn "this installer belongs to release $STAMPED; installing $VERSION as requested."
  fi
  valid_version "$VERSION" || die "'$VERSION' is not a valid version (expected for example 0.1.0 or v0.1.0-alpha.2)."
  # A development build (D-C175) has the identifier "dev" in its version and is
  # published under the tag dev-<version>.
  case ".${VERSION#*-}." in
    *.dev.*) TAG=dev-$VERSION ;;
    *) TAG=v$VERSION ;;
  esac
  BUNDLE_ROOT=oarfish_${VERSION}_linux_arm64
  BUNDLE=$BUNDLE_ROOT.tar.gz
  BASE_URL=${BASE_URL_OVERRIDE:-https://github.com/$OARFISH_REPO/releases/download/$TAG}

  # Tell a non-root user straight away; a dry run only reads, so it needs no root.
  if [ "$DRY_RUN" = 0 ]; then require_root; fi
  check_platform
  check_tools
  check_openssl
  check_space
  print_plan_install
  if [ "$DRY_RUN" = 1 ]; then say "Dry run: nothing was downloaded or changed."; exit 0; fi

  WORK=$(mktemp -d "${TMPDIR:-/tmp}/oarfish-install.XXXXXX") || die "cannot create a temporary directory."
  download_and_verify
  do_install
}

main "$@"
