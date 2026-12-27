package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// updateRig runs an update of uptime-kuma from an older image; fail says which
// command ends badly, up whether the page answers.
func updateRig(t *testing.T, fail string, up bool) (string, []string, packageHost) {
	t.Helper()
	old := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
	id := strings.Repeat("a", 64)
	ps := `[{"Id":"` + id + `","Names":["oarfish-uptime-kuma"],"Image":"` + old + `","State":"running","Labels":{"oarfish.template":"uptime-kuma"},"Ports":[{"host_port":8081,"container_port":3001}]}]`
	var calls []string
	h := packageHost{stateDir: t.TempDir(), pause: 1,
		free:        func(string) (uint64, bool) { return 10 << 30, true },
		answersHTTP: func(context.Context, int, string) bool { return up },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			line := strings.Join(args, " ")
			calls = append(calls, line)
			switch {
			case fail != "" && strings.Contains(line, fail):
				return nil, 1, nil
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case args[0] == "inspect":
				return []byte("/srv/oarfish-apps/uptime-kuma/data\n"), 0, nil
			case len(args) > 1 && args[1] == duTool:
				return []byte("100\tx"), 0, nil
			}
			return nil, 0, nil
		}}
	// The health time of the entry is long; a page that stays away ends it.
	ctx := context.Background()
	if !up {
		tpl := containerTemplates["uptime-kuma"]
		saved := tpl
		tpl.health.Seconds = 0
		containerTemplates["uptime-kuma"] = tpl
		t.Cleanup(func() { containerTemplates["uptime-kuma"] = saved })
	}
	got := h.updateContainer(ctx, id, deployHost{freeBytes: 5 << 30, memoryLimit: true, memoryMB: 4000})
	return got, calls, h
}

func ran(calls []string, part string) bool {
	return slices.ContainsFunc(calls, func(s string) bool { return strings.Contains(s, part) })
}

func TestUpdate(t *testing.T) {
	got, calls, h := updateRig(t, "", true)
	if got != refusalNone {
		t.Fatalf("%q %v", got, calls)
	}
	stop := slices.Index(calls, "stop oarfish-uptime-kuma")
	pull := slices.IndexFunc(calls, func(s string) bool { return strings.HasPrefix(s, "pull") })
	if pull < 0 || stop < pull || !ran(calls, cpTool+" -a -- /srv/oarfish-apps/uptime-kuma/data /srv/oarfish-apps/uptime-kuma/.before-update/data") {
		t.Errorf("order: %v", calls)
	}
	if r, err := h.readRecord("uptime-kuma"); err != nil || r == nil || r.Step != stepDone || r.Port != 8081 {
		t.Errorf("record %+v %v", r, err)
	}
}

func TestUpdateGoesBack(t *testing.T) {
	for name, c := range map[string]struct {
		fail string
		up   bool
		want string
	}{
		"no download": {"pull", true, refusalDownload},
		"no answer":   {"", false, refusalRolledBack},
		"copy fails":  {cpTool + " -a", true, refusalRolledBack},
		"run fails":   {"run --detach", true, refusalUpdateFailed},
	} {
		got, calls, h := updateRig(t, c.fail, c.up)
		if got != c.want {
			t.Errorf("%s: %q, want %q %v", name, got, c.want, calls)
		}
		r, _ := h.readRecord("uptime-kuma")
		// Without either version the record stays for the next try.
		if (r != nil && r.Step == stepRunning) != (c.want == refusalUpdateFailed) {
			t.Errorf("%s: record %+v", name, r)
		}
		if name == "no download" && ran(calls, "stop") {
			t.Errorf("%s: the app was stopped: %v", name, calls)
		}
	}
}

func TestAnsweredStatus(t *testing.T) {
	for start, want := range map[string]bool{"HTTP/1.1 200": true, "HTTP/1.0 302": true, "HTTP/1.1 401": true,
		"HTTP/1.1 404": false, "HTTP/1.1 502": false, "SSH-2.0-Open": false} {
		if answeredStatus(start) != want {
			t.Errorf("%q", start)
		}
	}
}

// A power cut while copying leaves a half copy: it must not take the place of
// the data.
func TestRecoverAfterPowerCut(t *testing.T) {
	for step, restores := range map[string]bool{stepCopying: false, stepRunning: true} {
		var calls []string
		h := packageHost{stateDir: t.TempDir(), run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			return nil, 0, nil
		}}
		image := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
		r := updateRecord{Step: step, Port: 8081, LogMB: 5, Folder: "/srv/oarfish-apps/uptime-kuma", Old: image, New: image}
		if err := h.writeRecord("uptime-kuma", r); err != nil {
			t.Fatal(err)
		}
		h.recoverUpdates(context.Background())
		if ran(calls, rmTool+" -rf") != restores {
			t.Errorf("%s: %v", step, calls)
		}
		if got, err := h.readRecord("uptime-kuma"); got != nil || err != nil {
			t.Errorf("%s: record %+v %v", step, got, err)
		}
	}
}

// An entry with a command of its own keeps it behind the image.
func TestStartVersionWithCommand(t *testing.T) {
	tpl := containerTemplates["uptime-kuma"]
	saved := tpl
	tpl.args = []string{"--flag", "value"}
	containerTemplates["uptime-kuma"] = tpl
	t.Cleanup(func() { containerTemplates["uptime-kuma"] = saved })
	var run []string
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] == "run" {
			run = args
		}
		return nil, 0, nil
	}}
	image := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
	if !h.startVersion(context.Background(), "uptime-kuma", updateRecord{Port: 8081, LogMB: 5}, image) {
		t.Fatal("not started")
	}
	if n := len(run); n < 3 || !slices.Equal(run[n-3:], []string{image, "--flag", "value"}) {
		t.Errorf("%v", run)
	}
}
