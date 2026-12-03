package main

// The release keys of ADR 0013 on the producer side: the roots file, the key
// list (release-keys.json with one minisign legacy signature file per root),
// the set hash of a component set and the signed line "component-set <number>
// <sethash>". The device verifies the same with internal/relverify; this is a
// separate module, so the rules are written twice, and the producer test of
// relverify (TestProducerCompatibility) proves that the two agree. The tool
// is stricter than the device in one place: a key list must be in the
// canonical layout, because install.sh reads it line by line.
//
//	bundlegen sethash -dir DIR
//	bundlegen keys    -roots FILE -dir DIR [-key-for SIGFILE -scope S -out PUBFILE]
//	bundlegen setsig  -roots FILE -keys DIR -sets DIR -hash HEX

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	keyListName      = "release-keys.json"
	setSignatureName = "component-set.sig"
	catalogueName    = "catalogue.json"
	maxSetFiles      = 16
	maxKeyList       = 16 << 10
	scopeRelease     = "release"
	scopeComponents  = "components"
)

// errNotFound marks a missing list or signature: the release check turns it
// into the dry-run line, a tag build into a failure.
var errNotFound = errors.New("not found")

var (
	printedIDPattern = regexp.MustCompile(`^[0-9A-F]{16}$`)
	setNamePattern   = regexp.MustCompile(`^oarfish-[0-9A-Za-z._-]{1,56}$`)
	canonicalEntry   = regexp.MustCompile(`^    \{"key_id": "([0-9A-F]{16})", "public_key": "([A-Za-z0-9+/]{54}==|[A-Za-z0-9+/]{55}=|[A-Za-z0-9+/]{56})", "scope": "([a-z][a-z0-9_]{0,31})", "status": "(valid|revoked)"\},?$`)
)

// validSetName is relverify.ValidSetName.
func validSetName(n string) bool {
	return n == catalogueName || setNamePattern.MatchString(n)
}

// pubKey is a minisign public key: the 8 id bytes in file order and the key.
type pubKey struct {
	rawID [8]byte
	pub   ed25519.PublicKey
	line  string
}

// printedID is the id as minisign prints it: the bytes reversed, upper case.
func (k pubKey) printedID() string {
	var rev [8]byte
	for i, b := range k.rawID {
		rev[7-i] = b
	}
	return strings.ToUpper(hex.EncodeToString(rev[:]))
}

func parseKeyLine(line string) (pubKey, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(line)
	if err != nil || len(b) != 42 || string(b[:2]) != "Ed" {
		return pubKey{}, errors.New("not a minisign Ed25519 public key line")
	}
	var k pubKey
	copy(k.rawID[:], b[2:10])
	k.pub = ed25519.PublicKey(append([]byte(nil), b[10:]...))
	k.line = line
	return k, nil
}

// roots is the roots file of release/oarfish-roots.pub.
type roots struct {
	version, threshold int
	keys               []pubKey
}

func readRoots(path string) (roots, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return roots{}, err
	}
	return parseRoots(b)
}

// parseRoots is trustkey.ParseRoots.
func parseRoots(b []byte) (roots, error) {
	bad := fmt.Errorf("roots file: malformed")
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return roots{}, bad
	}
	lines := strings.Split(string(b[:len(b)-1]), "\n")
	if len(lines) < 5 || len(lines) > 11 || lines[0] != "oarfish-roots 1" {
		return roots{}, bad
	}
	var r roots
	if _, err := fmt.Sscanf(lines[1], "roots_version %d", &r.version); err != nil || lines[1] != "roots_version "+strconv.Itoa(r.version) || r.version < 1 {
		return roots{}, bad
	}
	if _, err := fmt.Sscanf(lines[2], "threshold %d", &r.threshold); err != nil || lines[2] != "threshold "+strconv.Itoa(r.threshold) {
		return roots{}, bad
	}
	// The public key bytes too, as in trustkey.NewRoots.
	seen, seenKey := map[string]bool{}, map[string]bool{}
	for _, l := range lines[3:] {
		f := strings.Split(l, " ")
		if len(f) != 3 || f[0] != "root" || !printedIDPattern.MatchString(f[1]) {
			return roots{}, bad
		}
		k, err := parseKeyLine(f[2])
		if err != nil || k.printedID() != f[1] || seen[f[1]] || seenKey[string(k.pub)] {
			return roots{}, bad
		}
		seen[f[1]], seenKey[string(k.pub)] = true, true
		r.keys = append(r.keys, k)
	}
	if r.threshold < 2 || r.threshold > len(r.keys) {
		return roots{}, bad
	}
	return r, nil
}

func (r roots) find(id string) (pubKey, bool) {
	for _, k := range r.keys {
		if k.printedID() == id {
			return k, true
		}
	}
	return pubKey{}, false
}

// sigPayload reads a minisign legacy signature file: four lines, line 2 is
// "Ed", the key id and the signature. It returns the printed key id and the
// signature.
func sigPayload(b []byte) (string, []byte, error) {
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "untrusted comment: ") || !strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", nil, errors.New("not a minisign signature file")
	}
	p, err := base64.StdEncoding.Strict().DecodeString(lines[1])
	if err != nil || len(p) != 74 {
		return "", nil, errors.New("not a minisign signature line")
	}
	if string(p[:2]) != "Ed" {
		return "", nil, errors.New("not a legacy (Ed) signature; sign with minisign -S -l")
	}
	k := pubKey{}
	copy(k.rawID[:], p[2:10])
	return k.printedID(), p[10:], nil
}

// listedKey is one entry of a key list.
type listedKey struct {
	id     string
	key    pubKey
	scope  string
	status string
}

// keyList is a parsed key list.
type keyList struct {
	listVersion, rootsVersion int
	keys                      []listedKey
}

type rawList struct {
	SchemaVersion *int       `json:"schema_version"`
	ListVersion   *int       `json:"list_version"`
	RootsVersion  *int       `json:"roots_version"`
	Keys          []rawEntry `json:"keys"`
}

type rawEntry struct {
	KeyID     *string `json:"key_id"`
	PublicKey *string `json:"public_key"`
	Scope     *string `json:"scope"`
	Status    *string `json:"status"`
}

// parseKeyList decodes the list strictly and requires the canonical layout of
// docs/RELEASING.md, which install.sh reads line by line:
//
//	{
//	  "schema_version": 1,
//	  "list_version": <n>,
//	  "roots_version": <n>,
//	  "keys": [
//	    {"key_id": "<ID>", "public_key": "<line>", "scope": "<scope>", "status": "<valid|revoked>"},
//	    ...
//	  ]
//	}
func parseKeyList(b []byte) (*keyList, error) {
	if len(b) == 0 || len(b) > maxKeyList {
		return nil, errors.New("key list: empty or larger than 16 KiB")
	}
	var raw rawList
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil || dec.More() {
		return nil, fmt.Errorf("key list: not one strict JSON object: %v", err)
	}
	if raw.SchemaVersion == nil || *raw.SchemaVersion != 1 || raw.ListVersion == nil || *raw.ListVersion < 1 ||
		raw.RootsVersion == nil || *raw.RootsVersion < 1 || len(raw.Keys) == 0 || len(raw.Keys) > 8 {
		return nil, errors.New("key list: schema_version 1, a positive list_version and roots_version, and one to eight keys are required")
	}
	l := &keyList{listVersion: *raw.ListVersion, rootsVersion: *raw.RootsVersion}
	want := []string{"{", "  \"schema_version\": 1,", fmt.Sprintf("  \"list_version\": %d,", l.listVersion),
		fmt.Sprintf("  \"roots_version\": %d,", l.rootsVersion), "  \"keys\": ["}
	seen, seenKey := map[string]bool{}, map[string]bool{}
	for i, e := range raw.Keys {
		if e.KeyID == nil || e.PublicKey == nil || e.Scope == nil || e.Status == nil {
			return nil, errors.New("key list: an entry lacks a member")
		}
		k, err := parseKeyLine(*e.PublicKey)
		if err != nil || k.printedID() != *e.KeyID || seen[*e.KeyID] || seenKey[string(k.pub)] {
			return nil, errors.New("key list: a key_id is not the printed id of its key, or appears twice")
		}
		seen[*e.KeyID], seenKey[string(k.pub)] = true, true
		sep := ","
		if i == len(raw.Keys)-1 {
			sep = ""
		}
		line := fmt.Sprintf("    {\"key_id\": %q, \"public_key\": %q, \"scope\": %q, \"status\": %q}%s", *e.KeyID, *e.PublicKey, *e.Scope, *e.Status, sep)
		if !canonicalEntry.MatchString(line) {
			return nil, errors.New("key list: an entry has a scope or status outside the rules")
		}
		want = append(want, line)
		l.keys = append(l.keys, listedKey{id: *e.KeyID, key: k, scope: *e.Scope, status: *e.Status})
	}
	want = append(want, "  ]", "}", "")
	if string(b) != strings.Join(want, "\n") {
		return nil, errors.New("key list: not in the canonical layout of docs/RELEASING.md (one entry per line, single spaces, a final line feed)")
	}
	return l, nil
}

// verifyKeyList reads DIR/release-keys.json and every DIR/release-keys.json.sig.<ID>
// and requires the threshold of different roots. errNotFound: no list.
func verifyKeyList(dir string, r roots) (*keyList, []string, error) {
	b, err := os.ReadFile(filepath.Join(dir, keyListName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, errNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	l, err := parseKeyList(b)
	if err != nil {
		return nil, nil, err
	}
	if l.rootsVersion != r.version {
		return nil, nil, fmt.Errorf("key list: roots_version %d, the roots file has %d", l.rootsVersion, r.version)
	}
	sigs, _ := filepath.Glob(filepath.Join(dir, keyListName+".sig.*"))
	sort.Strings(sigs)
	var signers []string
	seen := map[string]bool{}
	for _, p := range sigs {
		sb, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, err
		}
		id, sig, err := sigPayload(sb)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %v", filepath.Base(p), err)
		}
		if filepath.Base(p) != keyListName+".sig."+id {
			return nil, nil, fmt.Errorf("%s: the file name does not name its key id %s", filepath.Base(p), id)
		}
		k, ok := r.find(id)
		if !ok || !ed25519.Verify(k.pub, b, sig) {
			return nil, nil, fmt.Errorf("%s: not a valid signature of a root key", filepath.Base(p))
		}
		if !seen[id] {
			seen[id] = true
			signers = append(signers, id)
		}
	}
	if len(signers) < r.threshold {
		return nil, signers, fmt.Errorf("key list: signed by %d different roots, %d needed", len(signers), r.threshold)
	}
	return l, signers, nil
}

func (l *keyList) key(id, scope string) (pubKey, error) {
	for _, e := range l.keys {
		if e.id != id {
			continue
		}
		if e.scope != scope {
			return pubKey{}, fmt.Errorf("key %s has the scope %s, not %s", id, e.scope, scope)
		}
		if e.status != "valid" {
			return pubKey{}, fmt.Errorf("key %s is revoked", id)
		}
		return e.key, nil
	}
	return pubKey{}, fmt.Errorf("key %s is not in the key list", id)
}

// setFile is one file of a component set.
type setFile struct {
	name string
	mode int64
	sha  string
}

// setHash is relverify.SetHash: SHA-256 over the sorted lines
// "<name> <mode> <sha256>\n".
func setHash(files []setFile) (string, error) {
	if len(files) == 0 || len(files) > maxSetFiles {
		return "", fmt.Errorf("a component set has %d files, one to sixteen are allowed", len(files))
	}
	sorted := append([]setFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
	h := sha256.New()
	for i, f := range sorted {
		if !validSetName(f.name) || (i > 0 && sorted[i-1].name == f.name) {
			return "", fmt.Errorf("%q is not a set name or appears twice", f.name)
		}
		if f.mode != 0o644 && f.mode != 0o755 {
			return "", fmt.Errorf("%s has mode %04o; a set file is 0644 or 0755", f.name, f.mode)
		}
		fmt.Fprintf(h, "%s %04o %s\n", f.name, f.mode, f.sha)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func setLine(n int64, hash string) []byte {
	return []byte(fmt.Sprintf("component-set %d %s\n", n, hash))
}

// readSetDir reads the set files of a directory: every file whose name is a
// set name, with mode 0755 when the file is executable and 0644 otherwise.
func readSetDir(dir string) ([]setFile, map[string][]byte, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var files []setFile
	data := map[string][]byte{}
	for _, e := range ents {
		if !e.Type().IsRegular() || !validSetName(e.Name()) {
			return nil, nil, fmt.Errorf("%s: %s is not a set file (oarfish-* or catalogue.json, a regular file)", dir, e.Name())
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		fi, err := e.Info()
		if err != nil {
			return nil, nil, err
		}
		mode := int64(0o644)
		if fi.Mode().Perm()&0o111 != 0 {
			mode = 0o755
		}
		files = append(files, setFile{name: e.Name(), mode: mode, sha: sum(b)})
		data[e.Name()] = b
	}
	return files, data, nil
}

// findSetSig looks for <n>.sig in setsDir that verifies over the line of hash
// with a valid key of the scope components. errNotFound: none does.
func findSetSig(setsDir string, l *keyList, hash string) (int64, string, []byte, error) {
	paths, _ := filepath.Glob(filepath.Join(setsDir, "*.sig"))
	for _, p := range paths {
		n, err := strconv.ParseInt(strings.TrimSuffix(filepath.Base(p), ".sig"), 10, 64)
		if err != nil || n < 1 || filepath.Base(p) != strconv.FormatInt(n, 10)+".sig" {
			return 0, "", nil, fmt.Errorf("%s: a set signature is named <number>.sig", filepath.Base(p))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return 0, "", nil, err
		}
		id, sig, err := sigPayload(b)
		if err != nil {
			return 0, "", nil, fmt.Errorf("%s: %v", filepath.Base(p), err)
		}
		k, err := l.key(id, scopeComponents)
		if err != nil {
			continue
		}
		if ed25519.Verify(k.pub, setLine(n, hash), sig) {
			return n, strings.ToLower(id), b, nil
		}
	}
	return 0, "", nil, errNotFound
}

// ---- subcommands -------------------------------------------------------------

func runSetHash(args []string) error {
	fs := flag.NewFlagSet("sethash", flag.ExitOnError)
	dir := fs.String("dir", "", "directory that holds the files of the component set")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("sethash: -dir is required")
	}
	files, _, err := readSetDir(*dir)
	if err != nil {
		return err
	}
	h, err := setHash(files)
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	for _, f := range files {
		fmt.Fprintf(os.Stderr, "%s %04o %s\n", f.name, f.mode, f.sha)
	}
	fmt.Println(h)
	return nil
}

func runKeys(args []string) error {
	fs := flag.NewFlagSet("keys", flag.ExitOnError)
	rootsFile := fs.String("roots", "", "roots file (release/oarfish-roots.pub)")
	dir := fs.String("dir", "", "directory with release-keys.json and its signature files")
	keyFor := fs.String("key-for", "", "a minisign signature file: write the public key of its signer to -out")
	scope := fs.String("scope", scopeRelease, "with -key-for: the scope the signer must have")
	out := fs.String("out", "", "with -key-for: the public key file to write")
	fs.Parse(args)
	if *rootsFile == "" || *dir == "" {
		return errors.New("keys: -roots and -dir are required")
	}
	r, err := readRoots(*rootsFile)
	if err != nil {
		return err
	}
	l, signers, err := verifyKeyList(*dir, r)
	if errors.Is(err, errNotFound) {
		fmt.Println("keys: no key list in", *dir)
		os.Exit(3)
	}
	if err != nil {
		return err
	}
	fmt.Printf("keys: list_version %d, roots_version %d, signed by %s\n", l.listVersion, l.rootsVersion, strings.Join(signers, ", "))
	for _, e := range l.keys {
		fmt.Printf("keys: %s %s %s\n", e.id, e.scope, e.status)
	}
	if *keyFor != "" {
		b, err := os.ReadFile(*keyFor)
		if err != nil {
			return err
		}
		id, _, err := sigPayload(b)
		if err != nil {
			return err
		}
		k, err := l.key(id, *scope)
		if err != nil {
			return err
		}
		if *out == "" {
			return errors.New("keys: -key-for needs -out")
		}
		return os.WriteFile(*out, []byte("untrusted comment: minisign public key "+id+"\n"+k.line+"\n"), 0o644)
	}
	return nil
}

func runSetSig(args []string) error {
	fs := flag.NewFlagSet("setsig", flag.ExitOnError)
	rootsFile := fs.String("roots", "", "roots file (release/oarfish-roots.pub)")
	keysDir := fs.String("keys", "", "directory with release-keys.json and its signature files (release/keys)")
	setsDir := fs.String("sets", "", "directory with the set signatures <number>.sig (release/component-sets)")
	hash := fs.String("hash", "", "the set hash (bundlegen sethash)")
	fs.Parse(args)
	if *rootsFile == "" || *keysDir == "" || *setsDir == "" || len(*hash) != 64 {
		return errors.New("setsig: -roots, -keys, -sets and a 64-digit -hash are required")
	}
	r, err := readRoots(*rootsFile)
	if err != nil {
		return err
	}
	l, _, err := verifyKeyList(*keysDir, r)
	if errors.Is(err, errNotFound) {
		fmt.Println("setsig: no key list, so no set signature can be valid")
		os.Exit(3)
	}
	if err != nil {
		return err
	}
	n, id, _, err := findSetSig(*setsDir, l, *hash)
	if errors.Is(err, errNotFound) {
		fmt.Println("setsig: no set signature verifies over this set hash")
		os.Exit(3)
	}
	if err != nil {
		return err
	}
	fmt.Printf("%d %s\n", n, id)
	return nil
}
