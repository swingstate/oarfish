package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDeploy(t *testing.T) {
	c := deployChoice{Template: "excalidraw", Port: 8080, LogMB: 5, MinFreeGB: 2}
	fine := deployHost{freeBytes: 3 << 30, memoryLimit: true}
	var calls []string
	h := packageHost{run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
		calls = append(calls, path+" "+strings.Join(args, " "))
		return []byte("[]"), 0, nil
	}}
	if got := h.deploy(context.Background(), c, fine); got != refusalNone {
		t.Fatalf("deploy: %q", got)
	}
	if !slices.ContainsFunc(calls, func(s string) bool {
		return strings.Contains(s, "run --detach") && strings.Contains(s, "max-size=5mb") && strings.HasSuffix(s, containerTemplates["excalidraw"].image)
	}) {
		t.Errorf("calls: %v", calls)
	}
	for want, on := range map[string]deployHost{
		refusalNoSpace:       {freeBytes: 1 << 30, memoryLimit: true},
		refusalPortInUse:     {freeBytes: 3 << 30, memoryLimit: true, portInUse: true},
		refusalNoMemoryLimit: {freeBytes: 3 << 30},
	} {
		calls = nil
		if got := h.deploy(context.Background(), c, on); got != want || calls != nil {
			t.Errorf("want %q, got %q, calls %v", want, got, calls)
		}
	}
	for _, bad := range []deployChoice{{Template: "other", Port: 8080, LogMB: 5, MinFreeGB: 2}, {Template: "excalidraw", Port: 8484, LogMB: 5, MinFreeGB: 2}, {Template: "excalidraw", Port: 8080, LogMB: 7, MinFreeGB: 2}} {
		if bad.valid() {
			t.Errorf("valid: %v", bad)
		}
	}
}

func TestRemoveOnlyOwnContainers(t *testing.T) {
	own, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	out := `[{"Id":"` + own + `","Names":["oarfish-excalidraw"],"State":"running","Labels":{"oarfish.template":"excalidraw"}},{"Id":"` + other + `","Names":["db"],"State":"running"}]`
	var removed []string
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] == "rm" {
			removed = append(removed, args[len(args)-1])
		}
		return []byte(out), 0, nil
	}}
	if got := h.removeContainer(context.Background(), other); got != refusalContainerGone {
		t.Errorf("a foreign container: %q", got)
	}
	if got := h.removeContainer(context.Background(), own); got != refusalNone || !slices.Equal(removed, []string{own}) {
		t.Errorf("own: %q %v", got, removed)
	}
}

// An app with a minimum is refused on hardware with less memory.
func TestDeployMinimumMemory(t *testing.T) {
	c := deployChoice{Template: "jellyfin", Port: 8080, LogMB: 5, MinFreeGB: 2}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, totalBytes: 415 << 20}
	if got := (packageHost{}).deploy(context.Background(), c, on); got != refusalLittleMemory {
		t.Errorf("%q", got)
	}
}

// The facts of a deploy: what cannot be read refuses.
func TestDeployFacts(t *testing.T) {
	f := packageHost{root: t.TempDir()}
	on := f.deployFacts(deployChoice{Port: 8080})
	if on.freeBytes != 0 || on.memoryLimit || !on.portInUse {
		t.Errorf("%+v", on)
	}
	for _, name := range []string{"tcp", "tcp6"} {
		dir := filepath.Join(f.root, "proc/net")
		line := "  sl  local_address rem_address   st\n   0: 00000000:1F90 00000000:0000 0A 0\n"
		if os.MkdirAll(dir, 0o755) != nil || os.WriteFile(filepath.Join(dir, name), []byte(line), 0o644) != nil {
			t.Fatal("write")
		}
	}
	if !f.portBusy(8080) || f.portBusy(8081) {
		t.Error("port")
	}
}

// An app with data gets folders of the chosen place; one without gets none.
func TestDeployFolders(t *testing.T) {
	args := deployArgs(deployChoice{Template: "excalidraw", Port: 8080, LogMB: 5, MinFreeGB: 2}, "", "")
	if slices.Contains(args, "--volume") {
		t.Error(args)
	}
	args = deployArgs(deployChoice{Template: "syncthing", Port: 8081, LogMB: 5, MinFreeGB: 2}, "/mnt/daten/oarfish-apps/syncthing", "")
	line := strings.Join(args, " ")
	for _, want := range []string{"--publish 8081:8384", "--publish 22000:22000/udp", "--env PUID=0",
		"--volume /mnt/daten/oarfish-apps/syncthing/sync:/var/syncthing/Sync"} {
		if !strings.Contains(line, want) {
			t.Errorf("%s is missing in %s", want, line)
		}
	}
}
