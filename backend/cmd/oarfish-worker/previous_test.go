package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const kumaImage = "docker.io/louislam/uptime-kuma@sha256:"

// previousRig is uptime-kuma after a good update from image 1 to image 2.
func previousRig(t *testing.T, op, fail string) (string, []string, packageHost) {
	t.Helper()
	id := strings.Repeat("a", 64)
	oldImage, newImage := kumaImage+strings.Repeat("1", 64), kumaImage+strings.Repeat("2", 64)
	ps := `[{"Id":"` + id + `","Names":["oarfish-uptime-kuma"],"Image":"` + newImage + `","State":"running","Labels":{"oarfish.template":"uptime-kuma"},"Ports":[{"host_port":8081,"container_port":3001}]}]`
	var calls []string
	h := packageHost{stateDir: t.TempDir(), pause: 1,
		free:        func(string) (uint64, bool) { return 10 << 30, true },
		answersHTTP: func(context.Context, int, string) bool { return true },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			line := strings.Join(args, " ")
			calls = append(calls, line)
			switch {
			case fail != "" && slices.ContainsFunc(strings.Split(fail, ","), func(f string) bool { return strings.Contains(line, f) }):
				return nil, 1, nil
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case len(args) > 1 && args[1] == duTool:
				return []byte("100\tx"), 0, nil
			case strings.HasPrefix(line, "image inspect"):
				return []byte("2048\n"), 0, nil
			}
			return nil, 0, nil
		}}
	r := updateRecord{Step: stepDone, Port: 8081, LogMB: 10, Folder: "/srv/oarfish-apps/uptime-kuma", Old: oldImage, New: newImage}
	if err := h.writeRecord("uptime-kuma", r); err != nil {
		t.Fatal(err)
	}
	rows, _, refusal := h.listContainers(context.Background(), engineRef)
	if refusal != refusalNone {
		t.Fatal(refusal)
	}
	h.markPrevious(rows)
	if len(rows) != 1 || !rows[0].Previous {
		t.Fatalf("not marked: %+v", rows)
	}
	if n := h.previousSize(context.Background(), h.previousOf(rows[0])); n == nil || *n != 102 {
		t.Fatalf("size %v", n)
	}
	calls = nil
	return h.previousStep(context.Background(), op, id, deployHost{memoryLimit: true}), calls, h
}

func TestBackToThePreviousVersion(t *testing.T) {
	got, calls, h := previousRig(t, opContainersUpdateBack, "")
	if got != refusalNone {
		t.Fatalf("%q %v", got, calls)
	}
	at := func(part string) int {
		return slices.IndexFunc(calls, func(s string) bool { return strings.Contains(s, part) })
	}
	remove, back := at("rm --force --ignore oarfish-uptime-kuma"), at(cpTool+" -a -- /srv/oarfish-apps/uptime-kuma/.before-update/data /srv/oarfish-apps/uptime-kuma/data")
	start, drop := at("run --detach"), at(rmTool+" -rf --one-file-system -- /srv/oarfish-apps/uptime-kuma/.before-update")
	if remove < 0 || back < remove || start < back || drop < start || !strings.Contains(calls[start], strings.Repeat("1", 64)) || !ran(calls, "image rm "+kumaImage+"2") {
		t.Errorf("order: %v", calls)
	}
	// The size of the log stays known; there is nothing left to go back to.
	if r, err := h.readRecord("uptime-kuma"); err != nil || r == nil || r.Old != "" || r.LogMB != 10 || r.Step != stepDone {
		t.Errorf("record %+v %v", r, err)
	}
}

// Whatever the way back needs is missing: the app is not touched.
func TestBackIsRefusedBeforeTheAppStops(t *testing.T) {
	for fail, want := range map[string]string{testTool + " -d": refusalFolder, "image exists,pull": refusalDownload} {
		got, calls, h := previousRig(t, opContainersUpdateBack, fail)
		if got != want || ran(calls, "rm --force") || ran(calls, rmTool) {
			t.Errorf("%s: %q %v", fail, got, calls)
		}
		if r, _ := h.readRecord("uptime-kuma"); r == nil || r.Old == "" || r.Step != stepDone {
			t.Errorf("%s: record %+v", fail, r)
		}
	}
}

// A way back that ends in the middle is finished by the next operation.
func TestBackIsFinishedLater(t *testing.T) {
	got, _, h := previousRig(t, opContainersUpdateBack, "run --detach")
	r, _ := h.readRecord("uptime-kuma")
	if got != refusalUpdateFailed || r == nil || r.Step != stepRunning {
		t.Fatalf("%q %+v", got, r)
	}
	var calls []string
	h.run = func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		calls = append(calls, strings.Join(args, " "))
		return nil, 0, nil
	}
	h.recoverUpdates(context.Background())
	if !ran(calls, kumaImage+"1") {
		t.Errorf("%v", calls)
	}
}

func TestForgetThePreviousVersion(t *testing.T) {
	got, calls, h := previousRig(t, opContainersUpdateForget, "")
	if got != refusalNone || ran(calls, "stop") || ran(calls, "rm --force") || !ran(calls, "image rm "+kumaImage+"1") ||
		!ran(calls, rmTool+" -rf --one-file-system -- /srv/oarfish-apps/uptime-kuma/.before-update") {
		t.Fatalf("%q %v", got, calls)
	}
	if r, err := h.readRecord("uptime-kuma"); err != nil || r == nil || r.Old != "" {
		t.Errorf("record %+v %v", r, err)
	}
	// A copy that cannot be removed is never a way back again.
	_, _, h = previousRig(t, opContainersUpdateForget, rmTool)
	if r, _ := h.readRecord("uptime-kuma"); r == nil || r.Old != "" {
		t.Errorf("record %+v", r)
	}
}
