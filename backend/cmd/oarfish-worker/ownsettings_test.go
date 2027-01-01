package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

// A change of an own container: the values stay unseen, the image stays, and
// where the container does not stay up the old description returns.
func TestOwnSettings(t *testing.T) {
	image := "docker.io/library/nginx@sha256:" + strings.Repeat("1", 64)
	id := strings.Repeat("a", 64)
	root := t.TempDir()
	for name, text := range map[string]string{
		"/proc/net/tcp": "header\n", "/proc/net/tcp6": "header\n", "/proc/net/udp": "header\n", "/proc/net/udp6": "header\n",
	} {
		p := filepath.Join(root, name)
		if os.MkdirAll(filepath.Dir(p), 0o700) != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
			t.Fatal(name)
		}
	}
	uid := os.Getuid()
	if os.MkdirAll(filepath.Join(root, passFolder(uid)), 0o700) != nil {
		t.Fatal("pass")
	}
	var calls, vars []string
	up := true
	h := packageHost{root: root, stateDir: t.TempDir(), pause: time.Millisecond,
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			switch {
			case args[0] == "ps":
				return []byte(`[{"Id":"` + id + `","Names":["oarfish-own-web"],"Image":"` + image + `","State":"running","Labels":{"oarfish.own":"web"}}]`), 0, nil
			case args[0] == "image" && args[1] == "inspect":
				return []byte(`[{"Digest":"sha256:` + strings.Repeat("1", 64) + `","Architecture":"arm64"}]`), 0, nil
			case args[0] == "inspect":
				if up {
					return []byte("true 5 0\n"), 0, nil
				}
				return []byte("false 0 5\n"), 0, nil
			case args[0] == "run":
				if i := slices.Index(args, "--env-file"); i >= 0 {
					b, _ := os.ReadFile(filepath.Join(root, args[i+1]))
					vars = append(vars, string(b))
				}
				// Only the new description fails to stay up.
				up = !strings.Contains(strings.Join(args, " "), "9999:")
			}
			return nil, 0, nil
		}}
	old := owncontainer.Spec{Name: "web", Image: "docker.io/library/nginx:latest", Ports: []owncontainer.Port{{Host: 8090, Inside: 80, Proto: "tcp"}},
		Env: []owncontainer.Var{{Name: "A", Value: "hidden"}}, MemoryMB: 256, LogMB: 5, MinFreeGB: 2}
	if err := h.keepOwn(ownRecord{Spec: old, Image: image, Step: stepDone}); err != nil {
		t.Fatal(err)
	}
	a := h.ownSettings(context.Background(), "web")
	if a.Code != refusalNone || a.Spec == nil || !a.Spec.Change || a.Spec.Env[0] != (owncontainer.Var{Name: "A", Keep: true}) {
		t.Fatalf("read %+v", a)
	}
	on := deployHost{memoryLimit: true, memoryMB: 4000, uid: uid, gid: os.Getgid()}
	change := func(port int) string {
		s := *a.Spec
		s.Ports = []owncontainer.Port{{Host: port, Inside: 80, Proto: "tcp"}}
		s.MemoryMB = 512
		refusal, plan := h.planOwn(context.Background(), &s, on, time.Now())
		if refusal != refusalNone {
			t.Fatalf("plan: %q", refusal)
		}
		b, _ := os.ReadFile(filepath.Join(h.stateDir, planName(plan.ID)))
		if !strings.Contains(string(b), `"hidden"`) {
			t.Fatalf("the kept value is not in the plan: %s", b)
		}
		next := old
		next.Ports, next.MemoryMB = s.Ports, 512
		return h.changeOwn(context.Background(), &next, image, on)
	}
	if got := change(8091); got != refusalNone {
		t.Fatalf("%q %v", got, calls)
	}
	r, err := h.readOwn("web")
	if err != nil || r.Step != stepDone || r.Settings || r.Spec.MemoryMB != 512 || r.Spec.Ports[0].Host != 8091 || r.Spec.Change {
		t.Fatalf("record %+v %v", r, err)
	}
	if vars[len(vars)-1] != "A=hidden\n" || slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "pull ") }) {
		t.Errorf("%q %v", vars, calls)
	}
	if got := change(9999); got != refusalRolledBack {
		t.Fatalf("%q %v", got, calls)
	}
	r, err = h.readOwn("web")
	if err != nil || r.Step != stepDone || r.Spec.Ports[0].Host != 8091 || ran(calls, "unshare") {
		t.Errorf("way back: %+v %v", r, err)
	}
}
