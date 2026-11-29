package relverify

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The failure matrix of ADR 0013 for the shared verification package. Every
// key is a throwaway key of trust_helpers_test.go.

func TestKeyListValid(t *testing.T) {
	rk := testRootKeys(t)
	rel, comp := newTestKey(t, "release key"), newTestKey(t, "component key")
	data := listJSON(7, 1, listEntry{rel, ScopeRelease, "valid"}, listEntry{comp, ScopeComponents, "valid"})
	for _, pair := range [][]testKey{{rk[0], rk[1]}, {rk[1], rk[2]}, {rk[0], rk[2]}, {rk[0], rk[1], rk[2]}} {
		l, err := VerifyKeyList(data, signedBy(data, pair...), testRoots(t))
		if err != nil {
			t.Fatalf("%v (%s)", err, detail(err))
		}
		if l.ListVersion != 7 || l.RootsVersion != 1 || len(l.Keys) != 2 || !bytes.Equal(l.Raw, data) {
			t.Fatalf("%+v", l)
		}
	}
}

// RK1: one root signature, the same root twice, a root of another set, a
// signature over other bytes, and a signature of a key that is no root.
func TestKeyListNeedsTwoDifferentRoots(t *testing.T) {
	rk := testRootKeys(t)
	rel := newTestKey(t, "release key")
	data := listJSON(1, 1, listEntry{rel, ScopeRelease, "valid"})
	other := listJSON(2, 1, listEntry{rel, ScopeRelease, "valid"})
	stranger := newTestKey(t, "not a root")
	cases := map[string][][]byte{
		"no signature":          nil,
		"one root":              signedBy(data, rk[0]),
		"the same root twice":   signedBy(data, rk[1], rk[1]),
		"one root and a key":    signedBy(data, rk[0], stranger),
		"over other bytes":      append(signedBy(data, rk[0]), rk[1].sign(other)),
		"a malformed signature": append(signedBy(data, rk[0]), []byte("not a signature\n")),
		"prehashed":             append(signedBy(data, rk[0]), sigFile(rk[1].payload("ED", data), "x")),
	}
	for name, sigs := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := VerifyKeyList(data, sigs, testRoots(t))
			wantCode(t, err, CodeKeyListInvalid)
		})
	}
	t.Run("roots of another version", func(t *testing.T) {
		r := testRoots(t)
		r.Version = 2
		_, err := VerifyKeyList(data, signedBy(data, rk[0], rk[1]), r)
		wantCode(t, err, CodeKeyListInvalid)
	})
}

func TestParseKeyListStrict(t *testing.T) {
	rel, comp := newTestKey(t, "release key"), newTestKey(t, "component key")
	good := string(listJSON(3, 1, listEntry{rel, ScopeRelease, "valid"}, listEntry{comp, ScopeComponents, "revoked"}))
	if _, err := ParseKeyList([]byte(good)); err != nil {
		t.Fatal(err)
	}
	relID := rel.key.PrintedID()
	var nine []listEntry
	for i := 0; i < 9; i++ {
		nine = append(nine, listEntry{newTestKey(t, "k"+strings.Repeat("x", i)), ScopeRelease, "valid"})
	}
	cases := map[string]string{
		"empty":                   "",
		"not json":                "release keys",
		"array":                   "[]",
		"unknown member":          strings.Replace(good, `"list_version"`, `"expires": 1, "list_version"`, 1),
		"member twice":            strings.Replace(good, `"list_version": 3,`, `"list_version": 3, "list_version": 4,`, 1),
		"member in upper case":    strings.Replace(good, `"list_version"`, `"List_version"`, 1),
		"member missing":          strings.Replace(good, `"roots_version": 1,`, ``, 1),
		"trailing data":           good + "{}",
		"schema 2":                strings.Replace(good, `"schema_version": 1`, `"schema_version": 2`, 1),
		"list version 0":          strings.Replace(good, `"list_version": 3`, `"list_version": 0`, 1),
		"list version negative":   strings.Replace(good, `"list_version": 3`, `"list_version": -3`, 1),
		"list version fraction":   strings.Replace(good, `"list_version": 3`, `"list_version": 3.0`, 1),
		"list version exponent":   strings.Replace(good, `"list_version": 3`, `"list_version": 3e2`, 1),
		"list version string":     strings.Replace(good, `"list_version": 3`, `"list_version": "3"`, 1),
		"list version huge":       strings.Replace(good, `"list_version": 3`, `"list_version": 99999999999`, 1),
		"roots version 0":         strings.Replace(good, `"roots_version": 1`, `"roots_version": 0`, 1),
		"no keys":                 string(listJSON(1, 1)),
		"keys not an array":       strings.Replace(good, `"keys": [`, `"keys": {"a": [`, 1),
		"nine keys":               string(listJSON(1, 1, nine...)),
		"entry member unknown":    strings.Replace(good, `"status": "valid"`, `"status": "valid", "note": "x"`, 1),
		"entry member missing":    strings.Replace(good, `, "status": "valid"`, ``, 1),
		"entry member case":       strings.Replace(good, `"scope": "release"`, `"Scope": "release"`, 1),
		"key id lower case":       strings.Replace(good, relID, strings.ToLower(relID), 1),
		"key id of another key":   strings.Replace(good, relID, comp.key.PrintedID(), 1),
		"key twice":               string(listJSON(1, 1, listEntry{rel, ScopeRelease, "valid"}, listEntry{rel, ScopeComponents, "valid"})),
		"public key not a key":    strings.Replace(good, keyLine(rel), strings.Repeat("A", 56), 1),
		"public key null":         strings.Replace(good, `"`+keyLine(rel)+`"`, `null`, 1),
		"scope empty":             strings.Replace(good, `"scope": "release"`, `"scope": ""`, 1),
		"scope upper case":        strings.Replace(good, `"scope": "release"`, `"scope": "Release"`, 1),
		"scope with a space":      strings.Replace(good, `"scope": "release"`, `"scope": "release x"`, 1),
		"status unknown":          strings.Replace(good, `"status": "valid"`, `"status": "expired"`, 1),
		"status in another case":  strings.Replace(good, `"status": "valid"`, `"status": "Valid"`, 1),
		"larger than 16 KiB":      good + strings.Repeat(" ", MaxKeyListFile),
		"nested beyond the shape": strings.Replace(good, `"scope": "release"`, `"scope": ["release"]`, 1),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseKeyList([]byte(in))
			wantCode(t, err, CodeKeyListInvalid)
		})
	}
}

// RK11: an entry with a scope this verifier does not know is unusable, and the
// rest of the list, its revocations included, applies.
func TestUnknownScopeDoesNotVoidTheList(t *testing.T) {
	rk := testRootKeys(t)
	rel, old, plugin := newTestKey(t, "release key"), newTestKey(t, "old release key"), newTestKey(t, "plugin key")
	data := listJSON(4, 1, listEntry{rel, ScopeRelease, "valid"}, listEntry{old, ScopeRelease, "revoked"},
		listEntry{plugin, "plugins", "valid"})
	l, err := VerifyKeyList(data, signedBy(data, rk[0], rk[2]), testRoots(t))
	if err != nil {
		t.Fatalf("the list with an unknown scope is void: %v (%s)", err, detail(err))
	}
	msg := []byte("checksums")
	if _, err := l.Lookup(rel.sign(msg), ScopeRelease); err != nil {
		t.Fatalf("the valid key is not usable: %v", err)
	}
	_, err = l.Lookup(old.sign(msg), ScopeRelease)
	wantCode(t, err, CodeKeyRevoked)
	for _, scope := range []string{ScopeRelease, ScopeComponents, "plugins"} {
		_, err = l.Lookup(plugin.sign(msg), scope)
		if scope == "plugins" {
			// The verifier would have to know the scope to ask for it; it is
			// listed, so the lookup itself finds it.
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		wantCode(t, err, CodeKeyScope)
	}
}

// RK3: a release signed by a revoked, an unknown or a wrongly scoped key.
func TestReleaseKeyScopeAndRevocation(t *testing.T) {
	r := newRelease(t, "0.1.0-test.1", true)
	b := r.build()
	rk := testRootKeys(t)
	list := func(entries ...listEntry) *KeyList {
		data := listJSON(2, 1, entries...)
		l, err := VerifyKeyList(data, signedBy(data, rk[0], rk[1]), testRoots(t))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	cases := map[string]struct {
		keys *KeyList
		want Code
	}{
		"revoked":         {list(listEntry{r.key, ScopeRelease, "revoked"}, listEntry{r.comp, ScopeComponents, "valid"}), CodeKeyRevoked},
		"unknown":         {list(listEntry{r.comp, ScopeComponents, "valid"}), CodeSignatureInvalid},
		"scope component": {list(listEntry{r.key, ScopeComponents, "valid"}), CodeKeyScope},
		"unknown scope":   {list(listEntry{r.key, "plugins", "valid"}), CodeKeyScope},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m := r.meta(b)
			m.Keys = tc.keys
			_, err := VerifyMetadata(m)
			wantCode(t, err, tc.want)
		})
	}
	// The key from the list must also really have signed: a list entry with
	// the id of the signature and another public key does not verify.
	t.Run("listed id, other key", func(t *testing.T) {
		m := r.meta(b)
		m.Keys = list(listEntry{r.key, ScopeRelease, "valid"})
		m.Keys.Keys[0].Key = newTestKey(t, "impostor").key
		_, err := VerifyMetadata(m)
		wantCode(t, err, CodeSignatureInvalid)
	})
}

// RK2: a lower version is old, the same version with other bytes a conflict,
// the same bytes no change, a higher version replaces.
func TestCompareKeyLists(t *testing.T) {
	rel := newTestKey(t, "release key")
	parse := func(version int, extra string) *KeyList {
		l, err := ParseKeyList(append(listJSON(version, 1, listEntry{rel, ScopeRelease, "valid"}), extra...))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	stored := parse(5, "")
	if replace, err := CompareKeyLists(nil, stored); err != nil || !replace {
		t.Fatal("no stored list: replace")
	}
	if replace, err := CompareKeyLists(stored, parse(6, "")); err != nil || !replace {
		t.Fatal("higher: replace")
	}
	if replace, err := CompareKeyLists(stored, parse(5, "")); err != nil || replace {
		t.Fatal("same bytes: no change")
	}
	_, err := CompareKeyLists(stored, parse(5, " "))
	wantCode(t, err, CodeKeyListConflict)
	_, err = CompareKeyLists(stored, parse(4, ""))
	wantCode(t, err, CodeKeyListOld)
	_, err = CompareKeyLists(stored, nil)
	wantCode(t, err, CodeInternal)
}

// RK6: a root change needs two old and two new roots, and the next version.
func TestRootChange(t *testing.T) {
	old := testRootKeys(t)
	n := []testKey{old[0], old[1], newTestKey(t, "root 4")} // root 3 lost, replaced
	data := rootChangeJSON(2, 2, n...)
	next, err := VerifyRootChange(testRoots(t), data, signedBy(data, old[0], old[1], n[2]))
	if err != nil {
		t.Fatalf("%v (%s)", err, detail(err))
	}
	if next.Version != 2 || next.Threshold != 2 || len(next.Keys) != 3 {
		t.Fatalf("%+v", next)
	}
	if _, ok := next.Find(old[2].key.ID()); ok {
		t.Fatal("the replaced root is still a root")
	}
	// A list of the new roots verifies with them and not with the old ones.
	rel := newTestKey(t, "release key")
	list := listJSON(9, 2, listEntry{rel, ScopeRelease, "valid"})
	if _, err := VerifyKeyList(list, signedBy(list, n[1], n[2]), next); err != nil {
		t.Fatal(err)
	}
	_, err = VerifyKeyList(list, signedBy(list, n[1], n[2]), testRoots(t))
	wantCode(t, err, CodeKeyListInvalid)

	fresh := []testKey{newTestKey(t, "root 5"), newTestKey(t, "root 6"), newTestKey(t, "root 7")}
	all := rootChangeJSON(2, 2, fresh...)
	cases := map[string]struct {
		data []byte
		sigs [][]byte
	}{
		"two old, one new":       {all, signedBy(all, old[0], old[1], fresh[0])},
		"one old, two new":       {all, signedBy(all, old[0], fresh[0], fresh[1])},
		"two new only":           {all, signedBy(all, fresh[0], fresh[1])},
		"old root counted twice": {all, signedBy(all, old[0], old[0], fresh[0], fresh[1])},
		"skipped version":        {rootChangeJSON(3, 2, fresh...), signedBy(rootChangeJSON(3, 2, fresh...), old[0], old[1], fresh[0], fresh[1])},
		"same version":           {rootChangeJSON(1, 2, fresh...), signedBy(rootChangeJSON(1, 2, fresh...), old[0], old[1], fresh[0], fresh[1])},
		"threshold one":          {rootChangeJSON(2, 1, fresh...), signedBy(rootChangeJSON(2, 1, fresh...), old[0], old[1], fresh[0])},
		"one root":               {rootChangeJSON(2, 2, fresh[0]), signedBy(rootChangeJSON(2, 2, fresh[0]), old[0], old[1], fresh[0])},
		"root twice":             {rootChangeJSON(2, 2, fresh[0], fresh[0]), signedBy(rootChangeJSON(2, 2, fresh[0], fresh[0]), old[0], old[1], fresh[0])},
		"unknown member":         {[]byte(strings.Replace(string(all), `"threshold"`, `"expires":1,"threshold"`, 1)), nil},
		"not json":               {[]byte("roots"), nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := VerifyRootChange(testRoots(t), tc.data, tc.sigs)
			wantCode(t, err, CodeKeyListInvalid)
		})
	}
}

// The set hash covers the name, the mode and the digest of every file: a
// renamed file, a changed mode, a changed byte, an added file all change it;
// the order of the input does not.
func TestSetHashCoversNameModeAndDigest(t *testing.T) {
	d := strings.Repeat("a", 64)
	base := []SetFile{{"oarfish-update-helper", 0o755, d}, {"oarfish-broker.socket", 0o644, strings.Repeat("b", 64)}}
	h0, err := SetHash(base)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := SetHash([]SetFile{base[1], base[0]}); h != h0 {
		t.Fatal("the hash depends on the order of the input")
	}
	// The exact definition: sorted lines "<name> <mode> <sha256>\n".
	lines := "oarfish-broker.socket 0644 " + strings.Repeat("b", 64) + "\noarfish-update-helper 0755 " + d + "\n"
	if h0 != SumHex([]byte(lines)) {
		t.Fatal("the hash is not the SHA-256 of the sorted lines")
	}
	for name, files := range map[string][]SetFile{
		"renamed":    {{"oarfish-update-helper2", 0o755, d}, base[1]},
		"mode":       {{"oarfish-update-helper", 0o644, d}, base[1]},
		"digest":     {{"oarfish-update-helper", 0o755, strings.Repeat("c", 64)}, base[1]},
		"file added": {base[0], base[1], {CatalogueName, 0o644, d}},
		"file gone":  {base[0]},
	} {
		h, err := SetHash(files)
		if err != nil {
			t.Fatal(err)
		}
		if h == h0 {
			t.Errorf("%s: the set hash did not change", name)
		}
	}
	for name, files := range map[string][]SetFile{
		"empty":           nil,
		"seventeen":       seventeen(d),
		"name twice":      {base[0], base[0]},
		"release file":    {{"oarfish", 0o755, d}},
		"unit of oarfish": {{"oarfish.service", 0o644, d}},
		"bare prefix":     {{"oarfish-", 0o644, d}},
		"path":            {{"oarfish-x/y", 0o644, d}},
		"mode 0700":       {{"oarfish-x", 0o700, d}},
		"upper hex":       {{"oarfish-x", 0o644, strings.Repeat("A", 64)}},
		"short digest":    {{"oarfish-x", 0o644, "ab"}},
	} {
		if _, err := SetHash(files); codeOf(err) != CodeManifestInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func seventeen(d string) []SetFile {
	var out []SetFile
	for i := 0; i < 17; i++ {
		out = append(out, SetFile{"oarfish-f" + strings.Repeat("x", i), 0o644, d})
	}
	return out
}

func TestSetLine(t *testing.T) {
	h := strings.Repeat("0", 64)
	if got := string(SetLine(12, h)); got != "component-set 12 "+h+"\n" {
		t.Fatalf("%q", got)
	}
	if got := string(SetLine(1<<40, h)); got != "component-set 1099511627776 "+h+"\n" {
		t.Fatalf("%q", got)
	}
}

// RK4 and the scope rule for the component set.
func TestVerifySet(t *testing.T) {
	r := newRelease(t, "0.1.0-test.1", true)
	m := parsed(t, r)
	h, err := m.SetHash()
	if err != nil {
		t.Fatal(err)
	}
	keys := testList(t, r.key, r.comp)
	sig := r.comp.sign(SetLine(3, h))
	id, err := VerifySet(3, h, sig, keys)
	if err != nil || id != r.comp.key.ID() {
		t.Fatalf("%v %s", err, id)
	}
	other := strings.Repeat("1", 64)
	cases := map[string]struct {
		number int64
		hash   string
		sig    []byte
		want   Code
	}{
		"not signed (number 0)":      {0, h, sig, CodeSignatureInvalid},
		"no signature":               {3, h, nil, CodeSignatureInvalid},
		"other number":               {4, h, sig, CodeSignatureInvalid},
		"other set":                  {3, other, sig, CodeSignatureInvalid},
		"signed by the release key":  {3, h, r.key.sign(SetLine(3, h)), CodeKeyScope},
		"signed by an unlisted key":  {3, h, newTestKey(t, "x").sign(SetLine(3, h)), CodeSignatureInvalid},
		"line without the line feed": {3, h, r.comp.sign(bytes.TrimSuffix(SetLine(3, h), []byte("\n"))), CodeSignatureInvalid},
		"malformed signature":        {3, h, []byte("x\n"), CodeSignatureInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := VerifySet(tc.number, tc.hash, tc.sig, keys)
			wantCode(t, err, tc.want)
		})
	}
	t.Run("revoked component key", func(t *testing.T) {
		rk := testRootKeys(t)
		data := listJSON(2, 1, listEntry{r.key, ScopeRelease, "valid"}, listEntry{r.comp, ScopeComponents, "revoked"})
		l, err := VerifyKeyList(data, signedBy(data, rk[0], rk[1]), testRoots(t))
		if err != nil {
			t.Fatal(err)
		}
		_, err = VerifySet(3, h, sig, l)
		wantCode(t, err, CodeKeyRevoked)
	})
}

// RK10: a lower number than the highest accepted one is old; the same is not.
func TestCheckSetNumber(t *testing.T) {
	if CheckSetNumber(5, 5) != nil || CheckSetNumber(5, 6) != nil || CheckSetNumber(0, 1) != nil {
		t.Fatal("equal or higher refused")
	}
	wantCode(t, CheckSetNumber(5, 4), CodeComponentSetOld)
}

// The open set form: another file of the pattern and catalogue.json join the
// set, any mode 0644 or 0755; a set file of mode 0755 must be a program.
func TestManifestOpenSet(t *testing.T) {
	r := newRelease(t, "0.1.0-test.1", true)
	r.files = append(r.files, tf{"oarfish-worker", 0o755, elfStub("worker")}, tf{CatalogueName, 0o644, []byte("{}\n")})
	r.signSet()
	r.setBundle(defaultEnts(r.root, r.files))
	m := parsed(t, r)
	if len(m.Components.Files) != 9 || len(m.SetFiles()) != 9 {
		t.Fatalf("%v", m.Components.Files)
	}
	if err := Inspect(bytes.NewReader(r.bundle), m, nil); err != nil {
		t.Fatalf("%v (%s)", err, detail(err))
	}
	h, _ := m.SetHash()
	if _, err := VerifySet(1, h, fileOf(r, SetSignatureName), testList(t, r.key, r.comp)); err != nil {
		t.Fatal(err)
	}
	t.Run("a program that is not ELF", func(t *testing.T) {
		r := newRelease(t, "0.1.0-test.1", true)
		r.files = append(r.files, tf{"oarfish-worker", 0o755, []byte("#!/bin/sh\n")})
		r.signSet()
		r.setBundle(defaultEnts(r.root, r.files))
		wantCode(t, Inspect(bytes.NewReader(r.bundle), parsed(t, r), nil), CodeRequirementsNotMet)
	})
	t.Run("a name outside the pattern", func(t *testing.T) {
		r := newRelease(t, "0.1.0-test.1", true)
		names := r.man["components"].(map[string]any)["files"].([]any)
		r.man["components"].(map[string]any)["files"] = append(names, "evil")
		b, _ := jsonOf(r.man)
		_, err := ParseManifest(b)
		wantCode(t, err, CodeManifestInvalid)
	})
	t.Run("seventeen set files", func(t *testing.T) {
		r := newRelease(t, "0.1.0-test.1", true)
		for i := 0; i < 10; i++ {
			r.files = append(r.files, tf{"oarfish-x" + strings.Repeat("y", i), 0o644, []byte("x")})
		}
		r.setNumber = 0 // seventeen files have no set hash to sign
		r.signSet()
		r.setBundle(defaultEnts(r.root, r.files))
		b, _ := jsonOf(r.man)
		_, err := ParseManifest(b)
		wantCode(t, err, CodeManifestInvalid)
	})
	t.Run("a set file not in the bundle", func(t *testing.T) {
		r := newRelease(t, "0.1.0-test.1", true)
		names := r.man["components"].(map[string]any)["files"].([]any)
		r.man["components"].(map[string]any)["files"] = append(names, "oarfish-worker")
		b, _ := jsonOf(r.man)
		_, err := ParseManifest(b)
		wantDetail(t, err, CodeManifestInvalid, "declared bundle shape")
	})
	t.Run("unsigned set has no signature file", func(t *testing.T) {
		r := newRelease(t, "0.1.0-test.1", true)
		r.setNumber = 0
		r.signSet()
		r.setBundle(defaultEnts(r.root, r.files))
		m := parsed(t, r)
		if m.Components.SetNumber != 0 || m.Components.KeyID != "0000000000000000" {
			t.Fatalf("%+v", m.Components)
		}
		if err := Inspect(bytes.NewReader(r.bundle), m, nil); err != nil {
			t.Fatal(err)
		}
	})
}

func fileOf(r *release, name string) []byte {
	for _, f := range r.files {
		if f.name == name {
			return f.data
		}
	}
	return nil
}

func FuzzParseKeyList(f *testing.F) {
	rel, comp := newTestKey(f, "release key"), newTestKey(f, "component key")
	f.Add(listJSON(3, 1, listEntry{rel, ScopeRelease, "valid"}, listEntry{comp, ScopeComponents, "revoked"}))
	f.Add(listJSON(1, 1, listEntry{rel, "plugins", "valid"}))
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := ParseKeyList(data)
		if err != nil {
			if codeOf(err) != CodeKeyListInvalid {
				t.Fatalf("code %q", codeOf(err))
			}
			return
		}
		if l.ListVersion < 1 || l.RootsVersion < 1 || len(l.Keys) == 0 || len(l.Keys) > 8 || !bytes.Equal(l.Raw, data) {
			t.Fatalf("%+v", l)
		}
		seen := map[string]bool{}
		for _, k := range l.Keys {
			if seen[k.ID] || k.ID != k.Key.PrintedID() || !scopeWord(k.Scope) {
				t.Fatalf("entry %+v", k)
			}
			seen[k.ID] = true
		}
	})
}

func FuzzParseRootChange(f *testing.F) {
	rk := testRootKeys(f)
	f.Add(rootChangeJSON(2, 2, rk...))
	f.Add(rootChangeJSON(2, 3, rk...))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := ParseRootChange(data)
		if err != nil {
			if codeOf(err) != CodeKeyListInvalid {
				t.Fatalf("code %q", codeOf(err))
			}
			return
		}
		if _, err := trustkey.NewRoots(r.Version, r.Threshold, r.Keys); err != nil {
			t.Fatalf("accepted an invalid set: %v", err)
		}
	})
}

func FuzzVerifyKeyList(f *testing.F) {
	rk := testRootKeys(f)
	rel := newTestKey(f, "release key")
	data := listJSON(3, 1, listEntry{rel, ScopeRelease, "valid"})
	s := signedBy(data, rk[0], rk[1])
	f.Add(data, s[0], s[1])
	f.Fuzz(func(t *testing.T, data, s1, s2 []byte) {
		_, err := VerifyKeyList(data, [][]byte{s1, s2}, testRoots(t))
		if err != nil && codeOf(err) != CodeKeyListInvalid {
			t.Fatalf("code %q", codeOf(err))
		}
	})
}

// The floor that the helper and the service embed (trustkey/floor, ADR 0013
// R4, R6): when there is one, it verifies against the embedded roots and is
// not newer than the list of release/keys/. TR1a embeds none; the first one
// comes with the release key of TR1d.
func TestEmbeddedFloorVerifies(t *testing.T) {
	roots, err := trustkey.EmbeddedRoots()
	if err != nil {
		t.Fatal(err)
	}
	data, sigMap, ok := trustkey.Floor()
	if !ok {
		t.Log("no embedded key list (TR1a)")
		return
	}
	var sigs [][]byte
	for _, s := range sigMap {
		sigs = append(sigs, s)
	}
	floor, err := VerifyKeyList(data, sigs, roots)
	if err != nil {
		t.Fatalf("the embedded key list does not verify: %v (%s)", err, detail(err))
	}
	repo, err := os.ReadFile("../../../release/keys/" + KeyListName)
	if err != nil {
		t.Fatalf("an embedded key list without release/keys/%s: %v", KeyListName, err)
	}
	l, err := ParseKeyList(repo)
	if err != nil {
		t.Fatal(err)
	}
	if floor.ListVersion > l.ListVersion {
		t.Fatalf("the embedded key list (version %d) is newer than release/keys (version %d)", floor.ListVersion, l.ListVersion)
	}
}
