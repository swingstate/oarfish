package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestRemoveWithData(t *testing.T) {
	id := strings.Repeat("a", 64)
	ps := `[{"Id":"` + id + `","Names":["oarfish-uptime-kuma"],"State":"running","Labels":{"oarfish.template":"uptime-kuma"}}]`
	remove := func(mount, fail string) (string, []string) {
		var calls []string
		h := packageHost{stateDir: t.TempDir(), run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			line := strings.Join(args, " ")
			calls = append(calls, line)
			switch {
			case fail != "" && strings.Contains(line, fail):
				return nil, 1, nil
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case args[0] == "inspect":
				return []byte(mount + "\n"), 0, nil
			}
			return nil, 0, nil
		}}
		return h.removeWithData(context.Background(), id), calls
	}
	at := func(calls []string, part string) int {
		return slices.IndexFunc(calls, func(s string) bool { return strings.Contains(s, part) })
	}

	got, calls := remove("/srv/oarfish-apps/uptime-kuma/data", "")
	gone, deleted := at(calls, "rm --force --volumes "+id), at(calls, "unshare "+rmTool+" -rf --one-file-system -- /srv/oarfish-apps/uptime-kuma")
	if got != refusalNone || gone < 0 || deleted < gone || !strings.HasSuffix(calls[deleted], "/uptime-kuma") {
		t.Errorf("%q %v", got, calls)
	}
	// A volume the engine made for a folder the image declares comes first.
	got, calls = remove("/var/lib/oarfish-containers/volumes/0f/_data\n/srv/oarfish-apps/uptime-kuma/data", "")
	if got != refusalNone || at(calls, "-- /srv/oarfish-apps/uptime-kuma") < 0 || at(calls, "-rf --one-file-system -- /var") >= 0 {
		t.Errorf("volume first: %q %v", got, calls)
	}
	// A folder that is not the app's, and a drive that is not mounted: nothing is removed.
	for _, mount := range []string{"/srv", "/srv/oarfish-apps/jellyfin/config", "/mnt/gone/oarfish-apps/uptime-kuma/data"} {
		got, calls := remove(mount, "")
		if got != refusalFolder || at(calls, "rm ") >= 0 || at(calls, rmTool) >= 0 {
			t.Errorf("%s: %q %v", mount, got, calls)
		}
	}
	if got, calls := remove("/srv/oarfish-apps/uptime-kuma/data", rmTool); got != refusalDataKept {
		t.Errorf("%q %v", got, calls)
	}
}
