package relverify

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The list of valid release keys and the change of the roots (ADR 0013 R2, R4,
// R5, R8). Both are signed by root keys in minisign legacy mode, each root in
// its own file; a file is valid when at least the threshold of different roots
// verify its exact bytes.

const (
	// KeyListName is the file name of the key list, in the repository
	// (release/keys/), in a release and in the helper's store.
	KeyListName = "release-keys.json"
	// SigSuffix joins a signed file and the printed id of the root that signed
	// it: release-keys.json.sig.<16 upper-case hexadecimal digits>.
	SigSuffix = ".sig."

	// ScopeRelease keys sign checksums.txt; ScopeComponents keys sign the line
	// of a component set.
	ScopeRelease    = "release"
	ScopeComponents = "components"

	// MaxKeyListFile is the limit of R2.
	MaxKeyListFile   = 16 << 10
	maxListedKeys    = 8
	maxRootChange    = 4 << 10
	maxScopeLen      = 32
	maxListedVersion = 1 << 31
)

// RootChangeName is the file name of the root change to version (R8):
// release-roots-<version>.json. A release carries the whole chain.
func RootChangeName(version int) string { return "release-roots-" + decimal(int64(version)) + ".json" }

// SigName is the name of the signature file of name by the root with the
// printed id.
func SigName(name, printedID string) string { return name + SigSuffix + printedID }

// ListedKey is one entry of a key list.
type ListedKey struct {
	// ID is the printed key id (16 upper-case hexadecimal digits).
	ID  string
	Key trustkey.Key
	// Scope is the scope as written; an entry whose scope this verifier does
	// not know is unusable, not an error (R2, A1).
	Scope   string
	Revoked bool
}

// KeyList is a parsed key list. Raw holds its exact bytes: the same version is
// accepted again only with the same bytes (R4).
type KeyList struct {
	ListVersion  int
	RootsVersion int
	Keys         []ListedKey
	Raw          []byte
}

// ParseKeyList decodes a key list strictly: at most 16 KiB, one JSON object
// with exactly the members schema_version (1), list_version and roots_version
// (positive integers) and keys (one to eight entries), each entry with exactly
// key_id, public_key, scope and status. An unknown member, a member twice, a
// member in another letter case, trailing data, a key_id that is not the
// printed id of its public_key, a key_id twice, a scope that is not a short
// lower-case word and a status other than valid or revoked fail. An unknown
// scope does not fail: that entry is unusable (Lookup).
//
// Every failure is CodeKeyListInvalid.
func ParseKeyList(data []byte) (*KeyList, error) {
	if len(data) == 0 || len(data) > MaxKeyListFile {
		return nil, fail(CodeKeyListInvalid, "the key list is empty or larger than the limit")
	}
	top, err := strictObject(data, true, "schema_version", "list_version", "roots_version", "keys")
	if err != nil {
		return nil, fail(CodeKeyListInvalid, "the key list is not one JSON object with exactly its members")
	}
	schema, ok1 := positive(top["schema_version"])
	lv, ok2 := positive(top["list_version"])
	rv, ok3 := positive(top["roots_version"])
	if !ok1 || !ok2 || !ok3 || schema != 1 {
		return nil, fail(CodeKeyListInvalid, "a version of the key list is not valid")
	}
	entries, err := strictArray(top["keys"])
	if err != nil || len(entries) == 0 || len(entries) > maxListedKeys {
		return nil, fail(CodeKeyListInvalid, "the key list does not hold one to eight keys")
	}
	l := &KeyList{ListVersion: lv, RootsVersion: rv, Raw: append([]byte(nil), data...)}
	seen, seenKey := map[string]bool{}, map[string]bool{}
	for _, raw := range entries {
		e, err := strictObject(raw, false, "key_id", "public_key", "scope", "status")
		if err != nil {
			return nil, fail(CodeKeyListInvalid, "a key entry is not an object with exactly its members")
		}
		var id, pub, scope, status string
		if !str(e["key_id"], &id) || !str(e["public_key"], &pub) || !str(e["scope"], &scope) || !str(e["status"], &status) {
			return nil, fail(CodeKeyListInvalid, "a member of a key entry is not a string")
		}
		k, err := trustkey.ParseLine(pub)
		if err != nil || len(pub) != trustkey.PayloadB64Len {
			return nil, fail(CodeKeyListInvalid, "a public key of the key list is not a minisign key line")
		}
		if id != k.PrintedID() {
			return nil, fail(CodeKeyListInvalid, "a key_id is not the printed id of its public key")
		}
		// The bytes too: a revoked key must not stand valid under another id.
		if seen[id] || seenKey[string(k.Public)] {
			return nil, fail(CodeKeyListInvalid, "the key list names a key twice")
		}
		seen[id], seenKey[string(k.Public)] = true, true
		if !scopeWord(scope) {
			return nil, fail(CodeKeyListInvalid, "a scope is not a lower-case word")
		}
		if status != "valid" && status != "revoked" {
			return nil, fail(CodeKeyListInvalid, "a status is neither valid nor revoked")
		}
		l.Keys = append(l.Keys, ListedKey{ID: id, Key: k, Scope: scope, Revoked: status == "revoked"})
	}
	return l, nil
}

// VerifyKeyList parses a key list and requires the signatures of at least the
// threshold of different roots of the given set, and its roots_version to be
// the version of that set. A signature of an unknown key or one that does not
// verify is ignored; two signatures of one root count once (R2, RK1).
func VerifyKeyList(data []byte, sigs [][]byte, roots trustkey.Roots) (*KeyList, error) {
	l, err := ParseKeyList(data)
	if err != nil {
		return nil, err
	}
	if l.RootsVersion != roots.Version {
		return nil, fail(CodeKeyListInvalid, "the key list is for other roots")
	}
	if !signedByThreshold(data, sigs, roots) {
		return nil, fail(CodeKeyListInvalid, "the key list is not signed by enough different roots")
	}
	return l, nil
}

// signedByThreshold counts the different roots whose signature verifies over
// msg.
func signedByThreshold(msg []byte, sigs [][]byte, roots trustkey.Roots) bool {
	signers := map[string]bool{}
	for _, s := range sigs {
		payload, err := parseSignatureFile(s)
		if err != nil {
			continue
		}
		k, ok := roots.Find(payloadKeyID(payload))
		if !ok || verifyPayload(msg, payload, k) != nil {
			continue
		}
		signers[k.ID()] = true
	}
	return roots.Threshold >= 2 && len(signers) >= roots.Threshold
}

// Lookup returns the key that signed sigFile, as the list allows it for
// scope: a key that is not in the list is CodeSignatureInvalid, a key with
// another scope (an unknown scope included) is CodeKeyScope, and a revoked key
// is CodeKeyRevoked (R5, RK3). The signature itself is checked by the caller
// with the key returned.
func (l *KeyList) Lookup(sigFile []byte, scope string) (trustkey.Key, error) {
	if l == nil {
		return trustkey.Key{}, fail(CodeKeyListInvalid, "there is no valid key list")
	}
	id, err := SignatureKeyID(sigFile)
	if err != nil {
		return trustkey.Key{}, err
	}
	return l.Key(id, scope)
}

// Key is Lookup for a key id that is already known (16 hexadecimal digits in
// either case), for example the one recorded at stage.
func (l *KeyList) Key(id, scope string) (trustkey.Key, error) {
	if l == nil {
		return trustkey.Key{}, fail(CodeKeyListInvalid, "there is no valid key list")
	}
	for _, e := range l.Keys {
		if !strings.EqualFold(e.ID, id) {
			continue
		}
		if e.Scope != scope {
			return trustkey.Key{}, fail(CodeKeyScope, "the key may not sign this")
		}
		if e.Revoked {
			return trustkey.Key{}, fail(CodeKeyRevoked, "the key is revoked")
		}
		return e.Key, nil
	}
	return trustkey.Key{}, fail(CodeSignatureInvalid, "the key is not in the key list")
}

// CompareKeyLists decides whether candidate replaces stored (R4): a higher
// list_version does (nil, true); the same version with the same bytes is no
// change (nil, false); the same version with other bytes is
// CodeKeyListConflict; a lower one is CodeKeyListOld. A nil stored list is
// replaced by any candidate.
func CompareKeyLists(stored, candidate *KeyList) (replace bool, err error) {
	if candidate == nil {
		return false, fail(CodeInternal, "no candidate key list")
	}
	switch {
	case stored == nil || candidate.ListVersion > stored.ListVersion:
		return true, nil
	case candidate.ListVersion < stored.ListVersion:
		return false, fail(CodeKeyListOld, "the key list is older than the one in use")
	case !bytes.Equal(candidate.Raw, stored.Raw):
		return false, fail(CodeKeyListConflict, "the key list has the version of the one in use and other bytes")
	}
	return false, nil
}

// ParseRootChange decodes a root change (R8, RootChangeName) strictly: one object with
// exactly schema_version (1), roots_version, threshold and roots (the key
// lines of two to eight different keys). Every failure is CodeKeyListInvalid.
func ParseRootChange(data []byte) (trustkey.Roots, error) {
	if len(data) == 0 || len(data) > maxRootChange {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the root change is empty or larger than the limit")
	}
	top, err := strictObject(data, true, "schema_version", "roots_version", "threshold", "roots")
	if err != nil {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the root change is not one JSON object with exactly its members")
	}
	schema, ok1 := positive(top["schema_version"])
	version, ok2 := positive(top["roots_version"])
	threshold, ok3 := positive(top["threshold"])
	if !ok1 || !ok2 || !ok3 || schema != 1 {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "a number of the root change is not valid")
	}
	lines, err := strictArray(top["roots"])
	if err != nil {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the roots of the root change are not an array")
	}
	var keys []trustkey.Key
	for _, raw := range lines {
		var line string
		if !str(raw, &line) || len(line) != trustkey.PayloadB64Len {
			return trustkey.Roots{}, fail(CodeKeyListInvalid, "a root of the root change is not a key line")
		}
		k, err := trustkey.ParseLine(line)
		if err != nil {
			return trustkey.Roots{}, fail(CodeKeyListInvalid, "a root of the root change is not a key line")
		}
		keys = append(keys, k)
	}
	r, err := trustkey.NewRoots(version, threshold, keys)
	if err != nil {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the roots of the root change are not a valid set")
	}
	return r, nil
}

// VerifyRootChange checks one step of the chain of R8 from current: the new
// set has the next version, the threshold of current's roots signed it and the
// threshold of its own roots signed it. A skipped version, too few old or too
// few new signatures are CodeKeyListInvalid (RK6).
func VerifyRootChange(current trustkey.Roots, data []byte, sigs [][]byte) (trustkey.Roots, error) {
	next, err := ParseRootChange(data)
	if err != nil {
		return trustkey.Roots{}, err
	}
	if next.Version != current.Version+1 {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the root change does not follow the roots in use")
	}
	if !signedByThreshold(data, sigs, current) {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the root change is not signed by enough of the roots in use")
	}
	if !signedByThreshold(data, sigs, next) {
		return trustkey.Roots{}, fail(CodeKeyListInvalid, "the root change is not signed by enough of its own roots")
	}
	return next, nil
}

// ---- strict JSON -------------------------------------------------------------

// strictObject reads one JSON object whose member names are exactly fields,
// each once and in that letter case. top additionally refuses anything after
// the object.
func strictObject(data []byte, top bool, fields ...string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errStrict
	}
	known := map[string]bool{}
	for _, f := range fields {
		known[f] = true
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok || !known[key] {
			return nil, errStrict
		}
		if _, dup := m[key]; dup {
			return nil, errStrict
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, errStrict
		}
		m[key] = v
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errStrict
	}
	if top {
		if _, err := dec.Token(); err != io.EOF {
			return nil, errStrict
		}
	}
	if len(m) != len(fields) {
		return nil, errStrict
	}
	return m, nil
}

// strictArray reads one JSON array into its raw elements.
func strictArray(data []byte) ([]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('[') {
		return nil, errStrict
	}
	var out []json.RawMessage
	for dec.More() {
		if len(out) >= 64 {
			return nil, errStrict
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, errStrict
		}
		out = append(out, v)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim(']') {
		return nil, errStrict
	}
	return out, nil
}

// errStrict is the one failure of the strict reader; callers map it to a code.
const errStrict = limitError("strict JSON")

// positive reads a JSON integer from 1 to 2^31 written as plain digits (no
// sign, fraction, exponent or leading zero).
func positive(raw json.RawMessage) (int, bool) {
	s := string(raw)
	if s == "" || len(s) > 10 || s[0] == '0' {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, n >= 1 && n <= maxListedVersion
}

// str reads a JSON string (not null).
func str(raw json.RawMessage, out *string) bool {
	if len(raw) == 0 || raw[0] != '"' {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

func scopeWord(s string) bool {
	if s == "" || len(s) > maxScopeLen || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}
