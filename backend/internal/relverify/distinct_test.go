package relverify

import (
	"crypto/sha256"
	"testing"
)

// ADR 0013 R2, R8: a key list must not name one public key under two ids, or a
// revoked key could stand valid beside itself.
func TestKeyListRejectsOnePublicKeyUnderTwoIDs(t *testing.T) {
	rel := newTestKey(t, "release key")
	other := testKeyWithID(t, sha256.Sum256([]byte("relverify test key seed release key")), [8]byte{1, 2, 3, 4, 5, 6, 7, 8})
	if other.key.PrintedID() == rel.key.PrintedID() || !other.key.Public.Equal(rel.key.Public) {
		t.Fatal("the fixture is not one public key under two ids")
	}
	for _, second := range []listEntry{{other, ScopeRelease, "revoked"}, {other, ScopeComponents, "valid"}} {
		_, err := ParseKeyList(listJSON(1, 1, listEntry{rel, ScopeRelease, "valid"}, second))
		wantCode(t, err, CodeKeyListInvalid)
	}
}
