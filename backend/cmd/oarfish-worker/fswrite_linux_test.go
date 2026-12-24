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
	code, res := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"src"}, DestRoot: "home", DestPath: "u/dst", Expect: 10_000})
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
	code, _ := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"f"}, DestRoot: "home", DestPath: "u/e", Expect: 10_000})
	wantCode(t, code, filesExists)
	code, _ = r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"f"}, DestRoot: "home", DestPath: "u/e", Replace: true, Expect: 10_000})
	wantCode(t, code, "none")
	if r.read(t, "u/e/f") != "1" {
		t.Fatal("not replaced")
	}
	code, _ = r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"d"}, DestRoot: "home", DestPath: "u/d/in", Expect: 10_000})
	wantCode(t, code, filesInvalidTarget)
	code, _ = r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "u", Expect: 10_000})
	wantCode(t, code, filesInvalidTarget)
}

func TestMoveInTheSameFileSystemRenames(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/to")
	r.put(t, "u/f", "x")
	code, res := r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "u/to", Expect: 10_000})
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
	code, _ := r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"f"}, DestRoot: "home", DestPath: "v", Expect: 10_000})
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
	code, res := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"d"}, Permanent: true, Expect: 10_000})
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
	code, res := r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f.txt"}, TrashPercent: 20, Expect: 10_000})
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
	// Without a trash nothing is removed until deleting for good is asked for.
	code, _ := r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f"}, TrashPercent: 0, Expect: 1})
	wantCode(t, code, filesNeedsPermanent)
	if !r.exists("u/sub/f") {
		t.Fatal("removed without the second question")
	}
	code, _ = r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f"}, Permanent: true, Expect: 1})
	wantCode(t, code, "none")
}

func TestNothingRunsWithoutTheCountTheDialogShowed(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/d/a", "x")
	r.own(t, "u/d")
	r.own(t, "u/to")
	for _, a := range []string{actionCopy, actionMove, actionDelete} {
		code, _ := r.w.change("home", "u", changeWork{Action: a, Names: []string{"d"}, DestRoot: "home", DestPath: "u/to", Permanent: true})
		wantCode(t, code, filesChanged)
	}
	if !r.exists("u/d/a") || r.exists("u/to/d") {
		t.Fatal("something happened")
	}
}

// moveAcross moves as between two drives.
func moveAcross(r *writeRig, during func()) (string, changeResult) {
	r.w.renames = func(_, _ *folder) bool { return false }
	if during != nil {
		done := false
		r.w.progress = func(entries, total int, _ int64) {
			if !done && entries == total {
				done = true
				during()
			}
		}
	}
	return r.w.change("home", "u", changeWork{Action: actionMove, Names: []string{"d"}, DestRoot: "home", DestPath: "u/to", Expect: 10_000})
}

func TestAMoveAcrossDrivesRefusesWhatACopyWouldLeaveBehind(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/d/a", "x")
	r.own(t, "u/d")
	r.own(t, "u/to")
	if err := os.Symlink("a", filepath.Join(r.dir, "u/d/link")); err != nil {
		t.Fatal(err)
	}
	code, _ := moveAcross(r, nil)
	wantCode(t, code, filesWouldLose)
	if !r.exists("u/d/a") || !r.exists("u/d/link") || r.exists("u/to/d") {
		t.Fatal("something was done")
	}
}

func TestAMoveAcrossDrivesKeepsWhatCameOrChangedAfterTheCopy(t *testing.T) {
	for name, during := range map[string]func(t *testing.T, r *writeRig){
		"new":     func(t *testing.T, r *writeRig) { r.put(t, "u/d/late", "new") },
		"changed": func(t *testing.T, r *writeRig) { r.put(t, "u/d/a", "a newer and longer version") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newWriteRig(t)
			r.put(t, "u/d/a", "x")
			r.own(t, "u/d")
			r.own(t, "u/to")
			code, _ := moveAcross(r, func() { during(t, r) })
			wantCode(t, code, filesChanged)
			kept := map[string]string{"new": "u/d/late", "changed": "u/d/a"}[name]
			if !r.exists(kept) {
				t.Fatal("removed what was not copied")
			}
		})
	}
}

func TestAMoveAcrossDrivesMoves(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/d/sub/a", "x")
	r.own(t, "u/d")
	r.own(t, "u/d/sub")
	r.own(t, "u/to")
	code, _ := moveAcross(r, nil)
	wantCode(t, code, "none")
	if r.exists("u/d") || r.read(t, "u/to/d/sub/a") != "x" {
		t.Fatal("not moved")
	}
}

func TestCancelStopsTheCopyAndLeavesNoTempFile(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/to")
	r.put(t, "u/big", strings.Repeat("x", 1<<20))
	r.w.cancelled = func() bool { return true }
	code, _ := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"big"}, DestRoot: "home", DestPath: "u/to", Expect: 10_000})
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
		code, _ := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{n}, Permanent: true, Expect: 10_000})
		wantCode(t, code, filesBlocked)
	}
	code, _ := r.w.change("home", ".ssh", changeWork{Action: actionMkdir, Name: "x"})
	wantCode(t, code, filesBlocked)
}

func TestDuplicateNamesAndOutOfRangeSettingsAreRefused(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/a", "x")
	code, _ := r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"a", "a"}, Permanent: true, Expect: 10_000})
	wantCode(t, code, filesPathInvalid)
	code, _ = r.w.change("home", "u", changeWork{Action: actionDelete, Names: []string{"a"}, TrashPercent: 21, Expect: 10_000})
	wantCode(t, code, filesPathInvalid)
	code, _ = r.w.change("home", "u", changeWork{Action: "format"})
	wantCode(t, code, filesPathInvalid)
}

func TestTheProductionIdentityIsRefusedForRoot(t *testing.T) {
	if err := (dropToOwner{}).become(0, 0); err == nil {
		t.Fatal("becoming root was accepted")
	}
}

func TestLeftoversOfAKilledChangeAreSwept(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/dst")
	r.own(t, "u/dst/.oarfish-0123abcd")
	r.own(t, "u/dst/.oarfish-trash")
	r.put(t, "u/dst/.oarfish-deadbeef", "half")
	r.put(t, "u/dst/.oarfish-deadbeef-old", "second name")
	r.put(t, "u/dst/.oarfish-notes", "mine")
	r.put(t, "u/f", "x")
	for _, n := range []string{".oarfish-deadbeef", ".oarfish-deadbeef-old"} {
		if os.Geteuid() == 0 {
			if err := os.Chown(filepath.Join(r.dir, "u/dst", n), 1000, 1000); err != nil {
				t.Skip(err)
			}
		}
	}
	code, _ := r.w.change("home", "u", changeWork{Action: actionCopy, Names: []string{"f"}, DestRoot: "home", DestPath: "u/dst", Expect: 1})
	wantCode(t, code, "none")
	for _, gone := range []string{"u/dst/.oarfish-0123abcd", "u/dst/.oarfish-deadbeef", "u/dst/.oarfish-deadbeef-old"} {
		if r.exists(gone) {
			t.Errorf("%s is still there", gone)
		}
	}
	if !r.exists("u/dst/.oarfish-trash") || !r.exists("u/dst/.oarfish-notes") {
		t.Fatal("what is not a temporary name was removed")
	}
}

func TestAFolderWithAMountBelowIsNotRenamed(t *testing.T) {
	r := newWriteRig(t)
	r.own(t, "u/d/drive")
	real, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := r.w.change("home", "u", changeWork{Action: actionMkdir, Name: "first"}) // loads the mount table
	wantCode(t, code, "none")
	r.src.mounts[1<<40] = mountEntry{point: filepath.Join(real, "u/d/drive")}
	code, _ = r.w.change("home", "u", changeWork{Action: actionRename, Names: []string{"d"}, NewName: "e"})
	wantCode(t, code, filesIsMount)
}

func TestTheTrashIsAtTheTopOfTheOwnersFolders(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to make a folder of root")
	}
	r := newWriteRig(t)
	if err := os.Mkdir(filepath.Join(r.dir, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.own(t, "shared/me")
	r.own(t, "shared/me/sub")
	r.own(t, "shared/me/.oarfish-trash") // the fake identity would make it as root
	r.put(t, "shared/me/sub/f", "x")
	if err := os.Chown(filepath.Join(r.dir, "shared/me/sub/f"), 1000, 1000); err != nil {
		t.Skip(err)
	}
	code, res := r.w.change("home", "shared/me/sub", changeWork{Action: actionDelete, Names: []string{"f"}, Expect: 1, TrashPercent: 5})
	wantCode(t, code, "none")
	if !res.Trashed || !r.exists("shared/me/.oarfish-trash") || r.exists("shared/.oarfish-trash") {
		t.Fatalf("res %+v", res)
	}
}
