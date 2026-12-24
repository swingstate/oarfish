//go:build linux

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// put writes a file that belongs to the owner of "u".
func (r *writeRig) mine(t *testing.T, rel, body string, mode os.FileMode) {
	t.Helper()
	r.put(t, rel, body)
	p := filepath.Join(r.dir, rel)
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		for ; p != r.dir; p = filepath.Dir(p) {
			if err := os.Chown(p, 1000, 1000); err != nil {
				t.Skipf("cannot chown: %v", err)
			}
		}
	}
}

func (r *writeRig) mode(t *testing.T, rel string) os.FileMode {
	t.Helper()
	st, err := os.Lstat(filepath.Join(r.dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestALinkIsMadeButNotToASecretOrABlockedPlace(t *testing.T) {
	r := newWriteRig(t)
	code, _ := r.w.change("home", "u", changeWork{Action: actionSymlink, Name: "l", Target: "notes.txt"})
	wantCode(t, code, "none")
	if to, err := os.Readlink(filepath.Join(r.dir, "u/l")); err != nil || to != "notes.txt" {
		t.Fatalf("%q %v", to, err)
	}
	for _, target := range []string{"/etc/passwd", "/", "../../../../../../../../etc", ".ssh/id_rsa", "x/server.key", ""} {
		if code, _ := r.w.change("home", "u", changeWork{Action: actionSymlink, Name: "m", Target: target}); code == "none" {
			t.Errorf("%q was linked", target)
		}
	}
	code, res := r.w.change("home", "u", changeWork{Action: actionSymlink, Name: "l", Target: "other"})
	wantCode(t, code, filesExists)
	if res.Name != "l" {
		t.Fatal("the taken name is named")
	}
}

func TestTheModeChangesWithoutNewRightsBelow(t *testing.T) {
	r := newWriteRig(t)
	r.mine(t, "u/d/plain", "a", 0o644)
	r.mine(t, "u/d/tool", "b", 0o755)
	r.mine(t, "u/d/.env", "c", 0o600)
	if err := os.Symlink("plain", filepath.Join(r.dir, "u/d/link")); err != nil {
		t.Fatal(err)
	}
	code, res := r.w.change("home", "u", changeWork{Action: actionChmod, Names: []string{"d"}, Mode: 0o750, Recursive: true, Expect: 100})
	wantCode(t, code, "none")
	if r.mode(t, "u/d") != 0o750 || r.mode(t, "u/d/plain") != 0o640 || r.mode(t, "u/d/tool") != 0o750 || r.mode(t, "u/d/.env") != 0o600 {
		t.Fatalf("modes %o %o %o %o", r.mode(t, "u/d"), r.mode(t, "u/d/plain"), r.mode(t, "u/d/tool"), r.mode(t, "u/d/.env"))
	}
	if res.Entries != 3 || res.Skipped != 2 {
		t.Fatalf("res %+v", res)
	}
	// One file by itself gets exactly what was chosen.
	code, _ = r.w.change("home", "u/d", changeWork{Action: actionChmod, Names: []string{"plain"}, Mode: 0o700})
	wantCode(t, code, "none")
	if r.mode(t, "u/d/plain") != 0o700 {
		t.Fatal("not set")
	}
	// A folder that lost its own rights can get them back.
	code, _ = r.w.change("home", "u", changeWork{Action: actionChmod, Names: []string{"d"}, Mode: 0o500, Recursive: true, Expect: 100})
	wantCode(t, code, "none")
	if r.mode(t, "u/d") != 0o500 {
		t.Fatalf("%o", r.mode(t, "u/d"))
	}
	_ = os.Chmod(filepath.Join(r.dir, "u/d"), 0o755)
	if code, _ := r.w.change("home", "u", changeWork{Action: actionChmod, Names: []string{"d"}, Mode: 0o4755}); code == "none" {
		t.Fatal("a special bit was set")
	}
}

func TestSaveReplacesOnlyWhatWasOpenedAndKeepsItInTheTrash(t *testing.T) {
	r := newWriteRig(t)
	r.mine(t, "u/sub/a.txt", "old", 0o755)
	// The test does not become the owner, so the trash is made for it.
	r.own(t, "u/"+trashName)
	st, err := os.Stat(filepath.Join(r.dir, "u/sub/a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	r.w.ready = func() bool { return true }
	save := func(size, mtime int64, body string) (string, changeResult) {
		r.w.body = strings.NewReader(body)
		return r.w.change("home", "u/sub", changeWork{Action: actionSave, Name: "a.txt", Size: int64(len(body)), BaseSize: size, BaseMTime: mtime, TrashPercent: 5})
	}
	code, _ := save(99, st.ModTime().Unix(), "new")
	wantCode(t, code, filesChanged)
	code, res := save(3, st.ModTime().Unix(), "newer text")
	wantCode(t, code, "none")
	if r.read(t, "u/sub/a.txt") != "newer text" || r.mode(t, "u/sub/a.txt") != 0o755 || !res.Trashed {
		t.Fatalf("%q %o %+v", r.read(t, "u/sub/a.txt"), r.mode(t, "u/sub/a.txt"), res)
	}
	items, _ := filepath.Glob(filepath.Join(r.dir, "u", trashName, "*", "item"))
	if len(items) != 1 {
		t.Fatalf("trash %v", items)
	}
	if b, _ := os.ReadFile(items[0]); string(b) != "old" {
		t.Fatalf("kept %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(r.dir, "u/sub", ".oarfish-*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestPackAndUnpack(t *testing.T) {
	for _, name := range []string{"all.zip", "all.tar", "all.tar.gz"} {
		t.Run(name, func(t *testing.T) {
			r := newWriteRig(t)
			r.mine(t, "u/d/a", "alpha", 0o644)
			r.mine(t, "u/d/sub/tool", "beta", 0o755)
			r.mine(t, "u/d/.env", "s", 0o600)
			r.mine(t, "u/d/server.key", "s", 0o600)
			code, res := r.w.change("home", "u", changeWork{Action: actionPack, Names: []string{"d"}, Name: name, Expect: 100})
			wantCode(t, code, "none")
			if res.Skipped != 2 {
				t.Fatalf("res %+v", res)
			}
			if code, _ := r.w.change("home", "u", changeWork{Action: actionPack, Names: []string{"d"}, Name: name, Expect: 100}); code != filesExists {
				t.Fatal("an archive was replaced")
			}
			code, res = r.w.change("home", "u", changeWork{Action: actionUnpack, Names: []string{name}})
			wantCode(t, code, "none")
			if r.read(t, "u/all/d/a") != "alpha" || r.mode(t, "u/all/d/sub/tool") != 0o755 || r.exists("u/all/d/.env") {
				t.Fatalf("res %+v", res)
			}
			code, _ = r.w.change("home", "u", changeWork{Action: actionUnpack, Names: []string{name}})
			wantCode(t, code, "none")
			if !r.exists("u/all (2)/d/a") {
				t.Fatal("never into an existing folder")
			}
		})
	}
}

func TestAnArchiveCannotWriteOutsideItsFolder(t *testing.T) {
	r := newWriteRig(t)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range []string{"../up", "/abs", "a/../../up", ".hidden", "x/.ssh/id_rsa", "ok"} {
		w, _ := z.Create(n)
		_, _ = io.WriteString(w, n)
	}
	_ = z.Close()
	r.mine(t, "u/bad.zip", b.String(), 0o644)
	code, res := r.w.change("home", "u", changeWork{Action: actionUnpack, Names: []string{"bad.zip"}})
	wantCode(t, code, "none")
	if res.Entries != 1 || res.Skipped != 5 || r.exists("up") || !r.exists("u/bad/ok") {
		t.Fatalf("res %+v", res)
	}

	b.Reset()
	g := gzip.NewWriter(&b)
	a := tar.NewWriter(g)
	_ = a.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: "l", Linkname: "/etc"})
	_ = a.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "l/passwd", Size: 1, Mode: 0o4755})
	_, _ = a.Write([]byte("x"))
	_ = a.Close()
	_ = g.Close()
	r.mine(t, "u/link.tar.gz", b.String(), 0o644)
	code, res = r.w.change("home", "u", changeWork{Action: actionUnpack, Names: []string{"link.tar.gz"}})
	wantCode(t, code, "none")
	st, err := os.Lstat(filepath.Join(r.dir, "u/link/l/passwd"))
	if err != nil || st.Mode()&os.ModeSetuid != 0 || res.Skipped != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestABombAndABrokenArchiveLeaveNothing(t *testing.T) {
	r := newWriteRig(t)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("zeros")
	_, _ = w.Write(make([]byte, 40<<20))
	_ = z.Close()
	r.mine(t, "u/bomb.zip", b.String(), 0o644)
	r.mine(t, "u/broken.zip", "not an archive", 0o644)
	for name, want := range map[string]string{"bomb.zip": filesBomb, "broken.zip": filesArchive} {
		code, _ := r.w.change("home", "u", changeWork{Action: actionUnpack, Names: []string{name}})
		wantCode(t, code, want)
	}
	entries, _ := os.ReadDir(filepath.Join(r.dir, "u"))
	if len(entries) != 2 {
		t.Fatalf("something was left: %v", entries)
	}
}

// Every writing operation has to reach filesWriteRequest: a missing case ends
// the worker without a word on the stream.
func TestEveryWritingOperationIsDispatched(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(src), "case opFilesMkdir,")
	arm := string(src)[i : i+strings.Index(string(src)[i:], "filesWriteRequest")]
	for op := range filesWriteActions {
		name := "opFiles"
		for _, part := range strings.Split(strings.TrimPrefix(op, "files."), "_") {
			name += strings.ToUpper(part[:1]) + part[1:]
		}
		if !strings.Contains(arm, name+",") && !strings.Contains(arm, name+":") {
			t.Errorf("%s is not dispatched", op)
		}
	}
}
