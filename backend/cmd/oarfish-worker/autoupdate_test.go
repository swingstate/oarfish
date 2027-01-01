package main

import (
	"context"
	"strings"
	"testing"
)

// autoRig is uptime-kuma from an older image with a page that answers or not.
func autoRig(t *testing.T, state string, up bool) (packageHost, string, *[]string) {
	t.Helper()
	old := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
	id := strings.Repeat("a", 64)
	ps := `[{"Id":"` + id + `","Names":["oarfish-uptime-kuma"],"Image":"` + old + `","State":"` + state + `","Labels":{"oarfish.template":"uptime-kuma"},"Ports":[{"host_port":8081,"container_port":3001}]}]`
	calls := &[]string{}
	h := packageHost{stateDir: t.TempDir(), pause: 1,
		free:        func(string) (uint64, bool) { return 10 << 30, true },
		answersHTTP: func(context.Context, int, string) bool { return up },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			*calls = append(*calls, strings.Join(args, " "))
			switch {
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case args[0] == "inspect":
				return []byte("/srv/oarfish-apps/uptime-kuma/data\n"), 0, nil
			case len(args) > 1 && args[1] == duTool:
				return []byte("100\tx"), 0, nil
			}
			return nil, 0, nil
		}}
	tpl := containerTemplates["uptime-kuma"]
	saved := tpl
	tpl.health.Seconds = 0
	if up {
		tpl.health.Seconds = 5
	}
	containerTemplates["uptime-kuma"] = tpl
	t.Cleanup(func() { containerTemplates["uptime-kuma"] = saved })
	return h, id, calls
}

var autoHost = deployHost{freeBytes: 5 << 30, memoryLimit: true, memoryMB: 4000}

// Without the consent of a person nothing is downloaded or stopped.
func TestAutoUpdateNeedsConsent(t *testing.T) {
	h, id, calls := autoRig(t, "running", true)
	if got := h.autoUpdate(context.Background(), id, autoHost); got != refusalAutoNotAllowed {
		t.Fatalf("%q", got)
	}
	if ran(*calls, "pull") || ran(*calls, "stop") {
		t.Errorf("%v", *calls)
	}
	if got := h.setAuto(context.Background(), id, true); got != refusalNone {
		t.Fatalf("set: %q", got)
	}
	if got := h.setAuto(context.Background(), id, false); got != refusalNone || h.autoAllowed("uptime-kuma") {
		t.Fatalf("unset: %q", got)
	}
}

func TestAutoUpdate(t *testing.T) {
	ctx := context.Background()
	h, id, _ := autoRig(t, "running", true)
	h.setAuto(ctx, id, true)
	if got := h.autoUpdate(ctx, id, autoHost); got != refusalNone {
		t.Fatalf("%q", got)
	}
	h, id, calls := autoRig(t, "exited", true)
	h.setAuto(ctx, id, true)
	if got := h.autoUpdate(ctx, id, autoHost); got != refusalAppStopped || ran(*calls, "pull") {
		t.Errorf("stopped app: %q %v", got, *calls)
	}
}

// A version that did not work is not tried again by itself; a click may.
func TestAutoUpdateNeverLoops(t *testing.T) {
	ctx := context.Background()
	h, id, calls := autoRig(t, "running", false)
	h.setAuto(ctx, id, true)
	if got := h.autoUpdate(ctx, id, autoHost); got != refusalRolledBack {
		t.Fatalf("%q", got)
	}
	*calls = nil
	if got := h.autoUpdate(ctx, id, autoHost); got != refusalVersionRefused || ran(*calls, "pull") {
		t.Fatalf("again: %q %v", got, *calls)
	}
	rows := []containerRow{{Name: "oarfish-uptime-kuma", Template: "uptime-kuma", Image: "x"}}
	h.markAuto(rows)
	if !rows[0].Auto || !rows[0].Held {
		t.Errorf("row %+v", rows[0])
	}
	h.updateContainer(ctx, id, autoHost)
	if !ran(*calls, "pull") {
		t.Errorf("a click must try: %v", *calls)
	}
}

// A power cut during an automatic run holds the version back.
func TestAutoUpdatePowerCut(t *testing.T) {
	for _, auto := range []bool{true, false} {
		h, _, _ := autoRig(t, "running", true)
		image := containerTemplates["uptime-kuma"].image
		old := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
		r := updateRecord{Step: stepRunning, Port: 8081, LogMB: 5, Folder: "/srv/oarfish-apps/uptime-kuma", Old: old, New: image, Auto: auto}
		if err := h.writeRecord("uptime-kuma", r); err != nil {
			t.Fatal(err)
		}
		h.recoverUpdates(context.Background())
		if refused, ok := h.refusedImage("uptime-kuma"); !ok || (refused == image) != auto {
			t.Errorf("auto %v: refused %q", auto, refused)
		}
	}
}
