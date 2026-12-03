// Package trustkey holds the root public keys that the update helper and the
// service trust (ADR 0013 R1, R6), the key list they embed as their floor (R4),
// and the parser of the minisign public key format.
//
// The roots file is a copy of release/oarfish-roots.pub inside this package,
// because go:embed cannot reach outside the module directory. The CI script
// scripts/check-helper-key.sh requires the copy to equal the original, like
// scripts/check-installer-key.sh does for install.sh. No key is read from the
// file system at run time: an on-disk root would be a mutable trust root.
//
// Since TR1a no release key is embedded (ADR 0013 R7): the release key and
// the component key come from the signed key list, which the roots verify
// (internal/relverify). The package only reads public keys. It verifies no
// signature and holds no secret.
package trustkey

import (
	"crypto/ed25519"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"strconv"
	"strings"
)

//go:embed oarfish-roots.pub
var rootsFile []byte

// floorDir is the key list of ADR 0013 R4 that the binary embeds: the files
// release-keys.json and release-keys.json.sig.<root key id>. It is renewed
// only with a change of the component set. In TR1a it holds no list.
//
//go:embed all:floor
var floorDir embed.FS

const (
	commentPrefix = "untrusted comment: "
	algorithm     = "Ed"
	keyIDLen      = 8
	payloadLen    = len(algorithm) + keyIDLen + ed25519.PublicKeySize
	// PayloadB64Len is the length of the base64 line of a public key.
	PayloadB64Len = 56
	maxFileLen    = 512

	rootsHeader   = "oarfish-roots 1"
	maxRootsFile  = 2048
	maxRoots      = 8
	minThreshold  = 2
	floorListName = "release-keys.json"
	floorSigName  = "release-keys.json.sig."
	maxFloorFile  = 64 << 10
)

// Key is a parsed minisign public key (legacy mode, algorithm "Ed").
type Key struct {
	// rawID is the key id in file order: the 8 bytes after the algorithm.
	rawID  [keyIDLen]byte
	Public ed25519.PublicKey
}

// ID returns the key id as 16 lowercase hexadecimal digits, in the convention
// of the manifest field components.key_id and of `bundlegen check
// -expect-key-id`: the digits minisign prints in the comment line of the key
// file (there in upper case), which are the 8 id bytes in reverse file order.
// For the root key root-1 the file holds 1aea1a5cdb2ed910 and ID returns
// 10d92edb5c1aea1a.
func (k Key) ID() string {
	var rev [keyIDLen]byte
	for i, b := range k.rawID {
		rev[keyIDLen-1-i] = b
	}
	return hex.EncodeToString(rev[:])
}

// PrintedID is ID in upper case: the form minisign prints, which the key
// list, the roots file and the names of signature files use.
func (k Key) PrintedID() string { return strings.ToUpper(k.ID()) }

// Parse reads a minisign public key file: the line "untrusted comment: ...",
// then one base64 line holding "Ed", the 8-byte key id and the 32-byte
// Ed25519 key. The comment is not trusted and not interpreted. Prehashed or
// unknown algorithms, other lengths and extra lines are refused.
func Parse(file []byte) (Key, error) {
	if len(file) == 0 || len(file) > maxFileLen {
		return Key{}, errors.New("trustkey: key file has an unexpected size")
	}
	lines := strings.Split(strings.TrimSuffix(string(file), "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], commentPrefix) {
		return Key{}, errors.New("trustkey: key file is not a two-line minisign public key")
	}
	return ParseLine(lines[1])
}

// ParseLine reads the base64 line of a minisign public key, as the key list
// and the roots file carry it.
func ParseLine(line string) (Key, error) {
	payload, err := base64.StdEncoding.Strict().DecodeString(line)
	if err != nil || len(payload) != payloadLen {
		return Key{}, errors.New("trustkey: key line is not a 42-byte minisign payload")
	}
	if string(payload[:len(algorithm)]) != algorithm {
		return Key{}, errors.New("trustkey: key algorithm is not Ed")
	}
	var k Key
	copy(k.rawID[:], payload[len(algorithm):])
	k.Public = ed25519.PublicKey(append([]byte(nil), payload[len(algorithm)+keyIDLen:]...))
	return k, nil
}

// Roots is a set of root keys with its version and threshold (ADR 0013 R1,
// R8): a key list is valid when Threshold different keys of the set signed it.
type Roots struct {
	Version   int
	Threshold int
	Keys      []Key
}

// Find returns the root with the printed or lowercase key id.
func (r Roots) Find(id string) (Key, bool) {
	for _, k := range r.Keys {
		if strings.EqualFold(k.ID(), id) {
			return k, true
		}
	}
	return Key{}, false
}

// NewRoots checks a set of roots: a version of at least 1, two to eight
// different keys and a threshold of at least two and at most the number of
// keys.
func NewRoots(version, threshold int, keys []Key) (Roots, error) {
	if version < 1 {
		return Roots{}, errors.New("trustkey: roots_version is not a positive integer")
	}
	if len(keys) < minThreshold || len(keys) > maxRoots {
		return Roots{}, errors.New("trustkey: the number of roots is not between two and eight")
	}
	if threshold < minThreshold || threshold > len(keys) {
		return Roots{}, errors.New("trustkey: the threshold is not between two and the number of roots")
	}
	// The key id is free text inside the key line, so the public key bytes are
	// compared as well: one private key must never count as two roots.
	seen, seenKey := map[string]bool{}, map[string]bool{}
	for _, k := range keys {
		if len(k.Public) != ed25519.PublicKeySize || seen[k.ID()] || seenKey[string(k.Public)] {
			return Roots{}, errors.New("trustkey: a root is missing or appears twice")
		}
		seen[k.ID()], seenKey[string(k.Public)] = true, true
	}
	return Roots{Version: version, Threshold: threshold, Keys: append([]Key(nil), keys...)}, nil
}

// EmbeddedRoots parses the embedded copy of release/oarfish-roots.pub.
func EmbeddedRoots() (Roots, error) { return ParseRoots(rootsFile) }

// ParseRoots reads the roots file. The format is strict, one item per line,
// each line ended by a line feed, nothing else:
//
//	oarfish-roots 1
//	roots_version <n>
//	threshold <t>
//	root <16 upper-case hexadecimal digits> <base64 key line>   (two to eight lines)
//
// The id of each root line must be the id inside its key, so a person who
// compares the ids of the file with an independent copy compares the keys.
func ParseRoots(file []byte) (Roots, error) {
	bad := errors.New("trustkey: the roots file is malformed")
	if len(file) == 0 || len(file) > maxRootsFile || file[len(file)-1] != '\n' {
		return Roots{}, bad
	}
	lines := strings.Split(string(file[:len(file)-1]), "\n")
	if len(lines) < 3+minThreshold || len(lines) > 3+maxRoots || lines[0] != rootsHeader {
		return Roots{}, bad
	}
	version, ok := numberAfter(lines[1], "roots_version ")
	if !ok {
		return Roots{}, bad
	}
	threshold, ok := numberAfter(lines[2], "threshold ")
	if !ok {
		return Roots{}, bad
	}
	var keys []Key
	for _, l := range lines[3:] {
		f := strings.Split(l, " ")
		if len(f) != 3 || f[0] != "root" || len(f[1]) != 16 || strings.ToUpper(f[1]) != f[1] || len(f[2]) != PayloadB64Len {
			return Roots{}, bad
		}
		k, err := ParseLine(f[2])
		if err != nil || k.PrintedID() != f[1] {
			return Roots{}, bad
		}
		keys = append(keys, k)
	}
	return NewRoots(version, threshold, keys)
}

// numberAfter reads a positive decimal integer without a sign or leading zero
// after prefix.
func numberAfter(line, prefix string) (int, bool) {
	s, ok := strings.CutPrefix(line, prefix)
	if !ok || s == "" || len(s) > 6 || s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// Floor returns the embedded key list and its signature files by root key id
// (printed form). ok is false when the binary embeds no list (TR1a). The bytes
// are not verified here: the caller verifies them against the roots like any
// other list (relverify.VerifyKeyList).
func Floor() (list []byte, sigs map[string][]byte, ok bool) {
	return floorFrom(floorDir)
}

func floorFrom(fsys fs.FS) ([]byte, map[string][]byte, bool) {
	entries, err := fs.ReadDir(fsys, "floor")
	if err != nil {
		return nil, nil, false
	}
	var list []byte
	sigs := map[string][]byte{}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() {
			continue
		}
		b, err := fs.ReadFile(fsys, "floor/"+name)
		if err != nil || len(b) > maxFloorFile {
			return nil, nil, false
		}
		switch {
		case name == floorListName:
			list = b
		case strings.HasPrefix(name, floorSigName):
			sigs[strings.TrimPrefix(name, floorSigName)] = b
		}
	}
	if list == nil {
		return nil, nil, false
	}
	return list, sigs, true
}
