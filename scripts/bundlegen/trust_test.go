package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The release keys on the producer side, with throwaway keys made here from a
// label. None is a real key.

type tkey struct {
	priv ed25519.PrivateKey
	k    pubKey
}

func newTKey(label string) tkey {
	seed := sha256.Sum256([]byte("bundlegen test key " + label))
	priv := ed25519.NewKeyFromSeed(seed[:])
	payload := append(append([]byte("Ed"), seed[24:32]...), priv.Public().(ed25519.PublicKey)...)
	k, err := parseKeyLine(base64.StdEncoding.EncodeToString(payload))
	if err != nil {
		panic(err)
	}
	return tkey{priv: priv, k: k}
}

func (t tkey) sign(msg []byte) []byte {
	p := append(append([]byte("Ed"), t.k.rawID[:]...), ed25519.Sign(t.priv, msg)...)
	return []byte("untrusted comment: signature from minisign secret key\n" + base64.StdEncoding.EncodeToString(p) + "\n" +
		"trusted comment: test\n" + base64.StdEncoding.EncodeToString(make([]byte, 64)) + "\n")
}

type tentry struct {
	k             tkey
	scope, status string
}

func canonicalList(version int, entries ...tentry) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "{\n  \"schema_version\": 1,\n  \"list_version\": %d,\n  \"roots_version\": 1,\n  \"keys\": [\n", version)
	for i, e := range entries {
		sep := ","
		if i == len(entries)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "    {\"key_id\": %q, \"public_key\": %q, \"scope\": %q, \"status\": %q}%s\n", e.k.k.printedID(), e.k.k.line, e.scope, e.status, sep)
	}
	b.WriteString("  ]\n}\n")
	return []byte(b.String())
}

// trustFixture writes a roots file and a key directory signed by the given
// roots, and returns the paths.
type trustFixture struct {
	roots     []tkey
	release   tkey
	comp      tkey
	rootsFile string
	keysDir   string
}

func newTrustFixture(t *testing.T, signers ...int) trustFixture {
	t.Helper()
	f := trustFixture{roots: []tkey{newTKey("r1"), newTKey("r2"), newTKey("r3")}, release: newTKey("release"), comp: newTKey("component")}
	dir := t.TempDir()
	var rb strings.Builder
	rb.WriteString("oarfish-roots 1\nroots_version 1\nthreshold 2\n")
	for _, r := range f.roots {
		rb.WriteString("root " + r.k.printedID() + " " + r.k.line + "\n")
	}
	f.rootsFile = filepath.Join(dir, "roots.pub")
	must(t, os.WriteFile(f.rootsFile, []byte(rb.String()), 0o644))
	f.keysDir = filepath.Join(dir, "keys")
	must(t, os.Mkdir(f.keysDir, 0o755))
	f.writeList(t, canonicalList(1, tentry{f.release, scopeRelease, "valid"}, tentry{f.comp, scopeComponents, "valid"}), signers...)
	return f
}

func (f trustFixture) writeList(t *testing.T, list []byte, signers ...int) {
	t.Helper()
	old, _ := filepath.Glob(filepath.Join(f.keysDir, "*"))
	for _, p := range old {
		os.Remove(p)
	}
	must(t, os.WriteFile(filepath.Join(f.keysDir, keyListName), list, 0o644))
	for _, i := range signers {
		r := f.roots[i]
		must(t, os.WriteFile(filepath.Join(f.keysDir, keyListName+".sig."+r.k.printedID()), r.sign(list), 0o644))
	}
}

func TestRootsFileOfTheRepository(t *testing.T) {
	r, err := readRoots(filepath.Join("..", "..", "release", "oarfish-roots.pub"))
	if err != nil {
		t.Fatal(err)
	}
	if r.version != 1 || r.threshold != 2 || len(r.keys) != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestVerifyKeyList(t *testing.T) {
	f := newTrustFixture(t, 0, 2)
	r, err := readRoots(f.rootsFile)
	must(t, err)
	l, signers, err := verifyKeyList(f.keysDir, r)
	if err != nil || l.listVersion != 1 || len(signers) != 2 {
		t.Fatalf("%v %v %+v", err, signers, l)
	}
	if _, err := l.key(f.release.k.printedID(), scopeRelease); err != nil {
		t.Fatal(err)
	}
	for name, signers := range map[string][]int{"one root": {1}, "none": nil} {
		t.Run(name, func(t *testing.T) {
			g := newTrustFixture(t, signers...)
			if _, _, err := verifyKeyList(g.keysDir, r); err == nil || !strings.Contains(err.Error(), "different roots") {
				t.Fatalf("err %v", err)
			}
		})
	}
	t.Run("the same root twice under two names", func(t *testing.T) {
		g := newTrustFixture(t, 0)
		list, _ := os.ReadFile(filepath.Join(g.keysDir, keyListName))
		must(t, os.WriteFile(filepath.Join(g.keysDir, keyListName+".sig."+g.roots[1].k.printedID()), g.roots[0].sign(list), 0o644))
		if _, _, err := verifyKeyList(g.keysDir, r); err == nil || !strings.Contains(err.Error(), "does not name its key id") {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("a signature of a key that is no root", func(t *testing.T) {
		g := newTrustFixture(t, 0)
		list, _ := os.ReadFile(filepath.Join(g.keysDir, keyListName))
		x := newTKey("stranger")
		must(t, os.WriteFile(filepath.Join(g.keysDir, keyListName+".sig."+x.k.printedID()), x.sign(list), 0o644))
		if _, _, err := verifyKeyList(g.keysDir, r); err == nil {
			t.Fatal("accepted")
		}
	})
	t.Run("no list", func(t *testing.T) {
		if _, _, err := verifyKeyList(t.TempDir(), r); err != errNotFound {
			t.Fatalf("err %v", err)
		}
	})
}

func TestKeyListCanonicalLayout(t *testing.T) {
	rel, comp := newTKey("release"), newTKey("component")
	good := string(canonicalList(3, tentry{rel, scopeRelease, "valid"}, tentry{comp, scopeComponents, "revoked"}))
	if _, err := parseKeyList([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"aligned spaces":    strings.Replace(good, `"scope": "release",`, `"scope": "release",   `, 1),
		"no final newline":  strings.TrimSuffix(good, "\n"),
		"tabs":              strings.ReplaceAll(good, "  ", "\t"),
		"members reordered": strings.Replace(good, `"list_version": 3,`+"\n"+`  "roots_version": 1,`, `"roots_version": 1,`+"\n"+`  "list_version": 3,`, 1),
		"one line":          `{"schema_version":1,"list_version":3,"roots_version":1,"keys":[]}`,
		"unknown member":    strings.Replace(good, `"schema_version": 1,`, `"schema_version": 1, "x": 1,`, 1),
		"bad status":        strings.Replace(good, `"revoked"`, `"expired"`, 1),
		"key id of another": strings.Replace(good, rel.k.printedID(), comp.k.printedID(), 1),
	} {
		if _, err := parseKeyList([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// signedComponentsInput is componentsTestInput with its set signed by the
// fixture's component key with number n.
func signedComponentsInput(t *testing.T, f trustFixture, n int64, signer tkey) bundleInput {
	in := componentsTestInput()
	h, err := setHash(in.Components.Files)
	must(t, err)
	in.Components.SetNumber, in.Components.SetSig = n, signer.sign(setLine(n, h))
	in.Components.KeyID = strings.ToLower(signer.k.printedID())
	return in
}

func writeTrustRelease(t *testing.T, f trustFixture, in bundleInput) string {
	t.Helper()
	dir := packRelease(t, in, filesOf(in), nil)
	ents, _ := os.ReadDir(f.keysDir)
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(f.keysDir, e.Name()))
		must(t, os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644))
	}
	return dir
}

func TestCheckWithRoots(t *testing.T) {
	f := newTrustFixture(t, 0, 1)
	opts := checkOptions{Roots: f.rootsFile}
	t.Run("a signed set", func(t *testing.T) {
		must(t, checkReleaseWith(writeTrustRelease(t, f, signedComponentsInput(t, f, 3, f.comp)), opts))
	})
	t.Run("an unsigned set", func(t *testing.T) {
		dir := writeTrustRelease(t, f, componentsTestInput())
		wantRejected(t, checkReleaseWith(dir, opts), "not signed")
		must(t, checkReleaseWith(dir, checkOptions{Roots: f.rootsFile, AllowUnsignedSet: true}))
	})
	t.Run("signed by the release key", func(t *testing.T) {
		wantRejected(t, checkReleaseWith(writeTrustRelease(t, f, signedComponentsInput(t, f, 3, f.release)), opts), "scope")
	})
	t.Run("a revoked component key", func(t *testing.T) {
		g := newTrustFixture(t, 0, 1)
		g.writeList(t, canonicalList(2, tentry{g.release, scopeRelease, "valid"}, tentry{g.comp, scopeComponents, "revoked"}), 0, 1)
		wantRejected(t, checkReleaseWith(writeTrustRelease(t, g, signedComponentsInput(t, g, 3, g.comp)), checkOptions{Roots: g.rootsFile}), "revoked")
	})
	t.Run("a signature over another number", func(t *testing.T) {
		in := signedComponentsInput(t, f, 3, f.comp)
		h, _ := setHash(in.Components.Files)
		in.Components.SetSig = f.comp.sign(setLine(4, h))
		wantRejected(t, checkReleaseWith(writeTrustRelease(t, f, in), opts), "does not verify")
	})
	t.Run("no key list", func(t *testing.T) {
		dir := packRelease(t, componentsTestInput(), filesOf(componentsTestInput()), nil)
		wantRejected(t, checkReleaseWith(dir, opts), "has no release-keys.json")
	})
}

func TestFindSetSig(t *testing.T) {
	f := newTrustFixture(t, 0, 1)
	r, _ := readRoots(f.rootsFile)
	l, _, err := verifyKeyList(f.keysDir, r)
	must(t, err)
	h := strings.Repeat("a", 64)
	sets := t.TempDir()
	must(t, os.WriteFile(filepath.Join(sets, "1.sig"), f.comp.sign(setLine(1, strings.Repeat("b", 64))), 0o644))
	must(t, os.WriteFile(filepath.Join(sets, "2.sig"), f.release.sign(setLine(2, h)), 0o644))
	if _, _, _, err := findSetSig(sets, l, h); err != errNotFound {
		t.Fatalf("err %v", err)
	}
	must(t, os.WriteFile(filepath.Join(sets, "3.sig"), f.comp.sign(setLine(3, h)), 0o644))
	n, id, _, err := findSetSig(sets, l, h)
	if err != nil || n != 3 || id != strings.ToLower(f.comp.k.printedID()) {
		t.Fatalf("%d %s %v", n, id, err)
	}
	must(t, os.WriteFile(filepath.Join(sets, "03.sig"), []byte("x"), 0o644))
	if _, _, _, err := findSetSig(sets, l, h); err == nil || err == errNotFound {
		t.Fatalf("a badly named signature: %v", err)
	}
}

func TestSetHashOfADirectory(t *testing.T) {
	dir := t.TempDir()
	for n, b := range testSetData() {
		mode := os.FileMode(0o644)
		if n == helperName || n == brokerName {
			mode = 0o755
		}
		p := filepath.Join(dir, n)
		must(t, os.WriteFile(p, b, mode))
		must(t, os.Chmod(p, mode))
	}
	files, _, err := readSetDir(dir)
	must(t, err)
	h, err := setHash(files)
	must(t, err)
	want, _ := setHash(componentsTestInput().Components.Files)
	if h != want {
		t.Fatalf("the directory gives %s, the input %s", h, want)
	}
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("x"), 0o644))
	if _, _, err := readSetDir(dir); err == nil {
		t.Fatal("a file that is not a set file was read")
	}
}
