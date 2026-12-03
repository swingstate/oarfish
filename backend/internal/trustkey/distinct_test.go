package trustkey

import (
	"encoding/base64"
	"testing"
)

// underOtherID is the same public key in a key line with another key id: the id
// is free text of the line, so it says nothing about who holds the private key.
func underOtherID(t *testing.T, line string) (string, string) {
	t.Helper()
	payload, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		t.Fatal(err)
	}
	payload[2] ^= 0xff
	other := base64.StdEncoding.EncodeToString(payload)
	k, err := ParseLine(other)
	if err != nil {
		t.Fatal(err)
	}
	return k.PrintedID(), other
}

// ADR 0013 R2, R8: two roots are two private keys, not two key ids.
func TestRootsRejectOnePublicKeyUnderTwoIDs(t *testing.T) {
	_, lineA := testLine("a")
	_, lineB := testLine("b")
	otherID, otherLine := underOtherID(t, lineA)
	var keys []Key
	for _, l := range []string{lineA, otherLine, lineB} {
		k, err := ParseLine(l)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	if keys[0].ID() == keys[1].ID() {
		t.Fatal("the ids of the fixture do not differ")
	}
	if _, err := NewRoots(1, 2, keys); err == nil {
		t.Error("NewRoots took one public key as two roots")
	}
	file := rootsText("1", "2", "a", "b") + "root " + otherID + " " + otherLine + "\n"
	if _, err := ParseRoots([]byte(file)); err == nil {
		t.Error("ParseRoots took one public key as two roots")
	}
}
