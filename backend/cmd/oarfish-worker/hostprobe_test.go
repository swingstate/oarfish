package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The vector of the preflight id: the SHA-256 of the text for the diagnostic
// object in the state absent. The core's host package holds the same vector in
// its test (TestPreflightVector); a change of the text fails both.
const vectorAbsent = "565906efbce335142b9e1665d7407261e279fe0d766069d101d930d55f5af5fa"

func TestPreflightVector(t *testing.T) {
	if got := preflightID("diagnostic", "probe", "absent"); got != vectorAbsent {
		t.Fatalf("preflight %s, want %s", got, vectorAbsent)
	}
}

func hostBody(cid, action, preflight string, managed bool) string {
	m := "false"
	if managed {
		m = "true"
	}
	return `{"v":1,"op":"host.probe","class":"hostread","correlation_id":"` + cid + `","action":"` + action +
		`","preflight":"` + preflight + `","managed":` + m + `}` + "\n"
}

// runHost runs host.probe with the marker in the given form and returns the
// refusal and the state of the result.
func runHost(t *testing.T, marker string, action, preflight string, managed bool) (string, string) {
	t.Helper()
	dir := rig(t)
	m := filepath.Join(t.TempDir(), "marker")
	switch marker {
	case "present":
		if err := os.WriteFile(m, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "folder":
		if err := os.Mkdir(m, 0o700); err != nil {
			t.Fatal(err)
		}
	case "link":
		if err := os.Symlink("/nonexistent", m); err != nil {
			t.Fatal(err)
		}
	}
	putRequest(t, dir, testCID, hostBody(testCID, action, preflight, managed), 0o600)
	var se bytes.Buffer
	if code := run([]string{"hostread"}, dir, m, productionVendor, packageHost{}, time.Now, &se); code != exitOK {
		t.Fatalf("exit %d: %s", code, se.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r result
	if err := dec.Decode(&r); err != nil || r.Refusal == nil || r.HostState == nil || r.Code != "success" || r.Op != "host.probe" {
		t.Fatalf("result %s: %v", data, err)
	}
	return *r.Refusal, *r.HostState
}

func TestHostProbeTransitions(t *testing.T) {
	pf := func(state string) string { return preflightID("diagnostic", "probe", state) }
	for _, c := range []struct {
		name, marker, action string
		managed              bool
		preflight            string
		refusal, state       string
	}{
		{"claim of an absent object", "absent", "claim", false, pf("absent"), "none", "managed"},
		{"claim of a foreign object", "present", "claim", false, pf("foreign"), "host_foreign_present", "foreign"},
		{"claim of a managed object", "absent", "claim", true, pf("managed"), "already_in_state", "managed"},
		{"claim of a drifted object", "present", "claim", true, pf("drifted"), "already_in_state", "drifted"},
		{"release of a managed object", "absent", "release", true, pf("managed"), "none", "absent"},
		{"release of a drifted object", "present", "release", true, pf("drifted"), "none", "foreign"},
		{"release of a foreign object", "present", "release", false, pf("foreign"), "host_not_managed", "foreign"},
		{"release of an absent object", "absent", "release", false, pf("absent"), "host_not_managed", "absent"},
		{"another preflight", "absent", "claim", false, pf("foreign"), "host_changed", "absent"},
		{"a folder for the marker", "folder", "claim", false, pf("absent"), "host_unknown", "unknown"},
		{"a link for the marker", "link", "claim", false, pf("absent"), "host_unknown", "unknown"},
		{"unknown before the preflight", "folder", "release", true, "0000000000000000000000000000000000000000000000000000000000000000", "host_unknown", "unknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			refusal, state := runHost(t, c.marker, c.action, c.preflight, c.managed)
			if refusal != c.refusal || state != c.state {
				t.Errorf("refusal %s state %s, want %s %s", refusal, state, c.refusal, c.state)
			}
		})
	}
}

// The members of host.probe belong to it alone: a worker.probe with them, or
// a host.probe without one of them, is no usable request.
func TestHostProbeMembers(t *testing.T) {
	pf := preflightID("diagnostic", "probe", "absent")
	for name, body := range map[string]string{
		"worker.probe with an action":   `{"v":1,"op":"worker.probe","class":"hostread","correlation_id":"` + testCID + `","action":"claim"}` + "\n",
		"host.probe without managed":    `{"v":1,"op":"host.probe","class":"hostread","correlation_id":"` + testCID + `","action":"claim","preflight":"` + pf + `"}` + "\n",
		"host.probe without action":     `{"v":1,"op":"host.probe","class":"hostread","correlation_id":"` + testCID + `","preflight":"` + pf + `","managed":false}` + "\n",
		"host.probe with a member more": `{"v":1,"op":"host.probe","class":"hostread","correlation_id":"` + testCID + `","action":"claim","preflight":"` + pf + `","managed":false,"path":"/"}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := rig(t)
			putRequest(t, dir, testCID, body, 0o600)
			if code, _ := runWorker(dir, "hostread"); code != exitNoRequest {
				t.Errorf("exit %d, want %d", code, exitNoRequest)
			}
		})
	}
}
