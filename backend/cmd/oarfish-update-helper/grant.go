package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// The administration mode as the helper sees it (ADR 0014 S3, TR1b-1). The
// broker writes one small file per grant into its grants directory: named by
// the SHA-256 of the grant, holding the deadline as a whole number of seconds
// of CLOCK_BOOTTIME. Before `activate` the helper reads that file, with its own
// code (it shares nothing with the broker, ADR 0010 U2), and refuses unless the
// grant of the request is live. It never writes there and never learns more of
// a grant than the request gives it.

const (
	grantHexLen = 64 // 256 bits as lowercase hexadecimal digits
	// grantsDirPath is RuntimeDirectory=oarfish-broker/grants of the broker.
	grantsDirPath = "/run/oarfish-broker/grants"
	maxGrantFile  = 32
)

// grantLive reports whether grant names a grant file whose deadline is still in
// the future at uptime now (seconds of CLOCK_BOOTTIME). Anything unusual (a
// missing file, a link, another kind of file, a long file, text that is not one
// plain decimal number and a newline) is a grant that is not live.
func grantLive(dir, grant string, now int64) bool {
	if !isHex(grantHexLen)(grant) {
		return false
	}
	sum := sha256.Sum256([]byte(grant))
	path := filepath.Join(dir, hex.EncodeToString(sum[:]))
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxGrantFile {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	deadline, ok := parseGrantDeadline(b)
	return ok && now < deadline
}

// parseGrantDeadline reads "<digits>\n": no sign, no leading zero, at most 12
// digits.
func parseGrantDeadline(b []byte) (int64, bool) {
	if len(b) < 2 || len(b) > 13 || b[len(b)-1] != '\n' || (len(b) > 2 && b[0] == '0') {
		return 0, false
	}
	var n int64
	for _, c := range b[:len(b)-1] {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, true
}

// grantOK is the check before activate.
func (h *handler) grantOK(grant string) bool {
	now, err := h.uptime()
	if err != nil {
		return false // fail closed
	}
	return grantLive(h.grantsDir, grant, now)
}
