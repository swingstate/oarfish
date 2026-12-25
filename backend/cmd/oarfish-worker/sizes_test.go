package main

import (
	"context"
	"strings"
	"testing"
)

func TestContainerSizes(t *testing.T) {
	a, b, c := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	ps := `[{"Id":"` + a + `","Names":["oarfish-syncthing"],"Image":"x","State":"running","Labels":{"oarfish.template":"syncthing"},"Size":{"rootFsSize":2048000,"rwSize":1024}},` +
		`{"Id":"` + b + `","Names":["oarfish-uptime-kuma"],"Image":"x","State":"exited","Labels":{"oarfish.template":"uptime-kuma"},"Size":{"rootFsSize":1024,"rwSize":0}},` +
		`{"Id":"` + c + `","Names":["other"],"Image":"x","State":"running","Size":{"rootFsSize":-1,"rwSize":0}}]`
	mounts := map[string]string{
		a: "/mnt/daten/oarfish-apps/syncthing/config\n/mnt/daten/oarfish-apps/syncthing/sync\n",
		b: "/etc/oarfish-apps/uptime-kuma/data\n", // not a folder of ours
	}
	var measured []string
	h := packageHost{run: func(_ context.Context, tool string, args []string) ([]byte, int, error) {
		if tool != podmanTool {
			t.Fatalf("ran %s", tool)
		}
		switch args[0] {
		case "ps":
			return []byte(ps), 0, nil
		case "image":
			return []byte("4096000 2.0.1\x1b[31m\n"), 0, nil
		case "inspect":
			return []byte(mounts[args[len(args)-1]]), 0, nil
		case "unshare":
			measured = append(measured, args[len(args)-1])
			return []byte("4096\t" + args[len(args)-1] + "\n"), 1, nil
		}
		t.Fatalf("ran %v", args)
		return nil, 0, nil
	}}
	sizes, refusal := h.containerSizes(context.Background())
	if refusal != refusalNone || len(sizes) != 3 {
		t.Fatalf("%v %q", sizes, refusal)
	}
	if s := sizes[0]; s.AppKiB != 2000 || s.DataKiB == nil || *s.DataKiB != 4096 || s.Folder != "/mnt/daten/oarfish-apps/syncthing" {
		t.Errorf("syncthing: %+v", s)
	}
	if s := sizes[0]; s.ImageKiB != 4000 || s.Version != "2.0.1[31m" || sizes[2].ImageKiB != 0 {
		t.Errorf("images: %+v", sizes)
	}
	if sizes[1].Folder != "" || sizes[2].Folder != "" || sizes[1].DataKiB != nil || sizes[2].DataKiB != nil || sizes[2].AppKiB != 0 {
		t.Errorf("others: %+v", sizes[1:])
	}
	if len(measured) != 1 || measured[0] != "/mnt/daten/oarfish-apps/syncthing" {
		t.Errorf("measured %v", measured)
	}
}
