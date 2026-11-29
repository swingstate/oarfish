package updater

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The trust fixture of ADR 0013 for the service's tests: three throwaway roots
// (threshold two) and a key list (version 1) that names the release key of
// the test, signed by roots 1 and 2, as the embedded floor. No key is real.

type testTrust struct {
	rootKeys []testKey
	roots    trustkey.Roots
	list     []byte
	sigs     [][]byte
}

func newTestTrust(t testing.TB, release testKey) testTrust {
	t.Helper()
	tt := testTrust{rootKeys: []testKey{newTestKey(t, "root 1"), newTestKey(t, "root 2"), newTestKey(t, "root 3")}}
	var keys []trustkey.Key
	for _, k := range tt.rootKeys {
		keys = append(keys, k.key)
	}
	r, err := trustkey.NewRoots(1, 2, keys)
	if err != nil {
		t.Fatal(err)
	}
	tt.roots = r
	tt.list = listJSON(1, listEntry{release, relverify.ScopeRelease, "valid"})
	tt.sigs = [][]byte{tt.rootKeys[0].sign(tt.list), tt.rootKeys[1].sign(tt.list)}
	return tt
}

// files returns a list and the signature files of the given roots, by name.
func (tt testTrust) files(data []byte, roots ...int) map[string][]byte {
	out := map[string][]byte{relverify.KeyListName: data}
	for _, i := range roots {
		k := tt.rootKeys[i]
		out[relverify.SigName(relverify.KeyListName, k.key.PrintedID())] = k.sign(data)
	}
	return out
}

type listEntry struct {
	key    testKey
	scope  string
	status string
}

func listJSON(version int, entries ...listEntry) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "{\n  \"schema_version\": 1,\n  \"list_version\": %d,\n  \"roots_version\": 1,\n  \"keys\": [\n", version)
	for i, e := range entries {
		sep := ","
		if i == len(entries)-1 {
			sep = ""
		}
		line := base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), e.key.id[:]...), e.key.key.Public...))
		fmt.Fprintf(&b, "    {\"key_id\": %q, \"public_key\": %q, \"scope\": %q, \"status\": %q}%s\n", e.key.key.PrintedID(), line, e.scope, e.status, sep)
	}
	b.WriteString("  ]\n}\n")
	return []byte(b.String())
}
