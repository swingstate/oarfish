package keystore

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// signer is a throwaway key of this test.
type signer struct {
	priv ed25519.PrivateKey
	id   byte
	key  trustkey.Key
	line string
}

func newSigner(t *testing.T, id byte) signer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	line := base64.StdEncoding.EncodeToString(append([]byte{'E', 'd', id, id, id, id, id, id, id, id}, pub...))
	k, err := trustkey.ParseLine(line)
	if err != nil {
		t.Fatal(err)
	}
	return signer{priv, id, k, line}
}

func (s signer) sign(msg []byte) []byte {
	sig := ed25519.Sign(s.priv, msg)
	p := append([]byte{'E', 'd', s.id, s.id, s.id, s.id, s.id, s.id, s.id, s.id}, sig...)
	global := ed25519.Sign(s.priv, append(append([]byte(nil), sig...), "t"...))
	b := base64.StdEncoding.EncodeToString
	return []byte("untrusted comment: t\n" + b(p) + "\ntrusted comment: t\n" + b(global) + "\n")
}

func listData(version int, k signer) []byte {
	return []byte(fmt.Sprintf(`{"schema_version":1,"list_version":%d,"roots_version":1,"keys":[{"key_id":"%s","public_key":"%s","scope":"apps","status":"valid"}]}`,
		version, k.key.PrintedID(), k.line))
}

func TestList(t *testing.T) {
	a, b, key := newSigner(t, 1), newSigner(t, 2), newSigner(t, 3)
	roots, err := trustkey.NewRoots(1, 2, []trustkey.Key{a.key, b.key})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	put := func(version int, signers ...signer) {
		d := filepath.Join(dir, keysDir, fmt.Sprintf("%s%d", listPrefix, version))
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		data := listData(version, key)
		os.WriteFile(filepath.Join(d, relverify.KeyListName), data, 0o600)
		for _, s := range signers {
			os.WriteFile(filepath.Join(d, relverify.SigName(relverify.KeyListName, s.key.PrintedID())), s.sign(data), 0o600)
		}
	}
	floor := listData(1, key)
	floorSigs := [][]byte{a.sign(floor), b.sign(floor)}
	store, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	version := func() int {
		l := List(store, roots, floor, floorSigs)
		if l == nil {
			return 0
		}
		return l.ListVersion
	}
	if version() != 1 {
		t.Fatal("the floor:", version())
	}
	put(2, a, b)
	put(3, a) // one root is not enough
	if version() != 2 {
		t.Error("the stored list:", version())
	}
	if l := List(nil, roots, floor, floorSigs); l == nil || l.ListVersion != 1 {
		t.Error("without a store")
	}
}

// The helper writes the store and this package reads it.
func TestLayoutIsTheHelpers(t *testing.T) {
	src, err := os.ReadFile("../../cmd/oarfish-update-helper/trust.go")
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"keysDir": keysDir, "listDirPrefix": listPrefix, "rootsDirPrefix": rootsPrefix} {
		found := false
		for _, line := range strings.Split(string(src), "\n") {
			f := strings.Fields(line)
			found = found || len(f) == 3 && f[0] == name && f[1] == "=" && f[2] == `"`+value+`"`
		}
		if !found {
			t.Errorf("the helper's %s is not %q", name, value)
		}
	}
}
