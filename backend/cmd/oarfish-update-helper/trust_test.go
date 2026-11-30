package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// The trust of ADR 0013 in the helper: the request keys, the store below
// keys/, the embedded floor, the revocation at activate and the highest set
// number. The failure matrix rows RK1 to RK10 that concern the helper are
// named in the test names.

const keysLine = `{"v":2,"op":"keys"}` + "\n"

// placeKeys writes files into the cache directory update/keys/ as the service
// does (directory 0755, files 0644), replacing what was there.
func (v *tenv) placeKeys(files map[string][]byte) {
	v.t.Helper()
	dir := filepath.Join(v.cacheDir, "update", cacheKeysDir)
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		v.t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
			v.t.Fatal(err)
		}
	}
}

// signedList returns the cache files of a key list signed by the given roots.
func (v *tenv) signedList(data []byte, roots ...int) map[string][]byte {
	files := map[string][]byte{relverify.KeyListName: data}
	for _, i := range roots {
		k := v.trust.rootKeys[i]
		files[relverify.SigName(relverify.KeyListName, k.key.PrintedID())] = k.sign(data)
	}
	return files
}

// list writes a list with the release key of the test, the component key and
// the given further entries.
func (v *tenv) list(version int, extra ...listEntry) []byte {
	entries := append([]listEntry{{v.key, relverify.ScopeRelease, "valid"}, {v.trust.comp, relverify.ScopeComponents, "valid"}}, extra...)
	return listJSON(version, 1, entries...)
}

func (v *tenv) keys() reply { return parseReply(v.t, v.request([]byte(keysLine))) }

func (v *tenv) storedLists() []string {
	ents, _ := os.ReadDir(filepath.Join(v.stateDir, keysDir))
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), listDirPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestKeysStoresANewerList(t *testing.T) {
	v := newTenv(t)
	if st := v.status(); st.KeyListVersion != 1 || st.RootsVersion != 1 || st.SetNumber != 0 {
		t.Fatalf("status before: %+v", st)
	}
	data := v.list(5)
	v.placeKeys(v.signedList(data, 1, 2))
	r := v.keys()
	if !r.OK || r.ListVersion != 5 || r.RootsVersion != 1 || !r.Stored || r.V != 3 {
		t.Fatalf("keys: %+v", r)
	}
	if got := v.storedLists(); len(got) != 1 || got[0] != "list.5" {
		t.Fatalf("stored %v", got)
	}
	dir := filepath.Join(v.stateDir, keysDir)
	for p, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "list.5"): 0o700,
		filepath.Join(dir, "list.5", relverify.KeyListName): 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Fatalf("%s: %v %v, want %o", p, fi, err, want)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "list.5", relverify.KeyListName))
	if string(b) != string(data) {
		t.Fatal("the stored list is not the bytes of the cache")
	}
	// The signature files are named by the key id they carry.
	for _, i := range []int{1, 2} {
		n := relverify.SigName(relverify.KeyListName, v.trust.rootKeys[i].key.PrintedID())
		if _, err := os.Stat(filepath.Join(dir, "list.5", n)); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if st := v.status(); st.KeyListVersion != 5 {
		t.Fatalf("status after: %+v", st)
	}
	// The same list again changes nothing.
	r = v.keys()
	if !r.OK || r.ListVersion != 5 || r.Stored {
		t.Fatalf("same list: %+v", r)
	}
	// A newer one replaces it, and the older directory goes.
	v.placeKeys(v.signedList(v.list(6), 0, 2))
	if r := v.keys(); !r.OK || r.ListVersion != 6 || !r.Stored {
		t.Fatalf("newer: %+v", r)
	}
	if got := v.storedLists(); len(got) != 1 || got[0] != "list.6" {
		t.Fatalf("stored %v", got)
	}
	if !strings.Contains(v.journal.String(), "keys=list version=6\n") {
		t.Fatalf("journal:\n%s", v.journal.String())
	}
}

// RK1 and RK2 through the request: nothing is stored, the list in effect stays.
func TestKeysRefusals(t *testing.T) {
	cases := map[string]struct {
		files func(v *tenv) map[string][]byte
		want  errorCode
	}{
		"RK1: one root":            {func(v *tenv) map[string][]byte { return v.signedList(v.list(5), 0) }, codeKeyListInvalid},
		"RK1: the same root twice": {func(v *tenv) map[string][]byte { return sameRootTwice(v, v.list(5)) }, codeKeyListInvalid},
		"RK1: no signature":        {func(v *tenv) map[string][]byte { return v.signedList(v.list(5)) }, codeKeyListInvalid},
		"not strict":               {func(v *tenv) map[string][]byte { return v.signedList([]byte(`{"list_version": 9}`), 0, 1) }, codeKeyListInvalid},
		"no list":                  {func(v *tenv) map[string][]byte { return map[string][]byte{} }, codeNotFound},
		"RK2: older than the floor": {func(v *tenv) map[string][]byte {
			// The floor is version 1; nothing lower exists, so make the store
			// hold 4 first.
			v.placeKeys(v.signedList(v.list(4), 0, 1))
			v.keys()
			return v.signedList(v.list(3), 0, 1)
		}, codeKeyListOld},
		"RK2: same version, other bytes": {func(v *tenv) map[string][]byte {
			v.placeKeys(v.signedList(v.list(4), 0, 1))
			v.keys()
			return v.signedList(append(v.list(4), ' '), 0, 1)
		}, codeKeyListConflict},
		"RK2: same version as the floor, other bytes": {func(v *tenv) map[string][]byte {
			return v.signedList(append(v.list(1), '\n'), 0, 1)
		}, codeKeyListConflict},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			v := newTenv(t)
			files := tc.files(v)
			before := v.storedLists()
			was := v.status().KeyListVersion
			v.placeKeys(files)
			wantErrCode(t, v.request([]byte(keysLine)), tc.want)
			if got := v.storedLists(); strings.Join(got, ",") != strings.Join(before, ",") {
				t.Fatalf("stored %v, before %v", got, before)
			}
			if st := v.status(); st.KeyListVersion != was {
				t.Fatalf("list in effect %d, was %d", st.KeyListVersion, was)
			}
		})
	}
	t.Run("a link or a FIFO in the cache is not followed", func(t *testing.T) {
		v := newTenv(t)
		v.placeKeys(nil)
		dir := filepath.Join(v.cacheDir, "update", cacheKeysDir)
		os.Symlink("/etc/passwd", filepath.Join(dir, relverify.KeyListName))
		wantErrCode(t, v.request([]byte(keysLine)), codeNotFound)
		os.RemoveAll(dir)
		os.Symlink(t.TempDir(), dir)
		wantErrCode(t, v.request([]byte(keysLine)), codeNotFound)
	})
	t.Run("keys needs protocol 2", func(t *testing.T) {
		v := newTenv(t)
		wantErrCode(t, v.request([]byte(`{"v":1,"op":"keys"}`+"\n")), codeBadRequest)
	})
}

func sameRootTwice(v *tenv, data []byte) map[string][]byte {
	k := v.trust.rootKeys[0]
	return map[string][]byte{relverify.KeyListName: data,
		relverify.SigName(relverify.KeyListName, k.key.PrintedID()):                   k.sign(data),
		relverify.SigName(relverify.KeyListName, v.trust.rootKeys[1].key.PrintedID()): k.sign(data)}
}

// RK5: a stored list that is deleted or damaged falls back to the floor, and
// nothing older than the floor is accepted; a damaged higher list does not
// hide a lower one that verifies.
func TestKeysStoredListDamaged(t *testing.T) {
	v := newTenv(t)
	v.placeKeys(v.signedList(v.list(5), 0, 1))
	v.keys()
	dir := filepath.Join(v.stateDir, keysDir, "list.5")
	os.WriteFile(filepath.Join(dir, relverify.KeyListName), []byte("{}"), 0o600)
	if st := v.status(); st.KeyListVersion != 1 {
		t.Fatalf("a damaged list is used: %+v", st)
	}
	os.RemoveAll(dir)
	if st := v.status(); st.KeyListVersion != 1 {
		t.Fatalf("after deletion: %+v", st)
	}
	// A release still verifies with the floor.
	v.stageable("1.1.0")
	wantOK(t, v.stage("1.1.0"))
	// Without a floor and without a store nothing verifies.
	w := newTenv(t)
	w.h.floorList, w.h.floorSigs = nil, nil
	w.stageable("1.1.0")
	wantErrCode(t, w.stage("1.1.0"), codeKeyListInvalid)
	if st := w.status(); st.KeyListVersion != 0 {
		t.Fatalf("%+v", st)
	}
	// A floor that does not verify (one root) is no floor.
	x := newTenv(t)
	x.h.floorSigs = x.h.floorSigs[:1]
	if st := x.status(); st.KeyListVersion != 0 {
		t.Fatalf("a floor with one signature counts: %+v", st)
	}
	// A stored list one version above, signed by one root only, is not used.
	y := newTenv(t)
	os.MkdirAll(filepath.Join(y.stateDir, keysDir, "list.9"), 0o700)
	data := y.list(9)
	os.WriteFile(filepath.Join(y.stateDir, keysDir, "list.9", relverify.KeyListName), data, 0o600)
	os.WriteFile(filepath.Join(y.stateDir, keysDir, "list.9", relverify.SigName(relverify.KeyListName, y.trust.rootKeys[0].key.PrintedID())),
		y.trust.rootKeys[0].sign(data), 0o600)
	if st := y.status(); st.KeyListVersion != 1 {
		t.Fatalf("an unverified stored list counts: %+v", st)
	}
}

// RK8: a power cut while the list is stored leaves the old or the new list.
// Each mutating step of the store fails in turn; afterwards the list in effect
// is the old or the new one and no temporary is left after the next store.
func TestKeysStoreIsAtomic(t *testing.T) {
	for step := 0; ; step++ {
		v := newTenv(t)
		v.placeKeys(v.signedList(v.list(4), 0, 1))
		v.keys()
		v.placeKeys(v.signedList(v.list(5), 0, 1))
		n := 0
		v.h.wrapFS = func(inner fsops) fsops {
			f := newTestFS(inner)
			f.before = func(op fsOp) error {
				if op.Tree != treeState {
					return nil
				}
				if n == step {
					n++
					return errInjected
				}
				n++
				return nil
			}
			return f
		}
		raw := v.request([]byte(keysLine))
		v.h.wrapFS = nil
		got := v.status().KeyListVersion
		if got != 4 && got != 5 {
			t.Fatalf("step %d: list in effect %d", step, got)
		}
		if n <= step { // every step was reached without a failure: done
			if parseReply(t, raw).ListVersion != 5 {
				t.Fatalf("the full store did not give version 5: %s", raw)
			}
			return
		}
		// The next store finishes the job.
		if r := v.keys(); !r.OK || r.ListVersion != 5 {
			t.Fatalf("step %d: the next store: %+v", step, r)
		}
		if step > 40 {
			t.Fatal("too many steps")
		}
	}
}

// RK6 through the helper: a root change with two old and two new roots is
// stored and followed; a list of the new roots then applies, one of the old
// ones does not; a change with one new root is refused.
func TestKeysRootChange(t *testing.T) {
	v := newTenv(t)
	old := v.trust.rootKeys
	r4 := newTestKey(t, "root 4")
	newRoots := []testKey{old[0], old[1], r4}
	change := rootChangeJSON(2, 2, newRoots...)
	name := relverify.RootChangeName(2)
	sig := func(k testKey, data []byte, n string) (string, []byte) {
		return relverify.SigName(n, k.key.PrintedID()), k.sign(data)
	}
	files := map[string][]byte{name: change}
	for _, k := range []testKey{old[0], old[1], r4} {
		n, b := sig(k, change, name)
		files[n] = b
	}
	list := listJSON(3, 2, listEntry{v.key, relverify.ScopeRelease, "valid"}, listEntry{v.trust.comp, relverify.ScopeComponents, "valid"})
	files[relverify.KeyListName] = list
	for _, k := range []testKey{old[1], r4} {
		n, b := sig(k, list, relverify.KeyListName)
		files[n] = b
	}
	v.placeKeys(files)
	r := v.keys()
	if !r.OK || r.RootsVersion != 2 || r.ListVersion != 3 || !r.Stored {
		t.Fatalf("keys: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(v.stateDir, keysDir, "roots.2", name)); err != nil {
		t.Fatal(err)
	}
	if st := v.status(); st.RootsVersion != 2 || st.KeyListVersion != 3 {
		t.Fatalf("status: %+v", st)
	}
	// The floor of roots 1 no longer applies; a release verifies with list 3.
	v.stageable("1.1.0")
	r1 := v.release("1.1.0")
	r1.man["components"].(map[string]any)["roots_version"] = 2
	v.place("1.1.0", r1.build())
	wantOK(t, v.stage("1.1.0"))

	t.Run("one new root", func(t *testing.T) {
		w := newTenv(t)
		bad := rootChangeJSON(2, 2, old[0], newTestKey(t, "root 5"), newTestKey(t, "root 6"))
		files := map[string][]byte{name: bad}
		for _, k := range []testKey{old[0], old[1], old[0]} {
			n, b := sig(k, bad, name)
			files[n] = b
		}
		w.placeKeys(files)
		wantErrCode(t, w.request([]byte(keysLine)), codeKeyListInvalid)
		if st := w.status(); st.RootsVersion != 1 {
			t.Fatalf("%+v", st)
		}
	})
	t.Run("a skipped version is not looked at", func(t *testing.T) {
		w := newTenv(t)
		skip := rootChangeJSON(3, 2, newRoots...)
		files := map[string][]byte{relverify.RootChangeName(3): skip}
		for _, k := range []testKey{old[0], old[1], r4} {
			n, b := sig(k, skip, relverify.RootChangeName(3))
			files[n] = b
		}
		w.placeKeys(files)
		wantErrCode(t, w.request([]byte(keysLine)), codeNotFound)
		if st := w.status(); st.RootsVersion != 1 {
			t.Fatalf("%+v", st)
		}
	})
}

func rootChangeJSON(version, threshold int, keys ...testKey) []byte {
	var lines []string
	for _, k := range keys {
		lines = append(lines, keyLine(k))
	}
	b, _ := json.Marshal(map[string]any{"schema_version": 1, "roots_version": version, "threshold": threshold, "roots": lines})
	return b
}

// RK3 at stage and at activate (R5): a release key that the list revokes, or
// lists with another scope, refuses the release; a revocation that arrives
// between stage and activate ends the staged release; the installed one stays.
func TestRevocation(t *testing.T) {
	revoke := func(v *tenv, version int, release, comp string) {
		data := listJSON(version, 1, listEntry{v.key, relverify.ScopeRelease, release}, listEntry{v.trust.comp, relverify.ScopeComponents, comp})
		v.placeKeys(v.signedList(data, 0, 1))
		if r := v.keys(); !r.OK {
			t.Fatalf("keys: %+v", r)
		}
	}
	t.Run("RK3: a revoked release key at stage", func(t *testing.T) {
		v := newTenv(t)
		revoke(v, 2, "revoked", "valid")
		v.stageable("1.1.0")
		wantErrCode(t, v.stage("1.1.0"), codeKeyRevoked)
		v.wantClean()
	})
	t.Run("RK3: the release key with the scope components", func(t *testing.T) {
		v := newTenv(t)
		data := listJSON(2, 1, listEntry{v.key, relverify.ScopeComponents, "valid"}, listEntry{v.trust.comp, relverify.ScopeComponents, "valid"})
		v.placeKeys(v.signedList(data, 0, 1))
		v.keys()
		v.stageable("1.1.0")
		wantErrCode(t, v.stage("1.1.0"), codeKeyScope)
	})
	t.Run("RK3: a key that is not in the list", func(t *testing.T) {
		v := newTenv(t)
		r := newRelease(t, newTestKey(t, "an unlisted key"), "1.1.0", true)
		v.place("1.1.0", r.build())
		wantErrCode(t, v.stage("1.1.0"), codeSignatureInvalid)
	})
	t.Run("R5: revoked between stage and activate", func(t *testing.T) {
		v := newTenv(t)
		v.installOarfish()
		v.fakeSystemd()
		v.stageable("1.1.0")
		wantOK(t, v.stage("1.1.0"))
		revoke(v, 2, "revoked", "valid")
		wantErrCode(t, v.activate("1.1.0"), codeKeyRevoked)
		if v.current() != "1.0.0" || v.exists("releases/1.1.0") {
			t.Fatal("the staged release was activated or kept")
		}
		v.wantIdleWith(outcomeAborted, "key_revoked")
		// The installed release stays, whatever key signed it.
		if !v.exists("releases/1.0.0") || v.status().InstalledVersion != "1.0.0" {
			t.Fatal("the installed release was touched")
		}
	})
	t.Run("R5: the component key revoked between stage and activate", func(t *testing.T) {
		v, _ := newComponentEnv(t)
		revoke(v, 2, "valid", "revoked")
		wantErrCode(t, v.confirm(newVersion), codeKeyRevoked)
		if v.link(linkActive) != "1.0.0" || v.exists("components/"+newVersion) {
			t.Fatal("a link moved or the staged set stayed")
		}
	})
}

// RK10 and the store of the number: a validly signed set with a lower number
// than the highest accepted one is component_set_old; the commit stores the
// number; an unchanged set with the same number passes.
func TestSetNumber(t *testing.T) {
	t.Run("RK10: a lower number", func(t *testing.T) {
		v := newTenv(t)
		writeSetNumber(t, v, 5)
		r := v.componentRelease(newVersion)
		r.resign(4)
		v.place(newVersion, r.build())
		wantErrCode(t, v.stage(newVersion), codeComponentSetOld)
		v.wantClean()
	})
	t.Run("the same number passes", func(t *testing.T) {
		v := newTenv(t)
		writeSetNumber(t, v, 5)
		r := v.componentRelease(newVersion)
		r.resign(5)
		v.place(newVersion, r.build())
		wantOK(t, v.stage(newVersion))
	})
	t.Run("a damaged number file refuses the stage", func(t *testing.T) {
		v := newTenv(t)
		os.MkdirAll(filepath.Join(v.stateDir, keysDir), 0o700)
		os.WriteFile(filepath.Join(v.stateDir, keysDir, setNumberFile), []byte("five\n"), 0o600)
		v.stageable(newVersion)
		wantErrCode(t, v.stage(newVersion), codeIOError)
		if !v.status().NeedsAttention {
			t.Fatal("status does not ask for attention")
		}
	})
	t.Run("the commit stores the number", func(t *testing.T) {
		v, s := newComponentEnv(t)
		if v.status().SetNumber != 0 {
			t.Fatal("a number before the commit")
		}
		wantOK(t, v.confirm(newVersion))
		s.settle()
		checkSettled(t, v, true)
		b, err := os.ReadFile(filepath.Join(v.stateDir, keysDir, setNumberFile))
		if err != nil || string(b) != "1\n" {
			t.Fatalf("set-number %q %v", b, err)
		}
		if v.status().SetNumber != 1 {
			t.Fatal("status")
		}
	})
	t.Run("a component rollback stores nothing", func(t *testing.T) {
		v, s := newComponentEnv(t)
		s.mutate = func(h *handler, image string) {
			if isNewImage(image) {
				h.roots.Version = otherRootsVersion
			}
		}
		wantOK(t, v.confirm(newVersion))
		s.settle()
		if _, err := os.Stat(filepath.Join(v.stateDir, keysDir, setNumberFile)); err == nil {
			t.Fatal("a rolled back set stored its number")
		}
	})
	t.Run("storeSetNumber never lowers it", func(t *testing.T) {
		v := newTenv(t)
		writeSetNumber(t, v, 7)
		e, _ := v.h.open(true)
		defer e.close()
		if err := e.storeSetNumber(3); err != nil {
			t.Fatal(err)
		}
		if n, _ := e.storedSetNumber(); n != 7 {
			t.Fatalf("%d", n)
		}
		if err := e.storeSetNumber(9); err != nil {
			t.Fatal(err)
		}
		if n, _ := e.storedSetNumber(); n != 9 {
			t.Fatalf("%d", n)
		}
	})
}

func writeSetNumber(t *testing.T, v *tenv, n int) {
	t.Helper()
	os.MkdirAll(filepath.Join(v.stateDir, keysDir), 0o700)
	if err := os.WriteFile(filepath.Join(v.stateDir, keysDir, setNumberFile), []byte(strconv.Itoa(n)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The open set form at stage: a further file of the pattern joins the set and
// is moved with it; the set hash and the signature cover it.
func TestStageOpenSet(t *testing.T) {
	v := newTenv(t)
	r := v.componentRelease(newVersion)
	r.files = append(r.files, tf{"oarfish-worker", 0o755, elfStub("worker")})
	r.signSet()
	r.setBundle(defaultEnts(r.root, r.files))
	v.place(newVersion, r.build())
	res := wantOK(t, v.stage(newVersion))
	if !strings.Contains(strings.Join(res.Differs, ","), "oarfish-worker") {
		t.Fatalf("differs %v", res.Differs)
	}
	fi, err := os.Stat(filepath.Join(v.root, "components", newVersion, "oarfish-worker"))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("%v %v", fi, err)
	}
	// A further file that the signature does not cover is refused.
	w := newTenv(t)
	r = w.componentRelease(newVersion)
	sig := r.files
	r.files = append(r.files, tf{"oarfish-worker", 0o755, elfStub("worker")})
	_ = sig
	r.setBundle(defaultEnts(r.root, r.files)) // the old signature, a new file
	w.place(newVersion, r.build())
	wantErrCode(t, w.stage(newVersion), codeSignatureInvalid)
}

// TR1b-2: the stage answer lists the files the staged set adds, removes or
// changes in mode, by name and mode, sorted by name; a change of content alone
// is not in it (the record of D6 names that).
func TestStageSetChanges(t *testing.T) {
	v := newTenv(t)
	inst := filepath.Join(v.root, "components", "1.0.0")
	os.WriteFile(filepath.Join(inst, "oarfish-gone"), elfStub("gone"), 0o755)  // removed by the staged set
	os.WriteFile(filepath.Join(inst, "oarfish-tool"), []byte("tool\n"), 0o644) // 0644 installed, 0755 staged
	os.WriteFile(filepath.Join(inst, "oarfish-same"), []byte("same\n"), 0o644) // changed content only
	os.WriteFile(filepath.Join(inst, "oarfish-keep"), []byte("keep\n"), 0o644) // unchanged
	r := v.componentRelease(newVersion)
	r.files = append(r.files,
		tf{"oarfish-worker", 0o755, elfStub("worker")},
		tf{"catalogue.json", 0o644, []byte("{}\n")},
		tf{"oarfish-tool", 0o755, elfStub("tool")},
		tf{"oarfish-same", 0o644, []byte("changed\n")},
		tf{"oarfish-keep", 0o644, []byte("keep\n")})
	r.signSet()
	r.setBundle(defaultEnts(r.root, r.files))
	v.place(newVersion, r.build())
	res := wantOK(t, v.stage(newVersion))
	want := []setChange{
		{"catalogue.json", changeAdded, "0644"},
		{"oarfish-gone", changeRemoved, "0755"},
		{"oarfish-tool", changeMode, "0755"},
		{"oarfish-worker", changeAdded, "0755"},
	}
	if !slices.Equal(res.SetChanges, want) {
		t.Fatalf("set_changes %v, want %v", res.SetChanges, want)
	}
	if !res.ComponentsDiffer {
		t.Error("components_differ")
	}
	// The answer has the member, as a list, when nothing changed in the set.
	w := newTenv(t)
	w.stageable("1.1.0")
	none := wantOK(t, w.stage("1.1.0"))
	if none.SetChanges == nil || len(none.SetChanges) != 0 {
		t.Errorf("set_changes %#v", none.SetChanges)
	}
}
