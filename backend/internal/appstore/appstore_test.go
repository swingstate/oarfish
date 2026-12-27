package appstore

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

type signer struct {
	priv ed25519.PrivateKey
	key  trustkey.Key
}

// newSigner is a throwaway key of this test.
func newSigner(t *testing.T) signer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	line := base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), 1, 2, 3, 4, 5, 6, 7, 8), pub...))
	k, err := trustkey.ParseLine(line)
	if err != nil {
		t.Fatal(err)
	}
	return signer{priv, k}
}

// sign writes a minisign legacy signature of msg.
func (s signer) sign(msg []byte) []byte {
	sig := ed25519.Sign(s.priv, msg)
	payload := append(append([]byte("Ed"), 1, 2, 3, 4, 5, 6, 7, 8), sig...)
	comment := "test"
	global := ed25519.Sign(s.priv, append(append([]byte(nil), sig...), comment...))
	b64 := base64.StdEncoding.EncodeToString
	return []byte("untrusted comment: test\n" + b64(payload) + "\ntrusted comment: " + comment + "\n" + b64(global) + "\n")
}

func (s signer) list(raw []byte, number int) []byte {
	return s.sign(relverify.AppListLine(int64(number), relverify.SumHex(raw)))
}

func list(number int, name string) []byte {
	return []byte(`{"schema_version":1,"list_number":` + strconv.Itoa(number) + `,"apps":[{"id":"a","name":"` + name + `","summary":{"de":"x","en":"x"},"website":"https://a.example","licence":"MIT","version":"1","image":"docker.io/library/a@sha256:` + strings.Repeat("0", 64) + `","port":80,"memory_mb":64,"architectures":["arm64"],"health":{"path":"/","seconds":60},"state":"offered"}]}`)
}

func TestAccept(t *testing.T) {
	s := newSigner(t)
	keys := &relverify.KeyList{Keys: []relverify.ListedKey{{ID: s.key.PrintedID(), Key: s.key, Scope: relverify.ScopeApps}}}
	store, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	floor := list(2, "Floor")
	number := func() int {
		c, err := Load(store, floor, keys)
		if err != nil {
			t.Fatal(err)
		}
		return c.List.Number
	}
	accept := func(raw []byte, n int) (bool, error) { return Accept(store, floor, raw, s.list(raw, n), keys) }
	if number() != 2 {
		t.Fatal("the floor is not used")
	}
	if ok, err := accept(floor, 2); ok || err != nil {
		t.Fatal("the list in use:", ok, err)
	}
	// The same bytes with the signature of an earlier list are still the list in use.
	if ok, err := Accept(store, floor, floor, s.list(list(1, "Old"), 1), keys); ok || err != nil {
		t.Fatal("the list in use without its own signature:", ok, err)
	}
	if ok, err := accept(list(3, "Three"), 3); !ok || err != nil || number() != 3 {
		t.Fatal("a newer list:", ok, err, number())
	}
	for name, c := range map[string]struct {
		raw  []byte
		sig  []byte
		want error
	}{
		"older":          {list(2, "Floor"), s.list(list(2, "Floor"), 2), ErrOld},
		"same number":    {list(3, "Other"), s.list(list(3, "Other"), 3), ErrConflict},
		"forged":         {list(4, "Four"), newSigner(t).list(list(4, "Four"), 4), ErrSignature},
		"changed after":  {list(4, "Changed"), s.list(list(4, "Four"), 4), ErrSignature},
		"other number":   {list(4, "Four"), s.list(list(4, "Four"), 9), ErrSignature},
		"damaged":        {[]byte("{"), s.list([]byte("{"), 4), ErrInvalid},
		"no signature":   {list(4, "Four"), nil, ErrSignature},
		"huge signature": {list(4, "Four"), make([]byte, maxSig+1), ErrSignature},
	} {
		if _, err := Accept(store, floor, c.raw, c.sig, keys); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if number() != 3 {
		t.Fatal("a refused list changed the store")
	}
	// A newer floor, as after an update of Oarfish, wins over the stored list.
	if c, _ := Load(store, list(5, "Five"), keys); c.List.Number != 5 || c.Stored {
		t.Error("the newer carried list is not used")
	}
	// A revoked key: back to the carried list.
	keys.Keys[0].Revoked = true
	if number() != 2 {
		t.Error("a list of a revoked key is used")
	}
}
