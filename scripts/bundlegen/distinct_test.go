package main

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// underOtherID is the same public key in a key line with another key id.
func underOtherID(t *testing.T, k tkey) tkey {
	t.Helper()
	payload := append(append([]byte("Ed"), k.k.rawID[:]...), k.k.pub...)
	payload[2] ^= 0xff
	other, err := parseKeyLine(base64.StdEncoding.EncodeToString(payload))
	must(t, err)
	if other.printedID() == k.k.printedID() {
		t.Fatal("the ids of the fixture do not differ")
	}
	return tkey{priv: k.priv, k: other}
}

func TestOnePublicKeyUnderTwoIDsIsRefused(t *testing.T) {
	rel := newTKey("release")
	list := canonicalList(1, tentry{rel, scopeRelease, "valid"}, tentry{underOtherID(t, rel), scopeRelease, "revoked"})
	if _, err := parseKeyList(list); err == nil || !strings.Contains(err.Error(), "appears twice") {
		t.Errorf("key list: err %v", err)
	}

	f := newTrustFixture(t, 0, 1)
	b, err := os.ReadFile(f.rootsFile)
	must(t, err)
	_, err = parseRoots(b)
	must(t, err)
	twin := underOtherID(t, f.roots[0])
	if _, err := parseRoots(append(b, []byte("root "+twin.k.printedID()+" "+twin.k.line+"\n")...)); err == nil {
		t.Error("roots: one public key was taken as two roots")
	}
}
