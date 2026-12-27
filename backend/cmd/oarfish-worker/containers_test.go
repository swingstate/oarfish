package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestContainers(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	podman := `[{"Id":"` + a + `","Names":["web"],"Image":"docker.io/library/nginx","State":"exited"},{"Id":"` + b + `","Names":["db\u001b[31m"],"Image":"x","State":"running"}]`
	docker := `{"ID":"` + a + `","Names":"web","Image":"nginx","State":"exited"}` + "\n" + `{"ID":"` + b + `","Names":"db","Image":"x","State":"weird"}` + "\n"
	for engine, out := range map[string]string{engineRef: podman, engineDocker: docker} {
		var calls []string
		h := packageHost{run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
			calls = append(calls, path+" "+strings.Join(args, " "))
			if args[0] == "ps" {
				return []byte(out), 0, nil
			}
			return nil, 0, nil
		}}
		rows, more, refusal := h.listContainers(context.Background(), engine)
		if refusal != refusalNone || more || len(rows) != 2 {
			t.Fatalf("%s: %v %v %q", engine, rows, more, refusal)
		}
		for _, r := range rows {
			if strings.ContainsRune(r.Name, 0x1b) {
				t.Errorf("%s: control character in %q", engine, r.Name)
			}
		}
		if engine == engineRef && rows[0].State != "running" {
			t.Errorf("running first: %v", rows)
		}
		if engine == engineDocker && !slices.ContainsFunc(rows, func(r containerRow) bool { return r.State == "other" }) {
			t.Errorf("unknown state: %v", rows)
		}
		if got := h.controlContainer(context.Background(), engine, "start", a); got != refusalNone {
			t.Errorf("%s: start %q", engine, got)
		}
		if last := calls[len(calls)-1]; !strings.HasSuffix(last, "start "+a) {
			t.Errorf("%s: %q", engine, last)
		}
		n := len(calls)
		for name, got := range map[string]string{
			"gone":     h.controlContainer(context.Background(), engine, "stop", strings.Repeat("c", 64)),
			"bad step": h.controlContainer(context.Background(), engine, "rm", a),
			"bad id":   h.controlContainer(context.Background(), engine, "stop", "web"),
		} {
			if got != refusalContainerGone {
				t.Errorf("%s: %s %q", engine, name, got)
			}
		}
		for _, c := range calls[n:] {
			if !strings.Contains(c, " ps ") {
				t.Errorf("%s: ran %q", engine, c)
			}
		}
	}
	for _, bad := range []string{"", "{}", `[{"Id":"short"}]`} {
		if _, err := parsePodman([]byte(bad)); err == nil {
			t.Errorf("podman accepted %q", bad)
		}
	}
	if _, err := parseDocker([]byte("not json\n")); err == nil {
		t.Error("docker accepted text")
	}
}

func TestRunContainers(t *testing.T) {
	id := strings.Repeat("a", 64)
	f := newEngineFake(t)
	var asUID uint32
	f.h.userRun = func(uid, _ uint32) func(context.Context, string, []string) ([]byte, int, error) {
		asUID = uid
		return func(context.Context, string, []string) ([]byte, int, error) {
			return []byte(`[{"Id":"` + id + `","Names":["web"],"Image":"x","State":"exited"}]`), 0, nil
		}
	}
	var res result
	runContainers(f.h, request{Op: opContainersList, Engine: engineRef}, &res)
	if *res.Refusal != refusalEngineMissing {
		t.Errorf("no user: %q", *res.Refusal)
	}
	f.write("etc/passwd", engineUser+":x:998:998:c:"+engineHome+":/usr/sbin/nologin\n")
	res = result{}
	runContainers(f.h, request{Op: opContainersList, Engine: engineRef}, &res)
	if *res.Refusal != refusalNone || res.Containers == nil || len(res.Containers.Rows) != 1 || asUID != 998 {
		t.Errorf("list: %q %v %d", *res.Refusal, res.Containers, asUID)
	}
	f.write("etc/passwd", engineUser+":x:0:0:c:"+engineHome+":/bin/sh\n")
	res = result{}
	runContainers(f.h, request{Op: opContainersStart, Engine: engineRef, Container: id}, &res)
	if *res.Refusal != refusalEngineMissing {
		t.Errorf("root as engine user: %q", *res.Refusal)
	}
}

// A warning beside the answer is not part of it.
func TestProgramAnswerWithoutItsWarnings(t *testing.T) {
	out, code, err := runStdout(context.Background(), "/bin/sh", []string{"-c", "echo warning >&2; echo answer"})
	if err != nil || code != 0 || string(out) != "answer\n" {
		t.Fatalf("%q %d %v", out, code, err)
	}
}

// Every operation on containers reaches runContainers: one that does not would
// write a result without a refusal, which the broker refuses.
func TestEveryContainersOperationIsCarried(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(src), "case opContainersList,")
	line, _, _ := strings.Cut(after, "\n")
	for _, name := range []string{"opContainersSizes", "opContainersStart", "opContainersStop", "opContainersRestart", "opContainersUse", "opContainersDeploy", "opContainersRemove"} {
		if !strings.Contains(line, name) {
			t.Errorf("%s is not carried", name)
		}
	}
}

// A restart of Podman is a stop and a start (ADR 0019 A15).
func TestRestartIsStopAndStart(t *testing.T) {
	id := strings.Repeat("a", 64)
	var calls []string
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] == "ps" {
			return []byte(`[{"Id":"` + id + `","Names":["x"],"Image":"i","State":"running"}]`), 0, nil
		}
		calls = append(calls, args[0])
		return nil, 0, nil
	}}
	if r := h.controlContainer(context.Background(), engineRef, "restart", id); r != refusalNone {
		t.Fatal(r)
	}
	if !slices.Equal(calls, []string{"stop", "start"}) {
		t.Errorf("%v", calls)
	}
}
