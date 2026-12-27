package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestUsedFoldersOfTheMounts(t *testing.T) {
	got := usedFoldersOf(strings.Join([]string{
		"oarfish-navidrome /srv/oarfish-apps/navidrome/data", "oarfish-navidrome /srv/oarfish-apps/navidrome/music",
		"oarfish-own-web /mnt/daten/oarfish-apps/own-web/data", "oarfish-own-web /mnt/daten/Meine Filme", "kino /mnt/daten/Meine Filme",
		"oarfish-safebucket-store /srv/oarfish-apps/safebucket/store", "x /run/lock", "x /srv/../etc", "x /srv", "x", "",
	}, "\n") + "\n")
	want := []string{
		"/srv/oarfish-apps/navidrome false [navidrome]", "/srv/oarfish-apps/navidrome/data false [navidrome]", "/srv/oarfish-apps/navidrome/music true [navidrome]",
		"/mnt/daten/oarfish-apps/own-web false [web]", "/mnt/daten/oarfish-apps/own-web/data false [web]", "/mnt/daten/Meine Filme true [web kino]",
		"/srv/oarfish-apps/safebucket false [safebucket]", "/srv/oarfish-apps/safebucket/store false [safebucket]",
	}
	var lines []string
	for _, f := range got {
		lines = append(lines, fmt.Sprint(f.Path, " ", f.Open, " ", f.Apps))
	}
	if !slices.Equal(lines, want) {
		t.Errorf("%q", lines)
	}
}

// The record follows the containers: a list asks the engine for the folders
// only when there are others, and a failure leaves the mark.
func TestUsedFoldersFollowTheContainers(t *testing.T) {
	ctx := context.Background()
	inspects, fails := 0, false
	h := packageHost{stateDir: t.TempDir(), run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] != "inspect" {
			return nil, 1, nil
		}
		inspects++
		if fails {
			return nil, 125, nil
		}
		return []byte("oarfish-jellyfin /srv/oarfish-apps/jellyfin/config\n"), 0, nil
	}}
	a, b := containerRow{ID: strings.Repeat("a", 64)}, containerRow{ID: strings.Repeat("b", 64), PartID: strings.Repeat("c", 64)}
	h.noteFolders(ctx, []containerRow{a, b})
	h.noteFolders(ctx, []containerRow{b, a})
	u, ok := h.readUsedFolders()
	if !ok || u.Changing || len(u.IDs) != 3 || len(u.Folders) != 2 || inspects != 1 {
		t.Fatalf("%+v %d", u, inspects)
	}
	h.foldersChanging()
	if u, _ := h.readUsedFolders(); !u.Changing || len(u.Folders) != 2 {
		t.Errorf("marked: %+v", u)
	}
	fails = true
	h.noteFolders(ctx, []containerRow{a})
	if u, _ := h.readUsedFolders(); !u.Changing || len(u.Folders) != 2 {
		t.Errorf("after a failure: %+v", u)
	}
	h.noteFolders(ctx, nil)
	if u, ok := h.readUsedFolders(); !ok || u.Changing || len(u.Folders) != 0 {
		t.Errorf("no containers: %+v", u)
	}
}

func TestOnlyChangesMarkTheFolders(t *testing.T) {
	for _, op := range []string{opContainersDeploy, opContainersRemove, opContainersRemoveData, opContainersUpdate, opContainersUpdateBack, opOwnCreate} {
		if !changesContainers(op) {
			t.Errorf("%s does not mark", op)
		}
	}
	for _, op := range []string{opContainersList, opContainersSizes, opContainersStart, opContainersStop, opOwnPlan} {
		if changesContainers(op) {
			t.Errorf("%s marks", op)
		}
	}
}

// A removal writes the record without the folders of what is gone.
func TestRemovingAnAppFreesItsFolder(t *testing.T) {
	f := newEngineFake(t)
	f.write("etc/passwd", engineUser+":x:998:998:c:"+engineHome+":/usr/sbin/nologin\n")
	id, gone := strings.Repeat("a", 64), false
	f.h.userRun = func(uint32, uint32) func(context.Context, string, []string) ([]byte, int, error) {
		return func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			switch {
			case args[0] == "ps" && gone:
				return []byte("[]"), 0, nil
			case args[0] == "ps":
				return []byte(`[{"Id":"` + id + `","Names":["oarfish-uptime-kuma"],"Image":"x","State":"running","Labels":{"oarfish.template":"uptime-kuma"}}]`), 0, nil
			case args[0] == "inspect":
				return []byte("oarfish-uptime-kuma /srv/oarfish-apps/uptime-kuma/data\n"), 0, nil
			case args[0] == "rm":
				if u, ok := f.h.readUsedFolders(); !ok || !u.Changing {
					t.Error("not marked before the change")
				}
				gone = true
			}
			return nil, 0, nil
		}
	}
	var res result
	runContainers(f.h, request{Op: opContainersList, Engine: engineRef}, &res)
	if u, ok := f.h.readUsedFolders(); !ok || u.Changing || len(u.Folders) != 2 {
		t.Fatalf("list: %+v", u)
	}
	runContainers(f.h, request{Op: opContainersRemove, Engine: engineRef, Container: id}, &res)
	if u, ok := f.h.readUsedFolders(); *res.Refusal != refusalNone || !ok || u.Changing || len(u.Folders) != 0 {
		t.Errorf("remove: %q %+v", *res.Refusal, u)
	}
}
