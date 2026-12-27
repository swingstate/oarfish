package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The one-time code of the second factor (ADR 0024 T1): TOTP (RFC 6238) with
// HMAC-SHA-1, 6 digits and 30 seconds, the values every authenticator app
// accepts, among them Apple Passwords. A code of one step before or after the
// current one is accepted.
const (
	totpPeriod      = 30
	totpDigits      = 6
	totpWindow      = 1
	totpSecretBytes = 20 // 160 bits
	totpIssuer      = "Oarfish"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() ([]byte, error) {
	b := make([]byte, totpSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// totpCode is the code of one time step (RFC 4226, 5.3).
func totpCode(secret []byte, step int64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, v%mod)
}

// totpMatch returns the time step whose code is code, within the window around
// now and after the last accepted step. Every step of the window is computed,
// whichever matches.
func totpMatch(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	cur := now.Unix() / totpPeriod
	var found int64
	ok := false
	for step := cur - totpWindow; step <= cur+totpWindow; step++ {
		if hmac.Equal([]byte(totpCode(secret, step, totpDigits)), []byte(code)) && step > last && !ok {
			found, ok = step, true
		}
	}
	return found, ok
}

// otpauthURI is what the QR code carries and what "open in the app" links to.
// account is the user name and, when known, the name of the hardware.
func otpauthURI(secret []byte, account string) string {
	q := url.Values{}
	q.Set("secret", base32NoPad.EncodeToString(secret))
	q.Set("issuer", totpIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	// Apps read "+" in the query as a plus sign, not as a space.
	return "otpauth://totp/" + url.PathEscape(totpIssuer+":"+account) + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}
