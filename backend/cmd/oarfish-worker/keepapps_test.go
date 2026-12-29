package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestKeepStartedApps(t *testing.T) {
	h := packageHost{root: t.TempDir()}
	if !h.keepStartedApps() {
		t.Fatal("not written")
	}
	if b, err := os.ReadFile(h.path(keepDropIn)); err != nil || string(b) != "[Service]\nKillMode=process\n" {
		t.Fatalf("%q %v", b, err)
	}
	if !h.dropKeepFile() || !h.dropKeepFile() {
		t.Fatal("not removed")
	}
	if _, err := os.Stat(h.path(keepDropIn)); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
}

// A stop that Podman reports as failed counts when the app does not run then.
func TestStopOfAContainerThatWasAlreadyGone(t *testing.T) {
	id := strings.Repeat("a", 64)
	for running, want := range map[string]string{"false\n": refusalNone, "true\n": refusalEngineFailed, "": refusalEngineFailed} {
		h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			switch args[0] {
			case "ps":
				return []byte(`[{"Id":"` + id + `","Names":["x"],"Image":"i","State":"running"}]`), 0, nil
			case "inspect":
				if running == "" {
					return nil, 125, errors.New("no answer")
				}
				return []byte(running), 0, nil
			}
			return nil, 125, errors.New("exit status 125")
		}}
		if got := h.controlContainer(context.Background(), engineRef, "stop", id); got != want {
			t.Errorf("running %q: %q", running, got)
		}
	}
}
