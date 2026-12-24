//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type recordIdentity struct{ calls [][2]int }

func (r *recordIdentity) become(uid, gid int) error {
	r.calls = append(r.calls, [2]int{uid, gid})
	return nil
}

// writeRig is a files rig with a folder "u" that belongs to a user that is not root.
type writeRig struct {
	*filesRig
	id *recordIdentity
	w  *writer
}

func newWriteRig(t *testing.T) *writeRig {
	t.Helper()
	r := &writeRig{filesRig: newFilesRig(t), id: &recordIdentity{}}
	r.w = newWriter(r.src, r.id)
	var n int
	r.w.nonce = func() string { n++; return strings.Repeat("0", 7) + string(rune('a'+n%6)) }
	r.own(t, "u")
	return r
}

// own makes a folder that belongs to a user that is not root (the running user
// when that already is one, 1000 otherwise).
func (r *writeRig) own(t *testing.T, name string) {
	t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		if err := os.Chown(p, 1000, 1000); err != nil {
			t.Skipf("cannot chown: %v", err)
		}
	}
}

func (r *writeRig) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (r *writeRig) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(r.dir, rel))
	return err == nil
}

func wantCode(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("code = %q, want %q", got, want)
	}
}

func TestMkdirMakesAFolderAsItsOwner(t *testing.T) {
	r := newWriteRig(t)
	code, res := r.w.change("home", "u", changeWork{Action: actionMkdir, Name: "new"})
	wantCode(t, code, "none")
	if res.Entries != 1 || !r.exists("u/new") {
		t.Fatalf("res %+v", res)
	}
	if len(r.id.calls) != 1 || r.id.calls[0][0] == 0 {
		t.Fatalf("identity %v", r.id.calls)
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionMkdir, Name: "new"})
	wantCode(t, code, filesExists)
}

func TestNamesAreChecked(t *testing.T) {
	r := newWriteRig(t)
	for _, n := range []string{".hidden", "a/b", "..", "", " x", "x ", "id_rsa", "a\x01b", "\xff"} {
		code, _ := r.w.change("home", "u", changeWork{Action: actionMkdir, Name: n})
		if code == "none" {
			t.Errorf("name %q was accepted", n)
		}
	}
}

func TestARootAndAFolderOfRootAreNotWritable(t *testing.T) {
	r := newWriteRig(t)
	code, _ := r.w.change("home", "", changeWork{Action: actionMkdir, Name: "x"})
	wantCode(t, code, filesWriteNotAllowed)
	if os.Geteuid() != 0 {
		t.Skip("needs root to make a folder of root")
	}
	if err := os.Mkdir(filepath.Join(r.dir, "rootdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _ = r.w.change("home", "rootdir", changeWork{Action: actionMkdir, Name: "x"})
	wantCode(t, code, filesWriteNotAllowed)
	if r.exists("rootdir/x") || len(r.id.calls) != 0 {
		t.Fatal("something was done as root")
	}
}

func TestRenameNeverReplacesUnlessAsked(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/a.txt", "A")
	r.put(t, "u/b.txt", "B")
	code, _ := r.w.change("home", "u", changeWork{Action: actionRename, Names: []string{"a.txt"}, NewName: "b.txt"})
	wantCode(t, code, filesExists)
	code, _ = r.w.change("home", "u", changeWork{Action: actionRename, Names: []string{"a.txt"}, NewName: "b.txt", Replace: true})
	wantCode(t, code, "none")
	if r.exists("u/a.txt") || r.read(t, "u/b.txt") != "A" {
		t.Fatal("not replaced")
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionRename, Names: []string{"b.txt"}, NewName: ".b"})
	wantCode(t, code, filesBlocked)
}

func TestAFolderIsNeverReplaced(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/f", "x")
	r.own(t, "u/d")
	code, _ := r.w.change("home", "u", changeWork{Action: actionRename, Names: []string{"f"}, NewName: "d", Replace: true})
	wantCode(t, code, filesIsDirectory)
}

func TestCopyKeepsContentModeAndTimeAndSkipsLinks(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/src/sub")
	r.own(t, "u/dst")
	r.put(t, "u/src/a.txt", "hello")
	r.put(t, "u/src/sub/b.txt", "world")
	if err := os.Chmod(filepath.Join(r.dir, "u/src/a.txt"), 0o4755); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(filepath.Join(r.dir, "u/src/a.txt"), when, when); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(r.dir, "u/src/link")); err != nil {
		t.Fatal(err)
	}
	code, res := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"src"}, DestRoot: "home", DestPath: "u/dst"})
	wantCode(t, code, "none")
	if res.Entries != 4 || res.Skipped != 1 {
		t.Fatalf("res %+v", res)
	}
	if r.read(t, "u/dst/src/a.txt") != "hello" || r.read(t, "u/dst/src/sub/b.txt") != "world" {
		t.Fatal("content")
	}
	st, _ := os.Stat(filepath.Join(r.dir, "u/dst/src/a.txt"))
	if st.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 || st.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", st.Mode())
	}
	if !st.ModTime().Equal(when) {
		t.Fatalf("time %v", st.ModTime())
	}
	if r.exists("u/dst/src/link") {
		t.Fatal("a link was copied")
	}
	if !r.exists("u/src/a.txt") {
		t.Fatal("source gone after copy")
	}
	ents, _ := os.ReadDir(filepath.Join(r.dir, "u/dst/src"))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), tempPrefix) {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestCopyRefusesWhatIsThereAndAFolderIntoItself(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/d/in")
	r.own(t, "u/e")
	r.put(t, "u/f", "1")
	r.put(t, "u/e/f", "2")
	code, _ := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"f"}, DestRoot: "home", DestPath: "u/e"})
	wantCode(t, code, filesExists)
	code, _ = r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"f"}, DestRoot: "home", DestPath: "u/e", Replace: true})
	wantCode(t, code, "none")
	if r.read(t, "u/e/f") != "1" {
		t.Fatal("not replaced")
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"d"}, DestRoot: "home", DestPath: "u/d/in"})
	wantCode(t, code, filesInvalidTarget)
	code, _ = r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "u"})
	wantCode(t, code, filesInvalidTarget)
}

func TestMoveInTheSameFileSystemRenames(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/to")
	r.put(t, "u/f", "x")
	code, res := r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "u/to"})
	wantCode(t, code, "none")
	if res.Entries != 1 || r.exists("u/f") || r.read(t, "u/to/f") != "x" {
		t.Fatalf("res %+v", res)
	}
}

func TestMoveNeedsTheSameOwner(t *testing.T) {
	r := newWriteRig(t)
	if os.Geteuid() != 0 {
		t.Skip("needs root to make a folder of another user")
	}
	r.own(t, "v")
	if err := os.Chown(filepath.Join(r.dir, "v"), 1001, 1001); err != nil {
		t.Fatal(err)
	}
	r.put(t, "u/f", "x")
	code, _ := r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "v"})
	wantCode(t, code, filesOwnerDiffers)
	if !r.exists("u/f") {
		t.Fatal("moved anyway")
	}
}

func TestCountRefusesMoreThanTheDialogShowed(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/d")
	r.own(t, "u/to")
	for _, n := range []string{"a", "b", "c"} {
		r.put(t, "u/d/"+n, n)
	}
	code, res := r.w.change("home", "u", changeWork{Action: actionCount, Names: []string{"d"}})
	wantCode(t, code, "none")
	if res.Entries != 4 || res.Bytes != 3 {
		t.Fatalf("res %+v", res)
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"d"}, DestRoot: "home", DestPath: "u/to", Expect: 2})
	wantCode(t, code, filesChanged)
	if r.exists("u/to/d") {
		t.Fatal("changed despite the refusal")
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"d"}, Expect: 2, Permanent: true})
	wantCode(t, code, filesChanged)
	if !r.exists("u/d/a") {
		t.Fatal("deleted despite the refusal")
	}
}

func TestDeleteForGoodRemovesTreesAndLinksButNotWhatTheyPointAt(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/d/in")
	r.put(t, "u/d/in/x", "x")
	r.put(t, "u/keep", "keep")
	if err := os.Symlink("../keep", filepath.Join(r.dir, "u/d/ln")); err != nil {
		t.Fatal(err)
	}
	code, res := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"d"}, Permanent: true})
	wantCode(t, code, "none")
	if r.exists("u/d") || !r.exists("u/keep") {
		t.Fatalf("res %+v", res)
	}
}

func TestDeleteGoesToTheTrashAndRecordsWhere(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/sub/f.txt", "bye")
	r.own(t, "u/sub")
	r.own(t, "u/"+trashName) // the test identity does not change the user, so the trash is made as its owner by hand
	code, res := r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f.txt"}, TrashPercent: 20})
	if code == filesNeedsPermanent {
		t.Skip("the test file system is too small for the trash")
	}
	wantCode(t, code, "none")
	if !res.Trashed || r.exists("u/sub/f.txt") {
		t.Fatalf("res %+v", res)
	}
	ents, err := os.ReadDir(filepath.Join(r.dir, "u", trashName))
	if err != nil || len(ents) != 1 || !validTrashID(ents[0].Name()) {
		t.Fatalf("trash %v %v", ents, err)
	}
	item := filepath.Join(r.dir, "u", trashName, ents[0].Name())
	if b, _ := os.ReadFile(filepath.Join(item, "item")); string(b) != "bye" {
		t.Fatal("item")
	}
	if b, _ := os.ReadFile(filepath.Join(item, "meta")); !strings.Contains(string(b), `"name":"f.txt"`) || !strings.Contains(string(b), `"dir":"u/sub"`) {
		t.Fatalf("meta %s", b)
	}
}

func TestTrashOffAndTooSmallNeedTheSecondQuestion(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/sub/f", "x")
	r.own(t, "u/sub")
	// The trash is never made at the root of the place, only below its first folder.
	code, _ := r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f"}, TrashPercent: 0})
	wantCode(t, code, "none") // 0 = off: removed for good, as the setting says
	if r.exists("u/sub/f") {
		t.Fatal("still there")
	}
	r.put(t, "u/sub/g", strings.Repeat("x", 1<<20))
	code, _ = r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"g"}, TrashPercent: 1})
	if code != filesNeedsPermanent && code != "none" {
		t.Fatalf("code %q", code)
	}
}

func TestCancelStopsTheCopyAndLeavesNoTempFile(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/to")
	r.put(t, "u/big", strings.Repeat("x", 1<<20))
	r.w.cancelled = func() bool { return true }
	code, _ := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"big"}, DestRoot: "home", DestPath: "u/to"})
	wantCode(t, code, filesCancelled)
	ents, _ := os.ReadDir(filepath.Join(r.dir, "u/to"))
	if len(ents) != 0 {
		t.Fatalf("left %v", ents)
	}
}

func TestHiddenAndSecretEntriesAreNotChanged(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/.profile", "x")
	r.put(t, "u/id_rsa", "x")
	for _, n := range []string{".profile", "id_rsa"} {
		code, _ := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{n}, Permanent: true})
		wantCode(t, code, filesBlocked)
	}
	code, _ := r.w.change("home", ".ssh", changeWork{Action: actionMkdir, Name: "x"})
	wantCode(t, code, filesBlocked)
}

func TestDuplicateNamesAndOutOfRangeSettingsAreRefused(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/a", "x")
	code, _ := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"a", "a"}, Permanent: true})
	wantCode(t, code, filesPathInvalid)
	code, _ = r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"a"}, TrashPercent: 21})
	wantCode(t, code, filesPathInvalid)
	code, _ = r.w.change("home", "u", changeWork{Action: "format"})
	wantCode(t, code, filesPathInvalid)
}

func TestTheProductionIdentityIsRefusedForRoot(t *testing.T) {
	if err := (dropToOwner{}).become(0, 0); err == nil {
		t.Fatal("becoming root was accepted")
	}
}
