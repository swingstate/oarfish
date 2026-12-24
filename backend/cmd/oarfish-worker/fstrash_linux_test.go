//go:build linux

package main

import (
	"strings"
	"testing"
)

// trashed puts u/sub/f into the trash of u and returns the listed items.
func trashed(t *testing.T, r *writeRig) []trashEntry {
	t.Helper()
	var got []trashEntry
	r.w.items = func(c []trashEntry) { got = append(got, c...) }
	code, _ := r.w.change("home", "u", changeWork{Action: actionTrashList})
	wantCode(t, code, "none")
	return got
}

func trashOne(t *testing.T, r *writeRig, content string) {
	t.Helper()
	r.put(t, "u/sub/f.txt", content)
	r.own(t, "u/sub")
	r.own(t, "u/.oarfish-trash") // the fake identity would make it as root
	code, _ := r.w.change("home", "u/sub", changeWork{Action: actionDelete, Names: []string{"f.txt"}, TrashPercent: 20, Expect: 1})
	wantCode(t, code, "none")
}

func TestTheTrashListsAndRestoresToTheOldPlace(t *testing.T) {
	r := newWriteRig(t)
	if got := trashed(t, r); len(got) != 0 {
		t.Fatalf("items %v", got)
	}
	trashOne(t, r, "one")
	got := trashed(t, r)
	if len(got) != 1 || got[0].Name != "f.txt" || got[0].Dir != "u/sub" || got[0].Bytes != 3 {
		t.Fatalf("items %+v", got)
	}
	code, res := r.w.change("home", "u/sub", changeWork{Action: actionRestore, Names: []string{got[0].ID}})
	wantCode(t, code, "none")
	if res.Entries != 1 || res.Elsewhere != 0 || r.read(t, "u/sub/f.txt") != "one" || len(trashed(t, r)) != 0 {
		t.Fatalf("res %+v", res)
	}
}

func TestARestoreNeverReplaces(t *testing.T) {
	r := newWriteRig(t)
	trashOne(t, r, "old")
	r.put(t, "u/sub/f.txt", "new")
	id := trashed(t, r)[0].ID
	code, res := r.w.change("home", "u", changeWork{Action: actionRestore, Names: []string{id}})
	wantCode(t, code, "none")
	if res.Elsewhere != 1 || r.read(t, "u/sub/f.txt") != "new" || r.read(t, "u/sub/f (2).txt") != "old" {
		t.Fatalf("res %+v", res)
	}
}

func TestARecordThatPointsElsewhereRestoresToTheTop(t *testing.T) {
	r := newWriteRig(t)
	trashOne(t, r, "x")
	id := trashed(t, r)[0].ID
	r.own(t, "other")
	// The record belongs to the owner of the trash, who can write anything in it.
	r.put(t, "u/.oarfish-trash/"+id+"/meta", `{"v":1,"root":"home","dir":"other","name":"f.txt","time":1,"bytes":1,"entries":1}`)
	code, res := r.w.change("home", "u", changeWork{Action: actionRestore, Names: []string{id}})
	wantCode(t, code, "none")
	if res.Elsewhere != 1 || r.exists("other/f.txt") || !r.exists("u/f.txt") {
		t.Fatalf("res %+v", res)
	}
}

func TestEmptyingTheTrash(t *testing.T) {
	r := newWriteRig(t)
	trashOne(t, r, strings.Repeat("x", 10))
	code, res := r.w.change("home", "u", changeWork{Action: actionTrashEmpty})
	wantCode(t, code, "none")
	if res.Entries != 1 || len(trashed(t, r)) != 0 {
		t.Fatalf("res %+v", res)
	}
	code, _ = r.w.change("home", "", changeWork{Action: actionTrashEmpty})
	wantCode(t, code, filesWriteNotAllowed)
}

func TestNumberedKeepsTheEnding(t *testing.T) {
	for in, want := range map[string]string{"a.txt": "a (2).txt", "a": "a (2)", strings.Repeat("ä", 127): strings.Repeat("ä", 125) + " (2)"} {
		if got := numbered(in, 2); got != want {
			t.Errorf("numbered(%q) = %q", in, got)
		}
	}
}
