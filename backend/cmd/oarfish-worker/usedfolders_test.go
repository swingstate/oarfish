package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestUsedFoldersOfTheMounts(t *testing.T) {
	got := usedFoldersOf(strings.Join([]string{
		"/srv/oarfish-apps/navidrome/data", "/srv/oarfish-apps/navidrome/music",
		"/mnt/daten/oarfish-apps/own-web/data", "/mnt/daten/Meine Filme", "/mnt/daten/Meine Filme",
		"/srv/oarfish-apps/unknown/x", "/run/lock", "/srv/../etc", "/srv", "",
	}, "\n") + "\n")
	want := []usedFolder{
		{Path: "/srv/oarfish-apps/navidrome"}, {Path: "/srv/oarfish-apps/navidrome/data"}, {Path: "/srv/oarfish-apps/navidrome/music", Open: true},
		{Path: "/mnt/daten/oarfish-apps/own-web"}, {Path: "/mnt/daten/oarfish-apps/own-web/data"}, {Path: "/mnt/daten/Meine Filme", Open: true},
		{Path: "/srv/oarfish-apps/unknown"}, {Path: "/srv/oarfish-apps/unknown/x"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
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
		return []byte("/srv/oarfish-apps/jellyfin/config\n"), 0, nil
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
				return []byte("/srv/oarfish-apps/uptime-kuma/data\n"), 0, nil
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
