package main

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The trust fixture of ADR 0013 for the helper's tests: three throwaway roots
// (threshold two), a component key, and a key list (list version 1) that names
// the release key of the test and the component key, signed by roots 1 and 2.
// The handler embeds it as its floor, as a production helper embeds the list
// of trustkey/floor. Every key is made here from a label; none is real.

type testTrust struct {
	rootKeys []testKey
	roots    trustkey.Roots
	comp     testKey
	list     []byte
	sigs     [][]byte
}

const otherRootsVersion = 7

func newTestTrust(t testing.TB, release testKey) testTrust {
	t.Helper()
	tt := testTrust{
		rootKeys: []testKey{newTestKey(t, "root 1"), newTestKey(t, "root 2"), newTestKey(t, "root 3")},
		comp:     newTestKey(t, "component key"),
	}
	var keys []trustkey.Key
	for _, k := range tt.rootKeys {
		keys = append(keys, k.key)
	}
	roots, err := trustkey.NewRoots(1, 2, keys)
	if err != nil {
		t.Fatal(err)
	}
	tt.roots = roots
	tt.list = listJSON(1, 1, listEntry{release, relverify.ScopeRelease, "valid"}, listEntry{tt.comp, relverify.ScopeComponents, "valid"})
	tt.sigs = tt.signedBy(tt.list, 0, 1)
	return tt
}

// signedBy returns the signature files of the roots with the given indexes.
func (tt testTrust) signedBy(data []byte, roots ...int) [][]byte {
	var out [][]byte
	for _, i := range roots {
		out = append(out, tt.rootKeys[i].sign(data))
	}
	return out
}

// install makes h trust tt: its roots and its list as the embedded floor.
func (tt testTrust) install(h *handler) {
	h.roots, h.floorList, h.floorSigs = tt.roots, tt.list, tt.sigs
}

func keyLine(k testKey) string {
	return base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), k.id[:]...), k.key.Public...))
}

type listEntry struct {
	key    testKey
	scope  string
	status string
}

// listJSON writes a key list in the canonical layout of docs/RELEASING.md.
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
