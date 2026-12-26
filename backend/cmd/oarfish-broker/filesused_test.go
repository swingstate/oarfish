package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const usedRecord = `{"ids":[],"folders":[{"path":"/srv/oarfish-apps/navidrome","apps":["navidrome"]},{"path":"/srv/oarfish-apps/navidrome/data","apps":["navidrome"]},` +
	`{"path":"/srv/oarfish-apps/navidrome/music","open":true,"apps":["navidrome","web"]},{"path":"/mnt/daten/Medien/Filme","open":true,"apps":["navidrome","web"]}]}`

// usedRig has a managed Podman and the record of the worker, "" for none.
func usedRig(t *testing.T, record string) *rig {
	t.Helper()
	r := newFilesRig(t)
	r.onRun = nil
	writeFile(t, r.ledgerPath(), "", 0o600)
	if err := r.writeLedger([]ledgerEntry{{Kind: packageKind, Ref: podmanRef, State: string(hostManaged),
		CID: testCID, Plugin: "containers", Time: r.now().UTC().Format(time.RFC3339)}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.state, appsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if record != "" {
		writeFile(t, filepath.Join(r.state, appsDir, usedFoldersFile), record, 0o600)
	}
	return r
}

func deleteLine(root, path, name string) string {
	return writeLine(opFilesDelete, `"root":"`+root+`","path":"`+path+`","names":["`+name+`"],"expect":1,"trash_percent":5,"permanent":false`)
}

func TestWhatAContainerUsesStays(t *testing.T) {
	r := usedRig(t, usedRecord)
	for _, c := range []struct {
		root, path, name string
		want             code
	}{
		{"srv", "oarfish-apps", "navidrome", codeFilesInUse},
		{"srv", "", "oarfish-apps", codeFilesInUse},
		{"srv", "oarfish-apps/navidrome", "app.env", codeFilesInUse},
		{"srv", "oarfish-apps/navidrome/data", "navidrome.db", codeFilesInUse},
		{"srv", "oarfish-apps/navidrome", "music", codeFilesInUse},
		{"mnt", "daten/Medien", "Filme", codeFilesInUse},
		{"mnt", "daten", "Medien", codeFilesInUse},
		// The person's own files, a removed app, and a name that only starts the same.
		{"srv", "oarfish-apps/navidrome/music", "lied.mp3", codeAccepted},
		{"mnt", "daten/Medien/Filme", "a.mkv", codeAccepted},
		{"srv", "oarfish-apps", "jellyfin", codeAccepted},
		{"mnt", "daten/Medien", "Filme2", codeAccepted},
		{"home", "u", "navidrome", codeAccepted},
	} {
		before := len(r.runList())
		a := r.ask(t, deleteLine(c.root, c.path, c.name))
		if a.Code != c.want || (len(r.runList()) > before) != (c.want == codeAccepted) {
			t.Errorf("%s %s/%s: %+v", c.root, c.path, c.name, a)
		}
	}
}

func TestRenameAndMoveAreHeldAndTheRestIsNot(t *testing.T) {
	at := `"root":"srv","path":"oarfish-apps","names":["jellyfin","navidrome"]`
	for op, c := range map[string]struct {
		m    string
		want code
	}{
		opFilesRename: {`"root":"srv","path":"oarfish-apps","names":["navidrome"],"new_name":"x","replace":false`, codeFilesInUse},
		opFilesMove:   {at + `,"dest_root":"home","dest_path":"u","replace":false,"expect":9`, codeFilesInUse},
		opFilesCopy:   {at + `,"dest_root":"home","dest_path":"u","replace":false,"expect":9`, codeAccepted},
	} {
		if a := usedRig(t, usedRecord).ask(t, writeLine(op, c.m)); a.Code != c.want {
			t.Errorf("%s: %+v", op, a)
		}
	}
}

// Without a record the containers are listed first; while they change, every
// folder of an app counts as used.
func TestTheRecordIsMadeWhenItIsMissing(t *testing.T) {
	r := usedRig(t, "")
	lists := 0
	r.onRun = func(r *rig) {
		if req := r.workerRequest(t); req["op"] == opContainersList {
			lists++
			writeFile(t, filepath.Join(r.state, appsDir, usedFoldersFile), usedRecord, 0o600)
			r.putResult(t, testCID, filesResult(opContainersList, classContainers, testCID, "none", `,"containers":{"rows":[],"more":false}`))
		}
	}
	if a := r.ask(t, deleteLine("mnt", "daten/Medien", "Filme")); a.Code != codeFilesInUse || lists != 1 {
		t.Fatalf("%+v, %d lists", a, lists)
	}
	if a := r.ask(t, deleteLine("srv", "oarfish-apps", "jellyfin")); a.Code != codeAccepted || lists != 1 {
		t.Errorf("%+v, %d lists", a, lists)
	}
	for name, record := range map[string]string{"changing": `{"changing":true,"folders":[]}`, "broken": `{`} {
		r := usedRig(t, record)
		if a := r.ask(t, deleteLine("srv", "oarfish-apps", "jellyfin")); a.Code != codeFilesInUse {
			t.Errorf("%s: %+v", name, a)
		}
		if a := r.ask(t, deleteLine("srv", "www", "a")); a.Code != codeAccepted {
			t.Errorf("%s, elsewhere: %+v", name, a)
		}
	}
}

func TestAListingSaysWhatIsUsed(t *testing.T) {
	r := usedRig(t, usedRecord)
	for _, c := range []struct {
		root, path, want string
	}{
		{"srv", "", "[{oarfish-apps [navidrome web]}]"},
		{"srv", "oarfish-apps", "[{navidrome [navidrome web]}]"},
		{"srv", "oarfish-apps/navidrome", "[{ [navidrome]}]"},
		{"srv", "oarfish-apps/navidrome/music", "[]"},
		{"mnt", "daten", "[{Medien [navidrome web]}]"},
		{"home", "u", "[]"},
	} {
		if a := r.ask(t, listLine(c.root, c.path)); a.Code != codeAccepted || fmt.Sprint(a.Used) != c.want {
			t.Errorf("%s/%s: %+v %v", c.root, c.path, a, a.Used)
		}
	}
	if u := (usedFolders{Changing: true}).here("/srv"); fmt.Sprint(u) != "[{oarfish-apps []}]" {
		t.Errorf("changing: %v", u)
	}
	many := usedFolders{}
	for i := range 60 {
		many.Folders = append(many.Folders, usedFolder{Path: "/mnt/daten/" + strings.Repeat("x", 100) + string(rune('A'+i)), Apps: []string{"a"}})
	}
	if u := many.here("/mnt/daten"); fmt.Sprint(u) != "[{ []}]" {
		t.Errorf("too much for an answer: %v", u)
	}
}
