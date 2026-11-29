package relverify

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The trust fixtures of ADR 0013: three throwaway roots with threshold two, a
// key list that names a release key and a component key, and the signature
// files of the roots. Every key is made here from a label; none is a real key.

func testRootKeys(t testing.TB) []testKey {
	return []testKey{newTestKey(t, "root 1"), newTestKey(t, "root 2"), newTestKey(t, "root 3")}
}

func testRoots(t testing.TB) trustkey.Roots {
	t.Helper()
	var keys []trustkey.Key
	for _, k := range testRootKeys(t) {
		keys = append(keys, k.key)
	}
	r, err := trustkey.NewRoots(1, 2, keys)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// keyLine is the base64 line of a public key, as the key list carries it.
func keyLine(k testKey) string {
	return strings.TrimSuffix(strings.SplitN(publicFile(k), "\n", 2)[1], "\n")
}

func publicFile(k testKey) string {
	payload := append(append([]byte("Ed"), k.id[:]...), k.key.Public...)
	return "untrusted comment: minisign public key " + k.key.PrintedID() + "\n" + b64(payload) + "\n"
}

type listEntry struct {
	key    testKey
	scope  string
	status string
}

// listJSON writes a key list in the canonical layout of RELEASING.md.
func listJSON(version, roots int, entries ...listEntry) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "{\n  \"schema_version\": 1,\n  \"list_version\": %d,\n  \"roots_version\": %d,\n  \"keys\": [\n", version, roots)
	for i, e := range entries {
		sep := ","
		if i == len(entries)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "    {\"key_id\": %q, \"public_key\": %q, \"scope\": %q, \"status\": %q}%s\n",
			e.key.key.PrintedID(), keyLine(e.key), e.scope, e.status, sep)
	}
	b.WriteString("  ]\n}\n")
	return []byte(b.String())
}

// signedBy returns the signature files of the given roots over data.
func signedBy(data []byte, roots ...testKey) [][]byte {
	var out [][]byte
	for _, r := range roots {
		out = append(out, r.sign(data))
	}
	return out
}

// testList is the verified list of a release key and a component key, signed
// by roots 1 and 2.
func testList(t testing.TB, release, comp testKey) *KeyList {
	t.Helper()
	data := listJSON(1, 1, listEntry{release, ScopeRelease, "valid"}, listEntry{comp, ScopeComponents, "valid"})
	rk := testRootKeys(t)
	l, err := VerifyKeyList(data, signedBy(data, rk[0], rk[1]), testRoots(t))
	if err != nil {
		t.Fatalf("VerifyKeyList: %v (%s)", err, detail(err))
	}
	return l
}

func rootChangeJSON(version, threshold int, keys ...testKey) []byte {
	var lines []string
	for _, k := range keys {
		lines = append(lines, keyLine(k))
	}
	b, _ := json.Marshal(map[string]any{"schema_version": 1, "roots_version": version, "threshold": threshold, "roots": lines})
	return b
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// parsedList is a list that names key with the scope release and is parsed,
// not verified: for a test that has the release key only.
func parsedList(t testing.TB, key trustkey.Key) *KeyList {
	t.Helper()
	data := fmt.Sprintf(`{"schema_version": 1, "list_version": 1, "roots_version": 1, "keys": [{"key_id": %q, "public_key": %q, "scope": "release", "status": "valid"}]}`,
		key.PrintedID(), b64(append(append([]byte("Ed"), rawID(key)...), key.Public...)))
	l, err := ParseKeyList([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// rawID is the id of key in file order.
func rawID(key trustkey.Key) []byte {
	b, _ := hex.DecodeString(key.ID())
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return b
}

func jsonOf(v any) ([]byte, error) { return json.Marshal(v) }
