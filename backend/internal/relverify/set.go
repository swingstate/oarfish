package relverify

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// The component set (ADR 0013 R1 with A1, ADR 0014 S5): the files that run as
// root or define how root code runs. Its hash covers the name, the mode and
// the SHA-256 of every file, and the component key signs the line
// "component-set <number> <sethash>".

const (
	// SetSignatureName is the signature of the set line, in the bundle beside
	// the set files. It is not a file of the set.
	SetSignatureName = "component-set.sig"
	// CatalogueName is the one set file name outside the pattern oarfish-*.
	CatalogueName = "catalogue.json"
	// MaxSetFiles is the most files a set may have (S5).
	MaxSetFiles = 16

	setNamePrefix = "oarfish-"
	maxSetName    = 64
	// maxSetNumber keeps the decimal form of a number short and exact.
	maxSetNumber = 1 << 40
)

// SetFile is one file of a component set.
type SetFile struct {
	Name   string
	Mode   uint32 // 0o644 or 0o755
	SHA256 string // 64 lowercase hexadecimal digits
}

// ValidSetName reports whether name may be a file of a component set: the
// name catalogue.json, or a plain file name of at most 64 characters from
// [0-9A-Za-z._-] that starts with "oarfish-" and has something after it. The
// release files oarfish and oarfish.service do not match.
func ValidSetName(name string) bool {
	if name == CatalogueName {
		return true
	}
	return len(name) > len(setNamePrefix) && len(name) <= maxSetName && strings.HasPrefix(name, setNamePrefix) && validFileName(name)
}

// SetHash is the set hash of R1: the SHA-256, as 64 lowercase hexadecimal
// digits, over the lines "<name> <mode> <sha256>\n" of every file, sorted by
// name (bytewise), with the mode as four octal digits (0644 or 0755). A set of
// zero or more than 16 files, a name twice, a name that is not a set name, a
// mode other than 0644 and 0755, or a digest that is not 64 lowercase
// hexadecimal digits has no hash (CodeManifestInvalid).
func SetHash(files []SetFile) (string, error) {
	if len(files) == 0 || len(files) > MaxSetFiles {
		return "", fail(CodeManifestInvalid, "a component set has no file or more than 16 files")
	}
	sorted := append([]SetFile(nil), files...)
	for i := 1; i < len(sorted); i++ { // at most 16 files: an insertion sort
		for j := i; j > 0 && sorted[j].Name < sorted[j-1].Name; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	h := sha256.New()
	for i, f := range sorted {
		if !ValidSetName(f.Name) || (i > 0 && sorted[i-1].Name == f.Name) {
			return "", fail(CodeManifestInvalid, "a component set has a name twice or a name that is not a set name")
		}
		mode := "0644"
		switch f.Mode {
		case 0o644:
		case 0o755:
			mode = "0755"
		default:
			return "", fail(CodeManifestInvalid, "a component set file has a mode other than 0644 and 0755")
		}
		if len(f.SHA256) != 64 || !isLowerHex(f.SHA256) {
			return "", fail(CodeManifestInvalid, "a component set file has no valid SHA-256")
		}
		h.Write([]byte(f.Name + " " + mode + " " + f.SHA256 + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SetLine is the exact bytes the component key signs: "component-set",
// the number in decimal, the set hash, separated by one space, ended by a line
// feed.
func SetLine(number int64, setHash string) []byte {
	return []byte("component-set " + decimal(number) + " " + setHash + "\n")
}

// decimal writes a non-negative number in decimal.
func decimal(n int64) string {
	if n <= 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// VerifySet checks the signature of a component set: number is at least 1 (0
// is a set that nobody signed, the dry run), the key that signed sigFile is in
// the list with the scope components and not revoked, and the signature
// verifies over SetLine(number, setHash). It returns the id of that key
// (lowercase, the convention of the manifest). RK4: an unsigned set or a
// signature of another key is CodeSignatureInvalid, a wrong scope
// CodeKeyScope, a revoked key CodeKeyRevoked.
func VerifySet(number int64, setHash string, sigFile []byte, keys *KeyList) (string, error) {
	if number < 1 || number > maxSetNumber || len(sigFile) == 0 {
		return "", fail(CodeSignatureInvalid, "the component set is not signed")
	}
	if len(setHash) != 64 || !isLowerHex(setHash) {
		return "", fail(CodeInternal, "no valid set hash")
	}
	k, err := keys.Lookup(sigFile, ScopeComponents)
	if err != nil {
		return "", err
	}
	payload, err := parseSignatureFile(sigFile)
	if err != nil {
		return "", err
	}
	if err := verifyPayload(SetLine(number, setHash), payload, k); err != nil {
		return "", err
	}
	return k.ID(), nil
}

// CheckSetNumber applies "no way back to an older set" (R1, RK10): a number
// below the highest accepted one is CodeComponentSetOld. The same number is
// allowed, so an unchanged set and the link back to known-good pass.
func CheckSetNumber(highest, number int64) error {
	if number < highest {
		return fail(CodeComponentSetOld, "the component set is older than the highest accepted one")
	}
	return nil
}
