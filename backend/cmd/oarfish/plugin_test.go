package main

import (
	"slices"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
)

// The plugin mode refuses anything but one known id, and without the stream
// of systemd it ends with an error, not a hang.
func TestPluginModeArguments(t *testing.T) {
	t.Setenv("LISTEN_FDS", "")
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"probe", "x"}, 2},
		{[]string{"other"}, 2},
		{[]string{"../probe"}, 2},
		{[]string{"probe"}, 1},
	} {
		if got := runPlugin(c.args); got != c.want {
			t.Errorf("%v: %d, want %d", c.args, got, c.want)
		}
	}
}

// The plugins the mode runs are the plugins whose manifests the core embeds.
func TestPluginModeKnowsTheBuiltins(t *testing.T) {
	var ids []string
	for _, b := range manifest.Builtins() {
		ids = append(ids, b.ID)
	}
	var mode []string
	for id := range plugins {
		mode = append(mode, id)
	}
	slices.Sort(mode)
	if !slices.Equal(ids, mode) {
		t.Fatalf("builtins %v, plugin mode %v", ids, mode)
	}
}
