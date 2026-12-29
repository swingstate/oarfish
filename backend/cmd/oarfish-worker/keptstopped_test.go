package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// keptRig is a host whose engine has one app with parts.
func keptRig(state, inspected string) (packageHost, *[]string, string, []string) {
	id, app := strings.Repeat("a", 64), ""
	for _, name := range slices.Sorted(maps.Keys(containerTemplates)) {
		if len(containerTemplates[name].parts) > 0 {
			app = name
			break
		}
	}
	calls := &[]string{}
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		switch args[0] {
		case "ps":
			return []byte(`[{"Id":"` + id + `","Names":["oarfish-` + app + `"],"Image":"i","State":"` + state +
				`","Labels":{"oarfish.template":"` + app + `"}}]`), 0, nil
		case "inspect":
			*calls = append(*calls, "inspect")
			return []byte(inspected), 0, nil
		}
		*calls = append(*calls, strings.Join(args, " "))
		return nil, 0, nil
	}}
	return h, calls, id, append([]string{id}, containerNames(app)[1:]...)
}

// What a person stops does not start with the hardware; a start gives it back
// (ADR 0019 A27).
func TestStoppedAppStaysStopped(t *testing.T) {
	for _, c := range []struct {
		step string
		want func(ids []string) []string
	}{
		{"stop", func(ids []string) (out []string) {
			for _, id := range ids {
				out = append(out, "stop "+id, "update --restart no "+id)
			}
			return out
		}},
		{"start", func(ids []string) (out []string) {
			for _, id := range slices.Backward(ids) {
				out = append(out, "update --restart always "+id, "start "+id)
			}
			return out
		}},
		// A restart never takes the policy away: a power cut in it would keep
		// the app stopped.
		{"restart", func(ids []string) (out []string) {
			for _, id := range ids {
				out = append(out, "stop "+id)
			}
			for _, id := range slices.Backward(ids) {
				out = append(out, "update --restart always "+id, "start "+id)
			}
			return out
		}},
	} {
		h, calls, id, ids := keptRig("running", "")
		if r := h.controlContainer(context.Background(), engineRef, c.step, id); r != refusalNone {
			t.Fatal(c.step, r)
		}
		if want := c.want(ids); !slices.Equal(*calls, want) {
			t.Errorf("%s: %q, want %q", c.step, *calls, want)
		}
	}
}

// An app stopped before this still has "always": the list takes it away while
// the engine still knows that a person stopped it.
func TestAppStoppedEarlierStaysStopped(t *testing.T) {
	for _, c := range []struct {
		state, facts string
		change       bool
	}{
		{"exited", "true always", true},
		// Ended by itself, or a start that failed: it starts again.
		{"exited", "false always", false},
		// Already done.
		{"exited", "true no", false},
		{"running", "true always", false},
	} {
		id := strings.Repeat("a", 64)
		h, calls, _, _ := keptRig(c.state, id+" "+c.facts+"\n")
		rows, _, _ := h.listContainers(context.Background(), engineRef)
		h.keepStoppedApps(context.Background(), rows)
		if got := ran(*calls, "update --restart no "+id); got != c.change {
			t.Errorf("%s %s: %q", c.state, c.facts, *calls)
		}
	}
}

// An own container without "start with the hardware" keeps its policy.
func TestStoppedOwnContainer(t *testing.T) {
	for _, boot := range []bool{true, false} {
		r, s := newOwnRig(t), ownSpec()
		s.Boot = boot
		_, p := r.plan(s)
		if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalNone {
			t.Fatal(got)
		}
		r.ps, r.calls = ownPS("oarfish-own-web", `{"oarfish.own":"web","oarfish.template":""}`), nil
		if got := r.controlContainer(context.Background(), engineRef, "stop", strings.Repeat("a", 64)); got != refusalNone {
			t.Fatal(got)
		}
		if ran(r.calls, "update --restart no") != boot {
			t.Errorf("boot %v: %q", boot, r.calls)
		}
	}
}
