package boardlist

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/platform/profiles"
	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

func published(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../release/boards/boards.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The list in the repository is what the owner signs: every profile in it must
// be one this program accepts, and it covers every built-in board.
func TestPublishedList(t *testing.T) {
	l, err := Parse(published(t))
	if err != nil || l.Skipped != 0 {
		t.Fatalf("parse: %v, %d skipped", err, l.Skipped)
	}
	reg, err := profiles.Load()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, p := range l.Profiles {
		have[p.ProfileID] = true
	}
	for _, p := range reg.All() {
		if p.Kind != profiles.KindGeneric && !have[p.ProfileID] {
			t.Errorf("%s is missing in release/boards/boards.json", p.ProfileID)
		}
	}
}

// edited is the published list after a change of its decoded form.
func edited(t *testing.T, change func(doc map[string]any, list []any)) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(published(t), &doc); err != nil {
		t.Fatal(err)
	}
	change(doc, doc["profiles"].([]any))
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseSkipsWhatNeedsANewerProgram(t *testing.T) {
	b := edited(t, func(_ map[string]any, list []any) {
		list[len(list)-1].(map[string]any)["something_new"] = true
	})
	l, err := Parse(b)
	if err != nil || l.Skipped != 1 {
		t.Fatalf("got %v, %+v", err, l)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, b := range map[string][]byte{
		"nothing":   nil,
		"not json":  []byte("x"),
		"trailing":  append(published(t), '{', '}'),
		"no number": edited(t, func(d map[string]any, _ []any) { delete(d, "list_number") }),
		"twice":     edited(t, func(d map[string]any, l []any) { d["profiles"] = append(l, l[0]) }),
		"unknown":   edited(t, func(d map[string]any, _ []any) { d["other"] = 1 }),
	} {
		if _, err := Parse(b); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInstallNeedsASignature(t *testing.T) {
	store, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := &Manager{Store: store}
	if _, err := m.Install(published(t), []byte("untrusted comment: x\n")); !errors.Is(err, ErrSignature) {
		t.Fatalf("got %v", err)
	}
	if m.Current() != nil {
		t.Fatal("an unsigned list is in use")
	}
}

// A throwaway key of this test signs as the owner does.
func TestInstall(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	id := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	b64 := base64.StdEncoding.EncodeToString
	key, err := trustkey.ParseLine(b64(append(append([]byte("Ed"), id...), pub...)))
	if err != nil {
		t.Fatal(err)
	}
	keys := &relverify.KeyList{Keys: []relverify.ListedKey{{ID: key.PrintedID(), Key: key, Scope: relverify.ScopeApps}}}
	sign := func(msg []byte) []byte {
		sig := ed25519.Sign(priv, msg)
		global := ed25519.Sign(priv, append(append([]byte(nil), sig...), "test"...))
		return []byte("untrusted comment: test\n" + b64(append(append([]byte("Ed"), id...), sig...)) + "\ntrusted comment: test\n" + b64(global) + "\n")
	}
	numbered := func(n int) ([]byte, []byte) {
		raw := edited(t, func(d map[string]any, _ []any) { d["list_number"] = n })
		return raw, sign(relverify.BoardListLine(int64(n), relverify.SumHex(raw)))
	}
	store, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := &Manager{Store: store, Keys: func() *relverify.KeyList { return keys }}

	two, twoSig := numbered(2)
	if ok, err := m.Install(two, twoSig); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := m.Install(two, twoSig); ok || err != nil {
		t.Fatal("the same list again:", ok, err)
	}
	one, oneSig := numbered(1)
	if _, err := m.Install(one, oneSig); !errors.Is(err, ErrOld) {
		t.Fatal("an older list:", err)
	}
	// A signature of an app list does not pass for a board list.
	three, _ := numbered(3)
	if _, err := m.Install(three, sign(relverify.AppListLine(3, relverify.SumHex(three)))); !errors.Is(err, ErrSignature) {
		t.Fatal("an app list signature:", err)
	}
	if l := m.Current(); l == nil || l.Number != 2 {
		t.Fatalf("in use: %+v", l)
	}
}
