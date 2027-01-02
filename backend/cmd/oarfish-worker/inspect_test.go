package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/containerview"
)

const inspected = `[{"RestartCount":2,
 "State":{"Running":true,"StartedAt":"2026-12-27T10:00:00.5+01:00","ExitCode":0,"Health":{"Status":"healthy"}},
 "Config":{"Env":["PASSWORD=hunter2"],"Cmd":["serve","--token","abc"],"Labels":{"a":"b"}},
 "HostConfig":{"Memory":268435456,"NetworkMode":"pasta","RestartPolicy":{"Name":"always"}},
 "NetworkSettings":{"Networks":{},"Ports":{"80/tcp":[{"HostIp":"192.168.1.2","HostPort":"8081"}],"53/udp":null,"nonsense":null}},
 "Mounts":[{"Type":"bind","Source":"/srv/oarfish-apps/x/data","Destination":"/data","RW":true},{"Type":"cgroup","Destination":"/c"}]}]`

// Of an inspection only the named members are read: nothing of the
// environment or the command.
func TestParseInspect(t *testing.T) {
	d, err := parseInspect([]byte(inspected))
	if err != nil || !d.Valid() {
		t.Fatalf("%v %+v", err, d)
	}
	out, _ := json.Marshal(d)
	want := `{"health":"healthy","restart":"always","restarts":2,"started":"2026-12-27T09:00:00Z","network":"pasta",` +
		`"ports":[{"port":53,"proto":"udp"},{"port":80,"proto":"tcp","host":8081}],"mounts":[{"kind":"bind","path":"/data","source":"/srv/oarfish-apps/x/data","write":true}],"memory_limit_kib":262144}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	for _, bad := range []string{"", "{}", "[]", `[{},{}]`} {
		if _, err := parseInspect([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestLogEnd(t *testing.T) {
	l := logEnd([]byte("\x1b[31mred\x1b[0m\tline\npassword=hunter2\x07\n"), false)
	if !l.Valid() || !l.Masked || l.Cut || len(l.Lines) != 2 || l.Lines[0] != "red    line" || strings.Contains(l.Lines[1], "hunter2") {
		t.Errorf("%+v", l)
	}
	// Half a first line is dropped: it may have lost the name that masks it.
	if l := logEnd([]byte("ret-value\nwhole\n"), true); !l.Cut || len(l.Lines) != 1 || l.Lines[0] != "whole" {
		t.Errorf("cut: %+v", l)
	}
	if l := logEnd(nil, false); !l.Valid() || len(l.Lines) != 0 {
		t.Errorf("empty: %+v", l)
	}
	// The newest lines that fit stay, also when each grows as JSON.
	big := strings.Repeat(strings.Repeat("<", containerview.MaxLine)+"\n", 500) + "last\n"
	l = logEnd([]byte(big), false)
	if !l.Valid() || !l.Cut || l.Lines[len(l.Lines)-1] != "last" {
		t.Errorf("big: valid %v cut %v lines %d", l.Valid(), l.Cut, len(l.Lines))
	}
}

func TestTailOutput(t *testing.T) {
	o := &tailOutput{max: 4}
	for _, s := range []string{"abc", "def", "ghij", "k"} {
		o.Write([]byte(s))
	}
	if data, cut := o.end(); string(data) != "hijk" || !cut {
		t.Errorf("%q %v", data, cut)
	}
}

// A log is read only of a container the engine lists, with fixed arguments.
func TestContainerEnd(t *testing.T) {
	id := strings.Repeat("a", 64)
	var asked []string
	h := packageHost{
		run: func(context.Context, string, []string) ([]byte, int, error) {
			return []byte(`[{"Id":"` + id + `","Names":["web"],"Image":"x","State":"running"}]`), 0, nil
		},
		logs: func(_ context.Context, _ string, args []string) ([]byte, bool, int, error) {
			asked = args
			return []byte("hello\n"), false, 0, nil
		},
	}
	l, refusal := h.containerEnd(context.Background(), engineRef, id, 100)
	if refusal != refusalNone || len(l.Lines) != 1 || strings.Join(asked, " ") != "logs --timestamps --tail 100 "+id {
		t.Fatalf("%q %+v %v", refusal, l, asked)
	}
	if _, refusal := h.containerEnd(context.Background(), engineRef, strings.Repeat("b", 64), 100); refusal != refusalContainerGone {
		t.Errorf("gone: %q", refusal)
	}
}
