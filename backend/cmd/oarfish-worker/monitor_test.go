package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestAppState(t *testing.T) {
	line := func(id, restarts, running, stopped, policy, health string) string {
		return strings.Join([]string{id, restarts, running, stopped, policy, health}, "|") + "\n"
	}
	for _, c := range []struct {
		name, state, stopped, policy, health string
		expected                             bool
	}{
		{"runs", "running", "false", "always", "healthy", true},
		{"stopped by itself", "exited", "false", "always", "", true},
		{"stopped by a person", "exited", "true", "no", "", false},
		{"forgotten stop, policy taken away", "exited", "false", "no", "", false},
		{"unhealthy", "running", "false", "always", "unhealthy", true},
		{"a word the page does not know", "running", "false", "always", "<b>", true},
	} {
		h, _, id, ids := keptRig(c.state, "")
		var out string
		for _, i := range ids {
			out += line(i, "3", "true", c.stopped, c.policy, c.health)
		}
		h.run = answerInspect(h, out)
		rows, _, refusal := h.listContainers(context.Background(), engineRef)
		if refusal != refusalNone {
			t.Fatal(refusal)
		}
		h.addAppState(context.Background(), rows)
		r := rows[0]
		want := c.health
		if want == "<b>" {
			want = ""
		}
		if r.ID != id || r.Expected != c.expected || r.Restarts != 3 || r.Health != want || r.PartDown {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	// A part that does not run counts to its app.
	h, _, _, ids := keptRig("running", "")
	out := line(ids[0], "0", "true", "false", "always", "")
	for _, i := range ids[1:] {
		out += line(i, "7", "false", "false", "always", "")
	}
	rows := []containerRow{{ID: ids[0], Name: "oarfish-" + partApp(), Template: partApp(), State: "running", PartIDs: ids[1:]}}
	h.run = answerInspect(h, out)
	h.addAppState(context.Background(), rows)
	if !rows[0].PartDown || rows[0].Restarts != 7 {
		t.Errorf("part: %+v", rows[0])
	}
}

// A container that is not an app of Oarfish is not looked at.
func TestAppStateLeavesForeignContainers(t *testing.T) {
	h := packageHost{run: func(context.Context, string, []string) ([]byte, int, error) {
		t.Fatal("the engine was asked")
		return nil, 0, nil
	}}
	h.addAppState(context.Background(), []containerRow{{ID: strings.Repeat("a", 64), Name: "web", State: "exited"}})
}

func TestOwnCheck(t *testing.T) {
	r := newOwnRig(t)
	on := func() deployHost { return r.deployFacts(deployChoice{}) }
	if got, refusal := r.checkOwnImages(context.Background(), on()); refusal != refusalNone || got == nil || len(got) != 0 {
		t.Fatalf("none: %v %q", got, refusal)
	}
	r.made()
	check := func(want string) {
		t.Helper()
		got, refusal := r.checkOwnImages(context.Background(), on())
		if refusal != refusalNone || !slices.Equal(got, []ownImage{{Name: "web", State: want}}) {
			t.Fatalf("%v %q, want %s", got, refusal, want)
		}
		for _, c := range r.calls {
			if strings.Contains(c, " pull ") || strings.Contains(c, " stop ") || strings.Contains(c, " run ") {
				t.Errorf("the check changed something: %s", c)
			}
		}
	}
	check(imageCurrent)
	r.index = strings.ReplaceAll(r.index, "eeee", "abab")
	check(imageNewer)
	r.fail, r.said = "manifest inspect", "no such host"
	check(imageUnknown)
	r.said = "Error: parsing manifest blob ..." // no list of architectures
	check(imageUnknown)
}

func partApp() string {
	for _, name := range slices.Sorted(maps.Keys(containerTemplates)) {
		if len(containerTemplates[name].parts) > 0 {
			return name
		}
	}
	return ""
}

// answerInspect answers inspect with out and everything else as h does.
func answerInspect(h packageHost, out string) func(context.Context, string, []string) ([]byte, int, error) {
	run := h.run
	return func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		if args[0] == "inspect" {
			return []byte(out), 0, nil
		}
		return run(ctx, path, args)
	}
}
