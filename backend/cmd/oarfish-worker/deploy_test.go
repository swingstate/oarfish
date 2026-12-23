package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestDeploy(t *testing.T) {
	c := deployChoice{Template: "web", Port: 8080, LogMB: 5, MinFreeGB: 2}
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
		return strings.Contains(s, "run --detach") && strings.Contains(s, "max-size=5mb") && strings.HasSuffix(s, containerTemplates["web"].image)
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
	for _, bad := range []deployChoice{{Template: "other", Port: 8080, LogMB: 5, MinFreeGB: 2}, {Template: "web", Port: 8484, LogMB: 5, MinFreeGB: 2}, {Template: "web", Port: 8080, LogMB: 7, MinFreeGB: 2}} {
		if bad.valid() {
			t.Errorf("valid: %v", bad)
		}
	}
}

func TestRemoveOnlyOwnContainers(t *testing.T) {
	own, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	out := `[{"Id":"` + own + `","Names":["oarfish-web"],"State":"running","Labels":{"oarfish.template":"web"}},{"Id":"` + other + `","Names":["db"],"State":"running"}]`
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
